// Package server is the HTTP daemon
package server

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"text/template"
	"time"

	"github.com/axllent/mailpit/config"
	"github.com/axllent/mailpit/internal/accounts"
	"github.com/axllent/mailpit/internal/auth"
	"github.com/axllent/mailpit/internal/connlimit"
	"github.com/axllent/mailpit/internal/licenses"
	"github.com/axllent/mailpit/internal/logger"
	"github.com/axllent/mailpit/internal/pop3"
	"github.com/axllent/mailpit/internal/prometheus"
	"github.com/axllent/mailpit/internal/shortuuid"
	"github.com/axllent/mailpit/internal/snakeoil"
	"github.com/axllent/mailpit/internal/storage"
	"github.com/axllent/mailpit/internal/tools"
	"github.com/axllent/mailpit/server/apiv1"
	"github.com/axllent/mailpit/server/handlers"
	"github.com/axllent/mailpit/server/websockets"
)

// skipUIAuthKey is a private context key used to signal that UI basic-auth
// should be bypassed for a specific request. This avoids mutating the global
// auth.UICredentials pointer (which is a data race under concurrent load).
type contextKey int

const (
	skipUIAuthKey contextKey = iota
	// bodyLimitKey carries an optional request body size cap (in bytes) through the
	// context. middleWareFunc reads it and applies it instead of the default 5 MB cap.
	// A value of 0 means unlimited. Used by sendAPIAuthMiddleware to honour
	// config.MaxMessageSize for the send endpoint.
	bodyLimitKey
	// publicRouteKey is set by publicRoute for what can be used without signing in to an account.
	publicRouteKey
)

// Listen will start the httpd
func Listen() {
	setCORSOrigins()
	setAllowedHosts()
	warnIfExposedWithoutHostProtection()

	isReady := &atomic.Value{}
	isReady.Store(false)

	websockets.MessageHub = websockets.NewHub()
	websockets.SetCheckOriginFunc(corsOriginAccessControl)

	go websockets.MessageHub.Run()

	go pop3.Run()

	r := apiRoutes()

	// kubernetes probes
	r.HandleFunc("GET "+config.Webroot+"livez", handlers.HealthzHandler)
	r.HandleFunc("GET "+config.Webroot+"readyz", handlers.ReadyzHandler(isReady))

	// proxy handler for screenshots
	r.HandleFunc("GET "+config.Webroot+"proxy", middleWareFunc(handlers.ProxyHandler))

	// virtual filesystem for /dist/ & some individual files
	r.Handle("GET "+config.Webroot+"dist/", publicRoute(embedController))
	r.Handle("GET "+config.Webroot+"api/", middleWareFunc(embedController))
	r.Handle("GET "+config.Webroot+"favicon.ico", publicRoute(embedController))
	r.Handle("GET "+config.Webroot+"favicon.svg", publicRoute(embedController))
	r.Handle("GET "+config.Webroot+"mailpit.svg", publicRoute(embedController))
	r.Handle("GET "+config.Webroot+"notification.png", publicRoute(embedController))

	// account sign-in & sign-out
	registerAccountRoutes(r)

	// redirect to webroot if no trailing slash
	if config.Webroot != "/" {
		redirect := strings.TrimRight(config.Webroot, "/")
		r.HandleFunc("GET "+redirect, middleWareFunc(addSlashToWebroot))
	}

	// UI shortcut
	r.HandleFunc("GET "+config.Webroot+"view/latest", middleWareFunc(handlers.RedirectToLatestMessage))

	// frontend testing + web UI via virtual index.html
	// Go's ServeMux wildcards must span a full path segment so {id}.html is invalid;
	// viewHandler dispatches on the path suffix instead.
	r.HandleFunc("GET "+config.Webroot+"view/", middleWareFunc(viewHandler))

	r.Handle("GET "+config.Webroot+"search", middleWareFunc(index))
	// Exact-match the webroot; stdlib "/" is always a subtree so we guard inside.
	r.HandleFunc("GET "+config.Webroot, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != config.Webroot {
			http.NotFound(w, r)
			return
		}
		middleWareFunc(index)(w, r)
	})

	if auth.UICredentials != nil {
		logger.Log().Info("[http] enabling basic authentication")
	}

	// Mark the application here as ready
	isReady.Store(true)

	server := &http.Server{
		Addr:              config.HTTPListen,
		ReadTimeout:       30 * time.Second,
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      30 * time.Second,
		Handler:           r,
	}

	// add temporary self-signed certificates to get deleted afterwards
	for _, keyPair := range snakeoil.Certificates() {
		storage.AddTempFile(keyPair.Public)
		storage.AddTempFile(keyPair.Private)
	}

	if config.UITLSCert != "" && config.UITLSKey != "" {
		logger.Log().Infof("[http] starting on %s (TLS)", config.HTTPListen)
		logger.Log().Infof("[http] accessible via https://%s%s", logger.CleanHTTPIP(config.HTTPListen), config.Webroot)
		ln, err := listenLimited("tcp", config.HTTPListen)
		if err != nil {
			storage.Close()
			logger.Log().Fatal(err)
		}

		if err := server.ServeTLS(ln, config.UITLSCert, config.UITLSKey); err != nil {
			storage.Close()
			logger.Log().Fatal(err)
		}

	} else {
		socketAddr, perm, isSocket := tools.UnixSocket(config.HTTPListen)

		if isSocket {
			if err := tools.PrepareSocket(socketAddr); err != nil {
				storage.Close()
				logger.Log().Fatal(err)
			}

			// delete the Unix socket file on exit
			storage.AddTempFile(socketAddr)

			ln, err := listenLimited("unix", socketAddr)
			if err != nil {
				storage.Close()
				logger.Log().Fatal(err)
			}

			if err := os.Chmod(socketAddr, perm); err != nil {
				storage.Close()
				logger.Log().Fatal(err)
			}

			logger.Log().Infof("[http] starting on %s", config.HTTPListen)

			if err := server.Serve(ln); err != nil {
				storage.Close()
				logger.Log().Fatal(err)
			}

		} else {
			logger.Log().Infof("[http] starting on %s", config.HTTPListen)
			logger.Log().Infof("[http] accessible via http://%s%s", logger.CleanHTTPIP(config.HTTPListen), config.Webroot)

			ln, err := listenLimited("tcp", config.HTTPListen)
			if err != nil {
				storage.Close()
				logger.Log().Fatal(err)
			}

			if err := server.Serve(ln); err != nil {
				storage.Close()
				logger.Log().Fatal(err)
			}
		}
	}
}

