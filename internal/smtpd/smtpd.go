// Package smtpd implements a basic SMTP server.
//
// This is a modified version of https://github.com/mhale/smtpd (v0.8.3, copied in October 2024) with these changes:
//
// Features
//   - Listening on a Unix socket (Server.Protocol and Server.SocketPerm), where a client has no IP address (#373).
//   - Mailpit Chaos: sender, recipient and authentication responses which fail on request (see the chaos package).
//   - MsgIDHandler is given the username of an authenticated client (#521).
//   - Server.IgnoreRejectedRecipients accepts a message for rejected recipients and drops it (#549).
//   - EHLO also advertises 8BITMIME (#648) and SMTPUTF8 (#496).
//
// Protocol
//   - MAIL FROM and RCPT TO are read more strictly, and an address is checked with net/mail: no control
//     characters, whitespace only in a quoted local part (#731), and at most 1024 characters (#620). This stops
//     header injection (GHSA-54wq-72mp-cq7c).
//   - MAIL FROM parameters must be separated by a space. An unsupported optional parameter is ignored (#407), the
//     SIZE and AUTH parameters are checked (#744).
//   - HELO or EHLO is required before MAIL (#621), and MAIL can not start while a transaction is in progress (#623).
//   - A MAIL command which is refused ends the transaction, so RCPT and DATA do not go on with the sender before it.
//   - A handler is only called for a message which has a recipient which was accepted (one for which they were
//     all rejected and dropped is acknowledged, and nothing more).
//   - XCLIENT arguments which are not name=value are ignored.
//   - The Received header is only made for a message which is passed on, and its date has no padded day.
//   - The "with" clause of the Received header is SMTP, ESMTP, ESMTPS, ESMTPA or ESMTPSA as per RFC 3848, rather
//     than always SMTP, so a message records whether it arrived over TLS and from an authenticated client (#785).
//   - TLS session tickets are not sent unless --smtp-tls-session-tickets is set, as some clients (Microsoft's outbound
//     mail servers) abort a TLS 1.3 handshake when the ticket comes with the server's Finished message (#785).
//
// Limits and robustness
//   - A command line is at most 2048 bytes (GHSA-w878-pj84-3j5v).
//   - The size of the data is checked as it is read, so a very long line is refused early (GHSA-r553-m4fv-5v97).
//     The rest of a message which is too large is read and dropped so it is not taken for commands.
//   - A client which disconnects during DATA is logged, and its session ends without a response (#721).
//   - A message is kept in pieces and put together once, and the bytes held by all the sessions at once are
//     limited (452 4.3.1 beyond it), so many senders can not use up the memory.
//   - At most 1000 connections (421 beyond), and an error accepting one (such as too many open files) is retried
//     rather than ending the server.
//   - A panic in a session ends that session (with 451), not the process.
//   - Relaying and forwarding (relay.go, forward.go) have time limits for connecting and for a pause in the
//     conversation (see smtpdial.go), so a server which does not answer does not hold the session of the sender.
//   - Shutdown waits for the open sessions to end (for up to 30 seconds, or until its context is done), it used to
//     return at once.
//   - The TLS handshake of a client which must use TLS (and so has no STARTTLS) is within the timeout.
//   - The reverse DNS lookup of a client is made in the background with a time limit, and is remembered for a
//     while (see hostcache.go), so a slow one does not stop other clients from connecting.
//
// Code
//   - Server.Appname is Server.AppName, and writef returns nothing as nothing used what it returned.
//   - ConfigureTLSWithPassphrase is removed (it used a deprecated function), and the counters are atomic types.
//   - The patterns are built once, rather than for each message, and the data races found by the race detector
//     are fixed.
package smtpd

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/mail"
	"os"
	"regexp"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/axllent/mailpit/internal/connlimit"
	"github.com/axllent/mailpit/internal/logger"
	"github.com/axllent/mailpit/internal/smtpd/chaos"
)

var (
	// Debug `true` enables verbose logging.
	Debug      = false
	rcptToRE   = regexp.MustCompile(`(?i)TO: ?<([^<>\v]+)>( |$)(.*)?`)
	mailFromRE = regexp.MustCompile(`(?i)FROM: ?<(|[^<>\v]+)>( |$)(.*)?`) // Delivery Status Notifications are sent with "MAIL FROM:<>"

	// extract mail size from 'MAIL FROM' parameter
	mailFromSizeRE = regexp.MustCompile(`(?U)(^| )[Ss][Ii][Zz][Ee]=(.*)($| )`)

	// extract auth from 'MAIL FROM' parameter
	mailFromAuthRE = regexp.MustCompile(`(?U)(^| )[Aa][Uu][Tt][Hh]=(.*)($| )`)

	// checkErrFormatRE matches SMTP error responses with a status code prefix
	checkErrFormatRE = regexp.MustCompile(`^([2-5][0-9]{2})[\s\-](.+)$`)
)

// Handler function called upon successful receipt of an email.
// Results in a "250 2.0.0 Ok: queued" response.
type Handler func(remoteAddr net.Addr, from string, to []string, data []byte) error

// MsgIDHandler function called upon successful receipt of an email. Returns a message ID.
// Results in a "250 2.0.0 Ok: queued as <message-id>" response.
type MsgIDHandler func(remoteAddr net.Addr, from string, to []string, data []byte, username *string) (string, error)

// HandlerRcpt function called on RCPT. Return accept status.
type HandlerRcpt func(remoteAddr net.Addr, from string, to string) bool

// AuthHandler function called when a login attempt is performed. Returns true if credentials are correct.
type AuthHandler func(remoteAddr net.Addr, mechanism string, username []byte, password []byte, shared []byte) (bool, error)

// ErrServerClosed is the default message when a server closes a connection
var ErrServerClosed = errors.New("Server has been closed")

// errLineTooLong is returned by readLine when an SMTP command line exceeds the
// maximum buffered length. Its text is a valid SMTP reply so callers may write
// it directly to the client.
var errLineTooLong = errors.New("500 5.5.2 Line too long")

// ListenAndServe listens on the TCP network address addr
// and then calls Serve with handler to handle requests
// on incoming connections.
func ListenAndServe(addr string, handler Handler, appName string, hostname string) error {
	srv := &Server{Addr: addr, Handler: handler, AppName: appName, Hostname: hostname}
	return srv.ListenAndServe()
}

// ListenAndServeTLS listens on the TCP network address addr
// and then calls Serve with handler to handle requests
// on incoming connections. Connections may be upgraded to TLS if the client requests it.
func ListenAndServeTLS(addr string, certFile string, keyFile string, handler Handler, appName string, hostname string) error {
	srv := &Server{Addr: addr, Handler: handler, AppName: appName, Hostname: hostname}
	err := srv.ConfigureTLS(certFile, keyFile)
	if err != nil {
		return err
	}
	return srv.ListenAndServe()
}

type maxSizeExceededError struct {
	limit int
}

func maxSizeExceeded(limit int) maxSizeExceededError {
	return maxSizeExceededError{limit}
}

// Error uses the RFC 5321 response message in preference to RFC 1870.
// RFC 3463 defines enhanced status code x.3.4 as "Message too big for system".
func (err maxSizeExceededError) Error() string {
	return fmt.Sprintf("552 5.3.4 Requested mail action aborted: exceeded storage allocation (%d)", err.limit)
}

// insufficientStorageError is returned by readData when too many messages are being received at once. It is a
// temporary failure, so the client is expected to try again.
type insufficientStorageError struct{}

