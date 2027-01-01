package htmlcheck

import (
	"context"
	"errors"
	"math"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/andybalholm/cascadia"
	"golang.org/x/net/html"
)

// found returns the Found count of each test of runCSSTests on the HTML.
func found(t *testing.T, h string) map[string]int {
	t.Helper()

	results, _, err := runCSSTests(context.Background(), parseHTML(t, h))
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]int{}
	for _, r := range results {
		m[r.Slug] = r.Score.Found
	}

	return m
}

// Each element is counted once for each test which the rules matching it or its own style use. A rule whose
// selectors do not all parse is not used, as in a browser, and neither are the <style> elements which premailer
// left out. Only the elements of the <body> are counted.
func TestRunCSSTestsMatchesRules(t *testing.T) {
	blockRemoteCSS(t)
	if err := loadJSONData(); err != nil {
		t.Fatal(err)
	}

	const h = `<html><head><title>t</title>
<style>
.a{opacity:0}
p.a, .a{opacity:1}
#b{padding:1px !important}
p, p[ {float:left}
a:hover{z-index:1}
*{box-sizing:border-box}
title{font-weight:bold}
@media (min-width:1px){p{line-height:1}}
p{font-size:1rem; margin:1rem}
</style>
<style media="print">p{text-indent:9px}</style>
<style data-premailer="ignore">p{word-break:normal}</style>
</head><body>
<p class="a">x</p><p id="b" style="opacity:0.5; font-size:2rem">y</p><a href="#">z</a>
</body></html>`

	got := found(t, h)
	for slug, want := range map[string]int{
		"css-opacity":     2, // the first <p> by two rules and the second by its style, each counted once
		"css-padding":     1,
		"css-important":   1,
		"css-float":       0, // the rule has a selector which does not parse
		"css-z-index":     0, // :hover never matches
		"css-box-sizing":  4, // the <body>, both <p> and the <a>
		"css-font-weight": 0, // the <title> is not in the <body>
		"css-line-height": 0, // in @media, which is tested in the CSS instead
		"css-text-indent": 0,
		"css-word-break":  0,
		"css-margin":      2,
		"css-unit-rem":    5, // 2 from the rule on each <p>, and 1 from the style of the second
	} {
		if got[slug] != want {
			t.Errorf("%s found %d times, want %d", slug, got[slug], want)
		}
	}
}

// One rule matching every element used to be copied into each of them, so a stylesheet of 1 MB in 100 elements took
// 655 MiB and about ten minutes. Now each rule is tested once, however many elements it matches.
func TestRunCSSTestsLargeStylesheet(t *testing.T) {
	blockRemoteCSS(t)
	if err := loadJSONData(); err != nil {
		t.Fatal(err)
	}

	var sb strings.Builder
	sb.WriteString("<html><head><style>div{opacity:0;")
	for i := 0; sb.Len() < 1<<20; i++ {
		sb.WriteString("--p")
		sb.WriteString(strings.Repeat("v", 40))
		sb.WriteString(":v;")
	}
	sb.WriteString("}</style></head><body>")
	sb.WriteString(strings.Repeat("<div>x</div>", 100))
	sb.WriteString("</body></html>")

	var m0, m1 runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&m0)
	start := time.Now()
	got := found(t, sb.String())
	runtime.ReadMemStats(&m1)

	if got["css-opacity"] != 100 {
		t.Errorf("css-opacity found %d times, want 100", got["css-opacity"])
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("took %v, want under 5s", took)
	}
	if mib := (m1.TotalAlloc - m0.TotalAlloc) >> 20; mib > 256 {
		t.Errorf("allocated %d MiB, want 256 or less", mib)
	}
}

