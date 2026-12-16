package htmlcheck

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"math/bits"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"regexp/syntax"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/andybalholm/cascadia"
	"github.com/axllent/mailpit/config"
	"github.com/axllent/mailpit/internal/logger"
	"github.com/axllent/mailpit/internal/tools"
	"github.com/vanng822/css"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Go cannot calculate any rendered CSS attributes, so the rules of the <style> elements are matched against the
// elements, and each element is tested with the declarations of the rules which match it and of its own style.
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

	// match the rules, unless there are none, for as long as maxMatchTime allows
	var fromRules map[*html.Node]elementTests
	var ruleUnits []int
	if cssCode == "" {
		// nothing to match
	} else if matched, units, err := matchStyleRules(ctx, doc); errors.Is(err, errSelectorsTooCostly) {
		logger.Log().Warnf("[html-check] skipping matching of CSS rules, it would take too long")
	} else if err != nil {
		return results, totalTests, err
	} else {
		fromRules, ruleUnits = matched, units
	}

	styles, unitsFound, complete := testStyles(doc, fromRules, ruleUnits, time.Now().Add(maxStyleTestTime))
	if !complete {
		logger.Log().Warnf("[html-check] skipping testing of the remaining style attributes, it would take too long")
	}
	totalTests = totalTests + len(cssInlineRegexTests) + len(styleInlineAttributes)
	for key, count := range styles {
		result, err := cie.getTest(key)
		if err == nil {
			result.Score.Found = count
			results = append(results, result)
		}
	}

	for i, key := range unitTestKeys {
		totalTests++
		result, err := cie.getTest(key)
		if err != nil {
			return results, totalTests, err
		}
		if unitsFound[i] > 0 {
			result.Score.Found = unitsFound[i]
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

var (
	// the keys of cssInlineRegexTests and cssRegexpUnitTests in order, so that a test is known by its position
	inlineTestKeys = sortedKeys(cssInlineRegexTests)
	unitTestKeys   = sortedKeys(cssRegexpUnitTests)
)

func sortedKeys(m map[string]*regexp.Regexp) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	return keys
}

// testSet holds one bit for each of the inline tests, by their position in inlineTestKeys.
type testSet [2]uint64

func init() {
	if len(inlineTestKeys) > len(testSet{})*64 {
		panic("htmlcheck: testSet is too small for cssInlineRegexTests")
	}
}

func (s *testSet) set(i int)       { s[i/64] |= 1 << (i % 64) }
func (s *testSet) has(i int) bool  { return s[i/64]&(1<<(i%64)) != 0 }
func (s *testSet) union(o testSet) { s[0] |= o[0]; s[1] |= o[1] }
func (s testSet) empty() bool      { return s[0] == 0 && s[1] == 0 }

// elementTests is which inline tests the declarations which apply to an element were found to use, and the
// number of the last rule which matched it (from 1), so that a rule is counted once for each element however many
// of its selectors match it. It is kept by value, as there may be one for each of a million elements or more, and
// what the unit tests match is only ever added up, so it is not kept for each element.
type elementTests struct {
	tests testSet
	rule  int
}

// addUnits adds the matches of each unit test in units, n times, to total.
func addUnits(total, units []int, n int) {
	for i, u := range units {
		total[i] += u * n
	}
}

var (
	// what every match of each inline and unit test contains, in lower case, as running the regular expressions is
	// slow (about 10 seconds per MB of declarations for all of them) and most declarations match none
	inlineTestLiterals = requiredLiterals(cssInlineRegexTests, inlineTestKeys)
	unitTestLiterals   = requiredLiterals(cssRegexpUnitTests, unitTestKeys)
)

// requiredLiterals returns, for the regular expression of each key, the longest literal which is one of the parts
// of the sequence it is made of, so must be in every match. It is in lower case, and empty if there is none.
func requiredLiterals(tests map[string]*regexp.Regexp, keys []string) []string {
	literals := make([]string, len(keys))
	for i, key := range keys {
		re, err := syntax.Parse(tests[key].String(), syntax.Perl)
		if err != nil {
			continue
		}
		re = re.Simplify()
		parts := []*syntax.Regexp{re}
		if re.Op == syntax.OpConcat {
			parts = re.Sub
		}
		for _, p := range parts {
			if p.Op == syntax.OpLiteral && len(string(p.Rune)) > len(literals[i]) {
				literals[i] = strings.ToLower(string(p.Rune))
			}
		}
	}

	return literals
}

// maxTestedDeclarationBytes is how much of a declaration is tested. Running all the regular expressions took about 5
// seconds per MB of a value with what each must contain in it, so this takes a third of a second at most. Anything
// they would match beyond it, in the same declaration, is not found.
const maxTestedDeclarationBytes = 64 * 1024

// maxStyleTestTime is the longest which testing the style attributes may take, after which the rest are not tested.
const maxStyleTestTime = 500 * time.Millisecond

// testDeclarations returns which inline tests a declaration uses, and how many times each unit test matches it.
// A regular expression is only run when what all its matches contain is there.
func testDeclarations(declaration string) (testSet, []int) {
	if len(declaration) > maxTestedDeclarationBytes {
		declaration = declaration[:maxTestedDeclarationBytes]
	}
	lower := strings.ToLower(declaration)

	var tests testSet
	for i, key := range inlineTestKeys {
		if strings.Contains(lower, inlineTestLiterals[i]) && cssInlineRegexTests[key].MatchString(declaration) {
			tests.set(i)
		}
	}
	units := make([]int, len(unitTestKeys))
	for i, key := range unitTestKeys {
		if strings.Contains(lower, unitTestLiterals[i]) {
			units[i] = len(cssRegexpUnitTests[key].FindAllString(declaration, -1))
		}
	}

	return tests, units
}

// testStyles returns how many elements use each inline test, in their style attribute or in a rule matching them
// (from fromRules, which may be nil and which it adds the style attributes to), how many times each unit test
// matches what applies to all the elements (adding the style attributes to ruleUnits, which may be nil), and
// whether any element has each of the styling attributes. Each style attribute is tested one declaration at a time
// (no test matches across a ";"), and once the deadline has passed the rest are not tested, which it returns false for.
func testStyles(doc *goquery.Document, fromRules map[*html.Node]elementTests, ruleUnits []int, deadline time.Time) (map[string]int, []int, bool) {
	all := fromRules
	if all == nil {
		all = make(map[*html.Node]elementTests)
	}
	unitsFound := make([]int, len(unitTestKeys))
	copy(unitsFound, ruleUnits)

	complete := true
styles:
	for _, n := range doc.Find("[style]").Nodes {
		style, err := tools.GetHTMLAttributeVal(n, "style")
		if err != nil {
			continue
		}
		e := all[n]
		for rest, more := style, true; more; {
			if time.Now().After(deadline) {
				complete = false
				all[n] = e
				break styles
			}
			var declaration string
			declaration, rest, more = strings.Cut(rest, ";")
			if strings.TrimSpace(declaration) == "" {
				continue
			}
			tests, units := testDeclarations(declaration)
			e.tests.union(tests)
			addUnits(unitsFound, units, 1)
		}
		all[n] = e
	}

	// count the elements using each inline test, going through only the tests each one uses
	counts := make([]int, len(inlineTestKeys))
	for _, e := range all {
		for w, bitsSet := range e.tests {
			for ; bitsSet != 0; bitsSet &= bitsSet - 1 {
				counts[w*64+bits.TrailingZeros64(bitsSet)]++
			}
		}
	}
	matches := make(map[string]int)
	for i, n := range counts {
		if n > 0 {
			matches[inlineTestKeys[i]] = n
		}
	}

	// whether any element has each of the styling attributes
	for id, test := range styleInlineAttributes {
		if len(doc.Find(test).Nodes) > 0 {
			matches[id]++
		}
	}

	return matches, unitsFound, complete
}

// maxMatchTime is the longest which matching the selectors of the rules may take, after which no rule is used.
// Matching is bounded by nothing else: cascadia tries every ancestor for each descendant combinator, every
// descendant for each :has() and every earlier sibling for each general sibling combinator, without remembering
// what it found, it visits every node, not only the elements, and each class, id or attribute step reads the
// attributes of every element it is tried on. A single selector such as ".q div div div div div" or
// ":has(:has(:has(:has(.z))))" took 8 seconds and 1 second in 100 nested elements (the second one 30 seconds in
// 200), ".z ~ p ~ p" took 35 seconds in 3,000 sibling elements, 2,000 selectors took a minute with a million
// comments (3 bytes each) in the document, and ".q b" took nearly four minutes in 4,000 elements inside a <body>
// with 2 MB of classes. Of 35,000 real emails with CSS, matching took at most 81 ms.
const maxMatchTime = 500 * time.Millisecond

// maxNodeWork is the most work, as estimated by nodeWork, which matching a selector against one node may take, as
// the time is only checked between nodes. A selector over it is not used. A unit took up to about 13 ns, so a node
// takes about a second at most, while 5 of the 35,000 real emails with CSS tried had a selector over it.
const maxNodeWork = 100_000_000

// errSelectorsTooCostly is returned by matchStyleRules when matching the selectors takes too long.
var errSelectorsTooCostly = errors.New("matching the CSS selectors takes too long")

// matchStyleRules returns, for each element in the <body> which a rule of the <style> elements matches, which inline
// tests the declarations of those rules use, and how many times each unit test matches the declarations of each
// rule, times the number of elements it matches. A rule whose selectors do not parse matches nothing (as in a
// browser), and a selector which may take too long to match against one node is not used. It returns
// errSelectorsTooCostly once matching has taken over maxMatchTime.
func matchStyleRules(ctx context.Context, doc *goquery.Document) (map[*html.Node]elementTests, []int, error) {
	body := doc.Get(0)
	if b := doc.Find("body").Nodes; len(b) > 0 {
		body = b[0]
	}
	shape := measureDocument(doc.Get(0))

	// Parsing takes time in proportion to the size of the CSS, so it is done before the time starts, leaving all of
	// it for testing the declarations and matching the selectors, either of which may take far longer.
	var rules []*css.CSSRule
	for _, s := range doc.Find("style:not([data-premailer='ignore'])").Nodes {
		if media, err := tools.GetHTMLAttributeVal(s, "media"); err == nil && media != "all" {
			continue
		}

		var sheet strings.Builder
		for c := s.FirstChild; c != nil; c = c.NextSibling {
			sheet.WriteString(c.Data)
		}
		rules = append(rules, css.Parse(sheet.String()).GetCSSRuleList()...)
	}

	deadline := time.Now().Add(maxMatchTime)
	matched := make(map[*html.Node]elementTests)
	totalUnits := make([]int, len(unitTestKeys))
	skipped := 0

	for r, rule := range rules {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		if rule.Type != css.STYLE_RULE || rule.Style.Selector == nil {
			continue
		}
		group, err := cascadia.ParseGroup(rule.Style.Selector.Text())
		if err != nil {
			continue
		}

		// what the declarations of the rule use
		var tests testSet
		units := make([]int, len(unitTestKeys))
		for _, d := range rule.Style.Styles {
			if d == nil || d.Value == nil {
				continue
			}
			if time.Now().After(deadline) {
				return nil, nil, errSelectorsTooCostly
			}
			declaration := d.Property + ":" + d.Value.Text()
			if d.Important {
				declaration += " !important"
			}
			t, u := testDeclarations(declaration)
			tests.union(t)
			for i, n := range u {
				units[i] += n
			}
		}
		if tests.empty() && slices.Max(units) == 0 {
			continue // nothing to record, so there is no need to match it
		}

		// the elements any of its selectors match, each counted once
		ruleNumber := r + 1
		elements := 0
		for _, sel := range group {
			work := nodeWork(sel.String(), shape)
			if work > maxNodeWork {
				skipped++
				continue
			}
			// check the time before every node when matching one may take long, and every few hundred otherwise
			checkEvery := 256
			if work > 10_000 {
				checkEvery = 1
			}
			if err := matchNodes(ctx, body, sel, deadline, checkEvery, func(n *html.Node) {
				if e := matched[n]; e.rule != ruleNumber {
					e.tests.union(tests)
					e.rule = ruleNumber
					matched[n] = e
					elements++
				}
			}); err != nil {
				return nil, nil, err
			}
		}
		addUnits(totalUnits, units, elements)
	}

	if skipped > 0 {
		logger.Log().Warnf("[html-check] skipped %d CSS selector(s) which would take too long to match", skipped)
	}

	return matched, totalUnits, nil
}

// matchNodes calls found with every element from root down which matches the selector, in document order. It returns
// errSelectorsTooCostly once the deadline has passed, or the error of the context once it is done, checking both
// before every checkEvery nodes.
func matchNodes(ctx context.Context, root *html.Node, sel cascadia.Sel, deadline time.Time, checkEvery int, found func(*html.Node)) error {
	visited := 0
	n := root
	for {
		if visited%checkEvery == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
			if time.Now().After(deadline) {
				return errSelectorsTooCostly
			}
		}
		visited++

		if n.Type == html.ElementNode && sel.Match(n) {
			found(n)
		}

		// the next node inside root, in document order
		if n.FirstChild != nil {
			n = n.FirstChild
			continue
		}
		for n != root && n.NextSibling == nil {
			n = n.Parent
		}
		if n == root {
			return nil
		}
		n = n.NextSibling
	}
}

