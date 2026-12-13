package handlers

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/axllent/mailpit/config"
	"github.com/axllent/mailpit/internal/logger"
	"github.com/axllent/mailpit/internal/storage"
	"github.com/axllent/mailpit/internal/tools"
)

func initProxyTestDB(t *testing.T) {
	t.Helper()
	logger.NoLogging = true
	config.Database = filepath.Join(t.TempDir(), "mailpit.db")
	config.Compression = 0
	config.TenantID = ""
	config.MaxMessages = 0
	if err := storage.InitDB(); err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	t.Cleanup(storage.Close)

	assetsMutex.Lock()
	assets = map[string]MessageAssets{}
	assetsMutex.Unlock()
}

func storeHTMLMessage(t *testing.T, html string) string {
	t.Helper()
	raw := []byte("From: a@example.test\r\nTo: b@example.test\r\nSubject: assets\r\n" +
		"MIME-Version: 1.0\r\nContent-Type: text/html; charset=utf-8\r\n\r\n" + html + "\r\n")
	id, err := storage.Store(&raw, nil)
	if err != nil {
		t.Fatalf("Store: %v", err)
	}
	return id
}

// fillHTMLSlots takes every HTML slot, and returns the function which gives them back.
func fillHTMLSlots(t *testing.T) func() {
	t.Helper()
	var releases []func()
	for {
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		release, err := tools.AcquireHTMLSlot(ctx)
		cancel()
		if err != nil {
			break
		}
		releases = append(releases, release)
	}
	if len(releases) == 0 {
		t.Fatal("no HTML slot could be taken")
	}
	done := false
	free := func() {
		if done {
			return
		}
		done = true
		for _, release := range releases {
			release()
		}
	}
	t.Cleanup(free)
	return free
}

// TestBuildAssetsScansOnlyTheStartOfTheHTML checks that only the first maxAssetScanBytes of the HTML are parsed
// for assets, with an asset (element and CSS url()) on each side of the limit, and the same message with the
// limit past its end as the control.
func TestBuildAssetsScansOnlyTheStartOfTheHTML(t *testing.T) {
	initProxyTestDB(t)

	early := `<img src="https://example.test/early.png"><div style="background:url(https://example.test/early-bg.png)"></div>`
	late := `<img src="https://example.test/late.png"><div style="background:url(https://example.test/late-bg.png)"></div>`
	html := "<html><body>" + early + strings.Repeat("<p>padding</p>", 1000) + late + "</body></html>"
	id := storeHTMLMessage(t, html)

	saved := maxAssetScanBytes
	t.Cleanup(func() { maxAssetScanBytes = saved })

	check := func(limit int, want map[string]bool) {
		t.Helper()
		maxAssetScanBytes = limit
		assetsMutex.Lock()
		delete(assets, id)
		assetsMutex.Unlock()
		for url, expected := range want {
			found, err := hasAsset(t.Context(), id, url)
			if err != nil {
				t.Fatalf("hasAsset(%q): %v", url, err)
			}
			if found != expected {
				t.Errorf("limit %d: hasAsset(%q) = %v, want %v", limit, url, found, expected)
			}
		}
	}

	// exploit: the late assets are past the limit
	check(len(early)+1000, map[string]bool{
		"https://example.test/early.png":    true,
		"https://example.test/early-bg.png": true,
		"https://example.test/late.png":     false,
		"https://example.test/late-bg.png":  false,
	})

	// control: the whole document is within the limit
	check(len(html)+1000, map[string]bool{
		"https://example.test/early.png":    true,
		"https://example.test/early-bg.png": true,
		"https://example.test/late.png":     true,
		"https://example.test/late-bg.png":  true,
	})
}

// TestHasAssetWaitsForAnHTMLSlot checks that the assets of a message are only built holding an HTML slot, and
// that a request which is over stops waiting for one. The control is a message whose assets are built already,
// which needs no slot.
func TestHasAssetWaitsForAnHTMLSlot(t *testing.T) {
	initProxyTestDB(t)
	id := storeHTMLMessage(t, `<img src="https://example.test/a.png">`)
	free := fillHTMLSlots(t)

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if _, err := hasAsset(ctx, id, "https://example.test/a.png"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("building the assets without a slot: err = %v, want %v", err, context.DeadlineExceeded)
	}

	free()
	found, err := hasAsset(t.Context(), id, "https://example.test/a.png")
	if err != nil || !found {
		t.Fatalf("with a slot: found = %v, err = %v", found, err)
	}

	// control: built already, so it needs no slot
	free = fillHTMLSlots(t)
	defer free()
	ctx2, cancel2 := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel2()
	found, err = hasAsset(ctx2, id, "https://example.test/a.png")
	if err != nil || !found {
		t.Fatalf("cached: found = %v, err = %v", found, err)
	}
}

// TestBuildingAssetsDoesNotHoldUpOtherMessages checks that the assets of one message are not built holding
// assetsMutex, which every proxy request (and stylesheet) needs, by holding up the build (all the HTML slots are
// taken) and checking that requests for another message are answered meanwhile.
func TestBuildingAssetsDoesNotHoldUpOtherMessages(t *testing.T) {
	initProxyTestDB(t)
	slow := storeHTMLMessage(t, `<img src="https://example.test/slow.png">`)
	other := storeHTMLMessage(t, `<img src="https://example.test/other.png">`)

	// control: the other message's assets are built before the slots are taken
	if found, err := hasAsset(t.Context(), other, "https://example.test/other.png"); err != nil || !found {
		t.Fatalf("other: found = %v, err = %v", found, err)
	}

	free := fillHTMLSlots(t)

	type result struct {
		found bool
		err   error
	}
	building := make(chan result, 1)
	go func() {
		found, err := hasAsset(context.Background(), slow, "https://example.test/slow.png")
		building <- result{found, err}
	}()

	// let it reach the wait for a slot
	time.Sleep(100 * time.Millisecond)

	answered := make(chan result, 1)
	go func() {
		recordAsset(other, "https://example.test/from-css.png")
		found, err := hasAsset(context.Background(), other, "https://example.test/from-css.png")
		answered <- result{found, err}
	}()

	select {
	case r := <-answered:
		if r.err != nil || !r.found {
			t.Fatalf("other while building: found = %v, err = %v", r.found, r.err)
		}
	case <-time.After(2 * time.Second):
		free()
		<-building
		t.Fatal("a request for another message waited for the assets of one being built")
	}

	select {
	case r := <-building:
		t.Fatalf("assets were built without a slot: found = %v, err = %v", r.found, r.err)
	default:
	}

	free()
	select {
	case r := <-building:
		if r.err != nil || !r.found {
			t.Fatalf("slow: found = %v, err = %v", r.found, r.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the build did not finish once a slot was free")
	}
}