func (insufficientStorageError) Error() string {
	return "452 4.3.1 Insufficient system storage, too many messages are being received, please try again later"
}

// maxConnections is the maximum number of concurrent SMTP sessions.
// It is a variable only so that tests can lower it.
var maxConnections = connlimit.Max

// maxConnectionsPerAddress is the maximum number of concurrent SMTP sessions from one address (an IPv4 address, or an
// IPv6 /64), so one client cannot take all of them. It is a variable only so that tests can lower it.
var maxConnectionsPerAddress = connlimit.MaxPerAddress

// LogFunc is a function capable of logging the client-server communication.
type LogFunc func(remoteIP, verb, line string)

// Server is an SMTP server.
type Server struct {
	Addr                     string // TCP address to listen on, defaults to ":25" (all addresses, port 25) if empty
	AppName                  string
	AuthHandler              AuthHandler
	AuthMechs                map[string]bool // Override list of allowed authentication mechanisms. Currently supported: LOGIN, PLAIN, CRAM-MD5. Enabling LOGIN and PLAIN will reduce RFC 4954 compliance.
	AuthRequired             bool            // Require authentication for every command except AUTH, EHLO, HELO, NOOP, RSET or QUIT as per RFC 4954. Ignored if AuthHandler is not configured.
	DisableReverseDNS        bool            // Disable reverse DNS lookups, enforces "unknown" hostname
	Handler                  Handler
	HandlerRcpt              HandlerRcpt
	Hostname                 string
	LogRead                  LogFunc
	LogWrite                 LogFunc
	MaxSize                  int // Maximum message size allowed, in bytes
	MaxRecipients            int // Maximum number of recipients, defaults to 100.
	MsgIDHandler             MsgIDHandler
	IgnoreRejectedRecipients bool // Accept emails to rejected recipients with 2xx response but silently drop them
	Timeout                  time.Duration
	TLSConfig                *tls.Config
	TLSListener              bool        // Listen for incoming TLS connections only (not recommended as it may reduce compatibility). Ignored if TLS is not configured.
	TLSRequired              bool        // Require TLS for every command except NOOP, EHLO, STARTTLS, or QUIT as per RFC 3207. Ignored if TLS is not configured.
	Protocol                 string      // Default tcp, supports unix
	SocketPerm               fs.FileMode // if using Unix socket, socket permissions

	initLimits   sync.Once
	limiter      *connlimit.Limiter
	perAddress   *connlimit.PerAddress
	inShutdown   atomic.Int32 // server was closed or shutdown
	openSessions atomic.Int32 // count of open sessions
	mu           sync.Mutex
	shutdownChan chan struct{}              // let the sessions know we are shutting down
	listeners    map[*net.Listener]struct{} // being served, closed by Close and Shutdown (guarded by mu)

	XClientAllowed []string // List of XCLIENT allowed IP addresses

	// lookupAddr is the reverse DNS lookup, net.DefaultResolver.LookupAddr if nil (it is set by the tests).
	lookupAddr func(ctx context.Context, ip string) ([]string, error)
	// reverseDNSTimeout is how long a reverse DNS lookup may take, defaultReverseDNSTimeout if zero (it is set by the tests).
	reverseDNSTimeout time.Duration
	// debug logs the sessions of this server as Debug does (it is set by the tests, which cannot change Debug while the
	// sessions of other tests read it).
	debug bool
	// hosts remembers the host names which were looked up for a while.
	hosts hostCache
	// receiving limits how many bytes of messages are held by sessions at once, nil for no limit (it is set by Serve
	// if MaxSize is, and by the tests).
	receiving *receiveLimit
}

// reverseDNSGrace is how much longer than the timeout of the lookup a session waits for its result, so the lookup
// (which stops at the timeout, and keeps the failure in the cache) has finished first. A lookup which does not stop
// is not waited for any longer than this.
const reverseDNSGrace = 250 * time.Millisecond

// defaultReverseDNSTimeout is how long a reverse DNS lookup may take before the remote host is "unknown".
const defaultReverseDNSTimeout = 2 * time.Second

// reverseLookup returns the host name of an IP address, or "unknown" if it has none or the lookup takes
// longer than the timeout. The name comes from DNS the owner of the address controls, so how long it takes
// is up to them.
func (srv *Server) reverseLookup(ip string) string {
	timeout := srv.reverseDNSTimeout
	if timeout <= 0 {
		timeout = defaultReverseDNSTimeout
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	lookup := srv.lookupAddr
	if lookup == nil {
		lookup = net.DefaultResolver.LookupAddr
	}

	if host, ok := srv.hosts.get(ip); ok {
		return host
	}

	names, err := lookup(ctx, ip)
	if err != nil || len(names) == 0 {
		srv.hosts.put(ip, "unknown", false)

		return "unknown"
	}

	srv.hosts.put(ip, names[0], true)

	return names[0]
}

// ConfigureTLS creates a TLS configuration from certificate and key files.
//
// TLS session tickets are disabled. Go's TLS 1.3 server sends a session ticket in the same flight as its Finished
// message, before it has received the client's Finished (RFC 8446 section 4.6.1 allows this). Some clients (such as
// Microsoft's outbound mail servers) abort the handshake when it does, then deliver the message without TLS (#785).
// See https://github.com/golang/go/issues/70232. Set TLSConfig.SessionTicketsDisabled to false to send them.
func (srv *Server) ConfigureTLS(certFile string, keyFile string) error {
	cfg, err := loadTLSConfig(certFile, keyFile)
	if err != nil {
		return err
	}
	srv.TLSConfig = cfg
	return nil
}

func loadTLSConfig(certFile, keyFile string) (*tls.Config, error) {
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, err
	}
	return &tls.Config{Certificates: []tls.Certificate{cert}, SessionTicketsDisabled: true}, nil
}

// // ConfigureTLSWithPassphrase creates a TLS configuration from a certificate,
// // an encrypted key file and the associated passphrase:
// func (srv *Server) ConfigureTLSWithPassphrase(
// 	certFile string,
// 	keyFile string,
// 	passphrase string,
// ) error {
// 	certPEMBlock, err := os.ReadFile(certFile)
// 	if err != nil {
// 		return err
// 	}
// 	keyPEMBlock, err := os.ReadFile(keyFile)
// 	if err != nil {
// 		return err
// 	}
// 	keyDERBlock, _ := pem.Decode(keyPEMBlock)
// 	keyPEMDecrypted, err := x509.DecryptPEMBlock(keyDERBlock, []byte(passphrase))
// 	if err != nil {
// 		return err
// 	}
// 	var pemBlock pem.Block
// 	pemBlock.Type = keyDERBlock.Type
// 	pemBlock.Bytes = keyPEMDecrypted
// 	keyPEMBlock = pem.EncodeToMemory(&pemBlock)
// 	cert, err := tls.X509KeyPair(certPEMBlock, keyPEMBlock)
// 	if err != nil {
// 		return err
// 	}
// 	srv.TLSConfig = &tls.Config{Certificates: []tls.Certificate{cert}}
// 	return nil
// }

