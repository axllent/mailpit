package smtpd

import (
	"bufio"
	"crypto/hmac"
	"crypto/md5" // #nosec G501 -- CRAM-MD5 is what the client sends
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// The credentials of a login are not logged in debug mode: the initial response of an AUTH command (the username and
// password of AUTH PLAIN), and the replies to the server's challenges. They were logged as they were read, in base64.
// Other commands, and an AUTH command with no initial response, are logged as they were (the controls).
func TestDebugLogHidesCredentials(t *testing.T) {
	const user, password = "someone", "s3cret-pass"
	b64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

	session := func(t *testing.T) (net.Conn, *bufio.Reader, func() []string) {
		t.Helper()

		var mu sync.Mutex
		var logged []string
		conn := newConn(t, &Server{
			debug:     true,
			AuthMechs: map[string]bool{"PLAIN": true, "LOGIN": true, "CRAM-MD5": true},
			AuthHandler: func(_ net.Addr, mechanism string, username, pass, shared []byte) (bool, error) {
				if mechanism == "CRAM-MD5" {
					mac := hmac.New(md5.New, []byte(password))
					mac.Write(shared)
					return string(username) == user && hex.EncodeToString(mac.Sum(nil)) == string(pass), nil
				}
				return string(username) == user && string(pass) == password, nil
			},
			LogRead: func(_, _, line string) {
				mu.Lock()
				logged = append(logged, line)
				mu.Unlock()
			},
		})
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		t.Cleanup(func() { _ = conn.Close() })

		return conn, bufio.NewReader(conn), func() []string {
			mu.Lock()
			defer mu.Unlock()
			return append([]string(nil), logged...)
		}
	}

	// send sends a line and returns the reply (the last line of it)
	send := func(t *testing.T, conn net.Conn, r *bufio.Reader, line string) string {
		t.Helper()

		if _, err := fmt.Fprintf(conn, "%s\r\n", line); err != nil {
			t.Fatal(err)
		}
		for {
			reply, err := r.ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			if len(reply) < 4 || reply[3] != '-' {
				return strings.TrimSpace(reply)
			}
		}
	}

	expect := func(t *testing.T, reply, code string) {
		t.Helper()
		if !strings.HasPrefix(reply, code) {
			t.Fatalf("reply %q, want %s", reply, code)
		}
	}

	for _, tc := range []struct {
		name  string
		login func(t *testing.T, conn net.Conn, r *bufio.Reader)
		want  []string // what is logged for the login
	}{
		{"PLAIN with an initial response", func(t *testing.T, conn net.Conn, r *bufio.Reader) {
			expect(t, send(t, conn, r, "AUTH PLAIN "+b64("\x00"+user+"\x00"+password)), "235")
		}, []string{"AUTH PLAIN " + hiddenCredentials}},
		{"PLAIN after a challenge", func(t *testing.T, conn net.Conn, r *bufio.Reader) {
			expect(t, send(t, conn, r, "AUTH PLAIN"), "334")
			expect(t, send(t, conn, r, b64("\x00"+user+"\x00"+password)), "235")
		}, []string{"AUTH PLAIN", hiddenCredentials}},
		{"LOGIN", func(t *testing.T, conn net.Conn, r *bufio.Reader) {
			expect(t, send(t, conn, r, "AUTH LOGIN"), "334")
			expect(t, send(t, conn, r, b64(user)), "334")
			expect(t, send(t, conn, r, b64(password)), "235")
		}, []string{"AUTH LOGIN", hiddenCredentials, hiddenCredentials}},
		{"LOGIN with an initial response", func(t *testing.T, conn net.Conn, r *bufio.Reader) {
			expect(t, send(t, conn, r, "auth login "+b64(user)), "334")
			expect(t, send(t, conn, r, b64(password)), "235")
		}, []string{"auth login " + hiddenCredentials, hiddenCredentials}},
		{"CRAM-MD5", func(t *testing.T, conn net.Conn, r *bufio.Reader) {
			challenge := send(t, conn, r, "AUTH CRAM-MD5")
			expect(t, challenge, "334")
			shared, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(challenge, "334 "))
			if err != nil {
				t.Fatal(err)
			}
			mac := hmac.New(md5.New, []byte(password))
			mac.Write(shared)
			expect(t, send(t, conn, r, b64(user+" "+hex.EncodeToString(mac.Sum(nil)))), "235")
		}, []string{"AUTH CRAM-MD5", hiddenCredentials}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conn, r, logged := session(t)
			expect(t, send(t, conn, r, "EHLO host.example.com"), "250")
			tc.login(t, conn, r)
			expect(t, send(t, conn, r, "MAIL FROM:<a@b.test>"), "250")

			// control: the commands around the login are logged as they were
			want := append(append([]string{"EHLO host.example.com"}, tc.want...), "MAIL FROM:<a@b.test>")
			got := logged()
			if strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Errorf("logged %q, want %q", got, want)
			}
			for _, l := range got {
				for _, secret := range []string{password, b64(password), b64("\x00" + user + "\x00" + password), b64(user)} {
					if strings.Contains(l, secret) {
						t.Errorf("logged %q, which has the credentials", l)
					}
				}
			}
		})
	}
}
