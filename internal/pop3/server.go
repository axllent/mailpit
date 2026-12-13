// Package pop3 is a simple POP3 server for Mailpit.
// By default it is disabled unless password credentials have been loaded.
//
// References: https://github.com/r0stig/golang-pop3 | https://github.com/inbucket/inbucket
// See RFC: https://datatracker.ietf.org/doc/html/rfc1939
package pop3

import (
	"bufio"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/axllent/mailpit/config"
	"github.com/axllent/mailpit/internal/auth"
	"github.com/axllent/mailpit/internal/connlimit"
	"github.com/axllent/mailpit/internal/logger"
	"github.com/axllent/mailpit/internal/storage"
	"github.com/axllent/mailpit/server/websockets"
)

const (
	// AUTHORIZATION is the initial state
	AUTHORIZATION = 1
	// TRANSACTION is the state after login
	TRANSACTION = 2
	// UPDATE is the state before closing
	UPDATE = 3
)

// Timeouts and delays. They are variables so that the tests can shorten them, and must not
// be changed once connections are being served.
var (
	// handshakeTimeout is how long a client has to complete the TLS handshake. The greeting
	// is the first write, and on a TLS connection that is what performs the handshake.
	handshakeTimeout = 30 * time.Second

	// authTimeout is how long a client that has not logged in may be idle between commands.
	authTimeout = 60 * time.Second

	// sessionTimeout is how long a logged in client may be idle between commands. RFC 1939
	// requires an inactivity timer to be at least 10 minutes.
	sessionTimeout = 600 * time.Second

	// failedLoginDelay is how long a failed login is held before the client is told, which
	// limits how fast passwords can be guessed (and how much hashing can be requested).
	failedLoginDelay = time.Second
)

// Run will start the POP3 server if enabled
func Run() {
	if auth.POP3Credentials == nil || config.POP3Listen == "" {
		// POP3 server is disabled without authentication
		return
	}

	var listener net.Listener
	var err error

	if config.POP3TLSCert != "" {
		cer, err2 := tls.LoadX509KeyPair(config.POP3TLSCert, config.POP3TLSKey)
		if err2 != nil {
			logger.Log().Errorf("[pop3] %s", err2.Error())
			return
		}

		tlsConfig := &tls.Config{
			Certificates: []tls.Certificate{cer},
			MinVersion:   tls.VersionTLS12,
		}

		listener, err = tls.Listen("tcp", config.POP3Listen, tlsConfig)
	} else {
		// unencrypted
		listener, err = net.Listen("tcp", config.POP3Listen)
	}

	if err != nil {
		logger.Log().Errorf("[pop3] %s", err.Error())
		return
	}

	logger.Log().Infof("[pop3] starting on %s", config.POP3Listen)

	serve(listener, connlimit.Max)
}

// serve accepts connections on the listener, allowing at most maxConns concurrent clients, and at most
// connlimit.MaxPerAddress from one address (an IPv4 address, or an IPv6 /64), so one client cannot take all of them.
func serve(listener net.Listener, maxConns int) {
	serveWith(listener, maxConns, connlimit.MaxPerAddress, handleClient)
}

// serveWith is serve with the function that handles each connection, so that tests can replace it.
func serveWith(listener net.Listener, maxConns, maxPerAddress int, handle func(net.Conn)) {
	limiter := connlimit.New("pop3", maxConns)
	perAddress := connlimit.NewPerAddress("pop3", maxPerAddress)

	var backoff connlimit.Backoff

	for {
		conn, err := listener.Accept()
		if err != nil {
			if !connlimit.Retryable(err) {
				return
			}
			// Errors such as running out of file descriptors are temporary
			logger.Log().Errorf("[pop3] accept error: %s", err.Error())
			backoff.Wait()
			continue
		}
		backoff.Reset()

		releaseAddress, ok := perAddress.TryAcquire(conn.RemoteAddr())
		if !ok {
			connlimit.Refuse(conn, "-ERR Too many connections from your address, please try again later\r\n")
			continue
		}

		if !limiter.TryAcquire() {
			releaseAddress()
			connlimit.Refuse(conn, "-ERR Too many connections, please try again later\r\n")
			continue
		}

		// run as goroutine
		go func() {
			defer limiter.Release()
			defer releaseAddress()

			// a panic while serving one client must not take the whole process down
			defer func() {
				if r := recover(); r != nil {
					logger.Log().Errorf("[pop3] recovered from panic: %v", r)
					_ = conn.Close()
				}
			}()

			handle(conn)
		}()
	}
}

type message struct {
	ID   string
	Size uint64
}