// What is kept for each matched element is small, as a document of 5 MB may have over a million of them. Keeping a
// struct, a slice of the unit tests and a set of elements for each rule, then copying them all, peaked at 550 MiB for
// 1.6 million elements; now it is about 130 MiB more than the parsed document. The control has the same elements
// with no rule matching them.
func TestMatchStyleRulesMemory(t *testing.T) {
	const elements = 500_000

	for _, tt := range []struct {
		name          string
		css           string
		wantMatched   int
		maxPerElement uint64
	}{
		{"control: no rule matches", "q{margin:1rem}", 0, 64},
		{"exploit: two rules match every element", "*{margin:1rem}p{margin:1rem}", elements, 224},
	} {
		t.Run(tt.name, func(t *testing.T) {
			doc := parseHTML(t, "<html><head><style>"+tt.css+"</style></head><body>"+strings.Repeat("<p>", elements)+"</body></html>")

			var m0, m1 runtime.MemStats
			runtime.GC()
			runtime.ReadMemStats(&m0)
			matched, units, err := matchStyleRules(context.Background(), doc)
			if err != nil {
				t.Fatal(err)
			}
			styles, _, _ := testStyles(doc, matched, units, time.Now().Add(time.Minute))
			runtime.ReadMemStats(&m1)

			if got := styles["css-margin"]; got < tt.wantMatched {
				t.Errorf("css-margin found %d times, want at least %d", got, tt.wantMatched)
			}
			if per := (m1.TotalAlloc - m0.TotalAlloc) / elements; per > tt.maxPerElement {
				t.Errorf("allocated %d bytes per element, want %d or less", per, tt.maxPerElement)
			}
		})
	}
}

// Every regular expression used to run over the whole of each style, so a style of 4 MB full of what they look for
// took about 26 seconds. Now only the first maxTestedDeclarationBytes of each declaration is tested, and testing
// stops after maxStyleTestTime. The controls have the same shape with values the tests do not look for, and what
// follows them must still be found.
func TestRunCSSTestsLongValues(t *testing.T) {
	blockRemoteCSS(t)
	if err := loadJSONData(); err != nil {
		t.Fatal(err)
	}

	rich := strings.Join(inlineTestLiterals, " ") + " " + strings.Join(unitTestLiterals, "1 ") + " "
	big := strings.Repeat(rich, (4<<20)/len(rich))
	bland := strings.Repeat("A", len(big))
	richStyles := strings.Repeat(`<p style="`+strings.Repeat(rich, 2)+`">x</p>`, (4<<20)/(2*len(rich)))

	for _, tc := range []struct {
		name, html string
		want       map[string]int
	}{
		{
			name: "one long style",
			html: `<html><body><p style="background-image:url(data:` + big + `)">x</p></body></html>`,
		},
		{
			name: "one long style, control",
			html: `<html><body><p style="background-image:url(data:` + bland + `); width:10px">x</p></body></html>`,
			want: map[string]int{"css-width": 1, "css-background-image": 1},
		},
		{
			name: "many long styles",
			html: `<html><body>` + richStyles + `</body></html>`,
		},
		{
			name: "many short styles, control",
			html: `<html><body>` + strings.Repeat(`<p style="width:1px">x</p>`, 20_000) + `</body></html>`,
			want: map[string]int{"css-width": 20_000},
		},
		{
			name: "one long rule",
			html: `<html><head><style>p{background-image:url(data:` + big + `)}</style></head><body><p>x</p></body></html>`,
		},
		{
			name: "one long rule, control",
			html: `<html><head><style>p{background-image:url(data:` + bland + `); width:10px}</style></head><body><p>x</p></body></html>`,
			want: map[string]int{"css-width": 1, "css-background-image": 1},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start := time.Now()
			got := found(t, tc.html)
			if took := time.Since(start); took > 5*time.Second {
				t.Errorf("took %v, want under 5s", took)
			}
			for slug, want := range tc.want {
				if got[slug] != want {
					t.Errorf("%s found %d times, want %d", slug, got[slug], want)
				}
			}
		})
	}
}

// Only the first maxTestedDeclarationBytes of a declaration are tested.
func TestTestDeclarationsLimit(t *testing.T) {
	pad := strings.Repeat(" ", maxTestedDeclarationBytes-len("opacity:"))
	if tests, _ := testDeclarations("opacity:" + pad); tests.empty() {
		t.Error("opacity at the start of a long declaration was not found")
	}
	if tests, _ := testDeclarations(pad + " opacity:1"); !tests.empty() {
		t.Error("opacity past the limit was found")
	}
}

// Matching stops when the request is cancelled.
func TestMatchStyleRulesCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	doc := parseHTML(t, `<html><head><style>p{opacity:0}</style></head><body><p>x</p></body></html>`)
	if _, _, err := matchStyleRules(ctx, doc); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