// listenLimited listens on the address, limiting the number of concurrent connections.
func listenLimited(network, address string) (net.Listener, error) {
	ln, err := net.Listen(network, address)
	if err != nil {
		return nil, err
	}

	return connlimit.Listener("http", ln, connlimit.Max), nil
}

// warnIfExposedWithoutHostProtection logs a warning at startup when Mailpit
// is listening on a non-loopback interface without any of the mitigations
// against DNS-rebinding attacks in place (Host allowlist or UI auth). The
// same class of attack technically applies to loopback listens too (the
// browser can be tricked into resolving an attacker-controlled name to
// 127.0.0.1 and issuing the request from that context), but browser-side
// protections such as Chrome's Local Network Access materially reduce that
// case, whereas a LAN-reachable listener is the shape most likely to be hit
// in practice and is worth flagging explicitly.
func warnIfExposedWithoutHostProtection() {
	if AllowedHosts != "" || auth.UICredentials != nil || accounts.Enabled() {
		return
	}
	if _, _, isSocket := tools.UnixSocket(config.HTTPListen); isSocket {
		return
	}
	host, _, err := net.SplitHostPort(config.HTTPListen)
	if err != nil {
		return
	}
	host = strings.Trim(host, "[]")
	if host == "" || host == "localhost" || host == "::1" {
		return
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return
	}
	logger.Log().Warnf(
		"[http] listening on %s without --ui-auth-file or --allowed-hosts; "+
			"the API is reachable from any host that can route to this interface",
		config.HTTPListen,
	)
}

