package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/axllent/mailpit/config"
	"github.com/axllent/mailpit/internal/accounts"
	"github.com/axllent/mailpit/internal/storage"
	"github.com/axllent/mailpit/server/apiv1"
	"github.com/axllent/mailpit/server/websockets"
	"github.com/gorilla/websocket"
)

// The hub is set once, before any test, as background tasks of other tests read it.
func init() {
	websockets.MessageHub = websockets.NewHub()
	websockets.SetCheckOriginFunc(corsOriginAccessControl)
	go websockets.MessageHub.Run()
}

// fakeDirectory has the users "admin" and "reader" (password "secret"), "outsider" who is in no group, and
// "broken" for whom the directory cannot be reached.
type fakeDirectory struct{}

func (fakeDirectory) Authenticate(username, password string) (accounts.Identity, error) {
	if username == "broken" {
		return accounts.Identity{}, accounts.ErrUnavailable
	}

	if password != "secret" {
		return accounts.Identity{}, accounts.ErrInvalidCredentials
	}

	switch username {
	case "admin":
		return accounts.Identity{Username: "admin", DisplayName: "Ada Admin", Role: accounts.RoleAdmin}, nil
	case "reader":
		return accounts.Identity{Username: "reader", Role: accounts.RoleReadOnly}, nil
	}

	return accounts.Identity{}, accounts.ErrNotAuthorized
}

// accountsServer starts a server with accounts enabled.
func accountsServer(t *testing.T) *httptest.Server {
	t.Helper()
	setup()
	accounts.Enable(fakeDirectory{}, time.Hour)

	ts := httptest.NewServer(apiRoutesWithUI())

	t.Cleanup(func() {
		ts.Close()
		accounts.Disable()
		storage.Close()
	})

	return ts
}

// apiRoutesWithUI is the API routes and those of the web UI which these tests use.
func apiRoutesWithUI() *http.ServeMux {
	r := apiRoutes()
	registerAccountRoutes(r)
	r.Handle("GET "+config.Webroot+"dist/", publicRoute(embedController))
	r.HandleFunc("GET "+config.Webroot+"view/", middleWareFunc(viewHandler))
	r.HandleFunc("GET "+config.Webroot+"{$}", middleWareFunc(index))

	return r
}

// browser returns a client which keeps cookies and does not follow redirects.
func browser(t *testing.T) *http.Client {
	t.Helper()

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}

	return &http.Client{
		Jar:           jar,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func request(t *testing.T, c *http.Client, method, target, body string, headers ...string) (*http.Response, string) {
	t.Helper()

	req, err := http.NewRequest(method, target, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}

	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}

	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()

	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}

	return res, string(b)
}

func login(t *testing.T, ts *httptest.Server, c *http.Client, username, password string) (*http.Response, string) {
	t.Helper()
	form := url.Values{"username": {username}, "password": {password}}

	return request(t, c, http.MethodPost, ts.URL+"/login", form.Encode(), "Content-Type", "application/x-www-form-urlencoded")
}

func signedIn(t *testing.T, ts *httptest.Server, username string) *http.Client {
	t.Helper()
	c := browser(t)

	if res, _ := login(t, ts, c, username, "secret"); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("sign in as %s: status %d", username, res.StatusCode)
	}

	return c
}

func createToken(t *testing.T, ts *httptest.Server, c *http.Client, role string) apiv1.CreatedAPIToken {
	t.Helper()

	res, body := request(t, c, http.MethodPost, ts.URL+"/api/v1/tokens",
		`{"Name":"test `+role+`","Role":"`+role+`","ExpiresInDays":1}`, "Content-Type", "application/json")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("create token: status %d: %s", res.StatusCode, body)
	}

	var token apiv1.CreatedAPIToken
	if err := json.Unmarshal([]byte(body), &token); err != nil {
		t.Fatal(err)
	}

	return token
}

func expectStatus(t *testing.T, what string, res *http.Response, want int) {
	t.Helper()

	if res.StatusCode != want {
		t.Errorf("%s: status %d, want %d", what, res.StatusCode, want)
	}
}

