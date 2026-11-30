package htmlcheck

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/axllent/mailpit/config"
	"github.com/axllent/mailpit/internal/logger"
	"github.com/axllent/mailpit/internal/tools"
	"github.com/vanng822/go-premailer/premailer"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Go cannot calculate any rendered CSS attributes, so we merge all styles
// into the HTML and detect elements with styles containing the keywords.
// The document is changed in place, so it must not be used for anything which needs the original.
func runCSSTests(ctx context.Context, doc *goquery.Document) ([]Warning, int, error) {
	results := []Warning{}
	totalTests := 0

	if err := inlineRemoteCSS(ctx, doc); err != nil {
		// the request was cancelled (e.g. the client disconnected), so abort
		if ctx.Err() != nil {
			return results, totalTests, ctx.Err()
		}
		// otherwise the remote stylesheets are not tested
	}

	cssCode := collectStyleCSS(doc)

	// merge all CSS inline, unless there is no CSS to merge or the document is so large
	// that doing so would take an unreasonable amount of CPU
	if cssCode == "" {
		// nothing to merge
	} else if elements := len(doc.Find("*").Nodes); mergeWithinBudget(elements, len(cssCode)) {
		if err := mergeInlineCSS(doc); err != nil {
			return results, totalTests, err
		}
	} else {
		logger.Log().Warnf("[html-check] skipping merging of CSS into elements, the HTML is too large (%d elements, %d bytes of CSS)", elements, len(cssCode))
	}

	inlineStyleResults := testInlineStyles(doc)
	totalTests = totalTests + len(cssInlineRegexTests) + len(styleInlineAttributes)
	for key, count := range inlineStyleResults {
		result, err := cie.getTest(key)
		if err == nil {
			result.Score.Found = count
			results = append(results, result)
		}

	}

	// get a list of all generated styles from all nodes
	allNodeStyles := []string{}
	for _, n := range doc.Find("*[style]").Nodes {
		style, err := tools.GetHTMLAttributeVal(n, "style")
		if err == nil {
			allNodeStyles = append(allNodeStyles, style)
		}
	}

	for key, re := range cssRegexpUnitTests {
		totalTests++
		result, err := cie.getTest(key)
		if err != nil {
			return results, totalTests, err
		}

		found := 0
		// loop through all styles to count total
		for _, styles := range allNodeStyles {
			found = found + len(re.FindAllString(styles, -1))
		}

		if found > 0 {
			result.Score.Found = found
			results = append(results, result)
		}
	}

	for key, re := range cssRegexpTests {
		totalTests++
		result, err := cie.getTest(key)
		if err != nil {
			return results, totalTests, err
		}

		found := len(re.FindAllString(cssCode, -1))
		if found > 0 {
			result.Score.Found = found
			results = append(results, result)
		}
	}

	return results, totalTests, nil
}

// maxMergeWork is the maximum value of (number of elements * bytes of CSS) for which the
// CSS is merged into the elements. Merging matches every rule against every element, so
// its cost grows with both and is otherwise only bounded by the message size.
// At this value merging takes in the order of seconds, while real emails are well below it.
const maxMergeWork int64 = 1_000_000_000

// mergeWithinBudget returns true if merging the CSS into the elements is within the work limit.
func mergeWithinBudget(elements, cssBytes int) bool {
	return int64(elements)*int64(cssBytes) <= maxMergeWork
}

// collectStyleCSS returns the content of all <style> elements concatenated.
func collectStyleCSS(doc *goquery.Document) string {
	var sb strings.Builder

	for _, n := range doc.Find("style").Nodes {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			sb.WriteString(c.Data)
		}
	}

	return sb.String()
}

// MergeInlineCSS merges header CSS into the element attributes of the document, in place.
// The premailer also renders the document, which is of no use here and is discarded.
func mergeInlineCSS(doc *goquery.Document) error {
	options := premailer.NewOptions()
	// options.RemoveClasses = true
	// options.CssToAttributes = false
	options.KeepBangImportant = true

	_, err := premailer.NewPremailer(doc, options).Transform()

	return err
}

const (
	// maxRemoteCSSBytes is the total number of bytes of remote CSS downloaded per HTML check.
	maxRemoteCSSBytes int64 = 5 * 1024 * 1024

	// maxRemoteCSSFiles is the maximum number of remote stylesheets requested per HTML check.
	maxRemoteCSSFiles = 10
)

// InlineRemoteCSS searches the HTML for linked stylesheets, downloads the content, and
// inserts new <style> blocks into the head, unless BlockRemoteCSSAndFonts is set.
// The number of stylesheets requested and the total bytes downloaded are both bounded,
// whichever limit is reached first stops any further downloads.
func inlineRemoteCSS(ctx context.Context, doc *goquery.Document) error {
	return inlineRemoteCSSWithLimits(ctx, doc, maxRemoteCSSFiles, maxRemoteCSSBytes)
}