// docShape is what the cost of matching a selector against one node depends on.
type docShape struct {
	nodes int // the number of nodes of every type (elements, text, comments), as each one is visited
	depth int // the most elements any element is nested in
	width int // the most children of any node, of every type, as each one is visited

	// The most attributes of any element plus the length of its classes, of its id, or of all its attribute
	// values. cascadia goes through all the attributes of an element to find the one a step reads, then reads its
	// whole value (to split the classes, or to search it).
	maxClass, maxID, maxAttrs int
}

// measureDocument returns the shape of the document. It does not recurse, as the nesting is not bounded.
func measureDocument(root *html.Node) docShape {
	shape := docShape{}

	// the nodes on the path to the current one, the next child of each to visit, and how many children it has so far
	type frame struct {
		node, next *html.Node
		children   int
	}
	stack := []frame{{node: root, next: root.FirstChild}}
	depth := 0

	for len(stack) > 0 {
		top := &stack[len(stack)-1]

		c := top.next
		if c == nil {
			// leaving the node
			if top.node.Type == html.ElementNode && top.node != root {
				depth--
			}
			stack = stack[:len(stack)-1]
			continue
		}

		top.next = c.NextSibling
		top.children++
		shape.width = max(shape.width, top.children)
		shape.nodes++

		if c.Type == html.ElementNode {
			depth++
			shape.depth = max(shape.depth, depth)

			classBytes, idBytes, allBytes := 0, 0, 0
			for _, a := range c.Attr {
				allBytes += len(a.Val)
				switch a.Key {
				case "class":
					classBytes += len(a.Val)
				case "id":
					idBytes += len(a.Val)
				}
			}
			shape.maxClass = max(shape.maxClass, len(c.Attr)+classBytes)
			shape.maxID = max(shape.maxID, len(c.Attr)+idBytes)
			shape.maxAttrs = max(shape.maxAttrs, len(c.Attr)+allBytes)
		}

		stack = append(stack, frame{node: c, next: c.FirstChild})
	}

	return shape
}

