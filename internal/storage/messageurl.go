package storage

import (
	"net/url"
	"regexp"
	"strings"
)

var messageURL = regexp.MustCompile(`(?i)\bhttps?://[^\s<>"\x00-\x1f]+`)

// firstURL uses the same decoded text (including anchor destinations) as search,
// before case folding. Never fetch a link or offer a truncated token for copying.
func firstURL(text string) string {
	const limit = 32 << 10
	window := text[:min(len(text), limit)]
	for _, loc := range messageURL.FindAllStringIndex(window, -1) {
		if loc[1] == limit && len(text) > limit {
			break
		}
		raw := strings.TrimRight(window[loc[0]:loc[1]], ".,;!?'")
		if strings.HasSuffix(raw, ")") && strings.Count(raw, ")") > strings.Count(raw, "(") {
			raw = strings.TrimSuffix(raw, ")")
		}
		if len(raw) > 4096 {
			continue
		}
		if u, err := url.Parse(raw); err == nil && u.Hostname() != "" && u.User == nil {
			return raw
		}
	}
	return ""
}
