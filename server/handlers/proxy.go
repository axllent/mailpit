// Package handlers contains a specific handlers
package handlers

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/axllent/mailpit/config"
	"github.com/axllent/mailpit/internal/logger"
	"github.com/axllent/mailpit/internal/storage"
	"github.com/axllent/mailpit/internal/tools"
)

const (
	// maxProxyBodySize is the maximum number of bytes read from a proxied
	// response body (fonts, images), each of which is held in memory while it
	// is sent. Prevents OOM on oversized responses. The fonts and images of
	// an email are far smaller than this.
	maxProxyBodySize = 10 * 1024 * 1024 // 10 MiB

	// maxProxyCSSSize is the maximum number of bytes of a proxied stylesheet, which is also rewritten (each
	// url() is looked at, made absolute, recorded and encoded): a 20 MiB one of many different urls took 5
	// seconds and 1.1 GiB. Real stylesheets are far smaller (a full copy of Bootstrap is 200 KB).
	maxProxyCSSSize = 2 * 1024 * 1024

	// maxProxyCSSOutputSize is the maximum size of a rewritten stylesheet. Every url() is replaced with an address
	// which holds the whole (base64 encoded) address of the asset, so a stylesheet of many short url(x) fetched from a
	// long address grows by a factor of a thousand or more, however small the stylesheet is. Real stylesheets stay
	// far below this.
	maxProxyCSSOutputSize = 8 * 1024 * 1024

	// maxProxyURLLength is the maximum length of an asset address (links, redirects and the addresses a stylesheet
	// resolves to). It bounds the replacement of each url() in a stylesheet.
	maxProxyURLLength = 8192

	// maxConcurrentCSSRewrites is how many stylesheets are rewritten at once, as each needs many times its size
	// in memory.
	maxConcurrentCSSRewrites = 4
)

var (
	// maxCSSAssets is the most urls which the stylesheets proxied for a message may add to its assets. It is a
	// variable for the tests.
	maxCSSAssets = 1000

	// maxAssetScanBytes is how much of the HTML of a message is looked at for the assets which may be proxied (as
	// much as the link check looks at). Parsing it takes about 30 times its size in memory: 40 MiB took 4.9 seconds
	// and 1.2 GiB. An asset after it is not proxied. It is a variable for the tests.
	maxAssetScanBytes = 5 << 20

	// cssSlots limits the stylesheets which are rewritten at once. It is a variable for the tests.
	cssSlots = make(chan struct{}, maxConcurrentCSSRewrites)

	// errCSSTooLarge is returned when a rewritten stylesheet would be larger than maxProxyCSSOutputSize
	errCSSTooLarge = errors.New("rewritten stylesheet is too large")

	// cssURLRe matches a url() of a stylesheet
	cssURLRe = regexp.MustCompile(`(?mi)(url\((\'|\")?([^\)\'\"]+)(\'|\")?\))`)

	// srcsetRe matches each address of a srcset attribute, and its optional size. An address may contain commas, but
	// does not start or end with one. This must match the same addresses as srcsetRe in utils/screenshotProxyURL.js.
	srcsetRe = regexp.MustCompile(`([^\t\n\f\r ,][^\t\n\f\r ]*[^\t\n\f\r ,]|[^\t\n\f\r ,])([\t\n\f\r ][^,]*)?(,|$)`)

	linkRe = regexp.MustCompile(`(?i)^https?:\/\/`)

	urlRe = regexp.MustCompile(`(?miU)url\(('|")?(https?:\/\/[^)'"]+)('|")?\)`)

	assetsMutex sync.Mutex

	assets = map[string]MessageAssets{}
)

// MessageAssets represents assets linked in a message
type MessageAssets struct {
	ID string
	// Created timestamp so we can expire old entries
	Created time.Time
	// Assets found in the message
	Assets []string
	// index keys every entry of Assets with strings.ToLower(url) for O(1)
	// membership tests. Kept in sync with Assets under assetsMutex; the
	// previous linear tools.InArray scan is quadratic in unique URL count
	// when a proxied stylesheet contains many url() references.
	index map[string]struct{}
	// fromCSS is how many of the assets were added by proxied stylesheets, which are limited to maxCSSAssets.
	fromCSS int
}

