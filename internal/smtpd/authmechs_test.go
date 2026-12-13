package smtpd

import (
	"bufio"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/axllent/mailpit/config"
	"github.com/axllent/mailpit/internal/auth"
)

// PLAIN and LOGIN (which send the password as it is) are only offered and accepted inside TLS, unless insecure
// authentication is allowed. They were offered before STARTTLS with --smtp-auth-accept-any and a certificate, which
// asked clients to send their password in clear text. With a password file STARTTLS is required, so it was not.
func TestPlainAuthOnlyInsideTLS(t *testing.T) {
	dir := t.TempDir()
	certFile, keyFile := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	if err := os.WriteFile(certFile, []byte(testCertPEM), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, []byte(testKeyPEM), 0600); err != nil {
		t.Fatal(err)
	}

	origCert, origKey, origAny, origInsecure, origSTARTTLS, origCreds := config.SMTPTLSCert, config.SMTPTLSKey,
		config.SMTPAuthAcceptAny, config.SMTPAuthAllowInsecure, config.SMTPRequireSTARTTLS, auth.SMTPCredentials
	t.Cleanup(func() {
		config.SMTPTLSCert, config.SMTPTLSKey, config.SMTPAuthAcceptAny, config.SMTPAuthAllowInsecure,
			config.SMTPRequireSTARTTLS, auth.SMTPCredentials = origCert, origKey, origAny, origInsecure, origSTARTTLS, origCreds
	})

	plain := "AUTH PLAIN " + base64.StdEncoding.EncodeToString([]byte("\x00user\x00pass"))

	// ehlo sends EHLO and returns its reply
	ehlo := func(t *testing.T, conn net.Conn, r *bufio.Reader) string {
		t.Helper()
		_, _ = fmt.Fprintf(conn, "EHLO host.example.com\r\n")
		var reply strings.Builder
		for {
			l, err := r.ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			reply.WriteString(l)
			if len(l) < 4 || l[3] != '-' {
				return reply.String()
			}
		}
	}

	for _, tc := range []struct {
		name                   string
		acceptAny, insecure    bool
		credentials            string
		requireSTARTTLS        bool
		beforeTLS, beforeReply string // whether AUTH is offered before STARTTLS ("AUTH" or ""), and the reply to it
	}{
		{name: "exploit: accept any", acceptAny: true, beforeReply: "504"},
		{name: "control: accept any, insecure allowed", acceptAny: true, insecure: true, beforeTLS: "AUTH", beforeReply: "235"},
		// a password file requires STARTTLS (as the configuration has it)
		{name: "control: password file", credentials: "user:pass", requireSTARTTLS: true, beforeReply: "530"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config.SMTPTLSCert, config.SMTPTLSKey = certFile, keyFile
			config.SMTPAuthAcceptAny, config.SMTPAuthAllowInsecure, config.SMTPRequireSTARTTLS = tc.acceptAny, tc.insecure, tc.requireSTARTTLS
			auth.SMTPCredentials = nil
			if tc.credentials != "" {
				if err := auth.SetSMTPAuth(tc.credentials); err != nil {
					t.Fatal(err)
				}
			}

			srv, err := newServer("127.0.0.1:0", func(net.Addr, string, []string, []byte, *string) (string, error) { return "id", nil }, authHandler)
			if err != nil {
				t.Fatal(err)
			}

			conn := newConn(t, srv)
			t.Cleanup(func() { _ = conn.Close() })
			_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
			r := bufio.NewReader(conn)

			// before STARTTLS
			if got := strings.Contains(ehlo(t, conn, r), "250-AUTH"); got != (tc.beforeTLS != "") {
				t.Errorf("AUTH offered before STARTTLS: %v", got)
			}
			_, _ = fmt.Fprintf(conn, "%s\r\n", plain)
			if reply, _ := r.ReadString('\n'); !strings.HasPrefix(reply, tc.beforeReply) {
				t.Errorf("AUTH PLAIN before STARTTLS: %q, want %s", reply, tc.beforeReply)
			}
			if tc.beforeReply == "235" {
				return
			}

			// inside TLS, PLAIN and LOGIN are offered and work
			_, _ = fmt.Fprintf(conn, "STARTTLS\r\n")
			if reply, _ := r.ReadString('\n'); !strings.HasPrefix(reply, "220") {
				t.Fatalf("STARTTLS: %q", reply)
			}
			tlsConn := tls.Client(conn, &tls.Config{InsecureSkipVerify: true}) // #nosec G402 -- the test certificate
			if err := tlsConn.Handshake(); err != nil {
				t.Fatal(err)
			}
			tr := bufio.NewReader(tlsConn)
			reply := ehlo(t, tlsConn, tr)
			if !strings.Contains(reply, "250-AUTH") || !strings.Contains(reply, "PLAIN") || !strings.Contains(reply, "LOGIN") {
				t.Errorf("PLAIN and LOGIN are not offered inside TLS: %q", reply)
			}
			_, _ = fmt.Fprintf(tlsConn, "%s\r\n", plain)
			if reply, _ := tr.ReadString('\n'); !strings.HasPrefix(reply, "235") {
				t.Errorf("AUTH PLAIN inside TLS: %q", reply)
			}
		})
	}
}
