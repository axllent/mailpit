package connlimit

import (
	"net"
	"testing"
)

func TestAddressKey(t *testing.T) {
	for _, tc := range []struct {
		addr net.Addr
		want string
	}{
		{&net.TCPAddr{IP: net.ParseIP("192.0.2.1"), Port: 1}, "192.0.2.1"},
		{&net.TCPAddr{IP: net.ParseIP("::ffff:192.0.2.1"), Port: 1}, "192.0.2.1"},
		{&net.TCPAddr{IP: net.ParseIP("2001:db8:1:2:3:4:5:6"), Port: 1}, "2001:db8:1:2::/64"},
		{&net.TCPAddr{IP: net.ParseIP("2001:db8:1:2:ffff::1"), Port: 1}, "2001:db8:1:2::/64"},
		{&net.TCPAddr{IP: net.ParseIP("::1"), Port: 1}, "::/64"},
		{&net.UnixAddr{Name: "/tmp/mailpit.sock", Net: "unix"}, ""},
		{&net.TCPAddr{}, ""},
	} {
		if got := addressKey(tc.addr); got != tc.want {
			t.Errorf("%v: %q, want %q", tc.addr, got, tc.want)
		}
	}
}

// One address (an IPv4 address, or an IPv6 /64) can have max connections. The controls are other addresses, which are
// counted on their own, and a connection which is given back.
func TestPerAddress(t *testing.T) {
	p := NewPerAddress("test", 2)
	tcp := func(ip string) net.Addr { return &net.TCPAddr{IP: net.ParseIP(ip), Port: 1} }

	acquire := func(addr net.Addr, want bool) func() {
		t.Helper()
		release, ok := p.TryAcquire(addr)
		if ok != want {
			t.Fatalf("%v: %v, want %v", addr, ok, want)
		}
		return release
	}

	r1 := acquire(tcp("192.0.2.1"), true)
	acquire(tcp("192.0.2.1"), true)
	acquire(tcp("192.0.2.1"), false)
	acquire(tcp("::ffff:192.0.2.1"), false) // the same address
	acquire(tcp("192.0.2.2"), true)         // control: another address

	// another address in the same IPv6 /64 is the same client
	acquire(tcp("2001:db8::1"), true)
	acquire(tcp("2001:db8::2"), true)
	acquire(tcp("2001:db8::ffff:3"), false)
	acquire(tcp("2001:db8:0:1::1"), true) // control: another /64

	// a connection which is given back can be made again, and giving it back twice does not give back another
	r1()
	r1()
	acquire(tcp("192.0.2.1"), true)
	acquire(tcp("192.0.2.1"), false)

	// what is not TCP (such as a Unix socket) is not limited
	for range 5 {
		acquire(&net.UnixAddr{Name: "/tmp/mailpit.sock", Net: "unix"}, true)
	}
}

// Only addresses with open connections are kept, so what is kept is as large as the connections.
func TestPerAddressForgetsClosed(t *testing.T) {
	p := NewPerAddress("test", 2)
	for i := range 1000 {
		release, ok := p.TryAcquire(&net.TCPAddr{IP: net.IPv4(10, 0, byte(i/256), byte(i)), Port: 1})
		if !ok {
			t.Fatal("refused")
		}
		release()
	}
	if len(p.open) != 0 {
		t.Errorf("%d addresses are kept", len(p.open))
	}
}
