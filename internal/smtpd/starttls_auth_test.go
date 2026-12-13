package smtpd

import (
	"crypto/tls"
	"encoding/base64"
	"net"
	"sync"
	"testing"
	"time"
)

// A login before STARTTLS is forgotten by STARTTLS (RFC 3207 section 4.2), as the client cannot know it was not made
// by someone between it and the server. It was kept, so the client's own login inside TLS was refused as a second
// one, its messages had the other username, and with authentication required, a client which did not log in again
// was let send. The control logs in only inside TLS.
func TestSTARTTLSForgetsTheLogin(t *testing.T) {
	plain := func(user string) string {
		return "AUTH PLAIN " + base64.StdEncoding.EncodeToString([]byte("\x00"+user+"\x00secret"))
	}

	session := func(t *testing.T, authRequired bool) (net.Conn, func() []string) {
		t.Helper()

		var mu sync.Mutex
		var users []string
		conn := newConn(t, &Server{
			TLSConfig:    &tls.Config{Certificates: []tls.Certificate{cert}},
			AuthMechs:    map[string]bool{"PLAIN": true},
			AuthRequired: authRequired,
			AuthHandler: func(_ net.Addr, _ string, _, password, _ []byte) (bool, error) {
				return string(password) == "secret", nil
			},
			MsgIDHandler: func(_ net.Addr, _ string, _ []string, _ []byte, username *string) (string, error) {
				mu.Lock()
				defer mu.Unlock()
				if username == nil {
					users = append(users, "")
				} else {
					users = append(users, *username)
				}
				return "id", nil
			},
		})
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		t.Cleanup(func() { _ = conn.Close() })

		return conn, func() []string {
			mu.Lock()
			defer mu.Unlock()
			return append([]string(nil), users...)
		}
	}

	startTLS := func(t *testing.T, conn net.Conn) net.Conn {
		t.Helper()

		cmdCode(t, conn, "STARTTLS", "220")
		tlsConn := tls.Client(conn, &tls.Config{InsecureSkipVerify: true}) // #nosec G402 -- the test certificate
		if err := tlsConn.Handshake(); err != nil {
			t.Fatal(err)
		}
		cmdCode(t, tlsConn, "EHLO host.example.com", "250")

		return tlsConn
	}

	send := func(t *testing.T, conn net.Conn) {
		t.Helper()

		cmdCode(t, conn, "MAIL FROM:<a@b.test>", "250")
		cmdCode(t, conn, "RCPT TO:<c@d.test>", "250")
		cmdCode(t, conn, "DATA", "354")
		cmdCode(t, conn, "Subject: s\r\n\r\nbody\r\n.", "250")
	}

	t.Run("control: a login inside TLS", func(t *testing.T) {
		conn, users := session(t, true)
		cmdCode(t, conn, "EHLO host.example.com", "250")
		tlsConn := startTLS(t, conn)
		cmdCode(t, tlsConn, plain("client"), "235")
		send(t, tlsConn)

		if got := users(); len(got) != 1 || got[0] != "client" {
			t.Errorf("messages from %q, want one from client", got)
		}
	})

	t.Run("exploit: a login before STARTTLS, then the client's own", func(t *testing.T) {
		conn, users := session(t, true)
		cmdCode(t, conn, "EHLO host.example.com", "250")
		cmdCode(t, conn, plain("attacker"), "235")
		tlsConn := startTLS(t, conn)
		cmdCode(t, tlsConn, plain("client"), "235")
		send(t, tlsConn)

		if got := users(); len(got) != 1 || got[0] != "client" {
			t.Errorf("messages from %q, want one from client", got)
		}
	})

	t.Run("exploit: a login before STARTTLS, and none after it", func(t *testing.T) {
		conn, users := session(t, true)
		cmdCode(t, conn, "EHLO host.example.com", "250")
		cmdCode(t, conn, plain("attacker"), "235")
		tlsConn := startTLS(t, conn)
		cmdCode(t, tlsConn, "MAIL FROM:<a@b.test>", "530")

		if got := users(); len(got) != 0 {
			t.Errorf("messages from %q, want none", got)
		}
	})

	// without authentication required, the message is sent, but not as from the user of the login before STARTTLS
	t.Run("exploit: a login before STARTTLS, and none after it, with authentication not required", func(t *testing.T) {
		conn, users := session(t, false)
		cmdCode(t, conn, "EHLO host.example.com", "250")
		cmdCode(t, conn, plain("attacker"), "235")
		tlsConn := startTLS(t, conn)
		send(t, tlsConn)

		if got := users(); len(got) != 1 || got[0] != "" {
			t.Errorf("messages from %q, want one from no user", got)
		}
	})
}