// What all matches of each regular expression contain is found, so that it is only run when that is there. The
// literal must be part of every match of the expression: the result of the tests is the same with or without it.
func TestRequiredLiterals(t *testing.T) {
	for i, key := range inlineTestKeys {
		if inlineTestLiterals[i] == "" {
			t.Errorf("%s has no literal, so it is always run", key)
		}
	}
	for i, key := range unitTestKeys {
		if unitTestLiterals[i] == "" {
			t.Errorf("%s has no literal, so it is always run", key)
		}
	}

	got := requiredLiterals(map[string]*regexp.Regexp{
		"a": regexp.MustCompile(`(?i)(^|\s|;)Accent-color(\s+)?:`),
		"b": regexp.MustCompile(`x|yyy`), // either may match, so neither is required
		"c": regexp.MustCompile(`\b\d+rem\b`),
	}, []string{"a", "b", "c"})
	if want := []string{"accent-color", "", "rem"}; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("requiredLiterals = %q, want %q", got, want)
	}

	for _, s := range []string{"display:flex", "DISPLAY : FLEX", "color:rgb(1,2,3) !important", "width:calc(1px + 2rem)",
		"margin-inline-end:1vw", "font:12px/1.5 x", "background-color:red", "a:1ch 2vh 3vmax 4vmin initial"} {
		tests, units := testDeclarations(s)
		for i, key := range inlineTestKeys {
			if want := cssInlineRegexTests[key].MatchString(s); tests.has(i) != want {
				t.Errorf("%q: %s = %v, want %v", s, key, tests.has(i), want)
			}
		}
		for i, key := range unitTestKeys {
			if want := len(cssRegexpUnitTests[key].FindAllString(s, -1)); units[i] != want {
				t.Errorf("%q: %s = %d, want %d", s, key, units[i], want)
			}
		}
	}
}

// Cascadia's matching of some selectors grows with a power of the nesting or of the siblings, with the number of
// nodes of any type, or with the size of the attributes or text it reads, so one selector in a small message took
// minutes. Each exploit is paired with a control of the same kind of selector in a document of the same shape,
// without what makes it costly, which matches the <p> (adding css-margin). Each exploit must finish quickly, by not
// using the selector or by stopping matching, and every control must match.
func TestRunCSSTestsSelectorWork(t *testing.T) {
	blockRemoteCSS(t)
	if err := loadJSONData(); err != nil {
		t.Fatal(err)
	}

	page := func(selector, body string) string {
		return "<html><head><style>" + selector + "{margin:0}</style></head><body>" + body + "</body></html>"
	}
	nested := func(depth int, selector, inside string) string {
		return page(selector, strings.Repeat("<div>", depth)+`<p class="z">x</p>`+inside+strings.Repeat("</div>", depth))
	}
	siblings := func(count int, selector string) string {
		return page(selector, `<b class="q">x</b>`+strings.Repeat("<p>x</p>", count))
	}
	// a comment of 3 bytes is a node, which every selector visits
	comments := func(count int) string {
		return strings.Repeat("<!>", count)
	}
	selectors := strings.Repeat("q,", 300) + "p"
	hugeClass := strings.Repeat("x ", 1<<20)

	for _, tt := range []struct {
		name    string
		html    string
		control bool
	}{
		{"control: descendant combinators", nested(200, "div div .z", ""), true},
		{"exploit: descendant combinators", nested(200, ".q div div div div div", ""), false},
		{"control: :has()", nested(200, "div:has(.z)", ""), true},
		{"exploit: nested :has()", nested(200, ":has(:has(:has(:has(.z))))", ""), false},
		{"exploit: nested :has() with an escape", nested(200, `:h\61s(:h\61s(:h\61s(:h\61s(.z))))`, ""), false},
		{"control: adjacent sibling combinator", siblings(3000, ".q + p"), true},
		// a general sibling combinator which finds nothing tries every earlier sibling of every earlier sibling (35 seconds)
		{"exploit: general sibling combinators", siblings(3000, ".z ~ p ~ p"), false},
		// matching 300 selectors visits a million comments 300 times (10 seconds)
		{"control: many selectors", page(selectors, "<p>x</p>"), true},
		{"exploit: many selectors and comments", page(selectors, "<p>x</p>"+comments(1_000_000)), false},
		// :has() visits the comments inside each element for each one it is tried on (24 seconds)
		{"control: two :has()", nested(200, ":has(:has(.z)) p", ""), true},
		{"exploit: two :has() and comments", nested(200, ":has(:has(.y))", comments(50_000)), false},
		// :contains() copies the 4 MB of text inside each of the 200 elements (3 GiB for each match)
		{"control: a plain selector and text", nested(200, "div p", strings.Repeat("x", 4<<20)), true},
		{"exploit: :contains() and text", nested(200, "div:contains(zz)", strings.Repeat("x", 4<<20)), false},
		// each <b> reads the 2 MB of classes of the <body> as its ancestor (almost 4 minutes)
		{"control: a class of an ancestor", `<html><head><style>.q p{margin:0}</style></head><body class="q"><p>x</p>` +
			strings.Repeat("<b></b>", 4000) + "</body></html>", true},
		{"exploit: a huge class of an ancestor", `<html><head><style>.q b{margin:0}</style></head><body class="` + hugeClass + `"><p>x</p>` +
			strings.Repeat("<b></b>", 4000) + "</body></html>", false},
		// each selector splits the 4 MB attribute (20 seconds)
		{"control: attribute selectors", page(strings.Repeat("[a~=zz],", 200)+"p", `<p a="zz">x</p>`), true},
		{"exploit: attribute selectors and a huge attribute", page(strings.Repeat("[a~=zz],", 200)+"b", `<p a="`+hugeClass+hugeClass+`">x</p>`), false},
		// a regular expression attribute selector runs the expression over the 4 MB attribute (90 seconds)
		{"control: an attribute selector and a huge attribute", page(`p[a*="x"]`, `<p a="`+hugeClass+hugeClass+`">x</p>`), true},
		{"exploit: a regular expression and a huge attribute", page("p[a#=("+strings.Repeat(".*", 1000)+"z)]", `<p a="`+hugeClass+hugeClass+`">x</p>`), false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			start := time.Now()
			got := found(t, tt.html)
			// matching most of the exploits takes over 10 seconds
			if took := time.Since(start); took > 5*time.Second {
				t.Fatalf("took %v, want under 5s", took)
			}
			if tt.control && got["css-margin"] == 0 {
				t.Fatal("the selector did not match")
			}
		})
	}
}