// ListenAndServe listens on the either a TCP network address srv.Addr or
// alternatively a Unix socket. and then calls Serve to handle requests on
// incoming connections. If srv.Addr is blank, ":25" is used.
func (srv *Server) ListenAndServe() error {
	if srv.inShutdown.Load() != 0 {
		return ErrServerClosed
	}

	if srv.Addr == "" {
		srv.Addr = ":25"
	}
	if srv.AppName == "" {
		srv.AppName = "smtpd"
	}
	if srv.Hostname == "" {
		srv.Hostname, _ = os.Hostname()
	}
	if srv.Timeout == 0 {
		srv.Timeout = 5 * time.Minute
	}
	if srv.Protocol == "" {
		srv.Protocol = "tcp"
	}

	var ln net.Listener
	var err error

	// If TLSListener is enabled, listen for TLS connections only.
	if srv.TLSConfig != nil && srv.TLSListener {
		ln, err = tls.Listen(srv.Protocol, srv.Addr, srv.TLSConfig)
	} else {
		ln, err = net.Listen(srv.Protocol, srv.Addr)
	}

	if err != nil {
		return err
	}

	if srv.Protocol == "unix" {
		// set permissions
		if err := os.Chmod(srv.Addr, srv.SocketPerm); err != nil {
			return err
		}
	}

	return srv.Serve(ln)
}

func (srv *Server) serveBoth(smtp, smtps net.Listener) error {
	results := make(chan error, 2)
	go func() { results <- srv.Serve(smtp) }()
	go func() { results <- srv.Serve(smtps) }()

	err := <-results
	_ = srv.Close()
	<-results
	return err
}

// Serve creates a new SMTP session after a network connection is established.
func (srv *Server) Serve(ln net.Listener) error {
	defer func() { _ = ln.Close() }()

	// Close and Shutdown close the listener, as Accept would otherwise wait for one more connection
	if !srv.trackListener(&ln, true) {
		return ErrServerClosed
	}
	defer srv.trackListener(&ln, false)

	// Set before any session starts, as sessions share the server and run concurrently.
	srv.initLimits.Do(func() {
		if srv.MaxRecipients == 0 {
			srv.MaxRecipients = 100
		}

		// Without a maximum size a message has no limit, and neither does what is held for it.
		if srv.receiving == nil && srv.MaxSize > 0 {
			srv.receiving = newReceiveLimit(max(defaultReceiveBytes, 10*int64(srv.MaxSize)))
		}

		srv.limiter = connlimit.New("smtpd", maxConnections)
		srv.perAddress = connlimit.NewPerAddress("smtpd", maxConnectionsPerAddress)
	})

	var backoff connlimit.Backoff

	for {
		// if we are shutting down, don't accept new connections
		select {
		case <-srv.getShutdownChan():
			return ErrServerClosed
		default:
		}

		conn, err := ln.Accept()
		if err != nil {
			// the listener was closed by Close or Shutdown
			if srv.inShutdown.Load() != 0 {
				return ErrServerClosed
			}
			if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
				continue
			}
			// Errors such as running out of file descriptors are temporary,
			// so back off and retry rather than bringing down the server.
			if connlimit.Retryable(err) {
				logger.Log().Errorf("[smtpd] accept error: %s", err.Error())
				backoff.Wait()
				continue
			}
			return err
		}
		backoff.Reset()

		releaseAddress, ok := srv.perAddress.TryAcquire(conn.RemoteAddr())
		if !ok {
			connlimit.Refuse(conn, "421 4.7.0 Too many connections from your address, please try again later\r\n")
			continue
		}

		if !srv.limiter.TryAcquire() {
			releaseAddress()
			connlimit.Refuse(conn, "421 4.3.2 Too many connections, please try again later\r\n")
			continue
		}

		session := srv.newSession(conn)
		srv.openSessions.Add(1)
		go func() {
			defer srv.limiter.Release()
			defer releaseAddress()
			session.serve()
		}()
	}
}

type session struct {
	srv           *Server
	conn          net.Conn
	br            *bufio.Reader
	bw            *bufio.Writer
	remoteIP      string      // Remote IP address
	remoteHost    string      // Remote hostname according to reverse DNS lookup
	remoteHostCh  chan string // Result of the reverse DNS lookup which is still running, nil if there is none
	remoteHostBy  time.Time   // When the lookup which is running gives up
	remoteName    string      // Remote hostname as supplied with EHLO
	esmtp         bool        // The client greeted with EHLO rather than HELO
	xClient       string      // Information string as supplied with XCLIENT
	xClientADDR   string      // Information string as supplied with XCLIENT ADDR
	xClientNAME   string      // Information string as supplied with XCLIENT NAME
	xClientTrust  bool        // Trust XCLIENT from current IP address
	tls           bool
	authenticated bool
	username      *string     // username, nil if not authenticated
	held          *dataBuffer // the message which is being received or handled, so its part of the limit is given back
	debug         bool        // verbose logging (Debug, or the server's debug), as it was when the session began
}

// Create new session from connection.
func (srv *Server) newSession(conn net.Conn) (s *session) {
	s = &session{
		srv:   srv,
		conn:  conn,
		br:    bufio.NewReaderSize(conn, 2048),
		bw:    bufio.NewWriter(conn),
		debug: Debug || srv.debug,
	}

	// Get remote end info for the Received header.
	s.remoteIP, _, _ = net.SplitHostPort(s.conn.RemoteAddr().String())
	if s.remoteIP == "" {
		s.remoteIP = "127.0.0.1"
	}
	// The host name is looked up when the session starts (see startReverseLookup), not here: this runs in the
	// accept loop, so a lookup which takes long would stop every other client from connecting.
	s.remoteHost = "unknown"

	// Set tls = true if TLS is already in use.
	_, s.tls = s.conn.(*tls.Conn)

	for _, checkIP := range srv.XClientAllowed {
		if s.remoteIP == checkIP {
			s.xClientTrust = true
		}
	}
	return
}

// startReverseLookup looks up the host name of the client in the background, so the banner is not held up
// by it. It is read by resolveRemoteHost when it is needed.
func (s *session) startReverseLookup() {
	if s.srv.DisableReverseDNS {
		return
	}

	timeout := s.srv.reverseDNSTimeout
	if timeout <= 0 {
		timeout = defaultReverseDNSTimeout
	}

	// buffered, so the goroutine ends when the lookup does even if nobody reads the result
	ch := make(chan string, 1)
	s.remoteHostCh = ch
	s.remoteHostBy = time.Now().Add(timeout + reverseDNSGrace)

	// the goroutine must not touch the session, which is used by another goroutine
	srv, ip := s.srv, s.remoteIP
	go func() { ch <- srv.reverseLookup(ip) }()
}

// resolveRemoteHost sets the remote host from the lookup which was started, waiting for it if it is still
// running (but not for longer than the lookup is allowed to take).
func (s *session) resolveRemoteHost() {
	ch := s.remoteHostCh
	if ch == nil {
		return
	}
	s.remoteHostCh = nil

	select {
	case host := <-ch:
		s.remoteHost = host
		return
	default:
	}

	timer := time.NewTimer(max(time.Until(s.remoteHostBy), 0))
	defer timer.Stop()

	select {
	case host := <-ch:
		s.remoteHost = host
	case <-timer.C:
		s.remoteHost = "unknown"
	}
}

func (srv *Server) getShutdownChan() <-chan struct{} {
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if srv.shutdownChan == nil {
		srv.shutdownChan = make(chan struct{})
	}

	return srv.shutdownChan
}

// trackListener adds a listener which is being served, or removes one which no longer is. A listener can not be added
// once the server is closed or shut down (it returns false), as it would not be closed.
func (srv *Server) trackListener(ln *net.Listener, add bool) bool {
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if !add {
		delete(srv.listeners, ln)
		return true
	}
	if srv.inShutdown.Load() != 0 {
		return false
	}
	if srv.listeners == nil {
		srv.listeners = make(map[*net.Listener]struct{})
	}
	srv.listeners[ln] = struct{}{}

	return true
}