func TestAccountsRequireSignIn(t *testing.T) {
	ts := accountsServer(t)
	c := browser(t)

	for _, path := range []string{
		"/api/v1/messages", "/api/v1/info", "/api/v1/webui", "/api/v1/tokens", "/api/v1/openapi.json",
		"/api/licenses", "/view/latest.html", "/view/latest.txt", "/api/events", "/",
		"/dist/%2e%2e/api/v1/openapi.json",
	} {
		res, _ := request(t, c, http.MethodGet, ts.URL+path, "")
		expectStatus(t, path, res, http.StatusUnauthorized)

		if got := res.Header.Get("WWW-Authenticate"); strings.HasPrefix(got, "Basic") {
			t.Errorf("%s: asks for basic authentication", path)
		}
	}

	res, _ := request(t, c, http.MethodDelete, ts.URL+"/api/v1/messages", "")
	expectStatus(t, "delete", res, http.StatusUnauthorized)
	res, _ = request(t, c, http.MethodPost, ts.URL+"/api/v1/send", "{}")
	expectStatus(t, "send", res, http.StatusUnauthorized)

	// basic authentication is not a way in, even with a correct password
	res, _ = request(t, c, http.MethodGet, ts.URL+"/api/v1/messages", "", "Authorization", "Basic YWRtaW46c2VjcmV0")
	expectStatus(t, "basic", res, http.StatusUnauthorized)

	// a browser opening a page is sent to sign in
	res, _ = request(t, c, http.MethodGet, ts.URL+"/view/abc?x=1", "", "Accept", "text/html,*/*")
	expectStatus(t, "page", res, http.StatusSeeOther)
	if got, want := res.Header.Get("Location"), "/login?next="+url.QueryEscape("/view/abc?x=1"); got != want {
		t.Errorf("redirected to %q, want %q", got, want)
	}

	// also behind a proxy which adds its own authorization
	res, _ = request(t, c, http.MethodGet, ts.URL+"/", "", "Accept", "text/html", "Authorization", "Basic eDp5")
	expectStatus(t, "page behind proxy", res, http.StatusSeeOther)

	res, body := request(t, c, http.MethodGet, ts.URL+"/login", "")
	expectStatus(t, "login page", res, http.StatusOK)
	if !strings.Contains(body, `name="password"`) {
		t.Error("the login page has no password field")
	}
}

func TestAccountsSignIn(t *testing.T) {
	ts := accountsServer(t)

	for _, tc := range []struct {
		username, password string
		status             int
	}{
		{"admin", "wrong", http.StatusUnauthorized},
		{"outsider", "secret", http.StatusForbidden},
		{"broken", "secret", http.StatusServiceUnavailable},
	} {
		c := browser(t)
		res, _ := login(t, ts, c, tc.username, tc.password)
		expectStatus(t, tc.username, res, tc.status)

		if len(res.Cookies()) != 0 {
			t.Errorf("%s: was given a cookie", tc.username)
		}
	}

	c := browser(t)
	res, _ := login(t, ts, c, "admin", "secret")
	expectStatus(t, "sign in", res, http.StatusSeeOther)

	cookies := res.Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteLaxMode || cookies[0].Path != "/" {
		t.Fatalf("unexpected session cookie: %v", cookies)
	}

	res, body := request(t, c, http.MethodGet, ts.URL+"/api/v1/webui", "")
	expectStatus(t, "webui", res, http.StatusOK)

	var ui apiv1.WebUIConfiguration
	if err := json.Unmarshal([]byte(body), &ui); err != nil {
		t.Fatal(err)
	}

	if want := (apiv1.WebUIAccount{Enabled: true, Username: "admin", DisplayName: "Ada Admin", Role: "admin"}); ui.Account != want {
		t.Errorf("account %+v, want %+v", ui.Account, want)
	}

	res, _ = request(t, c, http.MethodPost, ts.URL+"/logout", "")
	expectStatus(t, "sign out", res, http.StatusSeeOther)

	// the session is gone from the server, not only from the browser
	res, _ = request(t, &http.Client{}, http.MethodGet, ts.URL+"/api/v1/messages", "", "Cookie", sessionCookie+"="+cookies[0].Value)
	expectStatus(t, "old cookie", res, http.StatusUnauthorized)
}

func TestAccountsLockout(t *testing.T) {
	ts := accountsServer(t)
	c := browser(t)

	for range 5 {
		res, _ := login(t, ts, c, "admin", "wrong")
		expectStatus(t, "wrong password", res, http.StatusUnauthorized)
	}

	// refused without asking the directory, even with the right password
	res, _ := login(t, ts, c, "ADMIN", "secret")
	expectStatus(t, "after failures", res, http.StatusTooManyRequests)
}

