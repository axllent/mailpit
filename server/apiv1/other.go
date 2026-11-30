package apiv1

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/axllent/mailpit/config"
	"github.com/axllent/mailpit/internal/htmlcheck"
	"github.com/axllent/mailpit/internal/linkcheck"
	"github.com/axllent/mailpit/internal/mimeparser"
	"github.com/axllent/mailpit/internal/rspamd"
	"github.com/axllent/mailpit/internal/spamassassin"
	"github.com/axllent/mailpit/internal/storage"
	"github.com/axllent/mailpit/internal/tools"
)

// HTMLCheck returns a summary of the HTML client support
func HTMLCheck(w http.ResponseWriter, r *http.Request) {
	id, ok := resolveMessageID(w, r, r.PathValue("id"))
	if !ok {
		return
	}

	raw, err := storage.GetMessageRaw(id)
	if err != nil {
		fourOFour(w)
		return
	}

	e := bytes.NewReader(raw)

	parser := mimeparser.New()

	msg, err := parser.ReadEnvelope(e)
	if err != nil {
		httpError(w, err.Error())
		return
	}

	if msg.HTML == "" {
		httpError(w, "message does not contain HTML")
		return
	}

	// refuse before waiting for a slot, as the checker parses the whole document several times
	if len(msg.HTML) > htmlcheck.MaxHTMLBytes {
		htmlCheckTooLarge(w)
		return
	}

	release, err := tools.AcquireHTMLSlot(r.Context())
	if err != nil {
		// the client has gone, so there is nobody to send anything to
		return
	}
	checks, err := htmlcheck.RunTests(r.Context(), msg.HTML)
	release()
	if err != nil {
		if errors.Is(err, htmlcheck.ErrHTMLTooLarge) {
			htmlCheckTooLarge(w)
			return
		}
		httpError(w, err.Error())
		return
	}

	w.Header().Add("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(checks); err != nil {
		httpError(w, err.Error())
	}
}

// htmlCheckTooLarge responds that the HTML is too large to be checked
func htmlCheckTooLarge(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusRequestEntityTooLarge)
	_, _ = fmt.Fprintf(w, "The HTML of this message is too large to check (the limit is %d MiB)", htmlcheck.MaxHTMLBytes>>20)
}

// LinkCheck returns a summary of links in the email
func LinkCheck(w http.ResponseWriter, r *http.Request) {
	if config.DemoMode {
		httpError(w, "this functionality has been disabled for demonstration purposes")
		return
	}

	id, ok := resolveMessageID(w, r, r.PathValue("id"))
	if !ok {
		return
	}

	msg, err := storage.GetMessage(id)
	if err != nil {
		fourOFour(w)
		return
	}

	f := r.URL.Query().Get("follow")
	followRedirects := f == "true" || f == "1"

	summary, err := linkcheck.RunTests(r.Context(), msg, followRedirects)
	if err != nil {
		httpError(w, err.Error())
		return
	}

	w.Header().Add("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(summary); err != nil {
		httpError(w, err.Error())
	}
}

// SpamAssassinCheck returns a summary of SpamAssassin results (if enabled)
func SpamAssassinCheck(w http.ResponseWriter, r *http.Request) {
	id, ok := resolveMessageID(w, r, r.PathValue("id"))
	if !ok {
		return
	}

	// the message is only loaded if there is no recent result for it, and the number of
	// messages sent to SpamAssassin at once is limited
	notFound := false
	summary, err := spamassassin.CheckMessage(r.Context(), id, func() ([]byte, error) {
		raw, err := storage.GetMessageRaw(id)
		if err != nil {
			notFound = true
		}

		return raw, err
	})
	if notFound {
		fourOFour(w)
		return
	}
	if err != nil {
		httpError(w, err.Error())
		return
	}

	w.Header().Add("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(summary); err != nil {
		httpError(w, err.Error())
	}
}

// RspamdCheck returns a summary of Rspamd results (if enabled)
func RspamdCheck(w http.ResponseWriter, r *http.Request) {
	id, ok := resolveMessageID(w, r, r.PathValue("id"))
	if !ok {
		return
	}

	// the message is only loaded if there is no recent result for it, and the number of
	// messages sent to Rspamd at once is limited
	notFound := false
	summary, err := rspamd.CheckMessage(r.Context(), id, func() ([]byte, error) {
		raw, err := storage.GetMessageRaw(id)
		if err != nil {
			notFound = true
		}

		return raw, err
	})
	if notFound {
		fourOFour(w)
		return
	}
	if err != nil {
		httpError(w, err.Error())
		return
	}

	w.Header().Add("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(summary); err != nil {
		httpError(w, err.Error())
	}
}
