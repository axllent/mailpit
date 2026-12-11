package accounts

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"sync"
	"time"
)

// maxSessions is the most sessions which are kept, the one which expires first is dropped to make room.
const maxSessions = 10000

type session struct {
	identity Identity
	expires  time.Time
}

// SessionStore holds the web UI sessions in memory, so a restart signs everyone out.
type SessionStore struct {
	mu       sync.Mutex
	lifetime time.Duration
	// sessions by the hash of their ID
	sessions map[string]session
	now      func() time.Time
}

// NewSessionStore returns a store of sessions which expire after the lifetime, whether they are used or not,
// so that a change of group membership (or a disabled account) takes effect.
func NewSessionStore(lifetime time.Duration) *SessionStore {
	if lifetime <= 0 {
		lifetime = DefaultSessionLifetime
	}

	return &SessionStore{lifetime: lifetime, sessions: make(map[string]session), now: time.Now}
}

// Lifetime returns how long a session lasts.
func (s *SessionStore) Lifetime() time.Duration {
	return s.lifetime
}

// Create starts a session and returns its ID.
func (s *SessionStore) Create(identity Identity) string {
	id := randomString()

	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()
	oldest := ""

	for k, v := range s.sessions {
		if !now.Before(v.expires) {
			delete(s.sessions, k)
		} else if oldest == "" || v.expires.Before(s.sessions[oldest].expires) {
			oldest = k
		}
	}

	if len(s.sessions) >= maxSessions {
		delete(s.sessions, oldest)
	}

	identity.Token = false
	s.sessions[hash(id)] = session{identity: identity, expires: now.Add(s.lifetime)}

	return id
}

// Get returns the identity of a session which has not expired.
func (s *SessionStore) Get(id string) (Identity, bool) {
	key := hash(id)

	identity, ok := s.get(key)
	if ok {
		identity.StillValid = func() bool {
			_, ok := s.get(key)
			return ok
		}
	}

	return identity, ok
}

func (s *SessionStore) get(key string) (Identity, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	v, ok := s.sessions[key]
	if !ok {
		return Identity{}, false
	}

	if !s.now().Before(v.expires) {
		delete(s.sessions, key)
		return Identity{}, false
	}

	return v.identity, true
}

// Delete ends a session.
func (s *SessionStore) Delete(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.sessions, hash(id))
}

// randomString returns 256 random bits as text.
func randomString() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // never returns an error

	return base64.RawURLEncoding.EncodeToString(b)
}

// hash is used to store session IDs and access tokens. They are random, so a fast hash is enough.
func hash(s string) string {
	sum := sha256.Sum256([]byte(s))

	return hex.EncodeToString(sum[:])
}
