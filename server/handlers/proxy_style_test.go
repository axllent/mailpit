package handlers

import (
	"slices"
	"testing"
)

// TestBuildAssetsStyleAttributes checks that the addresses in style attributes may be proxied as the browser sees
// them, which is after the HTML entities are decoded.
func TestBuildAssetsStyleAttributes(t *testing.T) {
	initProxyTestDB(t)

	for name, tc := range map[string]struct {
		html    string
		allowed string
	}{
		"unquoted":         {`<p style="background:url(https://e.test/a.png)">`, "https://e.test/a.png"},
		"single quotes":    {`<p style="background:url('https://e.test/a.png')">`, "https://e.test/a.png"},
		"double quotes":    {`<p style='background:url("https://e.test/a.png")'>`, "https://e.test/a.png"},
		"encoded quotes":   {`<p style="background:url(&quot;https://e.test/a.png&quot;)">`, "https://e.test/a.png"},
		"encoded address":  {`<p style="background:url(https://e.test/a.png?a=1&amp;copy=2)">`, "https://e.test/a.png?a=1&copy=2"},
		"case insensitive": {`<p style="background:URL(https://e.test/a.png)">`, "https://e.test/a.png"},
		// controls
		"other protocol":  {`<p style="background:url(&quot;file:///etc/passwd&quot;)">`, ""},
		"other attribute": {`<p title="url(&quot;https://e.test/a.png&quot;)">`, ""},
		"not a url()":     {`<p style="content:&quot;https://e.test/a.png&quot;">`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := buildAssets(storeHTMLMessage(t, "<html><body>"+tc.html+"x</p></body></html>"))
			if err != nil {
				t.Fatal(err)
			}
			if tc.allowed == "" {
				if len(got.Assets) != 0 {
					t.Errorf("got %q, want none", got.Assets)
				}
			} else if !slices.Contains(got.Assets, tc.allowed) {
				t.Errorf("got %q, want %q", got.Assets, tc.allowed)
			}
		})
	}
}
