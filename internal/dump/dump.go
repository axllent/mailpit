// Package dump is used to export all messages from mailpit into a directory
package dump

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/axllent/mailpit/config"
	"github.com/axllent/mailpit/internal/logger"
	"github.com/axllent/mailpit/internal/storage"
	"github.com/axllent/mailpit/internal/tools"
	"github.com/axllent/mailpit/server/apiv1"
)

// httpClient bounds each remote request so a slow or hostile --http endpoint
// cannot hang the dump indefinitely.
var httpClient = &http.Client{Timeout: time.Minute}

// maxSummarySize caps the bytes read from the remote messages-summary endpoint
// to prevent a hostile server from exhausting memory via an unbounded response.
const maxSummarySize = 20 * 1024 * 1024 // 20 MiB

// pageSize is the per-request limit when paging through the remote messages
// summary endpoint.
const pageSize = 10000

// maxRemoteMessages caps how many message IDs will be accepted from a remote
// instance, so a hostile server cannot grow the ID map without bound by
// advertising an enormous total and serving endless unique pages.
const maxRemoteMessages = 1000000

var (
	linkRe = regexp.MustCompile(`(?i)^https?:\/\/`)

	// idRe matches a valid Mailpit message ID (alphanumeric or dash, 8–60 chars).
	idRe = regexp.MustCompile(`^[a-zA-Z0-9-]{8,60}$`)

	outDir string

	// Base URL of mailpit instance
	base string

	// URL is the base URL of a remove Mailpit instance
	URL string

	dumpIDs = make(map[string]struct {
		Timestamp time.Time
	})
)

// Sync will sync all messages from the specified database or API to the specified output directory
func Sync(d string) error {

	outDir = filepath.Clean(d)

	if URL != "" {
		if !linkRe.MatchString(URL) {
			return errors.New("invalid URL")
		}

		base = strings.TrimRight(URL, "/") + "/"
	}

	if base == "" && config.Database == "" {
		return errors.New("no database or API URL specified")
	}

	// the messages are for the user only (one which is there already is left as it is)
	if !tools.IsDir(outDir) {
		if err := os.MkdirAll(outDir, 0700); err != nil {
			return err
		}
	}

	if err := loadIDs(); err != nil {
		return err
	}

	if err := saveMessages(); err != nil {
		return err
	}

	return nil
}

// LoadIDs will load all message IDs from the specified database or API
func loadIDs() error {
	if base != "" {
		// remote
		logger.Log().Debugf("Fetching messages summary from %s", base)

		start := 0
		var total uint64
		for {
			data, err := fetchSummaryPage(start)
			if err != nil {
				return err
			}

			if start == 0 {
				total = data.Total
				if total > maxRemoteMessages {
					return fmt.Errorf("remote instance reports %d messages, exceeding the %d message limit", total, maxRemoteMessages)
				}
			}

			added := 0
			for _, m := range data.Messages {
				if _, exists := dumpIDs[m.ID]; !exists {
					added++
				}
				dumpIDs[m.ID] = struct {
					Timestamp time.Time
				}{Timestamp: m.Created}
			}

			logger.Log().Debugf("Fetched messages summary page start=%d size=%d (%d/%d)", start, len(data.Messages), len(dumpIDs), total)

			// stop on empty page to guard against stale/inconsistent Total
			if len(data.Messages) == 0 {
				break
			}

			if uint64(len(dumpIDs)) >= total {
				break
			}

			// a page of only already-seen IDs means the server is not making progress
			if added == 0 {
				return errors.New("remote instance returned no new messages before reaching its reported total")
			}

			if len(dumpIDs) > maxRemoteMessages {
				return fmt.Errorf("remote instance returned more than %d messages", maxRemoteMessages)
			}

			// advance by what was actually returned, as a proxy or server may
			// return fewer messages than requested
			start += len(data.Messages)
		}

		if uint64(len(dumpIDs)) < total {
			logger.Log().Warnf("remote instance reported %d messages but only %d were listed", total, len(dumpIDs))
		}

	} else {
		// make sure the database isn't pruned while open
		config.MaxMessages = 0

		// local database
		if err := storage.InitDB(); err != nil {
			return err
		}

		logger.Log().Debugf("Fetching messages summary from %s", config.Database)

		start := 0
		for {
			page, err := storage.List(start, 0, pageSize)
			if err != nil {
				return err
			}

			for _, m := range page {
				dumpIDs[m.ID] = struct {
					Timestamp time.Time
				}{Timestamp: m.Created}
			}

			if len(page) < pageSize {
				break
			}

			start += pageSize
		}
	}

	if len(dumpIDs) == 0 {
		return errors.New("no messages found")
	}

	return nil
}