// closeShutdownChan lets the sessions know that the server is shutting down, and closes the listeners, so no more
// connections are accepted. It returns the first error closing one.
func (srv *Server) closeShutdownChan() error {
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if srv.shutdownChan == nil {
		srv.shutdownChan = make(chan struct{})
	}

	select {
	case <-srv.shutdownChan:
	default:
		close(srv.shutdownChan)
	}

	var err error
	for ln := range srv.listeners {
		if cerr := (*ln).Close(); cerr != nil && err == nil {
			err = cerr
		}
		delete(srv.listeners, ln)
	}

	return err
}

// Close - stops accepting connections, without waiting for the current sessions to end
func (srv *Server) Close() error {
	srv.inShutdown.Store(1)
	return srv.closeShutdownChan()
}

// Shutdown - stops accepting connections, and waits for current sessions to complete
func (srv *Server) Shutdown(ctx context.Context) error {
	srv.inShutdown.Store(1)
	lnErr := srv.closeShutdownChan()

	// wait for up to 30 seconds to allow the current sessions to
	// end
	timer := time.NewTimer(100 * time.Millisecond)
	defer timer.Stop()

	for range 300 {
		// wait for open sessions to close
		if srv.openSessions.Load() == 0 {
			break
		}

		// this must wait (there is no default): with one the loop ends at once, as every pass is a check
		select {
		case <-timer.C:
			timer.Reset(100 * time.Millisecond)
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	return lnErr
}

// Function called to handle connection requests.
func (s *session) serve() {
	defer s.srv.openSessions.Add(-1)
	// pass the connection into the defer function to ensure it is closed,
	// otherwise results in a 5s timeout for each connection
	defer func(c net.Conn) { _ = c.Close() }(s.conn)
	// a panic while handling one session (eg: a message parser bug) must not take down the
	// whole process, so log it and drop only this connection. This is registered last so
	// that it runs before the connection is closed.
	defer s.releaseData()
	defer s.recoverPanic()

	var gotEHLO bool
	var from string
	var gotFROM bool
	var to []string
	var hasRejectedRecipients bool

	// resetTransaction ends the mail transaction, if there is one.
	resetTransaction := func() {
		from = ""
		gotFROM = false
		to = nil
		hasRejectedRecipients = false
	}

	// RFC 5321 specifies support for minimum of 100 recipients is required.
	if s.srv.MaxRecipients == 0 {
		s.srv.MaxRecipients = 100
	}

	// the lookup runs while the client is talking, it is needed for the Received header
	s.startReverseLookup()

	// A TLS connection (when TLS is required for every connection) is not handshaken until the first read or write,
	// which would be the banner, and no deadline applies to it yet. A client which connects and says nothing would
	// hold the connection (and its slot) for ever, so the handshake is done here, within the timeout.
	if tlsConn, ok := s.conn.(*tls.Conn); ok {
		if s.srv.Timeout > 0 {
			_ = s.conn.SetDeadline(time.Now().Add(s.srv.Timeout))
		}

		if err := tlsConn.Handshake(); err != nil {
			return
		}
	}

	// Send banner.
	s.writef("220 %s %s ESMTP Service ready", s.srv.Hostname, s.srv.AppName)

loop:
	for {
		// Attempt to read a line from the socket.
		// On timeout, send a timeout message and return from serve().
		// On error, assume the client has gone away i.e. return from serve().
		line, err := s.readLine()
		if err != nil {
			if errors.Is(err, errLineTooLong) {
				s.writef("%s", err.Error())
				continue
			}
			if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
				s.writef("421 4.4.2 %s %s ESMTP Service closing transmission channel after timeout exceeded", s.srv.Hostname, s.srv.AppName)
			}
			break
		}

		verb, args := s.parseLine(line)

		switch verb {
		case "HELO":
			s.remoteName = args
			s.esmtp = false
			s.writef("250 %s greets %s", s.srv.Hostname, s.remoteName)

			// RFC 2821 section 4.1.4 specifies that EHLO has the same effect as RSET, so reset for HELO too.
			gotEHLO = true
			from = ""
			gotFROM = false
			to = nil
			hasRejectedRecipients = false
		case "EHLO":
			s.remoteName = args
			s.esmtp = true
			s.writef("%s", s.makeEHLOResponse())

			// RFC 2821 section 4.1.4 specifies that EHLO has the same effect as RSET.
			gotEHLO = true
			from = ""
			gotFROM = false
			to = nil
			hasRejectedRecipients = false
		case "MAIL":
			if s.srv.TLSConfig != nil && s.srv.TLSRequired && !s.tls {
				s.writef("530 5.7.0 Must issue a STARTTLS command first")
				break
			}
			if s.srv.AuthHandler != nil && s.srv.AuthRequired && !s.authenticated {
				s.writef("530 5.7.0 Authentication required")
				break
			}
			if !gotEHLO {
				s.writef("503 5.5.1 Bad sequence of commands (HELO/EHLO required before MAIL)")
				break
			}
			// MAIL must not be sent while a transaction is open (RFC 5321 section 4.1.4). The transaction is open
			// from an accepted MAIL until DATA, RSET, HELO/EHLO or STARTTLS, whether or not any RCPT has been
			// accepted. It used to be refused only once a recipient had been accepted, so a second MAIL before
			// that (or after a refused RCPT) silently replaced the sender. A refused MAIL leaves the open
			// transaction as it was.
			if gotFROM {
				s.writef("503 5.5.1 Bad sequence of commands (RSET/HELO/EHLO required before MAIL)")
				break
			}

			// No transaction is open here. If this MAIL is refused there is still none, and RCPT and DATA are not
			// allowed.
			resetTransaction()

			match, err := extractAndValidateAddress(mailFromRE, args)
			if match == nil {
				if err != nil {
					s.writef("%s", err.Error())
				} else {
					s.writef("501 5.5.4 Syntax error in parameters or arguments (invalid FROM parameter)")
				}
			} else {
				// Mailpit Chaos
				if fail, code := chaos.Get().Sender.Trigger(); fail {
					s.writef("%d Chaos sender error", code)
					break
				}

				// Validate parameters if sent.
				if len(match[2]) > 0 { // A parameter is present
					if authMatch := mailFromAuthRE.FindStringSubmatch(match[3]); authMatch != nil {
						if !isValidAuthParam(authMatch[2]) {
							s.writef("501 5.5.4 Syntax error in parameters or arguments (invalid AUTH parameter)")
							break
						}
					}

					if sizeMatch := mailFromSizeRE.FindStringSubmatch(match[3]); sizeMatch != nil {
						// Enforce the maximum message size if one is set.
						size, err := strconv.Atoi(sizeMatch[2])
						if err != nil { // Bad SIZE parameter
							s.writef("501 5.5.4 Syntax error in parameters or arguments (invalid SIZE parameter)")
							break
						}
						if s.srv.MaxSize > 0 && size > s.srv.MaxSize { // SIZE above maximum size, if set
							err = maxSizeExceeded(s.srv.MaxSize)
							s.writef("%s", err.Error())
							break
						}
					}

					from = match[1]
					gotFROM = true
					s.writef("250 2.1.0 Ok")
				} else { // No parameters after FROM
					from = match[1]
					gotFROM = true
					s.writef("250 2.1.0 Ok")
				}
			}
		case "RCPT":
			if s.srv.TLSConfig != nil && s.srv.TLSRequired && !s.tls {
				s.writef("530 5.7.0 Must issue a STARTTLS command first")
				break
			}
			if s.srv.AuthHandler != nil && s.srv.AuthRequired && !s.authenticated {
				s.writef("530 5.7.0 Authentication required")
				break
			}
			if !gotFROM {
				s.writef("503 5.5.1 Bad sequence of commands (MAIL required before RCPT)")
				break
			}

			match, err := extractAndValidateAddress(rcptToRE, args)
			if match == nil {
				if err != nil {
					s.writef("%s", err.Error())
				} else {
					s.writef("501 5.5.4 Syntax error in parameters or arguments (invalid TO parameter)")
				}
			} else {
				// Mailpit Chaos
				if fail, code := chaos.Get().Recipient.Trigger(); fail {
					s.writef("%d Chaos recipient error", code)
					break
				}

				if len(to) >= s.srv.MaxRecipients {
					s.writef("452 4.5.3 Too many recipients")
				} else {
					accept := true
					if s.srv.HandlerRcpt != nil {
						accept = s.srv.HandlerRcpt(s.conn.RemoteAddr(), from, match[1])
					}
					if accept {
						to = append(to, match[1])
						s.writef("250 2.1.5 Ok")
					} else if s.srv.IgnoreRejectedRecipients {
						hasRejectedRecipients = true
						s.writef("250 2.1.5 Ok")
					} else {
						s.writef("550 5.1.0 Requested action not taken: mailbox unavailable")
					}
				}
			}
		case "DATA":
			if s.srv.TLSConfig != nil && s.srv.TLSRequired && !s.tls {
				s.writef("530 5.7.0 Must issue a STARTTLS command first")
				break
			}
			if s.srv.AuthHandler != nil && s.srv.AuthRequired && !s.authenticated {
				s.writef("530 5.7.0 Authentication required")
				break
			}
			hasRecipients := len(to) > 0 || hasRejectedRecipients
			if !gotFROM || !hasRecipients {
				s.writef("503 5.5.1 Bad sequence of commands (MAIL & RCPT required before DATA)")
				break
			}

			s.writef("354 Start mail input; end with <CR><LF>.<CR><LF>")

			// The transaction is over once the message has been handled, whether it was accepted or refused (RFC 5321
			// section 4.1.1.4), so it is ended here, before any of the ways out below. It used to be ended only once a
			// message was accepted, so after one which was refused (too large, or by the handler) the next MAIL was
			// refused with a 503 unless the client sent RSET first.
			msgFrom, msgTo, rejectedRecipients := from, to, hasRejectedRecipients
			resetTransaction()

			// Attempt to read message body from the socket.
			// On timeout, send a timeout message and return from serve().
			// On net.Error, assume the client has gone away i.e. return from serve().
			// On other errors, allow the client to try again.
			data, err := s.readChunks()
			if err != nil {
				switch err := err.(type) {
				case net.Error:
					if err.Timeout() {
						s.writef("421 4.4.2 %s %s ESMTP Service closing transmission channel after timeout exceeded", s.srv.Hostname, s.srv.AppName)
					}
					break loop
				case maxSizeExceededError, insufficientStorageError:
					s.writef("%s", err.Error())
					continue
				default:
					// io.EOF / io.ErrUnexpectedEOF mean the client disconnected mid-DATA.
					// Treat as client-gone and bail rather than sending a 451 into a dead socket.
					if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
						if s.srv.LogRead != nil {
							s.srv.LogRead(s.remoteIP, "READ", fmt.Sprintf("client disconnected during DATA: %s", err.Error()))
						} else {
							log.Printf("%s READ client disconnected during DATA: %s", s.remoteIP, err.Error())
						}
						break loop
					}
					// Surface the underlying error so operators can diagnose the 451.
					if s.srv.LogWrite != nil {
						s.srv.LogWrite(s.remoteIP, "ERROR", fmt.Sprintf("DATA read error: %s", err.Error()))
					} else {
						log.Printf("%s ERROR DATA read error: %s", s.remoteIP, err.Error())
					}
					s.writef("451 4.3.0 Requested action aborted: local error in processing")
					continue
				}
			}

			// Create Received header & put it and the message body together, which is only needed when it is going
			// to be passed on. What the message takes of the limit is given back once it has been handled.
			var msg []byte
			if len(msgTo) > 0 {
				s.resolveRemoteHost()
				msg = data.join(s.makeHeaders(msgTo))
			}

			// Pass mail on to handler only if there are valid recipients.
			if len(msgTo) > 0 && s.srv.Handler != nil {
				err := s.srv.Handler(s.conn.RemoteAddr(), msgFrom, msgTo, msg)
				msg = nil
				s.releaseData()
				if err != nil {
					if checkErrFormatRE.MatchString(err.Error()) {
						s.writef("%s", err.Error())
					} else {
						s.writef("451 4.3.5 Unable to process mail")
					}
					break
				}
				s.writef("250 2.0.0 Ok: queued")
			} else if len(msgTo) > 0 && s.srv.MsgIDHandler != nil {
				msgID, err := s.srv.MsgIDHandler(s.conn.RemoteAddr(), msgFrom, msgTo, msg, s.username)
				msg = nil
				s.releaseData()
				if err != nil {
					if checkErrFormatRE.MatchString(err.Error()) {
						s.writef("%s", err.Error())
					} else {
						s.writef("451 4.3.5 Unable to process mail")
					}
					break
				}

				if msgID != "" {
					s.writef("250 2.0.0 Ok: queued as %s", msgID)
				} else {
					s.writef("250 2.0.0 Ok: queued")
				}
			} else {
				msg = nil
				s.releaseData()
				if rejectedRecipients && s.debug {
					if s.srv.LogWrite != nil {
						s.srv.LogWrite(s.remoteIP, "DEBUG", "Message from sender silently dropped (rejected recipients)")
					} else {
						log.Printf("%s DEBUG Message from sender silently dropped (rejected recipients)", s.remoteIP)
					}
				}
				s.writef("250 2.0.0 Ok: queued")
			}
		case "QUIT":
			s.writef("221 2.0.0 %s %s ESMTP Service closing transmission channel", s.srv.Hostname, s.srv.AppName)
			break loop
		case "RSET":
			if s.srv.TLSConfig != nil && s.srv.TLSRequired && !s.tls {
				s.writef("530 5.7.0 Must issue a STARTTLS command first")
				break
			}
			s.writef("250 2.0.0 Ok")
			from = ""
			gotFROM = false
			to = nil
			hasRejectedRecipients = false
		case "NOOP":
			s.writef("250 2.0.0 Ok")
		case "XCLIENT":
			s.xClient = args
			if s.xClientTrust {
				xCArgs := strings.SplitSeq(args, " ")
				for xCArg := range xCArgs {
					xCParse := strings.Split(strings.TrimSpace(xCArg), "=")
					if len(xCParse) != 2 {
						continue
					}
					if strings.ToUpper(xCParse[0]) == "ADDR" && (net.ParseIP(xCParse[1]) != nil) {
						s.xClientADDR = xCParse[1]
					}
					if strings.ToUpper(xCParse[0]) == "NAME" && len(xCParse[1]) > 0 {
						if xCParse[1] != "[UNAVAILABLE]" {
							s.xClientNAME = xCParse[1]
						}
					}
				}
				if len(s.xClientADDR) > 7 {
					s.remoteIP = s.xClientADDR
					// the lookup which was started is for the address the client connected from
					s.remoteHostCh = nil
					if len(s.xClientNAME) > 4 {
						s.remoteHost = s.xClientNAME
					} else if s.srv.DisableReverseDNS {
						s.remoteHost = "unknown"
					} else {
						s.remoteHost = s.srv.reverseLookup(s.remoteIP)
					}
				}
			}
			s.writef("250 2.0.0 Ok")
		case "HELP", "VRFY", "EXPN":
			// See RFC 5321 section 4.2.4 for usage of 500 & 502 response codes.
			s.writef("502 5.5.1 Command not implemented")
		case "STARTTLS":
			// Parameters are not allowed (RFC 3207 section 4).
			if args != "" {
				s.writef("501 5.5.2 Syntax error (no parameters allowed)")
				break
			}

			// Handle case where TLS is requested but not configured (and therefore not listed as a service extension).
			if s.srv.TLSConfig == nil && !s.tls {
				s.writef("502 5.5.1 Command not implemented")
				break
			}

			// Handle case where STARTTLS is received when TLS is already in use.
			if s.tls {
				s.writef("503 5.5.1 Bad sequence of commands (TLS already in use)")
				break
			}

			s.writef("220 2.0.0 Ready to start TLS")

			// Establish a TLS connection with the client.
			tlsConn := tls.Server(s.conn, s.srv.TLSConfig)
			err := tlsConn.Handshake()
			if err != nil {
				s.writef("403 4.7.0 TLS handshake failed")
				break
			}

			// TLS handshake succeeded, switch to using the TLS connection.
			s.conn = tlsConn
			s.br = bufio.NewReaderSize(s.conn, 2048)
			s.bw = bufio.NewWriter(s.conn)
			s.tls = true

			// RFC 3207 specifies that the server must discard any prior knowledge obtained from the client. That includes
			// a login before STARTTLS (section 4.2), which a client cannot know was not made by someone between it and
			// the server: it was kept, so the client could not log in, its messages had the other username, and with
			// authentication required, a client which did not log in again was let send.
			s.authenticated = false
			s.username = nil
			s.remoteName = ""
			from = ""
			gotFROM = false
			to = nil
			hasRejectedRecipients = false
		case "AUTH":
			if s.srv.TLSConfig != nil && s.srv.TLSRequired && !s.tls {
				s.writef("530 5.7.0 Must issue a STARTTLS command first")
				break
			}
			// Handle case where AUTH is requested but not configured (and therefore not listed as a service extension).
			if s.srv.AuthHandler == nil {
				s.writef("502 5.5.1 Command not implemented")
				break
			}

			// Handle case where AUTH is received when already authenticated.
			if s.authenticated {
				s.writef("503 5.5.1 Bad sequence of commands (already authenticated for this session)")
				break
			}

			// RFC 4954 specifies that AUTH is not permitted during mail transactions.
			if gotFROM || len(to) > 0 {
				s.writef("503 5.5.1 Bad sequence of commands (AUTH not permitted during mail transaction)")
				break
			}

			// RFC 4954 requires a mechanism parameter.
			authType, authArgs := s.parseLine(args)
			if authType == "" {
				s.writef("501 5.5.4 Malformed AUTH input (argument required)")
				break
			}

			// RFC 4954 requires rejecting unsupported authentication mechanisms with a 504 response.
			allowedAuth := s.authMechs()
			if allowed, found := allowedAuth[authType]; !found || !allowed {
				s.writef("504 5.5.4 Unrecognized authentication type")
				break
			}

			// Mailpit Chaos
			if fail, code := chaos.Get().Authentication.Trigger(); fail {
				s.writef("%d Chaos authentication error", code)
				break
			}

			// RFC 4954 also specifies that ESMTP code 5.5.4 ("Invalid command arguments") should be returned
			// when attempting to use an unsupported authentication type.
			// Many servers return 5.7.4 ("Security features not supported") instead.
			switch authType {
			case "PLAIN":
				s.authenticated, err = s.handleAuthPlain(authArgs)
			case "LOGIN":
				s.authenticated, err = s.handleAuthLogin(authArgs)
			case "CRAM-MD5":
				s.authenticated, err = s.handleAuthCramMD5()
			}

			if err != nil {
				if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
					s.writef("421 4.4.2 %s %s ESMTP Service closing transmission channel after timeout exceeded", s.srv.Hostname, s.srv.AppName)
					break loop
				}

				s.writef("%s", err.Error())
				break
			}

			if s.authenticated {
				s.writef("235 2.7.0 Authentication successful")
			} else {
				s.writef("535 5.7.8 Authentication credentials invalid")
			}
		default:
			// See RFC 5321 section 4.2.4 for usage of 500 & 502 response codes.
			s.writef("500 5.5.2 Syntax error, command unrecognized")
		}
	}
}

