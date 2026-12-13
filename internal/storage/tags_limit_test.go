package storage

import (
	"fmt"
	"net/mail"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/axllent/mailpit/config"
	"github.com/axllent/mailpit/internal/tools"
)

func xTagsMessage(to string, tags []string) []byte {
	return []byte("From: a@example.com\r\nTo: " + to + "\r\nSubject: tags\r\nX-Tags: " + strings.Join(tags, ", ") + "\r\n\r\nbody\r\n")
}

func numberedTags(prefix string, n int) []string {
	tags := make([]string, n)
	for i := range tags {
		tags[i] = fmt.Sprintf("%s-%05d", prefix, i)
	}

	return tags
}

func TestUniqueTags(t *testing.T) {
	got := uniqueTags([]string{"Zebra", "apple", "ZEBRA", " Apple ", "!!!", "", "mango"})
	want := []string{"Zebra", "apple", "mango"}

	// the first of each tag is kept, in the order given (unlike sortedUniqueTags)
	if !slices.Equal(got, want) {
		t.Fatalf("uniqueTags = %v, want %v", got, want)
	}

	if got := sortedUniqueTags([]string{"Zebra", "apple", "ZEBRA"}); !slices.Equal(got, []string{"Zebra", "apple"}) {
		t.Fatalf("sortedUniqueTags = %v", got)
	}
}

// A message can have at most MaxTagsPerMessage tags, however many its headers ask for.
func TestMessageTagLimit(t *testing.T) {
	setup("")

	tests := []struct {
		name string
		tags int
		want int
	}{
		{"control: a few tags", 3, 3},
		{"control: exactly the limit", MaxTagsPerMessage, MaxTagsPerMessage},
		{"exploit: one over the limit", MaxTagsPerMessage + 1, MaxTagsPerMessage},
		{"exploit: thousands of tags", 5000, MaxTagsPerMessage},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw := xTagsMessage("x@example.com", numberedTags("tag", tt.tags))

			id, err := Store(&raw, nil)
			if err != nil {
				t.Fatal(err)
			}

			stored := getMessageTags(id)
			if len(stored) != tt.want {
				t.Fatalf("%d tags requested, %d stored, want %d", tt.tags, len(stored), tt.want)
			}
			if !slices.IsSorted(stored) {
				t.Fatal("the stored tags are not sorted")
			}
		})
	}
}

// When there are too many tags, the ones from the most trusted source are kept. Here the username
// and the plus-address tag sort after every X-Tags entry, so a limit applied after sorting would
// drop them.
func TestMessageTagLimitKeepsHigherPriorityTags(t *testing.T) {
	setup("")

	orig := config.TagsUsername
	config.TagsUsername = true
	t.Cleanup(func() { config.TagsUsername = orig })

	username := "zz-user"
	raw := xTagsMessage("dev+zz-plus@example.com", numberedTags("aa", 300))

	id, err := Store(&raw, &username)
	if err != nil {
		t.Fatal(err)
	}

	stored := getMessageTags(id)
	if len(stored) != MaxTagsPerMessage {
		t.Fatalf("%d tags stored, want %d", len(stored), MaxTagsPerMessage)
	}
	for _, want := range []string{"zz-user", "zz-plus"} {
		if !slices.Contains(stored, want) {
			t.Errorf("the tag %q was displaced by X-Tags entries, stored: %v", want, stored)
		}
	}

	// control: with only a few X-Tags, nothing is lost
	raw = xTagsMessage("dev+zz-plus@example.com", numberedTags("aa", 3))
	id, err = Store(&raw, &username)
	if err != nil {
		t.Fatal(err)
	}
	if got := getMessageTags(id); len(got) != 5 {
		t.Fatalf("expected 5 tags (3 X-Tags, the plus-address and the username), got %v", got)
	}
}

// The tags the API sets replace all of a message's tags, so asking for too many is an error
// rather than a silent truncation.
func TestSetMessageTagsLimit(t *testing.T) {
	setup("")

	raw := xTagsMessage("x@example.com", nil)
	id, err := Store(&raw, nil)
	if err != nil {
		t.Fatal(err)
	}

	// control
	if _, err := SetMessageTags(id, numberedTags("api", MaxTagsPerMessage)); err != nil {
		t.Fatalf("setting %d tags: %v", MaxTagsPerMessage, err)
	}
	if got := len(getMessageTags(id)); got != MaxTagsPerMessage {
		t.Fatalf("%d tags set", got)
	}

	// exploit
	if _, err := SetMessageTags(id, numberedTags("api", MaxTagsPerMessage+1)); err == nil {
		t.Fatalf("setting %d tags did not fail", MaxTagsPerMessage+1)
	}
	// and the message is left as it was
	if got := len(getMessageTags(id)); got != MaxTagsPerMessage {
		t.Fatalf("a failed request changed the tags, %d now set", got)
	}

	// duplicates and invalid tags are not counted
	many := append(numberedTags("api", MaxTagsPerMessage), numberedTags("api", MaxTagsPerMessage)...)
	many = append(many, "!!!", "", strings.ToUpper(many[0]))
	if _, err := SetMessageTags(id, many); err != nil {
		t.Fatalf("duplicates and invalid tags counted towards the limit: %v", err)
	}
}