func init() {
	// Start a goroutine to clean up old asset entries every minute
	go func() {
		for {
			time.Sleep(time.Minute)
			assetsMutex.Lock()
			now := time.Now()
			for id, entry := range assets {
				if now.Sub(entry.Created) > time.Minute {
					logger.Log().Debugf("[proxy] cleaning up assets for message %s", id)
					delete(assets, id)
				}
			}
			assetsMutex.Unlock()
		}
	}()
}

// ProxyHandler is used to proxy assets for printing.
// It accepts a base64-encoded message-id:url string as the `data` query parameter.
func ProxyHandler(w http.ResponseWriter, r *http.Request) {
	encoded := strings.TrimSpace(r.URL.Query().Get("data"))
	if encoded == "" {
		logger.Log().Warn("[proxy] Data missing")
		httpError(w, "Error: Data missing")
		return
	}

	decoded, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		logger.Log().Warnf("[proxy] Data parameter corrupted: %s", err.Error())
		httpError(w, "Error: invalid request")
		return
	}

	parts := strings.SplitN(string(decoded), ":", 2)
	if len(parts) != 2 {
		logger.Log().Warnf("[proxy] Invalid data parameter: %.200s", string(decoded))
		httpError(w, "Error: invalid request")
		return
	}

	id := parts[0]
	uri := parts[1]

	found, err := hasAsset(r.Context(), id, uri)
	if err != nil {
		httpError(w, "Error: invalid request")
		return
	}

	if !found {
		logger.Log().Warnf("[proxy] URL %.200s not found in message %.200s", uri, id)
		httpError(w, "Error: invalid request")
		return
	}

	if len(uri) > maxProxyURLLength || !linkRe.MatchString(uri) || !tools.IsValidLinkURL(uri) {
		logger.Log().Warnf("[proxy] invalid URL %.200s", uri)
		httpError(w, "Error: invalid URL")
		return
	}

	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
	}

	// Every request uses its own transport and a single request, so connections are never reused. Without these a
	// server which keeps the connection open would hold a file descriptor and goroutines for as long as it liked
	// (a transport has no idle timeout), and every request would add another.
	tr := &http.Transport{
		DialContext:       safeDialContext(dialer),
		DisableKeepAlives: true,
	}
	defer tr.CloseIdleConnections()

	if config.AllowUntrustedTLS {
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} // #nosec
	}

	client := &http.Client{
		Timeout:   10 * time.Second,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("too many redirects")
			}
			target := req.URL.String()
			if len(target) > maxProxyURLLength {
				return errors.New("blocked redirect to an oversized URL")
			}
			if !tools.IsValidLinkURL(target) {
				return fmt.Errorf("blocked redirect to invalid URL: %.200s", target)
			}
			return nil
		},
	}

	req, err := http.NewRequest("GET", uri, nil) // #nosec G704 -- URI is allowlisted via hasAsset + validated by IsValidLinkURL + internal IPs blocked by safeDialContext
	if err != nil {
		logger.Log().Warnf("[proxy] %s", err.Error())
		httpError(w, "Error: invalid request")
		return
	}

	// use requesting useragent
	req.Header.Set("User-Agent", r.UserAgent())

	resp, err := client.Do(req) // #nosec G704 -- URI is allowlisted via hasAsset + validated by IsValidLinkURL + internal IPs blocked by safeDialContext
	if err != nil {
		logger.Log().Warnf("[proxy] %s", err.Error())
		httpError(w, "Error: invalid request")
		return
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		logger.Log().Warnf("[proxy] received status code %d for %s", resp.StatusCode, uri)
		httpError(w, "Error: invalid request")
		return
	}

	ct := strings.ToLower(resp.Header.Get("content-type"))
	if !supportedProxyContentType(ct) {
		logger.Log().Warnf("[proxy] blocking unsupported content-type %s for %s", ct, uri)
		httpError(w, "Error: invalid request")
		return
	}

	isCSS := strings.HasPrefix(ct, "text/css")

	// a stylesheet is also rewritten, so it has a smaller limit
	limit := int64(maxProxyBodySize)
	if isCSS {
		limit = maxProxyCSSSize
	}

	limitedBody := io.LimitReader(resp.Body, limit+1)
	body, err := io.ReadAll(limitedBody)
	if err != nil {
		logger.Log().Warnf("[proxy] %s", err.Error())
		httpError(w, "Error: invalid request")
		return
	}
	if int64(len(body)) > limit {
		logger.Log().Warnf("[proxy] response body for %s exceeds %d bytes, blocking", uri, limit)
		httpError(w, "Error: response too large")
		return
	}

	// replace CSS url() values with proxy address, eg: fonts & images. This is before any header is relayed, as
	// a stylesheet which can not be rewritten is an error.
	if isCSS {
		release, err := acquireCSSSlot(r.Context())
		if err != nil {
			// the client has gone, so there is nobody to send anything to
			return
		}

		rewritten, err := rewriteCSS(id, resp.Request.URL.String(), body)
		release()
		if err != nil {
			logger.Log().Warnf("[proxy] %s for %.200s, blocking", err.Error(), uri)
			httpError(w, "Error: response too large")
			return
		}
		body = rewritten
	}

	// relay common headers
	w.Header().Set("content-type", ct)
	if resp.Header.Get("last-modified") != "" {
		w.Header().Set("last-modified", resp.Header.Get("last-modified"))
	}
	if resp.Header.Get("content-disposition") != "" {
		w.Header().Set("content-disposition", resp.Header.Get("content-disposition"))
	}
	if resp.Header.Get("cache-control") != "" {
		w.Header().Set("cache-control", resp.Header.Get("cache-control"))
	}

	logger.Log().Debugf("[proxy] %s (%d)", uri, resp.StatusCode)

	// relay status code - WriteHeader must come after Header.Set()
	w.WriteHeader(resp.StatusCode)

	if _, err := w.Write(body); err != nil {
		logger.Log().Warnf("[proxy] %s", err.Error())
	}
}