// recoverPanic recovers from a panic in the session, logs it with a stack trace, and makes a
// best-effort attempt to tell the client to retry. It must be called directly via defer.
func (s *session) recoverPanic() {
	r := recover()
	if r == nil {
		return
	}

	logger.Log().Errorf("[smtpd] panic in session from %s: %v\n%s", s.remoteIP, r, debug.Stack())

	// bound the write so a stalled client cannot hold this goroutine (and its connection slot)
	_ = s.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	s.writef("451 4.3.0 Requested action aborted: local error in processing")
}

// Wrapper function for writing a complete line to the socket.
func (s *session) writef(format string, args ...any) {
	if s.srv.Timeout > 0 {
		_ = s.conn.SetWriteDeadline(time.Now().Add(s.srv.Timeout))
	}

	line := fmt.Sprintf(format, args...)
	_, _ = fmt.Fprintf(s.bw, "%s\r\n", line)
	_ = s.bw.Flush()

	if s.debug {
		verb := "WROTE"
		if s.srv.LogWrite != nil {
			s.srv.LogWrite(s.remoteIP, verb, line)
		} else {
			log.Println(s.remoteIP, verb, line)
		}
	}
}

// Read a complete line from the socket.
// Lines longer than the reader buffer size are drained and rejected with errLineTooLong
// so that oversized input never allocates an attacker-controlled amount of memory.
func (s *session) readLine() (string, error) {
	return s.readLineLogged(false)
}