func TestAccountsRoles(t *testing.T) {
	ts := accountsServer(t)
	reader, admin := signedIn(t, ts, "reader"), signedIn(t, ts, "admin")

	res, _ := request(t, reader, http.MethodGet, ts.URL+"/api/v1/messages", "")
	expectStatus(t, "reader list", res, http.StatusOK)

	for _, r := range []struct{ method, path string }{
		{http.MethodDelete, "/api/v1/messages"},
		{http.MethodPut, "/api/v1/messages"},
		{http.MethodDelete, "/api/v1/search?query=x"},
		{http.MethodPut, "/api/v1/tags"},
		{http.MethodPut, "/api/v1/tags/x"},
		{http.MethodDelete, "/api/v1/tags/x"},
		{http.MethodPut, "/api/v1/chaos"},
		{http.MethodPost, "/api/v1/send"},
		{http.MethodPost, "/api/v1/message/x/release"},
		{http.MethodPost, "/api/v1/tokens"},
		{http.MethodDelete, "/api/v1/tokens/x"},
	} {
		res, _ := request(t, reader, r.method, ts.URL+r.path, "{}", "Content-Type", "application/json")
		expectStatus(t, "reader "+r.method+" "+r.path, res, http.StatusForbidden)
	}

	// listing tokens is a GET, which is not enough
	res, _ = request(t, reader, http.MethodGet, ts.URL+"/api/v1/tokens", "")
	expectStatus(t, "reader tokens", res, http.StatusForbidden)

	res, _ = request(t, admin, http.MethodDelete, ts.URL+"/api/v1/messages", "")
	expectStatus(t, "admin delete", res, http.StatusOK)
}

func TestAccountsCrossOrigin(t *testing.T) {
	ts := accountsServer(t)
	admin := signedIn(t, ts, "admin")

	// another application on the same host (so same "site", which gets the cookie)
	for _, headers := range [][]string{
		{"Sec-Fetch-Site", "same-site"},
		{"Origin", "http://127.0.0.1:1"},
	} {
		res, _ := request(t, admin, http.MethodDelete, ts.URL+"/api/v1/messages", "", headers...)
		expectStatus(t, headers[0], res, http.StatusForbidden)
	}

	res, _ := request(t, browser(t), http.MethodPost, ts.URL+"/login", "username=admin&password=secret",
		"Content-Type", "application/x-www-form-urlencoded", "Sec-Fetch-Site", "cross-site")
	expectStatus(t, "cross-site sign in", res, http.StatusForbidden)

	res, _ = request(t, admin, http.MethodPost, ts.URL+"/logout", "", "Sec-Fetch-Site", "cross-site")
	expectStatus(t, "cross-site sign out", res, http.StatusForbidden)

	// a token request must be JSON, which a form cannot send
	res, _ = request(t, admin, http.MethodPost, ts.URL+"/api/v1/tokens", `{"Name":"x","Role":"admin"}`, "Content-Type", "text/plain")
	expectStatus(t, "text/plain token", res, http.StatusUnsupportedMediaType)
}

