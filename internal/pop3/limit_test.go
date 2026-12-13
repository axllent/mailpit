package pop3

import (
	"bufio"
	"net"
	"strings"
	"testing"
	"time"
)

func TestMaxConnections(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()

	go serve(ln, 2)

	connect := func() (net.Conn, string) {
		c, err := net.Dial("tcp", ln.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
		line, err := bufio.NewReader(c).ReadString('\n')
		if err != nil {
			t.Fatalf("failed to read greeting: %v", err)
		}
		return c, line
	}

	// control: connections within the limit are greeted normally
	var held []net.Conn
	for range 2 {
		c, greeting := connect()
		if !strings.HasPrefix(greeting, "+OK") {
			t.Fatalf("expected +OK greeting, got %q", greeting)
		}
		held = append(held, c)
	}

	// exploit: the next connection is refused
	c, greeting := connect()
	_ = c.Close()
	if !strings.HasPrefix(greeting, "-ERR") {
		t.Fatalf("expected -ERR beyond the limit, got %q", greeting)
	}

	// control: a slot is reusable after a client disconnects
	_ = held[0].Close()
	var reused bool
	for range 20 {
		c, greeting := connect()
		_ = c.Close()
		if strings.HasPrefix(greeting, "+OK") {
			reused = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !reused {
		t.Fatal("slot was not reusable after a client disconnected")
	}

	_ = held[1].Close()
}

// One address can only have maxConnsPerAddress clients, so it cannot take all of them and keep every other client out.
// The controls are the connections within the limit, and a slot which is free again once a client disconnects.
func TestMaxConnectionsPerAddress(t *testing.T) {
	serveLimited := func(t *testing.T, maxConns, perAddress int) func() (net.Conn, string) {
		t.Helper()

		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = ln.Close() })
		go serveWith(ln, maxConns, perAddress, func(conn net.Conn) {
			defer conn.Close()
			_, _ = conn.Write([]byte("+OK\r\n"))
			_, _ = bufio.NewReader(conn).ReadString('\n')
		})

		return func() (net.Conn, string) {
			c, err := net.Dial("tcp", ln.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = c.Close() })
			_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
			line, err := bufio.NewReader(c).ReadString('\n')
			if err != nil {
				t.Fatalf("failed to read greeting: %v", err)
			}
			return c, line
		}
	}

	t.Run("the limit for one address", func(t *testing.T) {
		connect := serveLimited(t, 10, 2)

		var held []net.Conn
		for range 2 {
			c, greeting := connect()
			if !strings.HasPrefix(greeting, "+OK") {
				t.Fatalf("control: expected +OK greeting, got %q", greeting)
			}
			held = append(held, c)
		}

		// exploit: the address has as many clients as it may have (though there are 8 more for others)
		c, greeting := connect()
		_ = c.Close()
		if !strings.HasPrefix(greeting, "-ERR Too many connections from your address") {
			t.Fatalf("expected -ERR beyond the limit for the address, got %q", greeting)
		}

		// control: once a client disconnects, the address can have another
		_ = held[0].Close()
		var reused bool
		for range 20 {
			c, greeting := connect()
			_ = c.Close()
			if strings.HasPrefix(greeting, "+OK") {
				reused = true
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if !reused {
			t.Fatal("the address could not connect again after a client disconnected")
		}
	})

	// A connection which is refused as the server has all its clients gives back what it took of the address's limit.
	t.Run("refused by the limit for all addresses", func(t *testing.T) {
		connect := serveLimited(t, 1, 2)

		if _, greeting := connect(); !strings.HasPrefix(greeting, "+OK") {
			t.Fatalf("control: expected +OK greeting, got %q", greeting)
		}
		for range 5 {
			c, greeting := connect()
			_ = c.Close()
			if !strings.HasPrefix(greeting, "-ERR Too many connections, please") {
				t.Fatalf("expected -ERR beyond the limit for all addresses, got %q", greeting)
			}
		}
	})
}