// readAuthLine reads a line of a login (the reply to a 334 challenge), which is not logged, as it has the credentials.
func (s *session) readAuthLine() (string, error) {
	return s.readLineLogged(true)
}

// hiddenCredentials is logged in the place of credentials.
const hiddenCredentials = "[credentials hidden]"

// loggedLine returns what is logged for a line which was read: the credentials of a login are not logged. The line is
// hidden if it is the reply to a challenge (hide), and what follows the mechanism of an AUTH command (the initial
// response, which is the username and password of AUTH PLAIN) is hidden. They were logged as they were, and base64
// is not a secret.
func (s *session) loggedLine(line string, hide bool) string {
	if hide {
		return hiddenCredentials
	}
	if verb, args := s.parseLine(line); verb == "AUTH" {
		if mechanism, initial, ok := strings.Cut(args, " "); ok && strings.TrimSpace(initial) != "" {
			return strings.Fields(line)[0] + " " + mechanism + " " + hiddenCredentials
		}
	}

	return line
}

// readLineLogged reads a line, and logs it in debug mode (as loggedLine has it).
func (s *session) readLineLogged(hide bool) (string, error) {
	if s.srv.Timeout > 0 {
		_ = s.conn.SetReadDeadline(time.Now().Add(s.srv.Timeout))
	}

	lineBytes, isPrefix, err := s.br.ReadLine()
	if err != nil {
		return "", err
	}

	if isPrefix {
		// The command line exceeds the reader buffer; drain the remainder then reject.
		for isPrefix {
			_, isPrefix, err = s.br.ReadLine()
			if err != nil {
				return "", err
			}
		}
		return "", errLineTooLong
	}

	line := strings.TrimSpace(string(lineBytes))

	if s.debug {
		logged := s.loggedLine(line, hide)
		verb := "READ"
		if s.srv.LogRead != nil {
			s.srv.LogRead(s.remoteIP, verb, logged)
		} else {
			log.Println(s.remoteIP, verb, logged)
		}
	}

	return line, nil
}