// inlineRemoteCSSWithLimits adds the stylesheets to the document, in place.
func inlineRemoteCSSWithLimits(ctx context.Context, doc *goquery.Document, maxFiles int, maxBytes int64) error {
	if config.BlockRemoteCSSAndFonts {
		logger.Log().Debugf("[html-check] skip testing remote CSS content (--block-remote-css-and-fonts)")
		return nil
	}

	// seen only ever holds the stylesheets which are requested, so it is bounded by maxFiles
	seen := make(map[string]struct{})
	requested := 0
	remaining := maxBytes
	limited := false
	ignored := 0

	remoteCSS := doc.Find("link[rel=\"stylesheet\"]").Nodes

linkLoop:
	for _, link := range remoteCSS {
		attributes := link.Attr
		for _, a := range attributes {
			if a.Key == "href" {
				if err := ctx.Err(); err != nil {
					return err
				}

				// once the budget is spent no further work or bookkeeping is done
				if requested >= maxFiles || remaining <= 0 {
					limited = true
					break linkLoop
				}

				if !isValidURL(a.Val) {
					// skip invalid URL, logged once in total below as the number is attacker controlled
					ignored++
					continue
				}

				if _, ok := seen[a.Val]; ok {
					continue
				}
				seen[a.Val] = struct{}{}
				requested++

				resp, err := downloadCSSToBytes(ctx, a.Val, remaining)
				if err != nil {
					logger.Log().Warnf("[html-check] %s", err.Error())
					continue
				}

				// create new <style> block and insert downloaded CSS
				styleBlock := &html.Node{
					Type:     html.ElementNode,
					Data:     "style",
					DataAtom: atom.Style,
				}
				styleBlock.AppendChild(&html.Node{
					Type: html.TextNode,
					Data: string(resp),
				})

				remaining -= int64(len(resp))

				link.Parent.AppendChild(styleBlock)
			}
		}
	}

	if ignored > 0 {
		logger.Log().Warnf("[html-check] ignored %d unsupported stylesheet URL(s)", ignored)
	}

	if limited {
		logger.Log().Warnf("[html-check] remote CSS limit reached (max %d files or %d bytes), skipping remaining stylesheets", maxFiles, maxBytes)
	}

	return nil
}

// DownloadCSSToBytes returns a []byte slice from a URL.
// It requires the HTTP response code to be 200 and the content-type to be text/css.
// It will download a maximum of `limit` bytes.
func downloadCSSToBytes(ctx context.Context, url string, limit int64) ([]byte, error) {
	client := safeHTTPClient()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}

	req.Header.Set("User-Agent", "Mailpit HTML Checker/"+config.Version)

	// Get the link response data
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != 200 {
		err := fmt.Errorf("error downloading %s", url)
		return nil, err
	}

	ct := strings.ToLower(resp.Header.Get("content-type"))
	if !strings.Contains(ct, "text/css") {
		err := fmt.Errorf("invalid CSS content-type from %s: \"%s\" (expected \"text/css\")", url, ct)
		return nil, err
	}

	limitedReader := &io.LimitedReader{R: resp.Body, N: limit}

	body, err := io.ReadAll(limitedReader)
	if err != nil {
		return nil, err
	}

	return body, nil
}

// Test if the string is a supported URL.
// The URL must have the "http" or "https" scheme, and must not contain any login info (http://user:pass@<host>).
func isValidURL(str string) bool {
	u, err := url.Parse(str)

	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User.String() == ""
}

// Test the HTML for inline CSS styles and styling attributes
func testInlineStyles(doc *goquery.Document) map[string]int {
	matches := make(map[string]int)

	// find all elements containing a style attribute
	styles := doc.Find("[style]").Nodes
	for _, s := range styles {
		style, err := tools.GetHTMLAttributeVal(s, "style")
		if err != nil {
			continue
		}

		for id, test := range cssInlineRegexTests {
			if test.MatchString(style) {
				if _, ok := matches[id]; !ok {
					matches[id] = 0
				}
				matches[id]++
			}
		}
	}

	// find all elements containing styleInlineAttributes
	for id, test := range styleInlineAttributes {
		a := doc.Find(test).Nodes
		if len(a) > 0 {
			if _, ok := matches[id]; !ok {
				matches[id] = 0
			}
			matches[id]++
		}
	}

	return matches
}

func safeHTTPClient() *http.Client {
	dialer := &net.Dialer{
		Timeout:   5 * time.Second,
		KeepAlive: 30 * time.Second,
	}

	tr := &http.Transport{
		Proxy:                 nil, // avoid env proxy surprises unless you explicitly want it
		DialContext:           safeDialContext(dialer),
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		IdleConnTimeout:       30 * time.Second,
		MaxIdleConns:          50,
	}

	client := &http.Client{
		Transport: tr,
		Timeout:   15 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			// re-validate every redirect hop.
			if len(via) >= 3 {
				return errors.New("too many redirects")
			}
			if !isValidURL(req.URL.String()) {
				return errors.New("invalid redirect URL")
			}

			return nil
		},
	}

	return client
}

// safeDialContext is the same pattern as linkcheck/status.go::safeDialContext
// — copy the function (or factor a shared helper into internal/tools/net.go).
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
