package smtpd

import (
	"bufio"
	"net"
	"strings"
	"testing"
	"time"
)

func TestMaxConnections(t *testing.T) {
	maxConnections = 3
	defer func() { maxConnections = 1000 }()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	srv := &Server{DisableReverseDNS: true, Hostname: "test", AppName: "test"}
	go func() { _ = srv.Serve(ln) }()
	defer func() { _ = srv.Shutdown(t.Context()); _ = ln.Close() }()

	connect := func() (net.Conn, string) {
		c, err := net.Dial("tcp", ln.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
		line, err := bufio.NewReader(c).ReadString('\n')
		if err != nil {
			t.Fatalf("failed to read banner: %v", err)
		}
		return c, line
	}

	// control: connections within the limit get a normal banner
	var held []net.Conn
	for range 3 {
		c, banner := connect()
		if !strings.HasPrefix(banner, "220 ") {
			t.Fatalf("expected 220 banner, got %q", banner)
		}
		held = append(held, c)
	}

	// exploit: the next connection is refused with 421
	c, banner := connect()
	_ = c.Close()
	if !strings.HasPrefix(banner, "421 ") {
		t.Fatalf("expected 421 beyond the limit, got %q", banner)
	}

	// control: once a session ends its slot is reusable
	_ = held[0].Close()
	var reused bool
	for range 20 {
		c, banner := connect()
		_ = c.Close()
		if strings.HasPrefix(banner, "220 ") {
			reused = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !reused {
		t.Fatal("slot was not reusable after a session closed")
	}

	for _, c := range held {
		_ = c.Close()
	}
}

// One address can only have maxConnectionsPerAddress sessions, so it cannot take all of them and keep every other
// client out. The controls are the connections within the limit, and a slot which is free again once a session ends.
func TestMaxConnectionsPerAddress(t *testing.T) {
	origMax, origPerAddress := maxConnections, maxConnectionsPerAddress
	t.Cleanup(func() { maxConnections, maxConnectionsPerAddress = origMax, origPerAddress })

	serve := func(t *testing.T) func() (net.Conn, string) {
		t.Helper()

		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		srv := &Server{DisableReverseDNS: true, Hostname: "test", AppName: "test"}
		go func() { _ = srv.Serve(ln) }()
		t.Cleanup(func() { _ = srv.Shutdown(t.Context()); _ = ln.Close() })

		return func() (net.Conn, string) {
			c, err := net.Dial("tcp", ln.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = c.Close() })
			_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
			line, err := bufio.NewReader(c).ReadString('\n')
			if err != nil {
				t.Fatalf("failed to read banner: %v", err)
			}
			return c, line
		}
	}

	t.Run("the limit for one address", func(t *testing.T) {
		maxConnections, maxConnectionsPerAddress = 10, 3
		connect := serve(t)

		var held []net.Conn
		for range 3 {
			c, banner := connect()
			if !strings.HasPrefix(banner, "220 ") {
				t.Fatalf("control: expected 220 banner, got %q", banner)
			}
			held = append(held, c)
		}

		// exploit: the address has as many sessions as it may have (though there are 7 more for others)
		c, banner := connect()
		_ = c.Close()
		if !strings.HasPrefix(banner, "421 4.7.0 ") {
			t.Fatalf("expected 421 4.7.0 beyond the limit for the address, got %q", banner)
		}

		// control: once a session ends, the address can have another
		_ = held[0].Close()
		var reused bool
		for range 20 {
			c, banner := connect()
			_ = c.Close()
			if strings.HasPrefix(banner, "220 ") {
				reused = true
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if !reused {
			t.Fatal("the address could not connect again after a session closed")
		}
	})

	// A connection which is refused as the server has all its sessions gives back what it took of the address's
	// limit, or the address would run out of sessions it never had.
	t.Run("refused by the limit for all addresses", func(t *testing.T) {
		maxConnections, maxConnectionsPerAddress = 1, 2
		connect := serve(t)

		if _, banner := connect(); !strings.HasPrefix(banner, "220 ") {
			t.Fatalf("control: expected 220 banner, got %q", banner)
		}
		for range 5 {
			c, banner := connect()
			_ = c.Close()
			if !strings.HasPrefix(banner, "421 4.3.2 ") {
				t.Fatalf("expected 421 4.3.2 beyond the limit for all addresses, got %q", banner)
			}
		}
	})
}