// acquireCSSSlot waits until a stylesheet may be rewritten (see maxConcurrentCSSRewrites), and returns the function
// which gives the slot back. It stops waiting, and returns the error of the context, when the request is over.
func acquireCSSSlot(ctx context.Context) (func(), error) {
	select {
	case cssSlots <- struct{}{}:
		return func() { <-cssSlots }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// rewriteCSS replaces the url() values of a stylesheet, which was fetched from uri for the message id, with the proxy
// address of each. One which can not be (it is not valid, or the message has had as many added as it may) is left
// without the url(), which makes that declaration invalid, so the browser ignores it and does not fetch it.
//
// The result is never larger than maxProxyCSSOutputSize, as a replacement is many times the size of the url() it
// replaces. If it would be, the stylesheet is refused with errCSSTooLarge rather than shortened.
func rewriteCSS(id, uri string, body []byte) ([]byte, error) {
	if len(uri) > maxProxyURLLength {
		return nil, errCSSTooLarge
	}

	out := make([]byte, 0, len(body))
	appendOut := func(b ...byte) error {
		if len(out)+len(b) > maxProxyCSSOutputSize {
			return errCSSTooLarge
		}
		out = append(out, b...)

		return nil
	}

	// The replacement of each different url() is made once for the stylesheet, as the same one is often repeated.
	cache := map[string][]byte{}

	for pos := 0; pos < len(body); {
		m := cssURLRe.FindSubmatchIndex(body[pos:])
		if m == nil {
			if err := appendOut(body[pos:]...); err != nil {
				return nil, err
			}

			break
		}

		start, end := pos+m[0], pos+m[1]
		if err := appendOut(body[pos:start]...); err != nil {
			return nil, err
		}

		match := body[start:end]
		replacement, ok := cache[string(match)]
		if !ok {
			replacement = rewriteCSSURL(id, uri, body, pos, m)
			if len(cache) < maxCSSAssets {
				cache[string(match)] = replacement
			}
		}

		if err := appendOut(replacement...); err != nil {
			return nil, err
		}

		pos = end
	}

	return out, nil
}

// rewriteCSSURL returns what replaces a single url() of a stylesheet. m is the FindSubmatchIndex of body[pos:].
func rewriteCSSURL(id, uri string, body []byte, pos int, m []int) []byte {
	group := func(n int) string {
		if m[n*2] < 0 {
			return ""
		}

		return string(body[pos+m[n*2] : pos+m[n*2+1]])
	}

	// don't resolve inline `data:..`
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(group(3))), "data:") {
		return body[pos+m[0] : pos+m[1]]
	}

	address, err := absoluteURL(group(3), uri)
	if err != nil {
		logger.Log().Errorf("[proxy] %s", err.Error())
		return []byte(group(3))
	}

	// store asset address against message ID
	if len(address) > maxProxyURLLength || !recordAsset(id, address) {
		return []byte(group(3))
	}

	// encode with base64 to handle any special characters and group message ID with URL
	encoded := base64.StdEncoding.EncodeToString([]byte(id + ":" + address))

	return []byte("url(" + group(2) + config.Webroot + "proxy?data=" + url.QueryEscape(encoded) + group(4) + ")")
}

