package accounts

import (
	"testing"
	"time"
)

func TestSessions(t *testing.T) {
	s := NewSessionStore(time.Hour)
	now := time.Now()
	s.now = func() time.Time { return now }

	id := s.Create(Identity{Username: "alice", Role: RoleAdmin})

	identity, ok := s.Get(id)
	if !ok || identity.Username != "alice" || !identity.StillValid() {
		t.Fatalf("got %+v, %v", identity, ok)
	}

	if _, ok := s.Get(id + "x"); ok {
		t.Error("an unknown ID was accepted")
	}

	// using a session does not extend it
	now = now.Add(time.Hour)
	if _, ok := s.Get(id); ok || identity.StillValid() {
		t.Error("an expired session was accepted")
	}

	id = s.Create(Identity{Username: "alice"})
	s.Delete(id)
	if _, ok := s.Get(id); ok {
		t.Error("a deleted session was accepted")
	}
}

func TestLimiter(t *testing.T) {
	l := NewLimiter()
	now := time.Now()
	l.now = func() time.Time { return now }

	start := func(user, address string) (*Attempt, bool) {
		now = now.Add(time.Millisecond)
		return l.Start(user, "example.com", address)
	}

	// the ways of writing a name count together, and attempts count before they have finished
	for _, user := range []string{"bob", "Bob", "bob@example.com", " BOB@EXAMPLE.COM", "bob"} {
		if _, ok := start(user, "a"); !ok {
			t.Fatalf("%q refused too early", user)
		}
	}

	if _, ok := start("bob", "b"); ok {
		t.Error("the user is not limited")
	}

	now = now.Add(failureWindow)
	a, ok := start("bob", "b")
	if !ok {
		t.Fatal("the failures were not forgotten")
	}
	a.Succeeded()

	// neither successful nor cancelled attempts count
	for i := range 100 {
		a, ok := start("carol", "c")
		if !ok {
			t.Fatalf("attempt %d refused", i)
		}
		if i%2 == 0 {
			a.Succeeded()
		} else {
			a.Cancel()
		}
	}

	for i := range maxAddressFailures {
		if _, ok := start("user"+string(rune('A'+i)), "d"); !ok {
			t.Fatalf("address refused after %d", i)
		}
	}

	if _, ok := start("another", "d"); ok {
		t.Error("the address is not limited")
	}
}

func TestTokens(t *testing.T) {
	token, tokenHash := NewToken()

	if h, ok := HashToken(token); !ok || h != tokenHash {
		t.Error("the hash of a new token does not match")
	}

	if other, _ := NewToken(); other == token {
		t.Error("tokens repeat")
	}

	if _, ok := HashToken("password"); ok {
		t.Error("not a token")
	}
}
