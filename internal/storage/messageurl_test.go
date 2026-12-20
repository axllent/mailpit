package storage

import (
	"strings"
	"testing"
)

func TestFirstURL(t *testing.T) {
	for _, tc := range []struct{ body, want string }{
		{"Open (https://example.com/a_(b)). Next https://other.test", "https://example.com/a_(b)"},
		{"Never javascript:alert(1) ftp://files.test https://user:password@example.com", ""},
		{"https://example.test/" + strings.Repeat("a", 4096), ""},
		{strings.Repeat(" ", 32750) + "https://example.test/long", ""},
		{"HTTP://example.test/a?x=ABC%2Fa#step", "HTTP://example.test/a?x=ABC%2Fa#step"},
	} {
		if got := firstURL(tc.body); got != tc.want {
			t.Errorf("%.65q: got %q, want %q", tc.body, got, tc.want)
		}
	}
}