func apiRoutes() *http.ServeMux {
	r := http.NewServeMux()

	// API v1, the routes are defined (and documented) by apiv1.Routes
	registerAPIRoutes(r)

	r.HandleFunc("GET "+config.Webroot+"api/licenses", middleWareFunc(licenseInfo))

	// the OpenAPI specification, swagger.json being the original name of it
	r.HandleFunc("GET "+config.Webroot+"api/v1/openapi.json", middleWareFunc(openAPISpec))
	r.HandleFunc("GET "+config.Webroot+"api/v1/swagger.json", middleWareFunc(openAPISpec))

	// Prometheus metrics (if enabled and using existing server)
	if prometheus.GetMode() == "integrated" {
		r.HandleFunc("GET "+config.Webroot+"metrics", middleWareFunc(func(w http.ResponseWriter, r *http.Request) {
			prometheus.GetHandler().ServeHTTP(w, r)
		}))
	}

	// web UI websocket
	r.HandleFunc("GET "+config.Webroot+"api/events", middleWareFunc(apiWebsocket))

	// return blank 200 response for OPTIONS requests for CORS
	r.Handle("OPTIONS "+config.Webroot+"api/v1/", middleWareFunc(apiv1.GetOptions))

	return r
}

// BasicAuthResponse returns an basic auth response to the browser
func basicAuthResponse(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Basic realm="Login"`)
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = w.Write([]byte("Unauthorized.\n"))
}

// sendAPIAuthMiddleware handles authentication specifically for the send API endpoint.
// It can use dedicated send API authentication or accept any credentials based on configuration.
// It communicates skip-UI-auth intent via request context rather than mutating the global
// auth.UICredentials pointer, which would be a data race under concurrent load.
func sendAPIAuthMiddleware(fn http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Override the default 5 MB body cap with the send-specific limit so that
		// middleWareFunc applies config.MaxMessageSize (0 = unlimited) instead.
		r = r.WithContext(context.WithValue(r.Context(), bodyLimitKey, int64(config.MaxMessageSize)*1024*1024))

		// If send API auth accept any is enabled, bypass all authentication.
		if config.SendAPIAuthAcceptAny {
			ctx := context.WithValue(r.Context(), skipUIAuthKey, true)
			middleWareFunc(fn)(w, r.WithContext(ctx))
			return
		}

		// If Send API credentials are configured, only accept those credentials.
		if auth.SendAPICredentials != nil {
			user, pass, ok := r.BasicAuth()

			if !ok {
				basicAuthResponse(w)
				return
			}

			if !auth.SendAPICredentials.Match(user, pass) {
				basicAuthResponse(w)
				return
			}

			// Valid Send API credentials — bypass UI auth via context flag.
			ctx := context.WithValue(r.Context(), skipUIAuthKey, true)
			middleWareFunc(fn)(w, r.WithContext(ctx))
			return
		}

		// No Send API credentials configured — fall back to UI auth.
		middleWareFunc(fn)(w, r)
	}
}

type gzipResponseWriter struct {
	io.Writer
	http.ResponseWriter
}

func (w gzipResponseWriter) Write(b []byte) (int, error) {
	return w.Writer.Write(b)
}

// MiddleWareFunc http middleware adds optional basic authentication
// and gzip compression.
func middleWareFunc(fn http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Reject requests whose Host header falls outside --allowed-hosts before
		// any other work. This runs ahead of the CORS check because the
		// same-origin branch there compares two client-supplied values and
		// cannot distinguish a DNS-rebound request on its own; anchoring on
		// Host against an operator-declared allowlist is what distinguishes it.
		if !hostAccessControl(r) {
			http.Error(w, "Blocked due to disallowed Host header", http.StatusForbidden)
			return
		}

		// Limit request body size to 5 MB to prevent memory-exhaustion DoS via large
		// JSON bodies. sendAPIAuthMiddleware sets bodyLimitKey in the context to signal
		// that the handler manages its own limit (send.go uses config.MaxMessageSize),
		// so we skip the cap here for that route only.
		if _, ok := r.Context().Value(bodyLimitKey).(int64); !ok {
			r.Body = http.MaxBytesReader(w, r.Body, 5*1024*1024)
		}

		w.Header().Set("Referrer-Policy", "no-referrer")

		// generate a new random nonce on every request
		randomNonce := shortuuid.New()
		// header used to pass nonce through to function
		r.Header.Set("mp-nonce", randomNonce)

		// Prevent JavaScript XSS by adding a nonce for script-src
		cspHeader := strings.Replace(
			config.ContentSecurityPolicy,
			"script-src 'self';",
			fmt.Sprintf("script-src 'nonce-%s';", randomNonce),
			1,
		)

		w.Header().Set("Content-Security-Policy", cspHeader)

		// A browser navigation (a form submitted from a page, which can send a "text/plain" body without CORS) is
		// never how the API is used: the UI uses fetch(), and other clients do not send Sec-Fetch-Mode. The
		// handlers decode their JSON without looking at the Content-Type, so this is what refuses a form.
		if strings.HasPrefix(r.URL.Path, config.Webroot+"api/") && isNavigationWithBody(r) {
			http.Error(w, "Blocked: the API is not available to form submissions", http.StatusForbidden)
			return
		}

		if strings.HasPrefix(r.URL.Path, config.Webroot+"api/") || isHTMLPreviewRoute(r.URL.Path) {
			if allowed := corsOriginAccessControl(r); !allowed {
				http.Error(w, "Blocked due to CORS violation", http.StatusForbidden)
				return
			}
			w.Header().Set("Access-Control-Allow-Origin", r.Header.Get("Origin"))
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, PUT, OPTIONS")
			allowHeaders := "*"
			if accounts.Enabled() {
				// the wildcard does not include Authorization, which access tokens are sent in
				allowHeaders = "Authorization, *"
			}
			w.Header().Set("Access-Control-Allow-Headers", allowHeaders)
		}

		// Check authentication, with accounts if enabled, else basic authentication if configured.
		// OPTIONS requests are skipped if CORS is enabled, since browsers omit credentials for preflight checks.
		// skipUIAuthKey in the request context allows sendAPIAuthMiddleware to bypass UI auth
		// for a specific request without touching the global auth.UICredentials pointer.
		skipUIAuth, _ := r.Context().Value(skipUIAuthKey).(bool)
		isPublic, _ := r.Context().Value(publicRouteKey).(bool)
		isCORSOptionsRequest := AccessControlAllowOrigin != "" && r.Method == http.MethodOptions
		if accounts.Enabled() {
			// the send API has no authentication of its own with accounts, so skipUIAuth does not apply
			if !isPublic && !isCORSOptionsRequest {
				var ok bool
				if r, ok = authorizeAccount(w, r); !ok {
					return
				}
			}
		} else if !skipUIAuth && !isCORSOptionsRequest && auth.UICredentials != nil {
			user, pass, ok := r.BasicAuth()

			if !ok {
				basicAuthResponse(w)
				return
			}

			if !auth.UICredentials.Match(user, pass) {
				basicAuthResponse(w)
				return
			}
		}

		// WebSocket upgrade requests must not be wrapped in a gzip writer:
		// gzipResponseWriter does not implement http.Hijacker, which the
		// WebSocket library requires to take over the raw TCP connection.
		isWebSocketUpgrade := strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
		if isWebSocketUpgrade || config.DisableHTTPCompression || !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			fn(w, r)
			return
		}

		w.Header().Set("Content-Encoding", "gzip")
		gz := gzip.NewWriter(w)
		defer func() { _ = gz.Close() }()
		gzr := gzipResponseWriter{Writer: gz, ResponseWriter: w}
		fn(gzr, r)
	}
}

// isNavigationWithBody returns whether the request changes something and is a browser navigation (such as a
// form submission), as reported by the Sec-Fetch-Mode header which a page can not set or remove.
func isNavigationWithBody(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}

	// "nested-navigate" is how a navigation in an iframe (a form which targets one) is reported by some browsers
	mode := strings.ToLower(r.Header.Get("Sec-Fetch-Mode"))

	return mode == "navigate" || mode == "nested-navigate"
}

// isHTMLPreviewRoute returns whether the path is the HTML preview of a message: the webroot, "view/", an ID of
// letters and numbers and ".html". It has no state, as it is called by every request at once (it used to build a
// regular expression the first time, which two requests could do together).
func isHTMLPreviewRoute(path string) bool {
	rest, ok := strings.CutPrefix(path, config.Webroot+"view/")
	if !ok {
		return false
	}

	id, ok := strings.CutSuffix(rest, ".html")
	if !ok || id == "" {
		return false
	}

	for i := 0; i < len(id); i++ {
		c := id[i]
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') {
			return false
		}
	}

	return true
}

// Redirect to webroot
func addSlashToWebroot(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, config.Webroot, http.StatusFound)
}

// viewHandler routes /view/ requests based on path suffix.
// Go's ServeMux requires wildcards to span a full path segment,
// so patterns like /view/{id}.html are invalid; we dispatch manually here.
func viewHandler(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, config.Webroot+"view/")
	switch {
	case strings.HasSuffix(path, ".html"):
		apiv1.GetMessageHTML(w, r)
	case strings.HasSuffix(path, ".txt"):
		apiv1.GetMessageText(w, r)
	default:
		index(w, r)
	}
}

// Websocket to broadcast changes.
// Authentication and CORS are handled by middleWareFunc before this is reached.
func apiWebsocket(w http.ResponseWriter, r *http.Request) {
	websockets.ServeWs(websockets.MessageHub, w, r)
	storage.BroadcastMailboxStats()
}

// licenseInfo returns structured license information for Mailpit and its third-party dependencies.
func licenseInfo(w http.ResponseWriter, _ *http.Request) {
	w.Header().Add("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(licenses.All()); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
	}
}

// registerAPIRoutes registers the API routes defined by apiv1.Routes.
func registerAPIRoutes(r *http.ServeMux) {
	for _, rt := range apiv1.Routes {
		if rt.Handler == nil || (rt.Enabled != nil && !rt.Enabled()) {
			continue
		}

		handler := middleWareFunc(rt.Handler)
		if rt.SendAPI {
			handler = sendAPIAuthMiddleware(rt.Handler)
		}

		r.HandleFunc(rt.Method+" "+config.Webroot+strings.TrimPrefix(rt.Path, "/"), handler)
	}
}

// openAPISpec serves the OpenAPI specification. If Mailpit is served from a webroot then the
// webroot is added to the specification as its server URL.
func openAPISpec(w http.ResponseWriter, _ *http.Request) {
	f, err := distFS.ReadFile("ui/api/v1/openapi.json")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if config.Webroot != "/" {
		var doc map[string]json.RawMessage
		if err := json.Unmarshal(f, &doc); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		servers, _ := json.Marshal([]map[string]string{{"url": strings.TrimRight(config.Webroot, "/")}})
		doc["servers"] = servers

		if f, err = json.MarshalIndent(doc, "", "  "); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}

	w.Header().Add("Content-Type", "application/json")
	_, _ = w.Write(f)
}

// Just returns the default HTML template
func index(w http.ResponseWriter, r *http.Request) {

	var h = `<!DOCTYPE html>
<html lang="en" class="h-100">

<head>
	<meta charset="utf-8">
	<meta name="viewport" content="width=device-width,initial-scale=1.0">
	<meta name="referrer" content="no-referrer">
	<meta name="robots" content="noindex, nofollow, noarchive">
	<link rel="icon" href="{{ .Webroot }}favicon.svg">
	<title>Mailpit</title>
	<link rel=stylesheet href="{{ .Webroot }}dist/app.css?{{ .Version }}">
</head>

<body class="h-100">
	<div class="container-fluid h-100 d-flex flex-column" id="app" data-webroot="{{ .Webroot }}" data-version="{{ .Version }}">
		<noscript class="alert alert-warning position-absolute top-50 start-50 translate-middle">
			You need a browser with JavaScript enabled to use Mailpit
		</noscript>
	</div>

	<script src="{{ .Webroot }}dist/app.js?{{ .Version }}" nonce="{{ .Nonce }}"></script>
</body>

</html>`

	t, err := template.New("index").Parse(h)
	if err != nil {
		panic(err)
	}

	data := struct {
		Webroot string
		Version string
		Nonce   string
	}{
		Webroot: config.Webroot,
		Version: config.Version,
		Nonce:   r.Header.Get("mp-nonce"),
	}

	buff := new(bytes.Buffer)

	err = t.Execute(buff, data)
	if err != nil {
		panic(err)
	}

	w.Header().Add("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(buff.Bytes())
}
