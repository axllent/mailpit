// Package accounts implements user accounts for the web UI, signed in with Active Directory credentials,
// and the access tokens which give programs access to the API.
//
// Accounts are enabled by configuring a directory (see Enable). Without it Mailpit behaves as it always has.
package accounts

import (
	"context"
	"time"
)

// Role is what an account (or token) may do.
type Role string

const (
	// RoleReadOnly may view everything, but not change anything.
	RoleReadOnly Role = "readonly"
	// RoleAdmin may do everything.
	RoleAdmin Role = "admin"
)

// Valid returns whether the role is a known one.
func (r Role) Valid() bool {
	return r == RoleReadOnly || r == RoleAdmin
}

// DefaultSessionLifetime is how long a web UI sign-in lasts, unless configured otherwise.
const DefaultSessionLifetime = 8 * time.Hour

// Identity is who is making a request.
type Identity struct {
	// Username is the sAMAccountName of the user, or the name of the access token.
	Username string
	// DisplayName is the user's name, if the directory has one.
	DisplayName string
	// Role is what they may do.
	Role Role
	// Token is set when the request was authenticated with an access token rather than a web UI session.
	Token bool
	// StillValid, if set, returns whether the session or token is still valid, for connections which stay open.
	StillValid func() bool
}

var (
	// Directory authenticates users, nil when accounts are not enabled.
	Directory Authenticator
	// Sessions are the web UI sessions.
	Sessions = NewSessionStore(DefaultSessionLifetime)
	// Logins limits failed sign-in attempts.
	Logins = NewLimiter()
)

// Authenticator checks a username and password.
type Authenticator interface {
	Authenticate(username, password string) (Identity, error)
}

// Enable turns on accounts. It must be called before the HTTP server starts.
func Enable(d Authenticator, sessionLifetime time.Duration) {
	Directory = d
	Sessions = NewSessionStore(sessionLifetime)
	Logins = NewLimiter()
}

// Disable turns accounts off again, for tests.
func Disable() {
	Directory = nil
}

// Enabled returns whether accounts are in use.
func Enabled() bool {
	return Directory != nil
}

type contextKey struct{}

// WithIdentity returns a context carrying the identity of a request.
func WithIdentity(ctx context.Context, id Identity) context.Context {
	return context.WithValue(ctx, contextKey{}, id)
}

// FromContext returns the identity of a request, if it has one.
func FromContext(ctx context.Context) (Identity, bool) {
	id, ok := ctx.Value(contextKey{}).(Identity)

	return id, ok
}
