package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"html/template"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/axllent/mailpit/config"
	"github.com/axllent/mailpit/internal/accounts"
	"github.com/axllent/mailpit/internal/logger"
	"github.com/axllent/mailpit/internal/storage"
)

// sessionCookie is the name of the cookie which holds the web UI session.
const sessionCookie = "mailpit_session"

// maxLoginBody is the largest sign-in form which is read.
const maxLoginBody = 16 * 1024

// crossOrigin refuses requests made by pages of other origins, which would otherwise carry the session cookie.
var crossOrigin = http.NewCrossOriginProtection()

// publicRoute is for the routes which can be used without signing in to an account: the sign-in page and
// what it needs. It has no effect on the password file (basic) authentication.
func publicRoute(fn http.HandlerFunc) http.HandlerFunc {
	wrapped := middleWareFunc(fn)

	return func(w http.ResponseWriter, r *http.Request) {
		// only exactly the path which was routed, not one which leads elsewhere with ".."
		if p := r.URL.Path; strings.TrimSuffix(p, "/") == strings.TrimSuffix(path.Clean(p), "/") {
			r = r.WithContext(context.WithValue(r.Context(), publicRouteKey, true))
		}

		wrapped(w, r)
	}
}

// registerAccountRoutes adds the sign-in and sign-out routes, if accounts are enabled.
func registerAccountRoutes(r *http.ServeMux) {
	if !accounts.Enabled() {
		return
	}

	r.HandleFunc("GET "+config.Webroot+"login", publicRoute(loginPage))
	r.HandleFunc("POST "+config.Webroot+"login", publicRoute(loginSubmit))
	r.HandleFunc("POST "+config.Webroot+"logout", publicRoute(logout))
}

// authorizeAccount decides whether a request may be made, when accounts are enabled. It returns the request
// with the identity in its context, or writes the response and returns false.
func authorizeAccount(w http.ResponseWriter, r *http.Request) (*http.Request, bool) {
	identity, ok := requestIdentity(r)
	if !ok {
		unauthenticated(w, r)
		return r, false
	}

	safe := r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions

	// a browser sends the cookie by itself, so check where the request is from (a token has to be added)
	if !identity.Token {
		isWebSocket := strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
		if crossOrigin.Check(r) != nil || (isWebSocket && !sameOriginSocket(r)) {
			accountError(w, http.StatusForbidden, "Cross-origin requests are not allowed with a web UI session")
			return r, false
		}
	}

	if !safe && identity.Role != accounts.RoleAdmin {
		accountError(w, http.StatusForbidden, "You have read-only access")
		return r, false
	}

	return r.WithContext(accounts.WithIdentity(r.Context(), identity)), true
}

// requestIdentity returns who is making the request, from an access token or else a web UI session.
func requestIdentity(r *http.Request) (accounts.Identity, bool) {
	scheme, value, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if strings.EqualFold(scheme, "Bearer") {
		return tokenIdentity(strings.TrimSpace(value))
	}

	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return accounts.Identity{}, false
	}

	return accounts.Sessions.Get(cookie.Value)
}

func tokenIdentity(token string) (accounts.Identity, bool) {
	hash, ok := accounts.HashToken(token)
	if !ok {
		return accounts.Identity{}, false
	}

	t, err := storage.GetAPIToken(hash)
	if err != nil {
		if !errors.Is(err, storage.ErrAPITokenNotFound) {
			logger.Log().Errorf("[accounts] checking access token: %s", err.Error())
		}

		return accounts.Identity{}, false
	}

	role := accounts.Role(t.Role)
	if !role.Valid() {
		return accounts.Identity{}, false
	}

	if err := storage.TouchAPIToken(t); err != nil {
		logger.Log().Warnf("[accounts] recording use of access token: %s", err.Error())
	}

	return accounts.Identity{
		Username: t.Name,
		Role:     role,
		Token:    true,
		StillValid: func() bool {
			_, err := storage.GetAPIToken(hash)
			return err == nil
		},
	}, true
}

// sameOriginSocket returns whether a websocket is not opened by a page of another origin. Unlike for other
// requests the browser lets the page read what is received, and the upgrade is a GET request.
func sameOriginSocket(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" || r.Header.Get("Sec-Fetch-Site") == "same-origin" {
		return true
	}

	u, err := url.Parse(origin)

	return err == nil && asciiFoldString(u.Host) == asciiFoldString(r.Host)
}

// unauthenticated sends a browser which is opening a page to the sign-in page, and refuses anything else.
func unauthenticated(w http.ResponseWriter, r *http.Request) {
	// a proxy in front of Mailpit may add its own (basic) Authorization header, so only a token is refused
	scheme, _, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	isPage := r.Method == http.MethodGet && !strings.EqualFold(scheme, "Bearer") &&
		strings.Contains(r.Header.Get("Accept"), "text/html")

	if isPage {
		http.Redirect(w, r, config.Webroot+"login?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusSeeOther)
		return
	}

	// not "Basic", which would make the browser prompt for a password
	w.Header().Set("WWW-Authenticate", `Bearer realm="Mailpit"`)
	accountError(w, http.StatusUnauthorized, "Authentication required")
}

func accountError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(struct{ Error string }{message})
}

// safeNext returns where to go after signing in, which must be a page of this Mailpit.
func safeNext(next string) string {
	// browsers drop tabs and newlines, and read "\" as "/", either of which could turn a path into another host
	unsafe := strings.ContainsFunc(next, func(c rune) bool { return c < 0x20 || c == 0x7f || c == '\\' })
	if unsafe || !strings.HasPrefix(next, config.Webroot) || strings.HasPrefix(next, "//") {
		return config.Webroot
	}

	u, err := url.Parse(next)
	if err != nil || u.Scheme != "" || u.Host != "" ||
		u.Path == config.Webroot+"login" || u.Path == config.Webroot+"logout" {
		return config.Webroot
	}

	return next
}

