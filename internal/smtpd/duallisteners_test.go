package smtpd

import (
	"crypto/tls"
	"errors"
	"net"
	"net/smtp"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

func dualListeners(t *testing.T, startTLS bool) (string, string) {
	t.Helper()
	srv := &Server{Hostname: "localhost", AppName: "Mailpit", Timeout: 5 * time.Minute, DisableReverseDNS: true, MsgIDHandler: mailHandler, MaxSize: 1024 * 1024}
	cfg := &tls.Config{Certificates: []tls.Certificate{cert}}
	if startTLS {
		srv.TLSConfig = cfg
	}
	plain, implicit, err := bindSMTPListeners("127.0.0.1:0", "127.0.0.1:0", cfg)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- srv.serveBoth(plain, implicit) }()
	t.Cleanup(func() {
		_ = srv.Close()
		select {
		case err := <-done:
			if !errors.Is(err, ErrServerClosed) {
				t.Errorf("serveBoth returned %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Error("listeners did not stop")
		}
	})
	return plain.Addr().String(), implicit.Addr().String()
}

func TestDualListeners(t *testing.T) {
	for _, startTLS := range []bool{false, true} {
		plain, implicit := dualListeners(t, startTLS)
		for _, addr := range []string{plain, implicit} {
			conn := dialFrom(t, "127.0.0.1", addr)
			_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
			cfg := &tls.Config{InsecureSkipVerify: true}
			if addr == implicit {
				conn = tls.Client(conn, cfg)
			}
			client, err := smtp.NewClient(conn, "localhost")
			if err != nil {
				t.Fatal(err)
			}
			if offered, _ := client.Extension("STARTTLS"); offered != (addr == plain && startTLS) {
				t.Fatalf("STARTTLS offered on %s: %v", addr, offered)
			}
			if addr == plain && startTLS {
				if err := client.StartTLS(cfg); err != nil {
					t.Fatal(err)
				}
			}
			if err := client.Mail("a@b.test"); err != nil {
				t.Fatal(err)
			}
			if err := client.Rcpt("c@d.test"); err != nil {
				t.Fatal(err)
			}
			if err := client.Text.PrintfLine("DATA"); err != nil {
				t.Fatal(err)
			}
			if _, _, err := client.Text.ReadResponse(354); err != nil {
				t.Fatal(err)
			}
			if err := client.Text.PrintfLine("Subject: %s\r\n\r\nbody\r\n.", addr); err != nil {
				t.Fatal(err)
			}
			_, reply, err := client.Text.ReadResponse(250)
			if err != nil {
				t.Fatal(err)
			}
			_, id, ok := strings.Cut(reply, "queued as ")
			if !ok || !strings.Contains(stored(t, id), "Subject: "+addr+"\r\n") {
				t.Fatalf("message from %s missing in shared mailbox", addr)
			}
			if err := client.Quit(); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestTCPBindsBeforeUnixSocket(t *testing.T) {
	t.Chdir(t.TempDir())
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	_, _, err = bindSMTPListeners("unix:missing/smtp.sock:600", occupied.Addr().String(), &tls.Config{Certificates: []tls.Certificate{cert}})
	if err == nil || !strings.Contains(err.Error(), "implicit TLS") {
		t.Fatalf("expected TCP bind failure before Unix socket setup, got %v", err)
	}
}

func TestSMTPSBindFailureClosesSMTP(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires Unix sockets")
	}
	t.Chdir(t.TempDir())
	occupied, err := net.Listen("unix", "smtps.sock")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	_, _, err = bindSMTPListeners("unix:smtp.sock:600", "unix:smtps.sock:600", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err == nil || !strings.Contains(err.Error(), "implicit TLS") {
		t.Fatalf("expected SMTPS bind failure, got %v", err)
	}
	if _, err := os.Stat("smtp.sock"); !os.IsNotExist(err) {
		t.Fatalf("SMTP socket left after rollback: %v", err)
	}
}

func TestDualListenersShareLimits(t *testing.T) {
	origMax, origPerAddress := maxConnections, maxConnectionsPerAddress
	t.Cleanup(func() { maxConnections, maxConnectionsPerAddress = origMax, origPerAddress })
	for _, tc := range []struct {
		max, perAddress int
		reply           string
	}{
		{1, 2, "421 4.3.2"},
		{2, 1, "421 4.7.0"},
	} {
		t.Run(tc.reply, func(t *testing.T) {
			maxConnections, maxConnectionsPerAddress = tc.max, tc.perAddress
			plain, implicit := dualListeners(t, false)
			conn := tls.Client(dialFrom(t, "127.0.0.1", implicit), &tls.Config{InsecureSkipVerify: true})
			if line, err := banner(conn, 2*time.Second); err != nil || !strings.HasPrefix(line, "220 ") {
				t.Fatalf("SMTPS banner %q, error %v", line, err)
			}
			line, err := banner(dialFrom(t, "127.0.0.1", plain), 2*time.Second)
			if err != nil || !strings.HasPrefix(line, tc.reply) {
				t.Fatalf("SMTP response %q, error %v, want %s", line, err, tc.reply)
			}
		})
	}
}
