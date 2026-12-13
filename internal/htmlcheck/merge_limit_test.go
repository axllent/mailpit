package htmlcheck

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"testing"
)

// styledBytes returns the total length of the style attributes of the document, and how many elements have one.
func styledBytes(t *testing.T, h string) (int, int) {
	t.Helper()

	doc := parseHTML(t, h)
	if err := mergeInlineCSS(doc); err != nil {
		t.Fatal(err)
	}

	total, styled := 0, 0
	for _, n := range doc.Find("[style]").Nodes {
		for _, a := range n.Attr {
			if a.Key == "style" {
				total += len(a.Val)
				styled++
			}
		}
	}

	return total, styled
}

// The count must be what premailer copies into the elements: each match adds "property:value" plus a separator,
// so with no property repeated on an element it is the length of the styles plus one for each styled element.
// The document uses every kind of rule premailer leaves out, and a sibling selector which only matches once the
// <style> between the two elements is removed, so this fails if premailer and the count drift apart.
func TestMergedStyleBytesMatchesPremailer(t *testing.T) {
	const h = `<html><head>
<style>
.a{color:red;margin:0}
#b{padding:1px !important}
p.c, span{border:0}
a:hover{color:blue}
*{box-sizing:border-box}
div > *{float:none}
input:checked{width:1px}
@media (min-width:1px){p{line-height:1}}
@font-face{font-family:x}
div + p{text-indent:2px}
</style>
<style media="print">p{font-size:99px}</style>
<style data-premailer="ignore">p{font-weight:bold}</style>
</head><body>
<div class="a">x</div><style>em{font-style:normal}</style><p class="c" id="b">y</p>
<span>z</span><a href="#">l</a><em>e</em><input type="checkbox">
</body></html>`

	doc := parseHTML(t, h)
	before, _ := doc.Html()

	got, err := mergedStyleBytes(context.Background(), doc, maxMergedStyleBytes)
	if err != nil {
		t.Fatal(err)
	}

	if after, _ := doc.Html(); after != before {
		t.Fatalf("counting changed the document:\n%s\nwant:\n%s", after, before)
	}

	actual, styled := styledBytes(t, h)
	if actual == 0 {
		t.Fatal("premailer merged nothing, so the test document is wrong")
	}
	if want := actual + styled; got != want {
		t.Fatalf("mergedStyleBytes = %d, want %d (%d bytes of styles on %d elements)", got, want, actual, styled)
	}
}

// One rule matching every element copies the whole stylesheet into each of them. Both documents are within
// maxMergeWork, which is all that limited this before: the control adds less than maxMergedStyleBytes and is
// merged, the exploit adds more and is not, quickly and without the memory merging it would take.
func TestRunCSSTestsMergedStyleLimit(t *testing.T) {
	blockRemoteCSS(t)
	if err := loadJSONData(); err != nil {
		t.Fatal(err)
	}

	build := func(elements, cssBytes int) string {
		var sb strings.Builder
		sb.WriteString("<html><head><style>div{")
		for i := 0; sb.Len() < cssBytes; i++ {
			fmt.Fprintf(&sb, "--p%d:%s;", i, strings.Repeat("v", 40))
		}
		sb.WriteString("}</style></head><body>")
		sb.WriteString(strings.Repeat("<div>x</div>", elements))
		sb.WriteString("</body></html>")

		return sb.String()
	}

	for _, tt := range []struct {
		name       string
		elements   int
		cssBytes   int
		wantMerged bool
	}{
		{"control: under the limit is merged", 50, 4 * 1024, true},
		{"exploit: over the limit is not merged", 50, 24 * 1024, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := build(tt.elements, tt.cssBytes)

			doc := parseHTML(t, h)
			if !mergeWithinBudget(len(doc.Find("*").Nodes), len(collectStyleCSS(doc))) {
				t.Fatal("test input is over maxMergeWork, so it does not test maxMergedStyleBytes")
			}

			var m0, m1 runtime.MemStats
			runtime.GC()
			runtime.ReadMemStats(&m0)
			if _, _, err := runCSSTests(context.Background(), doc); err != nil {
				t.Fatal(err)
			}
			runtime.ReadMemStats(&m1)

			styled := doc.Find("div[style]").Length()
			if merged := styled == tt.elements; merged != tt.wantMerged {
				t.Fatalf("%d of %d elements were merged, want merged = %v", styled, tt.elements, tt.wantMerged)
			}
			if !tt.wantMerged {
				if styled != 0 {
					t.Fatalf("%d elements were merged, want none", styled)
				}
				if mib := (m1.TotalAlloc - m0.TotalAlloc) >> 20; mib > 64 {
					t.Fatalf("refusing to merge allocated %d MiB, want 64 or less", mib)
				}
			}
		})
	}
}

// Counting stops when the request is cancelled, and the <style> elements are put back.
func TestMergedStyleBytesCancelled(t *testing.T) {
	const h = `<html><head><style>p{color:red}</style></head><body><p>x</p><style>em{margin:0}</style></body></html>`

	doc := parseHTML(t, h)
	before, _ := doc.Html()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := mergedStyleBytes(ctx, doc, maxMergedStyleBytes); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if after, _ := doc.Html(); after != before {
		t.Fatalf("the document was not restored:\n%s\nwant:\n%s", after, before)
	}
}