var loginTemplate = template.Must(template.New("login").Parse(`<!DOCTYPE html>
<html lang="en" class="h-100">

<head>
	<meta charset="utf-8">
	<meta name="viewport" content="width=device-width,initial-scale=1.0">
	<meta name="robots" content="noindex, nofollow, noarchive">
	<link rel="icon" href="{{ .Webroot }}favicon.svg">
	<title>Sign in - Mailpit</title>
	<link rel="stylesheet" href="{{ .Webroot }}dist/app.css?{{ .Version }}">
</head>

<body class="h-100">
	<main class="d-flex h-100 align-items-center justify-content-center p-3">
		<form method="post" action="{{ .Webroot }}login" class="card shadow-sm w-100" style="max-width: 22rem">
			<div class="card-body p-4">
				<h1 class="h4 text-center mb-4">
					<img src="{{ .Webroot }}favicon.svg" alt="" width="32" height="32" class="me-2">Mailpit
				</h1>
				{{ if .Label }}<p class="text-center text-muted">{{ .Label }}</p>{{ end }}
				{{ if .Error }}<div class="alert alert-danger small" role="alert">{{ .Error }}</div>{{ end }}
				<input type="hidden" name="next" value="{{ .Next }}">
				<div class="mb-3">
					<label for="username" class="form-label">Username</label>
					<input type="text" id="username" name="username" class="form-control" value="{{ .Username }}"
						autocomplete="username" autocapitalize="none" spellcheck="false" required {{ if not .Username }}autofocus{{ end }}>
				</div>
				<div class="mb-4">
					<label for="password" class="form-label">Password</label>
					<input type="password" id="password" name="password" class="form-control"
						autocomplete="current-password" required {{ if .Username }}autofocus{{ end }}>
				</div>
				<button type="submit" class="btn btn-primary w-100">Sign in</button>
			</div>
		</form>
	</main>
</body>

</html>`))

type loginData struct {
	Webroot  string
	Version  string
	Label    string
	Next     string
	Username string
	Error    string
}

func renderLogin(w http.ResponseWriter, status int, data loginData) {
	data.Webroot = config.Webroot
	data.Version = config.Version
	data.Label = config.Label

	buf := new(bytes.Buffer)
	if err := loginTemplate.Execute(buf, data); err != nil {
		logger.Log().Errorf("[accounts] %s", err.Error())
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	// With "no-referrer" browsers send "Origin: null" when submitting a form, which looks cross-origin.
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

func loginPage(w http.ResponseWriter, r *http.Request) {
	next := safeNext(r.URL.Query().Get("next"))

	if _, ok := requestIdentity(r); ok {
		http.Redirect(w, r, next, http.StatusSeeOther)
		return
	}

	renderLogin(w, http.StatusOK, loginData{Next: next})
}

func loginSubmit(w http.ResponseWriter, r *http.Request) {
	if crossOrigin.Check(r) != nil {
		http.Error(w, "Blocked: cross-origin sign-in", http.StatusForbidden)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxLoginBody)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}

	username := r.PostForm.Get("username")
	data := loginData{Next: safeNext(r.PostForm.Get("next")), Username: username}

	address, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		address = r.RemoteAddr
	}

	attempt, ok := accounts.Logins.Start(username, config.LDAPDomain, address)
	if !ok {
		logger.Log().Warnf("[accounts] too many failed sign-ins, refusing %q from %s", username, address)
		data.Error = "Too many failed attempts, please try again later"
		renderLogin(w, http.StatusTooManyRequests, data)
		return
	}

	identity, err := accounts.Directory.Authenticate(username, r.PostForm.Get("password"))
	switch {
	case errors.Is(err, accounts.ErrInvalidCredentials):
		logger.Log().Warnf("[accounts] failed sign-in for %q from %s", username, address)
		data.Error = "Invalid username or password"
		renderLogin(w, http.StatusUnauthorized, data)
		return
	case errors.Is(err, accounts.ErrNotAuthorized):
		// the password was right, so this does not count towards locking the account
		attempt.Succeeded()
		logger.Log().Warnf("[accounts] %q from %s is not in a group with access", username, address)
		data.Error = "Your account does not have access to Mailpit"
		renderLogin(w, http.StatusForbidden, data)
		return
	case err != nil:
		attempt.Cancel()
		logger.Log().Errorf("[accounts] %s", err.Error())
		data.Error = "Sign-in is currently unavailable, please try again later"
		renderLogin(w, http.StatusServiceUnavailable, data)
		return
	}

	attempt.Succeeded()

	if old, err := r.Cookie(sessionCookie); err == nil {
		accounts.Sessions.Delete(old.Value)
	}

	setSessionCookie(w, r, accounts.Sessions.Create(identity), int(accounts.Sessions.Lifetime().Seconds()))
	logger.Log().Infof("[accounts] %q signed in from %s (%s)", identity.Username, address, identity.Role)

	http.Redirect(w, r, data.Next, http.StatusSeeOther)
}

func logout(w http.ResponseWriter, r *http.Request) {
	if crossOrigin.Check(r) != nil {
		http.Error(w, "Blocked: cross-origin sign-out", http.StatusForbidden)
		return
	}

	if cookie, err := r.Cookie(sessionCookie); err == nil {
		accounts.Sessions.Delete(cookie.Value)
	}

	setSessionCookie(w, r, "", -1)
	http.Redirect(w, r, config.Webroot+"login", http.StatusSeeOther)
}

func setSessionCookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	// X-Forwarded-Proto is set by a proxy which terminates TLS, believing it only makes the cookie stricter
	secure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    value,
		Path:     config.Webroot,
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
}