// An X-Tags header is split only as far as the entries which are looked at. It used to be split in full before the
// rest were dropped, which for a header of millions of commas made a slice of millions of entries (the size of which
// shows in its capacity). Headers with up to maxRawTags entries (the controls) give all of them, as before.
func TestXTagsFromHeader(t *testing.T) {
	huge := strings.Repeat(",", 2_000_000)
	got := xTagsFromHeader("a," + huge)
	if len(got) != maxRawTags || cap(got) > maxRawTags+1 {
		t.Fatalf("a header of 2,000,000 entries: %d entries with room for %d, want %d with room for no more than %d",
			len(got), cap(got), maxRawTags, maxRawTags+1)
	}
	if got[0] != "a" {
		t.Fatalf("the first entry is %q", got[0])
	}

	for _, n := range []int{1, 3, maxRawTags - 1, maxRawTags, maxRawTags + 1} {
		want := numberedTags("tag", n)
		got := xTagsFromHeader(" " + strings.Join(want, ",") + " ")
		if n > maxRawTags {
			want = want[:maxRawTags]
		}
		if !slices.Equal(got, want) {
			t.Fatalf("%d entries: got %d entries, want %d (first %q, last %q)", n, len(got), len(want), got[0], got[len(got)-1])
		}
	}
}

// Reading and storing a huge X-Tags header must not cost more than the tags that can be kept.
// 60,000 tags took almost 10 seconds to store before the limit.
func TestHugeXTagsHeaderIsCheap(t *testing.T) {
	setup("")

	raw := xTagsMessage("x@example.com", numberedTags("tag", 60000))

	start := time.Now()
	id, err := Store(&raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("storing a message with 60,000 X-Tags took %v", d)
	}
	if got := len(getMessageTags(id)); got != MaxTagsPerMessage {
		t.Fatalf("%d tags stored", got)
	}
}

// Plus-address tags are split only as far as the tags which are looked at, for all the addresses together. An address
// used to be split in full before the rest were dropped, so an address of millions of "+" made (and cleaned) a slice of
// millions of entries. Addresses with up to maxRawTags tags (the controls) give all of them, as before.
func TestTagsFromPlusAddresses(t *testing.T) {
	plus := func(tags []string) *mail.Address {
		return &mail.Address{Address: "dev+" + strings.Join(tags, "+") + "@example.com"}
	}

	t.Run("exploit: an address of 2,000,000 tags", func(t *testing.T) {
		d := Metadata{To: []*mail.Address{{Address: "dev+a" + strings.Repeat("+", 2_000_000) + "@example.com"}}}

		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		got := d.tagsFromPlusAddresses()
		runtime.ReadMemStats(&after)

		if len(got) != maxRawTags || got[0] != tools.SetTagCasing([]string{"a"})[0] {
			t.Fatalf("%d tags, the first %q, want %d", len(got), got[0], maxRawTags)
		}
		// splitting all of it allocated 32 MB for the slice alone
		if alloc := after.TotalAlloc - before.TotalAlloc; alloc > 1<<20 {
			t.Errorf("allocated %d bytes", alloc)
		}
	})

	t.Run("exploit: many addresses", func(t *testing.T) {
		d := Metadata{From: plus([]string{"from"})}
		for i := range maxRawTags * 3 {
			d.To = append(d.To, plus([]string{fmt.Sprintf("to-%05d", i)}))
		}

		got := d.tagsFromPlusAddresses()
		want := tools.SetTagCasing(numberedTags("to", maxRawTags))
		if !slices.Equal(got, want) {
			t.Fatalf("got %d tags (first %q, last %q), want %d", len(got), got[0], got[len(got)-1], len(want))
		}
	})

	for _, n := range []int{1, 3, maxRawTags - 1, maxRawTags, maxRawTags + 1} {
		t.Run(fmt.Sprintf("%d tags", n), func(t *testing.T) {
			// the tags are shared between the addresses, in the order To, Cc, Bcc and From
			all := numberedTags("tag", n)
			parts := [][]string{all[:n/2], all[n/2 : 3*n/4], all[3*n/4 : 7*n/8], all[7*n/8:]}
			d := Metadata{}
			if len(parts[0]) > 0 {
				d.To = []*mail.Address{{Address: "no-tags@example.com"}, plus(parts[0])}
			}
			if len(parts[1]) > 0 {
				d.Cc = []*mail.Address{plus(parts[1])}
			}
			if len(parts[2]) > 0 {
				d.Bcc = []*mail.Address{plus(parts[2])}
			}
			if len(parts[3]) > 0 {
				d.From = plus(parts[3])
			}

			want := all
			if n > maxRawTags {
				want = want[:maxRawTags]
			}
			if got := d.tagsFromPlusAddresses(); !slices.Equal(got, tools.SetTagCasing(want)) {
				t.Fatalf("got %d tags, want %d", len(got), len(want))
			}
		})
	}

	t.Run("no From", func(t *testing.T) {
		d := Metadata{To: []*mail.Address{plus([]string{"a", "b"})}}
		if got := d.tagsFromPlusAddresses(); len(got) != 2 {
			t.Fatalf("got %v", got)
		}
	})
}