// recordAsset appends url to the cached asset set for the given message ID if
// the message is already in the cache and the URL has not been seen. Membership
// is O(1) via MessageAssets.index; the previous linear tools.InArray scan is
// quadratic in unique URL count when a proxied stylesheet contains many url()
// references.
//
// A stylesheet is from anywhere, and can name as many different urls as it is long, so the message may only have
// maxCSSAssets added to it. It returns false if this one was not, as that is reached. It is true if it was, it was
// there already, or there is nothing cached for the message.
func recordAsset(id, url string) bool {
	assetsMutex.Lock()
	defer assetsMutex.Unlock()

	result, ok := assets[id]
	if !ok {
		return true
	}
	key := strings.ToLower(url)
	if _, seen := result.index[key]; seen {
		return true
	}
	if result.fromCSS >= maxCSSAssets {
		return false
	}
	result.Assets = append(result.Assets, url)
	result.index[key] = struct{}{}
	result.fromCSS++
	assets[id] = result

	return true
}

// hasAsset reports whether url is a known asset URL for the message ID,
// building and caching the initial asset set from the stored message HTML on
// first call. The check is case-insensitive to preserve the semantics of the
// previous tools.InArray-based implementation.
//
// The HTML is parsed without holding assetsMutex, as every proxy request needs it (the parse held up all of them),
// and while holding an HTML slot, as parsing takes memory, which ends with the request (ctx).
func hasAsset(ctx context.Context, id, url string) (bool, error) {
	key := strings.ToLower(url)

	assetsMutex.Lock()
	result, ok := assets[id]
	assetsMutex.Unlock()
	if ok {
		_, found := result.index[key]
		return found, nil
	}

	release, err := tools.AcquireHTMLSlot(ctx)
	if err != nil {
		return false, err
	}
	built, err := buildAssets(id)
	release()
	if err != nil {
		return false, err
	}

	// another request may have built them in the meantime, and stylesheets may have added to them since
	assetsMutex.Lock()
	defer assetsMutex.Unlock()
	if result, ok = assets[id]; !ok {
		assets[id] = built
		result = built
	}

	_, found := result.index[key]
	return found, nil
}

