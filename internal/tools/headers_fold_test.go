package tools

import (
	"bytes"
	"fmt"
	"math/rand"
	"mime"
	"net/mail"
	"strings"
	"testing"
)

func longestLine(b []byte) int {
	longest := 0
	for _, l := range bytes.Split(b, []byte("\r\n")) {
		longest = max(longest, len(l))
	}
	return longest
}

// The Subject was decoded, prefixed, and written on one line, so one which was folded (as a long one must be) gave
// a line of thousands of bytes, over the 998 which RFC 5322 allows, in relayed and forwarded mail. The control is a
// short Subject, which is one line as it was.
func TestPrefixSubjectFoldsALongSubject(t *testing.T) {
	jp := strings.Repeat("日本語のテキスト", 40)
	ascii := strings.TrimSpace(strings.Repeat("a fairly ordinary subject with words ", 60))

	for _, tc := range []struct {
		name, subject, want string
		maxLine             int
	}{
		// encoded-words are 75 bytes at most, after "Subject: "
		{"encoded", strings.ReplaceAll(mime.QEncoding.Encode("utf-8", jp), " ", "\r\n "), "[dev] " + jp, 9 + 75},
		{"ascii", foldEvery(ascii, 8), "[dev] " + ascii, maxFoldedLineLength},
		{"control: short", "hello", "[dev] hello", len("Subject: [dev] hello")},
	} {
		in := []byte("From: a@example.test\r\nSubject: " + tc.subject + "\r\n\r\nbody\r\n")
		out, err := PrefixSubject(in, "[dev]")
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}

		m, err := mail.ReadMessage(bytes.NewReader(out))
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		got, err := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject"))
		if err != nil || got != tc.want {
			t.Errorf("%s: Subject %.80q (%v), want %.80q", tc.name, got, err, tc.want)
		}
		if n := longestLine(out); n > tc.maxLine {
			t.Errorf("%s: a line of %d bytes, want %d at most", tc.name, n, tc.maxLine)
		}
	}
}

// foldEvery folds s before every nth space.
func foldEvery(s string, n int) string {
	words := strings.Split(s, " ")
	var b strings.Builder
	for i, w := range words {
		if i > 0 {
			if i%n == 0 {
				b.WriteString("\r\n")
			}
			b.WriteString(" ")
		}
		b.WriteString(w)
	}
	return b.String()
}

// The Bcc header which is added for the recipients who are not in the headers can have 100 of them. It was one line
// of thousands of bytes. The control is a single recipient.
func TestSetMessageHeaderFoldsALongValue(t *testing.T) {
	for _, n := range []int{100, 1} {
		addrs := make([]string, n)
		for i := range addrs {
			addrs[i] = fmt.Sprintf("recipient-%03d@example.test", i)
		}
		out, err := SetMessageHeader([]byte("From: a@example.test\r\nSubject: x\r\n\r\nbody\r\n"), "Bcc", strings.Join(addrs, ", "))
		if err != nil {
			t.Fatal(err)
		}
		if longest := longestLine(out); longest > maxFoldedLineLength {
			t.Errorf("%d recipients: a line of %d bytes", n, longest)
		}
		m, err := mail.ReadMessage(bytes.NewReader(out))
		if err != nil {
			t.Fatal(err)
		}
		list, err := m.Header.AddressList("Bcc")
		if err != nil || len(list) != n || list[n-1].Address != addrs[n-1] {
			t.Errorf("%d recipients: Bcc is %d addresses (%v)", n, len(list), err)
		}
	}
}

// Folding only puts line breaks before whitespace which is there, so taking them out gives the value back. It does
// not make a line of whitespace only, nor split a word which is too long (as it can not be).
func TestFoldHeader(t *testing.T) {
	rng := rand.New(rand.NewSource(5))
	pieces := []string{" ", "  ", "\t", "a", "word", "=?utf-8?q?=E6=97=A5?=", strings.Repeat("x", 100), "é"}

	for range 20000 {
		var b strings.Builder
		for range rng.Intn(60) {
			b.WriteString(pieces[rng.Intn(len(pieces))])
		}
		value := b.String()

		folded := foldHeader("Subject", value)
		if !strings.HasSuffix(folded, "\r\n") {
			t.Fatalf("%q: no line break at the end: %q", value, folded)
		}
		body := strings.TrimSuffix(folded, "\r\n")
		if unfolded := strings.ReplaceAll(body, "\r\n", ""); unfolded != "Subject: "+value {
			t.Fatalf("%q: unfolded to %q", value, unfolded)
		}

		lines := strings.Split(body, "\r\n")
		if len(lines) > 1 && strings.TrimSpace(strings.TrimPrefix(lines[0], "Subject:")) == "" {
			t.Fatalf("%q: the first line has none of the value: %q", value, folded)
		}
		// a line is only folded where the next piece would not fit on it
		for i := 1; i < len(lines); i++ {
			next := lines[i]
			if end := strings.IndexFunc(strings.TrimLeft(next, " \t"), func(r rune) bool { return r == ' ' || r == '\t' }); end >= 0 {
				next = next[:len(next)-len(strings.TrimLeft(next, " \t"))+end]
			}
			if len(lines[i-1])+len(next) <= maxFoldedLineLength {
				t.Fatalf("%q: folded where %q fitted on %q", value, next, lines[i-1])
			}
		}

		for i, line := range lines {
			if i > 0 && line[0] != ' ' && line[0] != '\t' {
				t.Fatalf("%q: a folded line does not start with whitespace: %q", value, line)
			}
			if i > 0 && strings.TrimLeft(line, " \t") == "" {
				t.Fatalf("%q: a line of whitespace only: %q", value, folded)
			}
			// only a line which is one word (and its whitespace) may be long, and whitespace at the end of the value,
			// which can not be a line of its own, stays on the last
			words := strings.Fields(strings.TrimPrefix(line, "Subject:"))
			if len(strings.TrimRight(line, " \t")) > maxFoldedLineLength && len(words) > 1 {
				t.Fatalf("%q: a line of %d bytes with more than one word: %q", value, len(line), line)
			}
		}
	}

	// control: short values are not folded
	if got := foldHeader("Subject", "hello world"); got != "Subject: hello world\r\n" {
		t.Errorf("got %q", got)
	}
}
