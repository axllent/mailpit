package linkcheck

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/axllent/mailpit/internal/storage"
)

var (
	testHTML = `
	<html>
	<head>
		<link rel=stylesheet href="http://remote-host/style.css"></link>
		<script async src="https://www.googletagmanager.com/gtag/js?id=ignored"></script>
	</head>
	<body>
		<div>
			<p><a href="http://example.com">HTTP link</a></p>
			<p><a href="https://example.com">HTTPS link</a></p>
			<p><a href="HTTPS://EXAMPLE.COM">HTTPS link</a></p>
			<p><a href="http://localhost">Localhost link</a> (ignored)</p>
			<p><a href="https://localhost">Localhost link</a> (ignored)</p>
			<p><a href='https://127.0.0.1'>Single quotes link</a> (ignored)</p>
			<p><img src=https://example.com/image.jpg></p>
			<p href="http://invalid-link.com">This should be ignored</p>
			<p><a href="http://link with spaces">Link with spaces</a></p>
			<p><a href="http://example.com/?blaah=yes&amp;test=true">URL-encoded characters</a></p>
		</div>
	</body>
	</html>`

	expectedHTMLLinks = []string{
		"http://example.com",
		"https://example.com",
		"HTTPS://EXAMPLE.COM",
		"http://localhost",
		"https://localhost",
		"https://127.0.0.1",
		"http://link with spaces",
		"http://example.com/?blaah=yes&test=true",
		"http://remote-host/style.css",  // css
		"https://example.com/image.jpg", // images
	}

	testTextLinks = `This is a line with http://example.com https://example.com
		HTTPS://EXAMPLE.COM
		[http://localhost]
		www.google.com < ignored
		|||http://example.com/?some=query-string|||
		// RFC2396 appendix E states angle brackets are recommended for text/plain emails to
		// recognize potential spaces in between the URL
		<https://example.com/ link with spaces>
	`

	expectedTextLinks = []string{
		"http://example.com",
		"https://example.com",
		"HTTPS://EXAMPLE.COM",
		"http://localhost",
		"http://example.com/?some=query-string",
		"https://example.com/ link with spaces",
	}
)

func TestLinkDetection(t *testing.T) {

	t.Log("Testing HTML link detection")

	m := storage.Message{}

	m.Text = testTextLinks
	m.HTML = testHTML

	textC := &linkCollector{seen: make(map[string]bool)}
	extractTextLinks(&m, textC)

	if !reflect.DeepEqual(textC.links, expectedTextLinks) {
		t.Fatalf("Failed to detect text links correctly")
	}

	htmlC := &linkCollector{seen: make(map[string]bool)}
	extractHTMLLinks(&m, htmlC)

	if !reflect.DeepEqual(htmlC.links, expectedHTMLLinks) {
		t.Fatalf("Failed to detect HTML links correctly")
	}
}

func TestLinkLimit(t *testing.T) {
	var html strings.Builder
	html.WriteString("<html><body>")
	for i := range maxUniqueLinks + 50 {
		fmt.Fprintf(&html, `<a href="http://example.com/%d">link</a>`, i)
	}
	html.WriteString("</body></html>")

	var text strings.Builder
	for i := range 100 {
		fmt.Fprintf(&text, " http://text-example.com/%d ", i)
	}

	m := storage.Message{HTML: html.String(), Text: text.String()}

	c := &linkCollector{seen: make(map[string]bool)}
	extractHTMLLinks(&m, c)
	extractTextLinks(&m, c)

	if len(c.links) != maxUniqueLinks {
		t.Fatalf("expected %d links, got %d", maxUniqueLinks, len(c.links))
	}

	for _, l := range c.links {
		if strings.HasPrefix(l, "http://text-example.com/") {
			t.Fatalf("text extractor should not have run once HTML filled the collector, got %q", l)
		}
	}
}

func TestTextLinkAtStart(t *testing.T) {
	tests := map[string][]string{
		"https://example.com/start":                       {"https://example.com/start"},
		"https://example.com/start\nhttp://example.com/2": {"https://example.com/start", "http://example.com/2"},
		"<https://example.com/start link>":                {"https://example.com/start link"},
		"text\nhttps://example.com/line":                  {"https://example.com/line"},
	}

	for text, expected := range tests {
		m := storage.Message{Text: text}
		c := &linkCollector{seen: make(map[string]bool)}
		extractTextLinks(&m, c)

		if !reflect.DeepEqual(c.links, expected) {
			t.Errorf("text %q: expected %v, got %v", text, expected, c.links)
		}
	}
}

// Only an attribute which is an http or https link is checked. One which only had a link in it was checked, and shown
// as a link in the web UI, so a link of another scheme (such as javascript:) with "http://" anywhere in it was
// clickable there. The controls are links in other cases, and with what a browser ignores around them (which is
// removed, so the link which is checked is the one a browser opens).
func TestHTMLLinksMustBeHTTP(t *testing.T) {
	html := `<html><body>
		<a href="javascript:alert(1)//http://example.com/a">exploit</a>
		<a href="JaVaScRiPt:alert(1)//https://example.com/b">exploit</a>
		<a href="java&#x09;script:alert(1)//http://example.com/c">exploit</a>
		<a href=" javascript:alert(1)//http://example.com/d">exploit</a>
		<a href="data:text/html,http://example.com/e">exploit</a>
		<a href="mailto:a@b.test?body=http://example.com/f">exploit</a>
		<img src="x:http://example.com/g">
		<link rel="stylesheet" href="vbscript:http://example.com/h">
		<a href="http://example.com/1">control</a>
		<a href="HTTPS://example.com/2">control</a>
		<a href="  http://example.com/3 ">control</a>
		<a href="&#x0a;https://example.com/4&#x09;">control</a>
		<img src="https://example.com/5.png">
		<link rel="stylesheet" href="https://example.com/6.css">
	</body></html>`

	c := &linkCollector{seen: make(map[string]bool)}
	extractHTMLLinks(&storage.Message{HTML: html}, c)

	want := []string{
		"http://example.com/1",
		"HTTPS://example.com/2",
		"http://example.com/3",
		"https://example.com/4",
		"https://example.com/6.css",
		"https://example.com/5.png",
	}
	if !reflect.DeepEqual(c.links, want) {
		t.Fatalf("links %q, want %q", c.links, want)
	}
}
