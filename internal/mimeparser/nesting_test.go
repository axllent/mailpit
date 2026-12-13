package mimeparser

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/jhillyerd/enmime/v2"
)

// nested returns a message of multipart parts nested depth deep, each with a different boundary, around a text part.
func nested(depth int, text string) string {
	var sb strings.Builder
	sb.WriteString("From: a@example.com\r\nTo: b@example.com\r\nSubject: x\r\nMIME-Version: 1.0\r\n")
	for d := range depth {
		fmt.Fprintf(&sb, "Content-Type: multipart/mixed; boundary=\"b%d\"\r\n\r\n--b%d\r\n", d, d)
	}
	sb.WriteString("Content-Type: text/plain\r\n\r\n" + text + "\r\n")
	for d := depth - 1; d >= 0; d-- {
		fmt.Fprintf(&sb, "--b%d--\r\n", d)
	}

	return sb.String()
}

// deepest returns the depth of the part tree under p, and the longest part ID in it.
func deepest(p *enmime.Part) (int, int) {
	depth, id := 0, len(p.PartID)
	for c := p.FirstChild; c != nil; c = c.NextSibling {
		d, i := deepest(c)
		depth, id = max(depth, d), max(id, i)
	}

	return depth + 1, id
}

// A part nested in another is read through the boundary reader of each one around it, so a message took its size
// times its depth to parse, and the ID of a part is as long as its depth. A message with MaxBoundaries different
// boundaries (the control) is parsed as it was. One nested deeper (the exploit) is parsed MaxBoundaries deep, with
// what is deeper kept as the data of a part and a warning about it, so its text is not lost.
func TestNestingIsLimited(t *testing.T) {
	for _, tc := range []struct {
		name      string
		depth     int
		wantDepth int
		wantText  bool
	}{
		{"control: as many boundaries as allowed", MaxBoundaries, MaxBoundaries + 1, true},
		{"exploit: nested 480 deep", 480, MaxBoundaries + 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, err := New().ReadEnvelope(strings.NewReader(nested(tc.depth, "hello")))
			if err != nil {
				t.Fatal(err)
			}

			depth, idLen := deepest(env.Root)
			if depth != tc.wantDepth {
				t.Fatalf("parsed %d deep, want %d", depth, tc.wantDepth)
			}
			if idLen > 2*MaxBoundaries+1 {
				t.Fatalf("a part ID is %d long, want at most %d", idLen, 2*MaxBoundaries+1)
			}

			if got := strings.TrimSpace(env.Text) == "hello"; got != tc.wantText {
				t.Fatalf("text = %q, want it parsed = %v", env.Text, tc.wantText)
			}

			if tc.wantText {
				return
			}

			// the part which is not parsed is an attachment of what is in it (so it can be downloaded), and says why
			var kept *enmime.Part
			for _, p := range env.Attachments {
				if strings.Contains(string(p.Content), "hello") {
					kept = p
				}
			}
			if kept == nil {
				t.Fatal("the part which was not parsed is not an attachment holding its text")
			}
			warned := false
			for _, e := range kept.Errors {
				warned = warned || strings.Contains(e.Error(), "boundary")
			}
			if !warned {
				t.Fatalf("no warning about the boundary which was left out: %v", kept.Errors)
			}
		})
	}
}

// The boundaries are counted for each message, so a parser which is shared (as Mailpit's are) parses every
// message the same, one after another or at once.
func TestBoundariesAreCountedForEachMessage(t *testing.T) {
	p := New()
	msg := nested(MaxBoundaries, "hello")

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 5 {
				env, err := p.ReadEnvelope(strings.NewReader(msg))
				if err != nil {
					t.Error(err)
					return
				}
				if strings.TrimSpace(env.Text) != "hello" {
					t.Errorf("text = %q, want hello", env.Text)
					return
				}
			}
		})
	}
	wg.Wait()
}

// A boundary used again is not counted again: parts with the same boundary as one around them can not have parts
// of their own, so they do not make a message deeper, and enmime parses the same header more than once.
func TestRepeatedBoundariesAreCountedOnce(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("From: a@example.com\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=\"top\"\r\n\r\n")
	// more sibling parts than MaxBoundaries, all with the same boundary
	for i := range MaxBoundaries * 3 {
		fmt.Fprintf(&sb, "--top\r\nContent-Type: multipart/alternative; boundary=\"alt\"\r\n\r\n"+
			"--alt\r\nContent-Type: text/plain\r\n\r\npart %d\r\n--alt--\r\n", i)
	}
	sb.WriteString("--top--\r\n")

	env, err := New().ReadEnvelope(strings.NewReader(sb.String()))
	if err != nil {
		t.Fatal(err)
	}

	n := 0
	for c := env.Root.FirstChild; c != nil; c = c.NextSibling {
		if c.FirstChild == nil {
			t.Fatalf("part %s was not parsed as multipart", c.PartID)
		}
		n++
	}
	if n != MaxBoundaries*3 {
		t.Fatalf("%d parts, want %d", n, MaxBoundaries*3)
	}
}
