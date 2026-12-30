package storage

import (
	"errors"
	"reflect"
	"testing"

	"github.com/axllent/mailpit/config"
)

// A term which cannot be understood used to be left out of the search, so a search which deleted messages
// deleted more than was asked for, and every message when nothing was left.
func TestSearchTermsAreNotDropped(t *testing.T) {
	setup("")
	defer Close()

	reset := func(t *testing.T) {
		t.Helper()
		_ = DeleteAllMessages()
		seedMessages(t, 5, false)
	}

	// the messages were made now, so a date in 2100 is after all of them and one in 2000 before them
	for _, tc := range []struct {
		name, query, tz string
		left            uint64 // the messages which are left, for a search which is not refused
		err             bool
	}{
		{name: "control: valid before date", query: "before:2100-01-01", left: 0},
		{name: "exploit: invalid before date", query: "before:yesterday", err: true},
		{name: "control: valid after date", query: "after:2000-01-01", left: 0},
		{name: "exploit: invalid after date", query: "after:2024-13-45", err: true},
		{name: "control: valid date with a term", query: "bulk0000001 before:2100-01-01", left: 4},
		{name: "exploit: invalid date with a term", query: "bulk0000001 before:yesterday", err: true},
		{name: "exploit: empty before date with a term", query: "bulk0000001 before:", err: true},
		{name: "exploit: empty after date with a term", query: "bulk0000001 after:", err: true},
		{name: "exploit: empty date excluded with a term", query: "bulk0000001 -before:", err: true},
		{name: "exploit: date with only punctuation", query: "bulk0000001 before:<>", err: true},
		{name: "control: valid date excluded", query: "-before:2000-01-01", left: 0},
		{name: "exploit: invalid date excluded", query: "-before:yesterday", err: true},
		{name: "control: valid time zone", query: "before:2100-01-01", tz: "Pacific/Auckland", left: 0},
		{name: "exploit: invalid time zone", query: "before:2100-01-01", tz: "Not/AZone", err: true},
		{name: "control: subject", query: "subject:subject", left: 0},
		{name: "exploit: empty subject", query: "subject:", err: true},
		{name: "control: to", query: "to:nobody", left: 5},
		{name: "exploit: to with only punctuation", query: "to:<>", err: true},
		{name: "control: message ID excluded", query: "-message-id:nothing", left: 0},
		{name: "exploit: empty message ID excluded", query: "-message-id:", err: true},
		{name: "control: a word", query: "common", left: 0},
		{name: "exploit: only punctuation", query: ",", err: true},
		{name: "control: larger than zero bytes", query: "larger:0", left: 0},
		{name: "control: smaller than zero bytes", query: "smaller:0", left: 5},
		{name: "exploit: invalid larger size", query: "larger:abc", err: true},
		{name: "exploit: unsupported smaller size unit", query: "smaller:1gb", err: true},
		{name: "exploit: empty larger size", query: "larger:", err: true},
		{name: "exploit: empty larger size with a term", query: "bulk0000001 larger:", err: true},
		{name: "exploit: empty smaller size with a term", query: "bulk0000001 smaller:", err: true},
		{name: "exploit: invalid size with a term", query: "bulk0000001 larger:xyz", err: true},
		{name: "exploit: invalid size excluded", query: "-smaller:xyz", err: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reset(t)

			err := DeleteSearch(tc.query, tc.tz)
			if tc.err != (err != nil) {
				t.Fatalf("DeleteSearch(%q, %q) error: %v", tc.query, tc.tz, err)
			}

			want := tc.left
			if tc.err {
				want = 5
			}
			if got := CountTotal(); got != want {
				t.Errorf("DeleteSearch(%q, %q) left %d messages, expected %d", tc.query, tc.tz, got, want)
			}
		})
	}
}

