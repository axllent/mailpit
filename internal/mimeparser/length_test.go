package mimeparser

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// chainedWords returns a media type in which each encoded-word decodes into the start of the next one, so
// that enmime decodes only one of them each time it goes over the value.
func chainedWords(size int) string {
	const word = "l1?q?=3D=3F?="
	return "text/plain; a==?" + strings.Repeat(word, size/len(word))
}

// manyParams returns a media type with many different parameters.
func manyParams(size int) string {
	var b strings.Builder
	b.WriteString("text/plain")
	for i := 0; b.Len() < size; i++ {
		fmt.Fprintf(&b, ";p%d=v", i)
	}
	return b.String()
}

// A long media type is parsed in about the time of a harmless one of the same size. Without the limits the
// exploit cases take from minutes to days, during which no other message is stored.
func TestLongMediaTypesAreParsedQuickly(t *testing.T) {
	const size = 2 << 20

	types := map[string]string{
		"chained encoded-words exploit case":     chainedWords(size),
		"many parameters exploit case":           manyParams(size),
		"chained words below the strict limit":   chainedWords(maxMediaTypeLength - 100),
		"many parameters below the strict limit": manyParams(maxMediaTypeLength - 100),
		"one long parameter control":             "text/plain; a=" + strings.Repeat("y", size),
		"no parameters control":                  "text/plain",
	}

	for name, ctype := range types {
		for _, header := range []string{"Content-Type", "Content-Disposition"} {
			t.Run(name+" "+header, func(t *testing.T) {
				t.Parallel()

				msg := "From: a@example.com\r\n" + header + ": " + ctype + "\r\n\r\nhello\r\n"
				done := make(chan error, 1)
				go func() {
					env, err := New().ReadEnvelope(strings.NewReader(msg))
					if err == nil && env.Root.ContentType != "text/plain" {
						err = fmt.Errorf("content type = %q", env.Root.ContentType)
					}
					done <- err
				}()

				select {
				case err := <-done:
					if err != nil {
						t.Fatal(err)
					}
				case <-time.After(10 * time.Second):
					t.Fatal("still parsing after 10 seconds")
				}
			})
		}
	}
}

// Media types on either side of the limits: what is lost with each, and that nothing else is.
func TestLongMediaTypeParameters(t *testing.T) {
	pad := func(n int) string { return "; pad=" + strings.Repeat("y", n) }

	tests := map[string]struct {
		ctype    string
		wantType string
		wantName string
	}{
		"short control":         {`text/plain; name="a.txt"` + pad(10), "text/plain", "a.txt"},
		"short tolerant":        {`text/plain; name=a b.txt` + pad(10), "text/plain", "a b.txt"},
		"long":                  {`text/plain; name="a.txt"` + pad(maxTolerantLength), "text/plain", "a.txt"},
		"long RFC 2231":         {`text/plain; name*=iso-8859-1''%E9.txt` + pad(maxTolerantLength), "text/plain", "é.txt"},
		"long malformed":        {`text/plain; name=a b.txt` + pad(maxTolerantLength), "text/plain", ""},
		"very long":             {`text/plain; name="a.txt"` + pad(maxMediaTypeLength), "text/plain", ""},
		"very long multipart":   {`Multipart/Mixed; boundary=B` + pad(maxMediaTypeLength), "application/octet-stream", ""},
		"long without type end": {strings.Repeat("y", maxMediaTypeLength+1), "application/octet-stream", ""},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			mtype, params, _, err := ParseMediaType(tc.ctype)
			if err != nil {
				t.Fatal(err)
			}
			if mtype != tc.wantType {
				t.Errorf("media type = %.40q, want %q", mtype, tc.wantType)
			}
			if params["name"] != tc.wantName {
				t.Errorf("name = %q, want %q", params["name"], tc.wantName)
			}
		})
	}
}

// An attachment with a file name longer than the tolerant parser is used for is kept.
func TestLongFileNameIsKept(t *testing.T) {
	want := strings.Repeat("a", 5000) + ".pdf"

	env, err := New().ReadEnvelope(strings.NewReader(message(`attachment; filename="` + want + `"`)))
	if err != nil {
		t.Fatal(err)
	}
	if len(env.Attachments) != 1 || env.Attachments[0].FileName != want {
		t.Fatalf("expected 1 attachment with its file name, got %d", len(env.Attachments))
	}
}

// A multipart message is still parsed with a long media type, and one whose boundary is dropped is kept
// rather than rejected.
func TestLongMultipartIsNotRejected(t *testing.T) {
	for name, tc := range map[string]struct {
		pad  int
		text string
	}{
		"short control": {10, "hi"},
		"long":          {maxTolerantLength, "hi"},
		"very long":     {maxMediaTypeLength, ""},
	} {
		t.Run(name, func(t *testing.T) {
			msg := "From: a@example.com\r\nContent-Type: multipart/mixed; boundary=B; pad=" +
				strings.Repeat("y", tc.pad) + "\r\n\r\n--B\r\nContent-Type: text/plain\r\n\r\nhi\r\n--B--\r\n"

			env, err := New().ReadEnvelope(strings.NewReader(msg))
			if err != nil {
				t.Fatal(err)
			}
			if env.Text != tc.text {
				t.Errorf("Text = %q, want %q", env.Text, tc.text)
			}
			if tc.text == "" && !strings.Contains(string(env.Root.Content), "hi") {
				t.Error("the content was not kept")
			}
		})
	}
}