// fetchSummaryPage fetches a single page of the remote messages summary,
// starting at the given offset.
func fetchSummaryPage(start int) (*apiv1.MessagesSummary, error) {
	url := base + "api/v1/messages?limit=" + strconv.Itoa(pageSize) + "&start=" + strconv.Itoa(start)
	res, err := httpClient.Get(url)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	if res.StatusCode != http.StatusOK {
		return nil, errors.New("error fetching messages summary: HTTP " + res.Status)
	}

	body, err := io.ReadAll(io.LimitReader(res.Body, maxSummarySize+1))
	if err != nil {
		return nil, err
	}

	if int64(len(body)) > maxSummarySize {
		return nil, errors.New("messages summary exceeds size cap")
	}

	var data apiv1.MessagesSummary
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, err
	}

	return &data, nil
}

func saveMessages() error {
	failed := 0

	for id, m := range dumpIDs {
		if !idRe.MatchString(id) {
			logger.Log().Errorf("skipping message with invalid ID: %q", id)
			failed++
			continue
		}

		out := filepath.Join(outDir, id+".eml")

		// skip if message exists, and report anything else which is there (such as a symlink, which is not followed)
		if fi, err := os.Lstat(out); err == nil {
			if !fi.Mode().IsRegular() {
				logger.Log().Errorf("error writing message %s: %s is there already and is not a file", id, out)
				failed++
			}
			continue
		}

		var b []byte

		limit := int64(config.MaxMessageSize) * 1024 * 1024

		if base != "" {
			res, err := httpClient.Get(base + "api/v1/message/" + id + "/raw")

			if err != nil {
				logger.Log().Errorf("error fetching message %s: %s", id, err.Error())
				failed++
				continue
			}

			if res.StatusCode != http.StatusOK {
				_ = res.Body.Close()
				logger.Log().Errorf("error fetching message %s: HTTP %d", id, res.StatusCode)
				failed++
				continue
			}

			if config.MaxMessageSize > 0 {
				b, err = io.ReadAll(io.LimitReader(res.Body, limit+1))
				_ = res.Body.Close()

				if err != nil {
					logger.Log().Errorf("error fetching message %s: %s", id, err.Error())
					failed++
					continue
				}

				if int64(len(b)) > limit {
					logger.Log().Warnf("message %s exceeds %d MiB size cap, skipping", id, config.MaxMessageSize)
					failed++
					continue
				}
			} else {
				b, err = io.ReadAll(res.Body)
				_ = res.Body.Close()

				if err != nil {
					logger.Log().Errorf("error fetching message %s: %s", id, err.Error())
					failed++
					continue
				}
			}
		} else {
			var err error
			b, err = storage.GetMessageRaw(id)
			if err != nil {
				logger.Log().Errorf("error fetching message %s: %s", id, err.Error())
				failed++
				continue
			}

			if config.MaxMessageSize > 0 && int64(len(b)) > limit {
				logger.Log().Warnf("message %s exceeds %d MiB size cap, skipping", id, config.MaxMessageSize)
				failed++
				continue
			}
		}

		saved, err := writeNewFile(out, b)
		if err != nil {
			logger.Log().Errorf("error writing message %s: %s", id, err.Error())
			failed++
			continue
		}
		if !saved {
			// it was saved in the meantime
			continue
		}

		_ = os.Chtimes(out, m.Timestamp, m.Timestamp)

		logger.Log().Debugf("Saved message %s to %s", id, out)
	}

	if failed > 0 {
		return fmt.Errorf("%d of %d messages could not be saved", failed, len(dumpIDs))
	}

	return nil
}

// writeNewFile writes b to a file at path which it creates, readable by the user only. It never writes to what is
// there already, nor follows a symlink (which whoever can write to the directory could have put there for another
// file of the user's): it returns false if a file is there (saved by another run), and an error for anything else.
// A file which can not be written in full is removed, so it is not skipped as saved next time.
func writeNewFile(path string, b []byte) (bool, error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600) // #nosec G304 -- the path is the output directory and a checked message ID
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			if fi, lerr := os.Lstat(path); lerr == nil && fi.Mode().IsRegular() {
				return false, nil
			}
			return false, fmt.Errorf("%s is there already and is not a file", path)
		}
		return false, err
	}

	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(path)
		return false, err
	}

	return true, nil
}
