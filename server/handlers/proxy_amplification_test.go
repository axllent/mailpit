package handlers

import (
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"

	"github.com/axllent/mailpit/config"
)

// mustRewriteCSS rewrites css and fails the test if it was refused.
func mustRewriteCSS(t *testing.T, id, uri, css string) string {
	t.Helper()

	out, err := rewriteCSS(id, uri, []byte(css))
	if err != nil {
		t.Fatalf("rewriteCSS: %s", err)
	}

	return string(out)
}

// The same short url() repeated is not counted against maxCSSAssets, and each is replaced by an address holding the
// whole address of the stylesheet, so a small stylesheet from a long address grew to gigabytes. Both are the same
// stylesheet served from a long address (the exploit) and a normal one (the control).
func TestProxyRefusesAmplifiedCSS(t *testing.T) {
	css := []byte(strings.Repeat("url(x)", 20000)) // 120 KB

	for _, tc := range []struct {
		name     string
		pathLen  int
		wantCode int
	}{
		{"control: normal address is rewritten", 20, http.StatusOK},
		{"exploit: long address is refused", 4000, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config.AllowInternalHTTPRequests = true
			t.Cleanup(func() { config.AllowInternalHTTPRequests = false })

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/css")
				_, _ = w.Write(css)
			}))
			t.Cleanup(srv.Close)

			uri := srv.URL + "/" + strings.Repeat("a", tc.pathLen) + "/s.css"
			const id = "amplify"
			seedAssets(id)
			recordAsset(id, uri)

			var before, after runtime.MemStats
			runtime.GC()
			runtime.ReadMemStats(&before)
			w := proxyRequest(id, uri)
			runtime.ReadMemStats(&after)

			if w.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d", w.Code, tc.wantCode)
			}
			if got := proxied(w.Body.String()); tc.wantCode == http.StatusOK && got != 20000 {
				t.Fatalf("%d urls were proxied, want 20000", got)
			}
			if w.Body.Len() > maxProxyCSSOutputSize {
				t.Fatalf("response is %d bytes, over %d", w.Body.Len(), maxProxyCSSOutputSize)
			}
			if tc.wantCode == http.StatusBadRequest {
				if mib := (after.TotalAlloc - before.TotalAlloc) >> 20; mib > 64 {
					t.Fatalf("refusing the stylesheet allocated %d MiB, want 64 or less", mib)
				}
			}
		})
	}
}

// A stylesheet repeating a url() is rewritten the same each time, so caching the replacement changes nothing.
func TestRewriteCSSRepeatedURLsAreIdentical(t *testing.T) {
	const id = "repeat"
	seedAssets(id)

	const base = "https://example.test/a/s.css"
	single := mustRewriteCSS(t, id, base, "url(x)")
	got := mustRewriteCSS(t, id, base, "url(x)url(x)")
	if got != single+single || proxied(single) != 1 {
		t.Fatalf("repeated url() was not rewritten the same: %q", got)
	}
	mustRewriteCSS(t, id, base, "url('y.png')")
	if n := len(snapshotAssets(id)); n != 2 {
		t.Fatalf("%d assets were recorded, want 2 (x and y.png)", n)
	}
}

// A redirect to an address which is too long is refused, where a normal one (the control) is followed.
func TestProxyRefusesOversizedRedirect(t *testing.T) {
	config.AllowInternalHTTPRequests = true
	t.Cleanup(func() { config.AllowInternalHTTPRequests = false })

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/redirect-long"):
			http.Redirect(w, r, srv.URL+"/"+strings.Repeat("a", maxProxyURLLength)+"/s.css", http.StatusFound)
		case strings.HasPrefix(r.URL.Path, "/redirect-short"):
			http.Redirect(w, r, srv.URL+"/s.css", http.StatusFound)
		default:
			w.Header().Set("Content-Type", "text/css")
			_, _ = w.Write([]byte("a{b:url(x)}"))
		}
	}))
	t.Cleanup(srv.Close)

	for _, tc := range []struct {
		path     string
		wantCode int
	}{
		{"/redirect-short", http.StatusOK},
		{"/redirect-long", http.StatusBadRequest},
	} {
		const id = "redirect"
		seedAssets(id)
		uri := srv.URL + tc.path
		recordAsset(id, uri)

		if w := proxyRequest(id, uri); w.Code != tc.wantCode {
			t.Fatalf("%s: status = %d, want %d", tc.path, w.Code, tc.wantCode)
		}
	}
}

// An address which is too long is not an asset of a message, and a stylesheet url() resolving to one is not proxied.
func TestProxyRefusesOversizedURLs(t *testing.T) {
	const id = "long"
	seedAssets(id)

	long := "https://example.test/" + strings.Repeat("a", maxProxyURLLength)

	got := mustRewriteCSS(t, id, "https://example.test/s.css", "a{b:url("+long+")}c{d:url(/ok.png)}")
	if proxied(got) != 1 || !strings.Contains(got, "a{b:"+long+"}") {
		t.Fatalf("want only the short url() proxied and the long one left bare, got %q", got[:200])
	}

	if _, err := rewriteCSS(id, long, []byte("a{b:url(x)}")); err == nil {
		t.Fatal("a stylesheet from an oversized address was rewritten")
	}
}
