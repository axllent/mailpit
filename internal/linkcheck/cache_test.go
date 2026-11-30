package linkcheck

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// Exploit shape: far more unique, long URLs than the cache may hold must not grow it.
func TestResultCacheIsBounded(t *testing.T) {
	c := newResultCache()
	long := strings.Repeat("a", maxLinkLength)

	for i := 0; i < resultCacheCap*3; i++ {
		c.put(fmt.Sprintf("http://r%d.invalid/%s", i, long), Link{StatusCode: 0, Status: "no such host"})
		if len(c.entries) > resultCacheCap || c.order.Len() > resultCacheCap {
			t.Fatalf("cache grew to %d entries, cap is %d", len(c.entries), resultCacheCap)
		}
	}

	// the newest result is kept, the oldest was evicted
	if _, ok := c.get(fmt.Sprintf("http://r%d.invalid/%s", resultCacheCap*3-1, long)); !ok {
		t.Fatal("the newest result was not kept")
	}
	if _, ok := c.get("http://r0.invalid/" + long); ok {
		t.Fatal("the oldest result was not evicted")
	}
}

// Control: the same number of repeated URLs is served from the cache, and returns the URL asked for.
func TestResultCacheHitsAndRefresh(t *testing.T) {
	c := newResultCache()
	for i := 0; i < resultCacheCap*3; i++ {
		c.put("http://example.com/same", Link{StatusCode: 200, Status: "OK"})
	}
	if len(c.entries) != 1 || c.order.Len() != 1 {
		t.Fatalf("repeated URL should use one entry, found %d", len(c.entries))
	}
	l, ok := c.get("http://example.com/same")
	if !ok || l.URL != "http://example.com/same" || l.StatusCode != 200 || l.Status != "OK" {
		t.Fatalf("got %+v, %v", l, ok)
	}
	if _, ok := c.get("http://example.com/other"); ok {
		t.Fatal("an uncached URL was returned")
	}
}

func TestResultCacheExpiry(t *testing.T) {
	c := newResultCache()
	c.put("http://old.example.com/", Link{StatusCode: 200, Status: "OK"})
	c.put("http://new.example.com/", Link{StatusCode: 200, Status: "OK"})

	// age the first entry
	c.order.Front().Value.(*cachedResult).expires = time.Now().Add(-time.Second)

	if _, ok := c.get("http://old.example.com/"); ok {
		t.Fatal("an expired result was returned")
	}
	if _, ok := c.get("http://new.example.com/"); !ok {
		t.Fatal("a fresh result was dropped")
	}

	// expired entries are dropped from the front on the next put
	c.order.Front().Value.(*cachedResult).expires = time.Now().Add(-time.Second)
	c.put("http://third.example.com/", Link{StatusCode: 200, Status: "OK"})
	if len(c.entries) != 1 {
		t.Fatalf("expected the expired entry to be swept, found %d", len(c.entries))
	}
}

// Oversized status text is not cached, a normal one is.
func TestResultCacheSkipsLongStatus(t *testing.T) {
	c := newResultCache()
	c.put("http://a.example.com/", Link{Status: strings.Repeat("x", maxCachedStatusLen+1)})
	c.put("http://b.example.com/", Link{Status: strings.Repeat("x", maxCachedStatusLen)})
	if _, ok := c.get("http://a.example.com/"); ok {
		t.Fatal("an oversized status was cached")
	}
	if _, ok := c.get("http://b.example.com/"); !ok {
		t.Fatal("a normal status was not cached")
	}
}