func handleClient(conn net.Conn) {
	var (
		user         = ""
		state        = AUTHORIZATION // Start with AUTHORIZATION state
		toDelete     []string        // Track messages marked for deletion
		messages     []message
		failedLogins int
	)

	defer func() {
		if state == UPDATE {
			if len(toDelete) > 0 {
				if err := storage.DeleteMessages(toDelete); err != nil {
					logger.Log().Errorf("[pop3] error deleting: %s", err.Error())
				}
				// Update web UI to remove deleted messages
				websockets.Broadcast("prune", nil)
			}
		}

		if err := conn.Close(); err != nil {
			logger.Log().Errorf("[pop3] %s", err.Error())
		}
	}()

	reader := bufio.NewReaderSize(conn, 512)

	logger.Log().Debugf("[pop3] connection opened by %s", conn.RemoteAddr().String())

	// A TLS connection does not handshake until it is first used, so do it now, within a
	// time limit. Otherwise a client that connects and says nothing keeps its connection
	// slot (and the greeting write blocked) for as long as it likes.
	_ = conn.SetDeadline(time.Now().Add(handshakeTimeout))
	if tlsConn, ok := conn.(*tls.Conn); ok {
		if err := tlsConn.Handshake(); err != nil {
			logger.Log().Debugf("[pop3] TLS handshake failed for %s: %s", conn.RemoteAddr().String(), err.Error())
			return
		}
	}
	// from here every read and write sets its own deadline
	_ = conn.SetDeadline(time.Time{})

	// First welcome the new connection
	serverName := "Mailpit"
	if config.Label != "" {
		serverName = fmt.Sprintf("Mailpit (%s)", config.Label)
	}
	sendResponse(conn, fmt.Sprintf("+OK %s POP3 server", serverName))

	for {
		// Set read deadline, which is shorter until the client has logged in
		timeoutDuration := sessionTimeout
		if state == AUTHORIZATION {
			timeoutDuration = authTimeout
		}
		if err := conn.SetReadDeadline(time.Now().Add(timeoutDuration)); err != nil {
			logger.Log().Errorf("[pop3] %s", err.Error())
			return
		}

		// Reads a line from the client
		lineBytes, isPrefix, err := reader.ReadLine()
		if err != nil {
			if err == io.EOF {
				logger.Log().Debugf("[pop3] client disconnected: %s", conn.RemoteAddr().String())
			} else {
				logger.Log().Errorf("[pop3] read error: %s", err.Error())
			}
			return
		}
		if isPrefix {
			// Command line exceeds the 512 byte buffer (RFC 1939 allows commands up to 255
			// octets); drain the rest of the line without keeping it, and reject.
			for isPrefix {
				_, isPrefix, err = reader.ReadLine()
				if err != nil {
					return
				}
			}
			sendResponse(conn, "-ERR line too long")
			continue
		}
		rawLine := string(lineBytes)

		// Parses the command
		cmd, args := getCommand(rawLine)
		cmd = strings.ToUpper(cmd) // Commands in the POP3 are case-insensitive

		logger.Log().Debugf("[pop3] received: %s (%s)", sanitizeLogLine(rawLine), conn.RemoteAddr().String())

		switch cmd {
		case "CAPA":
			// List our capabilities per RFC2449
			sendResponse(conn, "+OK capability list follows")
			sendResponse(conn, "TOP")
			sendResponse(conn, "USER")
			sendResponse(conn, "UIDL")
			sendResponse(conn, "IMPLEMENTATION Mailpit")
			sendResponse(conn, ".")
		case "USER":
			if state == AUTHORIZATION {
				if len(args) != 1 {
					sendResponse(conn, "-ERR must supply a user")
					return
				}
				sendResponse(conn, "+OK")
				user = args[0]
			} else {
				sendResponse(conn, "-ERR user already specified")
			}
		case "PASS":
			if state == AUTHORIZATION {
				if user == "" {
					sendResponse(conn, "-ERR must supply a user")
					return
				}
				if len(args) < 1 {
					sendResponse(conn, "-ERR must supply a password")
					return
				}

				pass := strings.Join(args, " ")
				if authUser(user, pass) {
					sendResponse(conn, "+OK signed in")
					var err error
					messages, err = getMessages()
					if err != nil {
						logger.Log().Errorf("[pop3] %s", err.Error())
					}
					state = TRANSACTION
				} else {
					failedLogins++
					time.Sleep(failedLoginDelay)
					sendResponse(conn, "-ERR invalid password")
					logger.Log().Warnf("[pop3] failed login: %s", user)
					if failedLogins >= 5 {
						logger.Log().Warnf("[pop3] too many failed logins, disconnecting: %s", conn.RemoteAddr().String())
						return
					}
				}
			} else {
				sendResponse(conn, "-ERR user not specified")
			}
		case "STAT", "LIST", "UIDL", "RETR", "TOP", "NOOP", "DELE", "RSET":
			if state == TRANSACTION {
				if err := handleTransactionCommand(conn, cmd, args, messages, &toDelete); err != nil {
					// the client has stopped reading or has gone
					logger.Log().Debugf("[pop3] write error: %s", err.Error())
					return
				}
			} else {
				sendResponse(conn, "-ERR user not authenticated")
			}
		case "QUIT":
			sendResponse(conn, "+OK goodbye")
			state = UPDATE
			return
		default:
			sendResponse(conn, "-ERR unknown command")
		}
	}
}