// work returns nodeWork for the selector as cascadia serialises it, or 0 if it does not parse.
func work(selector string, shape docShape) float64 {
	group, err := cascadia.ParseGroup(selector)
	if err != nil {
		return 0
	}

	return nodeWork(group.String(), shape)
}

// The selectors are parsed as cascadia does, so escapes do not hide the steps which search the document.
func TestNodeWork(t *testing.T) {
	shape := docShape{nodes: 10, depth: 20, width: 30}

	for _, tt := range []struct {
		selector string
		want     float64
	}{
		{"p", 1},
		{"div > p", 1},
		{"div > p + a", 30},
		{"div p", 20},
		{"div p a", 190},
		{":has(.z)", 10},
		{`:h\61s(.z)`, 10},
		{":has(:has(.y))", 10 * 20},
		{`:not(:has(.z)) p`, 10 * 20},
		{"a ~ p", 30},
		{"p:nth-child(2) ~ p", 30 * 30},
		{"div p:first-child", 20 * 30},
		{"p:empty", 30},
		{"p[", 0}, // does not parse, so matches nothing
	} {
		if got := work(tt.selector, shape); got != tt.want {
			t.Errorf("nodeWork(%q) = %v, want %v", tt.selector, got, tt.want)
		}
	}

	// more steps than half the depth can not choose more ways than half the depth does
	if got, want := work(strings.Repeat("div ", 50)+"p", shape), work(strings.Repeat("div ", 10)+"p", shape); got != want {
		t.Errorf("50 descendant combinators = %v, want %v as for 10", got, want)
	}

	// what these pseudo-classes cost is not estimated, including when they are hidden with escapes
	for _, selector := range []string{"p:contains(x)", "p:containsOwn(x)", "p:matches(x)", "p:matchesOwn(x)", `p:l\61ng(en)`,
		"input:enabled", "input:disabled", "input:checked", ":not(:contains(x))", "p[a#=(x)]", `p[a#=(x) i]`} {
		if got := work(selector, shape); !math.IsInf(got, 1) {
			t.Errorf("nodeWork(%q) = %v, want +Inf", selector, got)
		}
	}
	// other attribute selectors are estimated (but one whose value has "#=" in it is not, which errs on the safe side)
	for _, selector := range []string{`p[a="x"]`, `p[a*="#"]`, "p#x"} {
		if got := work(selector, shape); math.IsInf(got, 1) || got == 0 {
			t.Errorf("nodeWork(%q) = %v, want a finite estimate", selector, got)
		}
	}
}

