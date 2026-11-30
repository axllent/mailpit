package apiv1

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/axllent/mailpit/internal/htmlcheck"
	"github.com/axllent/mailpit/internal/storage"
	"github.com/axllent/mailpit/internal/tools"
)

func htmlCheck(ctx context.Context, id string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/message/"+id+"/html-check", nil).WithContext(ctx)
	req.SetPathValue("id", id)
	rr := httptest.NewRecorder()
	HTMLCheck(rr, req)

	return rr
}

func TestHTMLCheckLimits(t *testing.T) {
	initTestDB(t)

	orig := htmlcheck.MaxHTMLBytes
	t.Cleanup(func() { htmlcheck.MaxHTMLBytes = orig })

	id := storeHTMLEmail(t, viewTestHTML)
	msg, err := storage.GetMessage(id)
	if err != nil {
		t.Fatal(err)
	}
	size := len(msg.HTML)

	// control: exactly at the limit
	htmlcheck.MaxHTMLBytes = size
	rr := htmlCheck(context.Background(), id)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"Total"`) {
		t.Fatalf("at the limit: status %d: %.100q", rr.Code, rr.Body.String())
	}

	// exploit: one byte over
	htmlcheck.MaxHTMLBytes = size - 1

	// it is refused before the slot is requested, so it does not wait for one
	var releases []func()
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
		release, err := tools.AcquireHTMLSlot(ctx)
		cancel()
		if err != nil {
			break
		}
		releases = append(releases, release)
	}
	t.Cleanup(func() {
		for _, r := range releases {
			r()
		}
	})

	start := time.Now()
	rr = htmlCheck(context.Background(), id)
	if rr.Code != http.StatusRequestEntityTooLarge || !strings.Contains(rr.Body.String(), "too large to check") {
		t.Fatalf("over the limit: status %d: %.100q", rr.Code, rr.Body.String())
	}
	if time.Since(start) > time.Second {
		t.Fatal("an oversized document waited for a slot")
	}

	// control: a document within the limit waits for a slot, and stops waiting when the client has gone
	htmlcheck.MaxHTMLBytes = size
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	rr = htmlCheck(ctx, id)
	if rr.Body.Len() != 0 {
		t.Fatalf("a cancelled request got a response: status %d: %.100q", rr.Code, rr.Body.String())
	}
}