func TestAccountsTokens(t *testing.T) {
	ts := accountsServer(t)
	admin := signedIn(t, ts, "admin")
	plain := &http.Client{}

	read := createToken(t, ts, admin, "readonly")
	full := createToken(t, ts, admin, "admin")

	if !strings.HasPrefix(read.Token, accounts.TokenPrefix) || read.Details.CreatedBy != "admin" || read.Details.Expires == nil {
		t.Errorf("unexpected token: %+v", read)
	}

	res, body := request(t, admin, http.MethodGet, ts.URL+"/api/v1/tokens", "")
	expectStatus(t, "list", res, http.StatusOK)
	if strings.Contains(body, read.Token) || strings.Contains(body, full.Token) {
		t.Error("the list of tokens contains a token")
	}

	bearer := func(token string) []string { return []string{"Authorization", "Bearer " + token} }

	res, _ = request(t, plain, http.MethodGet, ts.URL+"/api/v1/messages", "", bearer(read.Token)...)
	expectStatus(t, "read token get", res, http.StatusOK)
	res, _ = request(t, plain, http.MethodDelete, ts.URL+"/api/v1/messages", "", bearer(read.Token)...)
	expectStatus(t, "read token delete", res, http.StatusForbidden)
	res, _ = request(t, plain, http.MethodDelete, ts.URL+"/api/v1/messages", "", bearer(full.Token)...)
	expectStatus(t, "admin token delete", res, http.StatusOK)

	// the send API accepts an admin token, and records its name
	send := `{"From":{"Email":"a@example.com"},"To":[{"Email":"b@example.com"}],"Subject":"s","Text":"t"}`
	res, body = request(t, plain, http.MethodPost, ts.URL+"/api/v1/send", send, bearer(full.Token)...)
	expectStatus(t, "send", res, http.StatusOK)

	var sent struct{ ID string }
	if err := json.Unmarshal([]byte(body), &sent); err != nil {
		t.Fatal(err)
	}
	message, err := storage.GetMessage(sent.ID)
	if err != nil {
		t.Fatal(err)
	}
	if message.Username != "test admin" {
		t.Errorf("message username %q, want the token name", message.Username)
	}

	// a token cannot manage tokens, whatever its role
	res, _ = request(t, plain, http.MethodGet, ts.URL+"/api/v1/tokens", "", bearer(full.Token)...)
	expectStatus(t, "token lists tokens", res, http.StatusForbidden)
	res, _ = request(t, plain, http.MethodPost, ts.URL+"/api/v1/tokens", `{"Name":"x","Role":"admin"}`,
		"Authorization", "Bearer "+full.Token, "Content-Type", "application/json")
	expectStatus(t, "token creates token", res, http.StatusForbidden)

	// a wrong token is refused, even if a good session comes with it
	res, _ = request(t, admin, http.MethodGet, ts.URL+"/api/v1/messages", "", bearer(read.Token+"x")...)
	expectStatus(t, "wrong token", res, http.StatusUnauthorized)

	res, _ = request(t, admin, http.MethodDelete, ts.URL+"/api/v1/tokens/"+read.Details.ID, "")
	expectStatus(t, "revoke", res, http.StatusOK)
	res, _ = request(t, plain, http.MethodGet, ts.URL+"/api/v1/messages", "", bearer(read.Token)...)
	expectStatus(t, "revoked token", res, http.StatusUnauthorized)
	res, _ = request(t, admin, http.MethodDelete, ts.URL+"/api/v1/tokens/"+read.Details.ID, "")
	expectStatus(t, "revoke again", res, http.StatusNotFound)

	// an expired token is refused
	token, hash := accounts.NewToken()
	if _, err := storage.CreateAPIToken("old", hash, "admin", "admin", time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	res, _ = request(t, plain, http.MethodGet, ts.URL+"/api/v1/messages", "", bearer(token)...)
	expectStatus(t, "expired token", res, http.StatusUnauthorized)

	for _, invalid := range []string{
		`{"Name":"","Role":"admin"}`,
		`{"Name":"x","Role":"root"}`,
		`{"Name":"x","Role":"admin","ExpiresInDays":-1}`,
	} {
		res, _ = request(t, admin, http.MethodPost, ts.URL+"/api/v1/tokens", invalid, "Content-Type", "application/json")
		expectStatus(t, invalid, res, http.StatusBadRequest)
	}
}

func TestAccountsWebsocket(t *testing.T) {
	ts := accountsServer(t)
	admin := signedIn(t, ts, "admin")
	u, _ := url.Parse(ts.URL)
	cookie := admin.Jar.Cookies(u)[0]
	socketURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/events"
	header := http.Header{"Cookie": {cookie.String()}, "Origin": {ts.URL}}

	// not from a page of another origin, even one which CORS allows for the API
	corsAllowOrigins = map[string]bool{"*": true}
	defer func() { corsAllowOrigins = map[string]bool{} }()
	_, res, err := websocket.DefaultDialer.Dial(socketURL, http.Header{"Cookie": header["Cookie"], "Origin": {"http://127.0.0.1:1"}})
	if err == nil || res.StatusCode != http.StatusForbidden {
		t.Fatal("cross-origin websocket was not refused")
	}

	conn, _, err := websocket.DefaultDialer.Dial(socketURL, header)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()

	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, _, err := conn.ReadMessage(); err != nil {
		t.Fatalf("no message while signed in: %v", err)
	}

	// once signed out nothing more is sent, and the connection is closed
	accounts.Sessions.Delete(cookie.Value)
	websockets.Broadcast("test", "secret")

	for {
		_, message, err := conn.ReadMessage()
		if err != nil {
			if strings.Contains(err.Error(), "timeout") {
				t.Fatal("the connection was not closed")
			}
			break
		}

		if strings.Contains(string(message), "secret") {
			t.Fatal("received a message after signing out")
		}
	}
}

func TestSafeNext(t *testing.T) {
	original := config.Webroot
	defer func() { config.Webroot = original }()

	config.Webroot = "/"
	for next, want := range map[string]string{
		"":                     "/",
		"/view/abc?x=1":        "/view/abc?x=1",
		"/search?q=tag%3Aa":    "/search?q=tag%3Aa",
		"//evil.example.com":   "/",
		"/\\evil.example.com":  "/",
		"/\t/evil.example.com": "/",
		"https://evil.example": "/",
		"javascript:alert(1)":  "/",
		"/login?next=/":        "/",
		"/logout":              "/",
		"evil.example.com/":    "/",
	} {
		if got := safeNext(next); got != want {
			t.Errorf("safeNext(%q) = %q, want %q", next, got, want)
		}
	}

	config.Webroot = "/mail/"
	for next, want := range map[string]string{"/mail/view/abc": "/mail/view/abc", "/other/": "/mail/"} {
		if got := safeNext(next); got != want {
			t.Errorf("safeNext(%q) = %q, want %q", next, got, want)
		}
	}
}