func TestSearchReadStatusNeedsTerms(t *testing.T) {
	setup("")
	defer Close()

	t.Run("control: a word", func(t *testing.T) {
		_ = DeleteAllMessages()
		seedMessages(t, 5, false)

		if err := SetSearchReadStatus("bulk0000001", "", true); err != nil {
			t.Fatal(err)
		}
		if got := CountUnread(); got != 4 {
			t.Errorf("%d unread, expected 4", got)
		}
	})

	t.Run("exploit: only punctuation", func(t *testing.T) {
		_ = DeleteAllMessages()
		seedMessages(t, 5, false)

		if err := SetSearchReadStatus(",", "", true); !errors.Is(err, ErrSearchHasNoTerms) {
			t.Fatalf("error: %v", err)
		}
		if got := CountUnread(); got != 5 {
			t.Errorf("%d unread, expected 5", got)
		}
	})
}

// Listing messages changes nothing, so a search with nothing to search for lists them all, as it did.
func TestSearchListsWithoutTerms(t *testing.T) {
	setup("")
	defer Close()
	_ = DeleteAllMessages()
	seedMessages(t, 5, false)

	for _, q := range []string{",", "subject:"} {
		if _, total, err := Search(q, "", 0, 0, 50); err != nil || total != 5 {
			t.Errorf("Search(%q): %d, %v", q, total, err)
		}
	}

	// a time zone is only used for a date
	if _, total, err := Search("common", "Not/AZone", 0, 0, 50); err != nil || total != 5 {
		t.Errorf("Search with an invalid time zone and no date: %d, %v", total, err)
	}

	if _, _, err := Search("before:yesterday", "", 0, 0, 50); err == nil {
		t.Error("Search with an invalid date: no error")
	}
	if _, err := SearchUnreadCount("before:yesterday", "", 0); err == nil {
		t.Error("SearchUnreadCount with an invalid date: no error")
	}

	// a date and a size are always needed, so a missing one is an error here too
	for _, q := range []string{"before:", "after:", "-before:", "-after:", "larger:", "smaller:", "-larger:", "larger:abc"} {
		if _, _, err := Search(q, "", 0, 0, 50); err == nil {
			t.Errorf("Search(%q): no error", q)
		}
	}
}

// A size of 0 used to be searched for as text, so it matched a message which contains the search itself.
func TestSearchZeroSizeIsNotText(t *testing.T) {
	setup("")
	defer Close()
	_ = DeleteAllMessages()

	msg := []byte("From: from@example.com\r\nTo: to@example.com\r\nSubject: about smaller:0\r\n\r\nHello\r\n")
	if _, err := Store(&msg, nil); err != nil {
		t.Fatal(err)
	}

	for q, want := range map[string]int{
		"about":      1, // control: the message is found by its text
		"smaller:1m": 1, // control: a size which is not 0
		"smaller:0":  0, // no message is smaller than 0 bytes
		"-smaller:0": 1,
	} {
		if _, total, err := Search(q, "", 0, 0, 50); err != nil || total != want {
			t.Errorf("Search(%q): %d results, error %v, want %d", q, total, err, want)
		}
	}
}

// A tag filter is a search which tags what it matches, so one which would match every message is ignored.
func TestTagFiltersNeedTerms(t *testing.T) {
	setup("")
	defer Close()

	orig := config.TagFilters
	t.Cleanup(func() { config.TagFilters = orig; LoadTagFilters() })

	// the type of the filters is not exported, so they are built with reflection
	filters := reflect.MakeSlice(reflect.TypeOf(config.TagFilters), 0, 4)
	for _, f := range []struct{ match, tag string }{
		{"subject:", "empty"},
		{"before:yesterday", "baddate"},
		{"subject:hello", "fine"},
		{"before:2100-01-01", "gooddate"},
	} {
		filter := reflect.New(filters.Type().Elem()).Elem()
		filter.FieldByName("Match").SetString(f.match)
		filter.FieldByName("Tags").Set(reflect.ValueOf([]string{f.tag}))
		filters = reflect.Append(filters, filter)
	}
	reflect.ValueOf(&config.TagFilters).Elem().Set(filters)
	LoadTagFilters()

	got := []string{}
	for _, f := range tagFilters {
		got = append(got, f.Tags...)
	}
	if !reflect.DeepEqual(got, []string{"fine", "gooddate"}) {
		t.Errorf("tag filters: %v", got)
	}
}