// The parts of a selector, as cascadia serialises it, which search more than the node: descendant combinators
// (serialised with a space either side of the space) and :has() search through the ancestors or descendants, while
// sibling combinators, :haschild(), :empty and the child position pseudo-classes search through the siblings or
// children. Anything matching in an attribute value only counts too many, so the estimate is never lower for it.
var (
	deepSelectorParts = []string{"   ", ":has("}
	wideSelectorParts = []string{" ~ ", " + ", ":haschild(", ":nth-", ":first-", ":last-", ":only-", ":empty"}

	// The steps whose cost depends on more than the shape and attributes of the document: matching :contains() and
	// :matches() copies all the text inside each element tried, :lang(), :enabled, :disabled and :checked search
	// the ancestors or copy an attribute, and a regular expression attribute selector ([a#=(...)], which cascadia
	// serialises with "#=") runs the expression over the value, which took 90 seconds for one of 2 KB against an
	// attribute of 4 MB. No email client supports :contains(), :matches() or regular expression attribute selectors,
	// and premailer did not merge the others, so a selector with any of them is not estimated.
	unestimatedSelectorParts = []string{":contains", ":matches", ":lang(", ":enabled", ":disabled", ":checked", "#="}
)

// nodeWork returns an estimate of the most work of matching the selector against one node of the document, which
// is infinite if it can not be estimated. It is the ways the deep steps can be chosen among the ancestors of the
// node (each one is tried in turn), times the siblings each wide step may search, times the nodes inside it if it
// has :has() (each one is tried), times the cost of reading the attributes of an element for each class ("."), id
// ("#") or attribute ("[", or :link which looks for an href) step. It takes the selector as cascadia serialises it,
// so that escapes such as ":h\61s(" are decoded.
func nodeWork(s string, shape docShape) float64 {
	for _, p := range unestimatedSelectorParts {
		if strings.Contains(s, p) {
			return math.Inf(1)
		}
	}

	deep, wide := 0, 0
	for _, p := range deepSelectorParts {
		deep += strings.Count(s, p)
	}
	for _, p := range wideSelectorParts {
		wide += strings.Count(s, p)
	}

	// the first :has() tries every node inside, and each further deep step every ancestor of each of those
	inside := 1.0
	if strings.Contains(s, ":has(") {
		inside = float64(shape.nodes)
		deep--
	}

	reads := 1 + float64(strings.Count(s, "."))*float64(shape.maxClass) + float64(strings.Count(s, "#"))*float64(shape.maxID) +
		float64(strings.Count(s, "[")+strings.Count(s, ":link"))*float64(shape.maxAttrs)

	return inside * choose(shape.depth, deep) * math.Pow(float64(max(shape.width, 1)), float64(wide)) * reads
}

// choose returns the largest number of ways of choosing up to k of n, which is n choose k for k up to n/2.
func choose(n, k int) float64 {
	k = min(k, n/2)
	c := 1.0
	for i := range k {
		c = c * float64(n-i) / float64(i+1)
	}

	return c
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

// testInlineStyles returns how many elements use each inline test in their style attribute, and whether any
// element has each of the styling attributes.
func testInlineStyles(doc *goquery.Document) map[string]int {
	matches, _, _ := testStyles(doc, nil, nil, time.Now().Add(maxStyleTestTime))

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
