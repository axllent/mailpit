package handlers

import (
	"slices"
	"testing"
)

// TestBuildAssetsSrcset checks that the addresses of responsive images may be proxied. The same cases are tested in
// server/ui-src/utils/screenshotProxyURL.test.js, as both must find the same addresses.
func TestBuildAssetsSrcset(t *testing.T) {
	initProxyTestDB(t)

	for name, tc := range map[string]struct {
		html string
		want []string
	}{
		"single":             {`<img srcset="https://e.test/a.png">`, []string{"https://e.test/a.png"}},
		"sizes":              {`<img srcset="https://e.test/a.png 1x, https://e.test/b.png 2x">`, []string{"https://e.test/a.png", "https://e.test/b.png"}},
		"no space":           {`<img srcset="https://e.test/a.png 1x,https://e.test/b.png 2x">`, []string{"https://e.test/a.png", "https://e.test/b.png"}},
		"first without size": {`<img srcset="https://e.test/a.png, https://e.test/b.png 2x">`, []string{"https://e.test/a.png", "https://e.test/b.png"}},
		"new lines":          {"<img srcset=\"\n\thttps://e.test/a.png 100w,\n\thttps://e.test/b.png 200w\n\">", []string{"https://e.test/a.png", "https://e.test/b.png"}},
		"commas":             {`<img srcset="https://e.test/w_1,h_2/a.png 1x">`, []string{"https://e.test/w_1,h_2/a.png"}},
		"nested address":     {`<img srcset="https://e.test/w_1,https://f.test/a.png 1x">`, []string{"https://e.test/w_1,https://f.test/a.png"}},
		"picture":            {`<picture><source srcset="https://e.test/a.png"><img src="https://e.test/b.png"></picture>`, []string{"https://e.test/b.png", "https://e.test/a.png"}},
		// controls
		"empty":             {`<img srcset=""><img srcset=" , ">`, []string{}},
		"other protocols":   {`<img srcset="file:///etc/passwd 1x, data:image/png;base64,AAAA 2x, /local.png 3x">`, []string{}},
		"other elements":    {`<a srcset="https://e.test/a.png">x</a>`, []string{}},
		"address in a size": {`<img srcset="https://e.test/a.png https://e.test/b.png">`, []string{"https://e.test/a.png"}},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := buildAssets(storeHTMLMessage(t, "<html><body>"+tc.html+"</body></html>"))
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got.Assets, tc.want) {
				t.Errorf("got %q, want %q", got.Assets, tc.want)
			}
		})
	}
}
