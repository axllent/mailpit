package apiv1

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"runtime"
	"strings"
	"testing"

	"github.com/axllent/mailpit/internal/storage"
)

// mustLinkInlineImages links the inline images of msg, and fails the test if it was refused.
func mustLinkInlineImages(t testing.TB, msg *storage.Message) string {
	t.Helper()

	got, err := linkInlineImages(msg)
	if err != nil {
		t.Fatalf("linkInlineImages: %s", err)
	}

	return got
}

// unlimitedCIDLinkGrowth lifts maxCIDLinkGrowth for the test, for the tests of how long linking takes, which link
// many more references than it allows.
func unlimitedCIDLinkGrowth(t *testing.T) {
	t.Helper()

	orig := maxCIDLinkGrowth
	maxCIDLinkGrowth = math.MaxInt
	t.Cleanup(func() { maxCIDLinkGrowth = orig })
}

// Linking the images may add maxGrowth to the HTML (the control) and no more (the exploit): the address of a part
// is many times longer than "cid:" and its Content-ID, and the HTML can name one as many times as it likes.
func TestRewriteCIDLinksGrowthLimit(t *testing.T) {
	urls := map[string]string{"x": "/api/v1/message/abc/part/1"}
	perRef := len(urls["x"]) - len("cid:x")
	html := strings.Repeat(`<img src=cid:x>`, 100)

	for _, tc := range []struct {
		name      string
		maxGrowth int
		wantErr   bool
	}{
		{"control: exactly the limit", 100 * perRef, false},
		{"exploit: one byte over", 100*perRef - 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := rewriteCIDLinks(html, urls, tc.maxGrowth)
			if gotErr := errors.Is(err, errCIDLinksTooLarge); gotErr != tc.wantErr {
				t.Fatalf("err = %v, want too large = %v", err, tc.wantErr)
			}
			if !tc.wantErr && len(got) != len(html)+100*perRef {
				t.Fatalf("result is %d long, want %d", len(got), len(html)+100*perRef)
			}
		})
	}
}

// storeMessage stores raw and returns its ID.
func storeMessage(t *testing.T, raw string) string {
	t.Helper()

	b := []byte(raw)
	id, err := storage.Store(&b, nil)
	if err != nil {
		t.Fatal(err)
	}

	return id
}

// inlineImageMessage returns a message of HTML naming an inline image refs times, with the image nested depth deep.
func inlineImageMessage(depth, refs int) string {
	var sb strings.Builder
	sb.WriteString("From: a@example.test\r\nTo: b@example.test\r\nSubject: x\r\nMIME-Version: 1.0\r\n" +
		"Content-Type: multipart/related; boundary=\"b0\"\r\n\r\n--b0\r\nContent-Type: text/html; charset=utf-8\r\n\r\n")
	sb.WriteString(strings.Repeat(`<img src=cid:x>`, refs))
	sb.WriteString("\r\n--b0\r\n")
	for d := 1; d < depth; d++ {
		fmt.Fprintf(&sb, "Content-Type: multipart/mixed; boundary=\"b%d\"\r\n\r\n--b%d\r\n", d, d)
	}
	sb.WriteString("Content-Type: image/png\r\nContent-ID: <x>\r\nContent-Disposition: inline\r\n" +
		"Content-Transfer-Encoding: base64\r\n\r\nQUFB\r\n")
	for d := depth - 1; d >= 0; d-- {
		fmt.Fprintf(&sb, "--b%d--\r\n", d)
	}

	return sb.String()
}

// A message naming its inline image a few times is rendered with the image linked (the control), and one naming it
// so many times that linking it would add more than maxCIDLinkGrowth is refused (the exploit), without the memory
// linking it would take: 1 MB of HTML became 69 MB.
func TestViewHTMLRefusesTooManyCIDLinks(t *testing.T) {
	initTestDB(t)

	for _, tc := range []struct {
		name     string
		refs     int
		wantCode int
	}{
		{"control: a few links", 100, http.StatusOK},
		{"exploit: 1 MB of links", 70000, http.StatusRequestEntityTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := storeMessage(t, inlineImageMessage(1, tc.refs))

			var m0, m1 runtime.MemStats
			runtime.GC()
			runtime.ReadMemStats(&m0)
			rr := viewHTML(context.Background(), id, "")
			runtime.ReadMemStats(&m1)

			if rr.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d", rr.Code, tc.wantCode)
			}
			if tc.wantCode == http.StatusOK && strings.Count(rr.Body.String(), "/part/") != tc.refs {
				t.Fatalf("%d links, want %d", strings.Count(rr.Body.String(), "/part/"), tc.refs)
			}
			if tc.wantCode != http.StatusOK {
				if mib := (m1.TotalAlloc - m0.TotalAlloc) >> 20; mib > 64 {
					t.Fatalf("refusing allocated %d MiB, want 64 or less", mib)
				}
			}
		})
	}
}

// The ID of a part is as long as it is nested deep, and is in every link to it. An image nested a few deep is
// linked (the control). One nested 480 deep is past mimeparser.MaxBoundaries, so it is kept in an attachment of
// what is that deep rather than parsed, and no part with a long ID is linked (the exploit).
func TestViewHTMLDeeplyNestedImage(t *testing.T) {
	initTestDB(t)

	for _, tc := range []struct {
		name       string
		depth      int
		wantLinked bool
	}{
		{"control: nested 3 deep", 3, true},
		{"exploit: nested 480 deep", 480, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := inlineImageMessage(tc.depth, 1000)
			id := storeMessage(t, raw)

			rr := viewHTML(context.Background(), id, "")
			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d", rr.Code)
			}

			body := rr.Body.String()
			if linked := strings.Contains(body, "/part/"); linked != tc.wantLinked {
				t.Fatalf("image linked = %v, want %v", linked, tc.wantLinked)
			}
			if len(body) > len(raw)*4 {
				t.Fatalf("the HTML is %d bytes, for a message of %d", len(body), len(raw))
			}
		})
	}
}
