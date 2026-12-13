package connlimit

import (
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/axllent/mailpit/internal/logger"
)

// MaxPerAddress is the maximum number of concurrent connections from one address (an IPv4 address, or an IPv6 /64) to
// a service which limits them. Without it one client could take all Max connections and keep them open, and every
// other client was refused until it stopped. It is far above what a client needs (an application or a CI host sending
// in parallel), and a client needs at least Max/MaxPerAddress addresses to take every connection.
const MaxPerAddress = 100

// PerAddress caps the number of concurrent connections from each address. IPv6 addresses are counted by their /64, as
// that is what a host or network is usually given: a client can use any of its addresses, so counting each IPv6
// address on its own would not limit it.
type PerAddress struct {
	service  string
	max      int
	mu       sync.Mutex
	open     map[string]int // only addresses with open connections are kept, so it is as large as the connections
	lastWarn atomic.Int64   // unix nanoseconds
}

// NewPerAddress returns a PerAddress allowing up to max concurrent connections from each address.
func NewPerAddress(service string, max int) *PerAddress {
	return &PerAddress{service: service, max: max, open: map[string]int{}}
}

// addressKey returns what the connections from addr are counted by: the IPv4 address (an IPv4-mapped IPv6 address is
// one), or the /64 of an IPv6 address. It is empty for an address which is not TCP (such as a Unix socket, which is
// local), which is not limited.
func addressKey(addr net.Addr) string {
	tcp, ok := addr.(*net.TCPAddr)
	if !ok || tcp.IP == nil {
		return ""
	}

	if ip4 := tcp.IP.To4(); ip4 != nil {
		return ip4.String()
	}

	return (&net.IPNet{IP: tcp.IP.Mask(net.CIDRMask(64, 128)), Mask: net.CIDRMask(64, 128)}).String()
}

// TryAcquire reserves a connection for addr without blocking. It returns a function which gives it back, or false
// (and logs a rate-limited warning) when the address has as many connections as it may have.
func (p *PerAddress) TryAcquire(addr net.Addr) (release func(), ok bool) {
	key := addressKey(addr)
	if key == "" {
		return func() {}, true
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.open[key] >= p.max {
		p.warn(key)
		return nil, false
	}
	p.open[key]++

	var once sync.Once
	return func() {
		once.Do(func() {
			p.mu.Lock()
			defer p.mu.Unlock()
			if p.open[key]--; p.open[key] <= 0 {
				delete(p.open, key)
			}
		})
	}, true
}

func (p *PerAddress) warn(key string) {
	now := time.Now().UnixNano()
	last := p.lastWarn.Load()
	if now-last < int64(warnInterval) || !p.lastWarn.CompareAndSwap(last, now) {
		return
	}
	logger.Log().Warnf("[%s] connection limit of %d from %s reached, new connections from it are being refused", p.service, p.max, key)
}
