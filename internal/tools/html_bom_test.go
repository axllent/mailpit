package tools

import (
	"context"
	"strings"
	"testing"
	"unicode/utf16"
)

func utf16Bytes(s string, bigEndian bool) string {
	var b []byte
	for _, u := range utf16.Encode([]rune(s)) {
		if bigEndian {
			b = append(b, byte(u>>8), byte(u))
		} else {
			b = append(b, byte(u), byte(u>>8))
		}
	}
	return string(b)
}

// A document which starts with a UTF-16 byte order mark is decoded as UTF-16 by a browser, whatever its charset, so
// a <meta> refresh written in UTF-16 was not seen (it was checked as UTF-8) and was followed. The byte order mark is
// replaced, so it is decoded as UTF-8 as well. The controls are a UTF-8 byte order mark, and the same bytes later in
// the document, where a browser does not look for one, which are left as they were.
func TestStripHTMLRedirectsUTF16ByteOrderMark(t *testing.T) {
	doc := `<html><head><meta http-equiv="refresh" content="0;url=https://evil.test/"></head><body>x</body></html>`

	for _, tc := range []struct {
		name, in, want string
	}{
		{"UTF-16LE", "\xff\xfe" + utf16Bytes(doc, false), "��" + utf16Bytes(doc, false)},
		{"UTF-16BE", "\xfe\xff" + utf16Bytes(doc, true), "��" + utf16Bytes(doc, true)},
		// what is left must not be one again
		{"two of them", "\xff\xfe\xff\xfe" + utf16Bytes(doc, false), "��\xff\xfe" + utf16Bytes(doc, false)},
		{"control: UTF-8", "\xef\xbb\xbf<html><body>x</body></html>", "\xef\xbb\xbf<html><body>x</body></html>"},
		{"control: not at the start", "<html><body>\xff\xfe x</body></html>", "<html><body>\xff\xfe x</body></html>"},
		{"control: none", "<html><body>x</body></html>", "<html><body>x</body></html>"},
	} {
		got, err := StripHTMLRedirects(context.Background(), tc.in)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got != tc.want {
			t.Errorf("%s: got %.40q, want %.40q", tc.name, got, tc.want)
		}
		if strings.HasPrefix(got, "\xff\xfe") || strings.HasPrefix(got, "\xfe\xff") {
			t.Errorf("%s: starts with a UTF-16 byte order mark: %.20q", tc.name, got)
		}
	}
}