// Parse a line read from the socket.
func (s *session) parseLine(line string) (verb string, args string) {
	if before, after, ok := strings.Cut(line, " "); ok {
		verb = strings.ToUpper(before)
		args = strings.TrimSpace(after)
	} else {
		verb = strings.ToUpper(line)
		args = ""
	}
	return verb, args
}

// Read the message data following a DATA command.
func (s *session) readData() ([]byte, error) {
	data, err := s.readChunks()
	if err != nil {
		return nil, err
	}
	defer s.releaseData()

	return data.join(nil), nil
}

// releaseData gives back what the message which is held takes of the limit, and drops it.
func (s *session) releaseData() {
	if s.held != nil {
		s.held.release()
		s.held = nil
	}
}

// readChunks reads the message data following a DATA command, which is held in s.held until releaseData is called
// (so it counts towards the limit while it is being handled).
//
// A line is not put together before it is stored, it is stored as it arrives: a long line (up to MaxSize) would
// otherwise be copied each time it grows. So the end of the data (a line which is only a period) and the period
// which is added to the start of a line (RFC 5321 section 4.5.2) are looked for at the start of a line.
func (s *session) readChunks() (*dataBuffer, error) {
	s.releaseData()

	d := &dataBuffer{limit: s.srv.receiving}
	s.held = d

	fail := func(err error) (*dataBuffer, error) {
		s.releaseData()
		return nil, err
	}

	lines := newDataLines()
	for {
		if s.srv.Timeout > 0 {
			_ = s.conn.SetReadDeadline(time.Now().Add(s.srv.Timeout))
		}

		// Read in buffer-sized pieces. ErrBufferFull means there was no newline in them yet, so the size is checked
		// for each piece: a single long line can not make us hold the whole over-limit payload before it is refused.
		fragment, err := s.br.ReadSlice('\n')
		if err != nil && err != bufio.ErrBufferFull {
			return fail(err)
		}
		complete := err == nil

		if lines.isEnd(fragment, complete) {
			return d, nil
		}
		read := fragment
		if lines.start && !lines.isPeriodLine(fragment, complete) && fragment[0] == '.' {
			// Remove leading period (RFC 5321 section 4.5.2)
			fragment = fragment[1:]
		}
		lines.next(read, complete)

		// The size of what has been read with this piece, which is more than the message is going to be
		if s.srv.MaxSize > 0 && d.size+len(fragment) > s.srv.MaxSize {
			s.releaseData()
			s.drainData(lines)
			return nil, maxSizeExceeded(s.srv.MaxSize)
		}

		if !d.write(fragment) {
			// too many messages are being received: the rest of this one is read (and not kept) so the client
			// can try again, as it is for a message which is too large
			s.releaseData()
			s.drainData(lines)
			return nil, insufficientStorageError{}
		}
	}
}

// dataLines follows where the lines of message data start, as it is read in pieces with ReadSlice.
//
// The data ends with a line which is only a period after a <CR><LF> (RFC 5321 section 4.1.1.4), and only after a
// <CR><LF>, as Postfix (smtpd_forbid_bare_newline) does: a line which ends with a <LF> on its own is still a line,
// but "<LF>.<CR><LF>" is not the end of the data. It used to be, so what followed it was read as commands, which is
// SMTP smuggling: a server before this one which does not take a <LF> on its own as a line break passes the whole
// of it on as one message, which this server then read as two, the second from whoever the sender chose. A line
// which is only a period and does not end the data is kept as it is.
type dataLines struct {
	start  bool // the next piece starts a line
	crlf   bool // the line before ended with <CR><LF>
	lastCR bool // the piece before ended with <CR>, which can be split from its <LF>
}

// newDataLines is for the start of the data, which follows the <CR><LF> of the DATA command.
func newDataLines() dataLines {
	return dataLines{start: true, crlf: true}
}

// isPeriodLine reports whether the piece is a line which is only a period.
func (l dataLines) isPeriodLine(fragment []byte, complete bool) bool {
	return l.start && complete && bytes.Equal(fragment, []byte(".\r\n"))
}

// isEnd reports whether the piece is the end of the data.
func (l dataLines) isEnd(fragment []byte, complete bool) bool {
	return l.crlf && l.isPeriodLine(fragment, complete)
}

// next moves on past a piece, as it was read (before a period was removed from it).
func (l *dataLines) next(fragment []byte, complete bool) {
	if complete {
		n := len(fragment)
		l.crlf = (n >= 2 && fragment[n-2] == '\r') || (n == 1 && l.lastCR)
	}
	l.start = complete
	l.lastCR = len(fragment) > 0 && fragment[len(fragment)-1] == '\r'
}

// drainData reads and discards the remainder of a DATA stream up to
// the \r\n.\r\n terminator. This prevents protocol desynchronisation
// when rejecting an oversized message: without draining, leftover body
// lines would be misinterpreted as SMTP commands on the next read.
// The end of the data is the one readChunks looks for, from where it stopped (lines), or the rest of the message
// would be read as commands.
func (s *session) drainData(lines dataLines) {
	for {
		if s.srv.Timeout > 0 {
			_ = s.conn.SetReadDeadline(time.Now().Add(s.srv.Timeout))
		}
		line, err := s.br.ReadSlice('\n')
		if err != nil && err != bufio.ErrBufferFull {
			return // connection error or EOF; caller will handle
		}
		complete := err == nil
		if lines.isEnd(line, complete) {
			return
		}
		lines.next(line, complete)
	}
}

// Create the Received header to comply with RFC 2821 section 3.8.2.
// TODO: Work out what to do with multiple to addresses.
func (s *session) makeHeaders(to []string) []byte {
	var buffer bytes.Buffer
	if len(to) == 0 {
		return buffer.Bytes()
	}

	now := time.Now().Format("Mon, 2 Jan 2006 15:04:05 -0700 (MST)")
	fmt.Fprintf(&buffer, "Received: from %s (%s [%s])\r\n", s.remoteName, s.remoteHost, s.remoteIP)
	fmt.Fprintf(&buffer, "        by %s (%s) with %s\r\n", s.srv.Hostname, s.srv.AppName, s.withProtocol())
	fmt.Fprintf(&buffer, "        for <%s>; %s\r\n", to[0], now)
	return buffer.Bytes()
}

// withProtocol returns the protocol type for the "with" clause of the Received header as per RFC 3848,
// so a message records whether it arrived over TLS (ESMTPS) and from an authenticated client (ESMTPA).
// A client which greeted with HELO uses plain SMTP, which has no TLS or AUTH extensions to record.
func (s *session) withProtocol() string {
	if !s.esmtp {
		return "SMTP"
	}

	p := "ESMTP"
	if s.tls {
		p += "S"
	}
	if s.authenticated {
		p += "A"
	}

	return p
}

