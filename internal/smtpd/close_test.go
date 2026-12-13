package smtpd

import (
	"bufio"
	"errors"
	"net"
	"strings"
	"testing"
	"time"
)

// TestCloseStopsServe checks that Close and Shutdown close the listener, so Serve returns at once. Serve waited in
// Accept until one more connection came, as neither closed it. The control is that Serve was answering before.
func TestCloseStopsServe(t *testing.T) {
	for name, stop := range map[string]func(*Server) error{
		"Close":    func(srv *Server) error { return srv.Close() },
		"Shutdown": func(srv *Server) error { return srv.Shutdown(t.Context()) },
	} {
		t.Run(name, func(t *testing.T) {
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = ln.Close() })
			addr := ln.Addr().String()

			srv := &Server{Hostname: "test", AppName: "test", Timeout: 5 * time.Second}
			served := make(chan error, 1)
			go func() { served <- srv.Serve(ln) }()

			// control: it is serving
			conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
			greeting, err := bufio.NewReader(conn).ReadString('\n')
			if err != nil || !strings.HasPrefix(greeting, "220 ") {
				t.Fatalf("greeting %q, err %v", greeting, err)
			}
			_ = conn.Close()

			if err := stop(srv); err != nil {
				t.Fatalf("%s: %v", name, err)
			}

			select {
			case err := <-served:
				if !errors.Is(err, ErrServerClosed) {
					t.Fatalf("Serve returned %v, want %v", err, ErrServerClosed)
				}
			case <-time.After(2 * time.Second):
				t.Fatalf("Serve did not return after %s, as the listener is still open", name)
			}

			if conn, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
				_ = conn.Close()
				t.Fatalf("a connection was accepted after %s", name)
			}
		})
	}
}

// TestServeAfterCloseIsRefused checks that a listener can not be added once the server is closed (it would not be
// closed), with one added before as the control.
func TestServeAfterCloseIsRefused(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	srv := &Server{}
	if !srv.trackListener(&ln, true) {
		t.Fatal("a listener was refused before Close")
	}
	_ = srv.Close()
	_ = ln.(*net.TCPListener).SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := ln.Accept(); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("Close did not close the listener: Accept returned %v", err)
	}

	ln2, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln2.Close() })
	if srv.trackListener(&ln2, true) {
		t.Fatal("a listener was added after Close")
	}
}