// handleTransactionCommand handles the commands available once logged in. It returns an
// error if a message could not be sent to the client, after which the connection should be closed.
func handleTransactionCommand(conn net.Conn, cmd string, args []string, messages []message, toDelete *[]string) (sendErr error) {
	// isDeleted reports whether the 1-based message number has been
	// marked for deletion in this session. Per RFC 1939, deleted
	// messages must be invisible to all commands until RSET.
	isDeleted := func(nr int) bool {
		return slices.Contains(*toDelete, messages[nr-1].ID)
	}

	switch cmd {
	case "STAT":
		count := 0
		totalSize := uint64(0)
		for i, m := range messages {
			if !isDeleted(i + 1) {
				count++
				totalSize += m.Size
			}
		}
		sendResponse(conn, fmt.Sprintf("+OK %d %d", count, totalSize))
	case "LIST":
		if len(args) > 0 {
			arg, _ := getSafeArg(args, 0)
			nr, err := strconv.Atoi(arg)
			if err != nil || nr < 1 || nr > len(messages) || isDeleted(nr) {
				sendResponse(conn, "-ERR no such message")
				return
			}
			sendResponse(conn, fmt.Sprintf("+OK %d %d", nr, messages[nr-1].Size))
		} else {
			count := 0
			totalSize := uint64(0)
			for i, m := range messages {
				if !isDeleted(i + 1) {
					count++
					totalSize += m.Size
				}
			}
			sendResponse(conn, fmt.Sprintf("+OK %d messages (%d octets)", count, totalSize))

			for row, m := range messages {
				if !isDeleted(row + 1) {
					sendResponse(conn, fmt.Sprintf("%d %d", row+1, m.Size))
				}
			}
			sendResponse(conn, ".")
		}
	case "UIDL":
		if len(args) > 1 {
			sendResponse(conn, "-ERR UIDL takes at most one argument")
		} else if len(args) == 1 {
			nr, err := strconv.Atoi(args[0])
			if err != nil {
				sendResponse(conn, "-ERR no such message")
				return
			}

			if nr < 1 || nr > len(messages) || isDeleted(nr) {
				sendResponse(conn, "-ERR no such message")
				return
			}

			m := messages[nr-1]

			sendResponse(conn, fmt.Sprintf("+OK %d %s", nr, m.ID))
		} else {
			sendResponse(conn, "+OK unique-id listing follows")
			for row, m := range messages {
				if !isDeleted(row + 1) {
					sendResponse(conn, fmt.Sprintf("%d %s", row+1, m.ID))
				}
			}
			sendResponse(conn, ".")
		}

	case "RETR":
		if len(args) != 1 {
			sendResponse(conn, "-ERR no such message")
			return
		}

		nr, err := strconv.Atoi(args[0])
		if err != nil || nr < 1 || nr > len(messages) || isDeleted(nr) {
			sendResponse(conn, "-ERR no such message")
			return
		}

		m := messages[nr-1]
		raw, err := storage.GetMessageRaw(m.ID)
		if err != nil {
			sendResponse(conn, "-ERR no such message")
			return
		}
		size := len(raw)
		sendResponse(conn, fmt.Sprintf("+OK %d octets", size))

		// When all lines of the response have been sent, a
		// final line is sent, consisting of a termination octet (decimal code
		// 046, ".") and a CRLF pair. If any line of the multi-line response
		// begins with the termination octet, the line is "byte-stuffed" by
		// pre-pending the termination octet to that line of the response.
		// @see: https://www.ietf.org/rfc/rfc1939.txt
		if sendErr = sendMultiline(conn, raw); sendErr != nil {
			return sendErr
		}
		sendResponse(conn, ".")
	case "TOP":
		arg, err := getSafeArg(args, 0)
		if err != nil {
			sendResponse(conn, "-ERR TOP requires two arguments")
			return
		}
		nr, err := strconv.Atoi(arg)
		if err != nil || nr < 1 || nr > len(messages) || isDeleted(nr) {
			sendResponse(conn, "-ERR no such message")
			return
		}

		arg2, err := getSafeArg(args, 1)
		if err != nil {
			sendResponse(conn, "-ERR TOP requires two arguments")
			return
		}

		lines, err := strconv.Atoi(arg2)
		if err != nil {
			sendResponse(conn, "-ERR TOP requires two arguments")
			return
		}

		m := messages[nr-1]
		top, err := getTop(m.ID, lines)
		if err != nil {
			sendResponse(conn, err.Error())
			return
		}

		sendResponse(conn, "+OK top of message follows")
		if sendErr = sendMultiline(conn, top); sendErr != nil {
			return sendErr
		}
		sendResponse(conn, ".")
	case "NOOP":
		sendResponse(conn, "+OK")
	case "DELE":
		arg, _ := getSafeArg(args, 0)
		nr, err := strconv.Atoi(arg)
		if err != nil || nr < 1 || nr > len(messages) {
			sendResponse(conn, "-ERR no such message")
			return
		}

		if isDeleted(nr) {
			sendResponse(conn, "-ERR message already deleted")
			return
		}
		*toDelete = append(*toDelete, messages[nr-1].ID)
		sendResponse(conn, "+OK message marked for deletion")
	case "RSET":
		*toDelete = []string{}
		sendResponse(conn, "+OK")
	default:
		sendResponse(conn, "-ERR unknown command")
	}

	return nil
}