// Each step which reads an attribute may read the most attributes and the longest value of any element, each time
// the selector tries an element. A selector without such a step reads none.
func TestNodeWorkAttributes(t *testing.T) {
	shape := docShape{nodes: 10, depth: 20, width: 30, maxClass: 100, maxID: 200, maxAttrs: 300}

	for _, tt := range []struct {
		selector string
		want     float64
	}{
		{"p", 1},
		{"div p", 20},
		{".a", 1 + 100},
		{"p.a.b", 1 + 2*100},
		{`.a\.b`, 1 + 2*100}, // an escaped "." only counts too many
		{"#a", 1 + 200},
		{"[a]", 1 + 300},
		{`[a~="b"]`, 1 + 300},
		{"a:link", 1 + 300},
		{".q b", 20 * (1 + 100)},
		{".a ~ p", 30 * (1 + 100)},
		{"div:has(.z)", 10 * (1 + 100)},
	} {
		if got := work(tt.selector, shape); got != tt.want {
			t.Errorf("nodeWork(%q) = %v, want %v", tt.selector, got, tt.want)
		}
	}
}

func TestMeasureDocument(t *testing.T) {
	for _, tt := range []struct {
		html string
		want docShape
	}{
		// html, head and body are added by the parser
		{"", docShape{nodes: 3, depth: 2, width: 2}},
		{"<p>a</p><p>b</p><p>c<b>d</b></p>", docShape{nodes: 11, depth: 4, width: 3}},
		// the parser refuses more than 512 open elements
		{strings.Repeat("<div>", 500) + "x", docShape{nodes: 504, depth: 502, width: 2}},
		{strings.Repeat("<span></span>", 5000) + "<div><i></i></div>", docShape{nodes: 5005, depth: 4, width: 5001}},
		// comments and text are nodes, and children
		{"<p>a<!--b--><!>c</p>", docShape{nodes: 8, depth: 3, width: 4}},
		// the <p> has 3 attributes
		{`<p class="ab" id="c" x="yz">t</p><b class="abcd"></b>`, docShape{nodes: 6, depth: 3, width: 2,
			maxClass: 3 + 2, maxID: 3 + 1, maxAttrs: 3 + 5}},
	} {
		if got := measureDocument(parseHTML(t, tt.html).Get(0)); got != tt.want {
			t.Errorf("measureDocument(%.40q) = %+v, want %+v", tt.html, got, tt.want)
		}
	}
}

// Every element from the root down which matches is found, in document order, as goquery's Find does.
func TestMatchNodes(t *testing.T) {
	const h = `<!DOCTYPE html><!--c--><html><head><title>t</title></head><body>
<div id="x" class="a"><p>1</p><!--c--><p class="a">2<b>3</b></p>text<b data-x="y">4</b></div>
<table><tr><td><p>5</p></td></tr></table><p></p></body></html>`

	doc := parseHTML(t, h)
	for _, selector := range []string{"p", "div p", ".a", "#x", "p + p", "p ~ b", ":has(b)", "body > *", "[data-x]",
		"p:first-child", "p:empty", "html", "head", "title", "q", "td p", "div > b", ":not(p)"} {
		group, err := cascadia.ParseGroup(selector)
		if err != nil {
			t.Fatalf("%q: %v", selector, err)
		}
		for _, every := range []int{1, 3, 256} {
			got := 0
			if err := matchNodes(context.Background(), doc.Get(0), group[0], time.Now().Add(time.Minute), every, func(n *html.Node) {
				got++
			}); err != nil {
				t.Fatal(err)
			}
			if want := doc.Find(selector).FilterFunction(func(_ int, s *goquery.Selection) bool {
				return s.Nodes[0].Type == html.ElementNode
			}).Length(); got != want {
				t.Errorf("matchNodes(%q) found %d, want %d", selector, got, want)
			}
		}
	}

	sel, _ := cascadia.Parse("p")
	if err := matchNodes(context.Background(), doc.Get(0), sel, time.Now().Add(-time.Second), 1, func(*html.Node) {}); !errors.Is(err, errSelectorsTooCostly) {
		t.Errorf("past the deadline: err = %v, want errSelectorsTooCostly", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := matchNodes(ctx, doc.Get(0), sel, time.Now().Add(time.Minute), 1, func(*html.Node) {}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: err = %v, want context.Canceled", err)
	}
}