// Determine allowed authentication mechanisms.
// RFC 4954 specifies that plaintext authentication mechanisms such as LOGIN and PLAIN require a TLS connection.
// This can be explicitly overridden e.g. setting s.srv.AuthMechs["LOGIN"] = true.
func (s *session) authMechs() (mechs map[string]bool) {
	mechs = map[string]bool{"LOGIN": s.tls, "PLAIN": s.tls, "CRAM-MD5": true}

	for mech := range mechs {
		allowed, found := s.srv.AuthMechs[mech]
		if found {
			mechs[mech] = allowed
		}
	}

	return
}

// Create the greeting string sent in response to an EHLO command.
func (s *session) makeEHLOResponse() (response string) {
	response = fmt.Sprintf("250-%s greets %s\r\n", s.srv.Hostname, s.remoteName)

	// RFC 1870 specifies that "SIZE 0" indicates no maximum size is in force.
	response += fmt.Sprintf("250-SIZE %d\r\n", s.srv.MaxSize)

	// Only list STARTTLS if TLS is configured, but not currently in use.
	if s.srv.TLSConfig != nil && !s.tls {
		response += "250-STARTTLS\r\n"
	}

	// Only list AUTH if an AuthHandler is configured and at least one mechanism is allowed.
	if s.srv.AuthHandler != nil {
		var mechs []string
		for mech, allowed := range s.authMechs() {
			if allowed {
				mechs = append(mechs, mech)
			}
		}
		if len(mechs) > 0 {
			response += "250-AUTH " + strings.Join(mechs, " ") + "\r\n"
		}
	}

	response += "250-ENHANCEDSTATUSCODES\r\n"
	// RFC 6531 specifies that the presence of SMTPUTF8 should include 8BITMIME
	// "Servers offering this extension MUST provide support for, and announce, the 8BITMIME extension"
	// https://www.rfc-editor.org/rfc/rfc6531#section-3.1:
	response += "250-8BITMIME\r\n"
	response += "250 SMTPUTF8" // last entry must use a space instead of a dash
	return
}

func (s *session) handleAuthLogin(arg string) (bool, error) {
	var err error

	if arg == "" {
		s.writef("334 %s", base64.StdEncoding.EncodeToString([]byte("Username:")))
		arg, err = s.readAuthLine()
		if err != nil {
			return false, err
		}
	}

	username, err := base64.StdEncoding.DecodeString(arg)
	if err != nil {
		return false, errors.New("501 5.5.2 Syntax error (unable to decode)")
	}

	s.writef("334 %s", base64.StdEncoding.EncodeToString([]byte("Password:")))
	line, err := s.readAuthLine()
	if err != nil {
		return false, err
	}

	password, err := base64.StdEncoding.DecodeString(line)
	if err != nil {
		return false, errors.New("501 5.5.2 Syntax error (unable to decode)")
	}

	// Validate credentials.
	authenticated, err := s.srv.AuthHandler(s.conn.RemoteAddr(), "LOGIN", username, password, nil)
	if authenticated {
		uname := string(username)
		s.username = &uname
	} else {
		s.username = nil
	}

	return authenticated, err
}

func (s *session) handleAuthPlain(arg string) (bool, error) {
	var err error

	// If fast mode (AUTH PLAIN [arg]) is not used, prompt for credentials.
	if arg == "" {
		s.writef("334 ")
		arg, err = s.readAuthLine()
		if err != nil {
			return false, err
		}
	}

	data, err := base64.StdEncoding.DecodeString(arg)
	if err != nil {
		return false, errors.New("501 5.5.2 Syntax error (unable to decode)")
	}

	parts := bytes.Split(data, []byte{0})
	if len(parts) != 3 {
		return false, errors.New("501 5.5.2 Syntax error (unable to parse)")
	}

	// Validate credentials.
	authenticated, err := s.srv.AuthHandler(s.conn.RemoteAddr(), "PLAIN", parts[1], parts[2], nil)
	if authenticated {
		uname := string(parts[1])
		s.username = &uname
	} else {
		s.username = nil
	}

	return authenticated, err
}

func (s *session) handleAuthCramMD5() (bool, error) {
	shared := "<" + strconv.Itoa(os.Getpid()) + "." + strconv.Itoa(time.Now().Nanosecond()) + "@" + s.srv.Hostname + ">"

	s.writef("334 %s", base64.StdEncoding.EncodeToString([]byte(shared)))

	data, err := s.readAuthLine()
	if err != nil {
		return false, err
	}

	if data == "*" {
		return false, errors.New("501 5.7.0 Authentication cancelled")
	}

	buf, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return false, errors.New("501 5.5.2 Syntax error (unable to decode)")
	}

	fields := strings.Split(string(buf), " ")
	if len(fields) < 2 {
		return false, errors.New("501 5.5.2 Syntax error (unable to parse)")
	}

	// Validate credentials.
	authenticated, err := s.srv.AuthHandler(s.conn.RemoteAddr(), "CRAM-MD5", []byte(fields[0]), []byte(fields[1]), []byte(shared))

	return authenticated, err
}

// Extract and validate email address from a regex match.
// This ensures that only RFC 5322 compliant email addresses are accepted (if set).
func extractAndValidateAddress(re *regexp.Regexp, args string) ([]string, error) {
	match := re.FindStringSubmatch(args)
	if match == nil {
		return nil, nil
	}

	// RFC 5321 §4.1.2 permits SP inside a quoted local-part, so reject only
	// whitespace that appears outside a quoted-string. mail.ParseAddress
	// below still rejects CR/LF/NUL (see GHSA-54wq-72mp-cq7c).
	if hasUnquotedWhitespace(match[1]) {
		return nil, errors.New("553 5.1.3 The address is not a valid RFC 5321 address")
	}

	// first argument will be the email address, validate it if not empty
	if match[1] != "" {
		a, err := mail.ParseAddress(match[1])
		if err != nil {
			return nil, errors.New("553 5.1.3 The address is not a valid RFC 5321 address")
		}

		// https://datatracker.ietf.org/doc/html/rfc5321#section-4.5.3.1
		// RFC states that the local part of an email address SHOULD not exceed 64 characters
		// and the domain part SHOULD not exceed 255 characters, however as per https://github.com/axllent/mailpit/issues/620
		// it appears that investigated mail servers do not actually implement this limit, but rather enforce
		// a much larger limit (ie: 1024 characters).
		if len(a.Address) > 1024 {
			return nil, errors.New("500 The address is too long")
		}
	}

	return match, nil
}

// hasUnquotedWhitespace reports whether s contains a space or tab that is not
// enclosed in a quoted-string. Backslash escapes inside a quoted-string are
// honoured so that a quoted-pair does not prematurely close the quote.
func hasUnquotedWhitespace(s string) bool {
	inQuotes := false
	escaped := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if escaped {
			escaped = false
			continue
		}
		switch c {
		case '\\':
			if inQuotes {
				escaped = true
			}
		case '"':
			inQuotes = !inQuotes
		case ' ', '\t':
			if !inQuotes {
				return true
			}
		}
	}
	return false
}

// isValidAuthParam validates an AUTH parameter value per RFC 4954 and RFC 3461 (xtext).
func isValidAuthParam(val string) bool {
	if val == "<>" {
		return true
	}
	if len(val) == 0 {
		return false
	}
	for i := 0; i < len(val); i++ {
		c := val[i]
		if c == '+' {
			if i+2 >= len(val) || !isHex(val[i+1]) || !isHex(val[i+2]) {
				return false
			}
			i += 2
		} else if c < 33 || c > 126 || c == '=' {
			return false
		}
	}
	return true
}

func isHex(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}
