package accounts

import (
	"strings"
	"sync"
	"time"
)

const (
	// maxUserFailures is how many wrong passwords are tried for one username within the window. It should be
	// lower than the account lockout threshold of the domain, so that the sign-in page cannot lock accounts.
	maxUserFailures = 5
	// maxAddressFailures is how many failures are accepted from one address within the window.
	maxAddressFailures = 30
	// failureWindow is how long a failure is remembered.
	failureWindow = 15 * time.Minute
	// maxLimiterKeys bounds the memory used.
	maxLimiterKeys = 10000
)

// Limiter limits the number of failed sign-ins, by username and by client address.
type Limiter struct {
	mu       sync.Mutex
	attempts map[string][]time.Time
	now      func() time.Time
}

// NewLimiter returns an empty limiter.
func NewLimiter() *Limiter {
	return &Limiter{attempts: make(map[string][]time.Time), now: time.Now}
}

// Attempt is a sign-in which has been allowed. It counts as a failure until Succeeded or Cancel is called, so
// that attempts which are made at the same time are limited too.
type Attempt struct {
	limiter       *Limiter
	user, address string
	at            time.Time
}

// userKey makes "Bob", "bob" and "bob@example.com" count as the same user, if example.com is the domain.
func userKey(username, domain string) string {
	username = strings.ToLower(strings.TrimSpace(username))
	if domain != "" {
		username = strings.TrimSuffix(username, "@"+strings.ToLower(domain))
	}

	return "user:" + username
}

// Start returns an attempt, or false if there have been too many failures.
func (l *Limiter) Start(username, domain, address string) (*Attempt, bool) {
	a := &Attempt{limiter: l, user: userKey(username, domain), address: "addr:" + address}

	l.mu.Lock()
	defer l.mu.Unlock()

	a.at = l.now()

	if len(l.attempts) >= maxLimiterKeys {
		for k := range l.attempts {
			l.prune(k, a.at)
		}
	}

	if l.prune(a.user, a.at) >= maxUserFailures || l.prune(a.address, a.at) >= maxAddressFailures {
		return nil, false
	}

	if len(l.attempts) >= maxLimiterKeys {
		return nil, false
	}

	l.attempts[a.user] = append(l.attempts[a.user], a.at)
	l.attempts[a.address] = append(l.attempts[a.address], a.at)

	return a, true
}

// Succeeded forgets the failures of the user, and does not count this attempt against the address.
func (a *Attempt) Succeeded() {
	a.limiter.mu.Lock()
	defer a.limiter.mu.Unlock()

	delete(a.limiter.attempts, a.user)
	a.limiter.remove(a.address, a.at)
}

// Cancel does not count the attempt, for when the password could not be checked.
func (a *Attempt) Cancel() {
	a.limiter.mu.Lock()
	defer a.limiter.mu.Unlock()

	a.limiter.remove(a.user, a.at)
	a.limiter.remove(a.address, a.at)
}

// prune drops the expired attempts of a key and returns how many are left. The mutex must be held.
func (l *Limiter) prune(key string, now time.Time) int {
	kept := l.attempts[key][:0]
	for _, t := range l.attempts[key] {
		if now.Sub(t) < failureWindow {
			kept = append(kept, t)
		}
	}

	if len(kept) == 0 {
		delete(l.attempts, key)
		return 0
	}

	l.attempts[key] = kept

	return len(kept)
}

// remove drops one attempt of a key. The mutex must be held.
func (l *Limiter) remove(key string, at time.Time) {
	list := l.attempts[key]
	for i, t := range list {
		if t.Equal(at) {
			l.attempts[key] = append(list[:i], list[i+1:]...)
			break
		}
	}

	if len(l.attempts[key]) == 0 {
		delete(l.attempts, key)
	}
}