// buildAssets parses the stored message HTML (the first maxAssetScanBytes of it) and returns the initial set of
// linked asset URLs. It is not to be called holding assetsMutex.
func buildAssets(id string) (MessageAssets, error) {
	msg, err := storage.GetMessage(id)
	if err != nil {
		return MessageAssets{}, err
	}

	links := []string{}
	index := map[string]struct{}{}

	add := func(link string) {
		if len(link) > maxProxyURLLength || !linkRe.MatchString(link) {
			return
		}
		key := strings.ToLower(link)
		if _, seen := index[key]; seen {
			return
		}
		index[key] = struct{}{}
		links = append(links, link)
	}

	html := msg.HTML
	if len(html) > maxAssetScanBytes {
		logger.Log().Warnf("[proxy] only looking at the first %d bytes of the HTML of message %s for assets", maxAssetScanBytes, id)
		html = html[:maxAssetScanBytes]
	}

	reader := strings.NewReader(html)

	// load the HTML document
	doc, err := goquery.NewDocumentFromReader(reader)
	if err != nil {
		return MessageAssets{}, err
	}

	// css & font links
	doc.Find("link").Each(func(_ int, s *goquery.Selection) {
		if href, exists := s.Attr("href"); exists {
			add(href)
		}
	})

	// images
	doc.Find("img").Each(func(_ int, s *goquery.Selection) {
		if src, exists := s.Attr("src"); exists {
			add(src)
		}
	})

	// responsive images, including the <source> elements of a <picture>
	doc.Find("img[srcset], source[srcset]").Each(func(_ int, s *goquery.Selection) {
		for _, match := range srcsetRe.FindAllStringSubmatch(s.AttrOr("srcset", ""), -1) {
			add(match[1])
		}
	})

	// background="<>" links
	doc.Find("[background]").Each(func(_ int, s *goquery.Selection) {
		if bg, exists := s.Attr("background"); exists {
			add(bg)
		}
	})

	// url(<>) links in style blocks
	addCSS := func(css string) {
		for _, match := range urlRe.FindAllStringSubmatch(css, -1) {
			add(match[2])
		}
	}
	addCSS(html)

	// url(<>) links in style attributes, which may contain HTML entities (eg: &quot; and &amp;)
	doc.Find("[style]").Each(func(_ int, s *goquery.Selection) {
		addCSS(s.AttrOr("style", ""))
	})

	return MessageAssets{
		ID:      id,
		Created: time.Now(),
		Assets:  links,
		index:   index,
	}, nil
}

// AbsoluteURL will return a full URL regardless whether it is relative or absolute.
// This is used to replace relative CSS url(...) links when proxying.
func absoluteURL(link, baseURL string) (string, error) {
	// scheme relative links, eg <script src="//example.com/script.js">
	if len(link) > 1 && link[0:2] == "//" {
		base, err := url.Parse(baseURL)
		if err != nil {
			return link, err
		}
		link = base.Scheme + ":" + link
	}

	u, err := url.Parse(link)
	if err != nil {
		return link, err
	}

	// remove hashes
	u.Fragment = ""

	base, err := url.Parse(baseURL)
	if err != nil {
		return link, err
	}

	result := base.ResolveReference(u)

	// ensure link is HTTP(S)
	if result.Scheme != "http" && result.Scheme != "https" {
		return link, fmt.Errorf("invalid URL: %s", result.String())
	}

	return result.String(), nil
}

// HTTPError returns a basic error message (400 response)
func httpError(w http.ResponseWriter, msg string) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", config.ContentSecurityPolicy)
	w.Header().Set("Content-Type", "text/plain")
	w.WriteHeader(http.StatusBadRequest)
	_, _ = fmt.Fprint(w, msg) // #nosec G705 -- msg is always a hardcoded string literal, never user input
}

// SupportedProxyContentType checks if the content-type is supported for proxying.
// This is limited to fonts, images and css only.
func supportedProxyContentType(ct string) bool {
	ct = strings.ToLower(ct)

	types := []string{
		"font/otf",
		"font/ttf",
		"font/woff",
		"font/woff2",
		"image/apng",
		"image/avif",
		"image/bmp",
		"image/gif",
		"image/jpeg",
		"image/jpg",
		"image/png",
		"image/tiff",
		"image/svg+xml",
		"image/webp",
		"text/css",
	}

	for _, t := range types {
		if strings.HasPrefix(ct, t) {
			return true
		}
	}

	return false
}

// SafeDialContext is a custom dialer that checks if the resolved IP addresses are internal before allowing the connection.
func safeDialContext(dialer *net.Dialer) func(ctx context.Context, network, address string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}

		ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, err
		}

		if !config.AllowInternalHTTPRequests {
			for _, ip := range ips {
				if tools.IsInternalIP(ip.IP) {
					return nil, fmt.Errorf("blocked request to %s (%s): private/reserved address", host, ip)
				}
			}
		}

		return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
	}
}
