package storage

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/axllent/mailpit/config"
)

func TestMaxAgeCutoff(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	maxHours := int(math.MaxInt64 / int64(time.Hour))

	tests := []struct {
		name   string
		hours  int
		want   time.Time
		wantOK bool
	}{
		{"disabled", 0, time.Time{}, false},
		{"negative", -1, time.Time{}, false},
		{"one day", 24, now.Add(-24 * time.Hour), true},
		// control: the largest representable age gives a cutoff in the past
		{"largest representable", maxHours, now.Add(-time.Duration(maxHours) * time.Hour), true},
		// one hour more overflowed and put the cutoff in the future, deleting every message
		{"one past largest", maxHours + 1, time.Time{}, false},
		{"999999 days", 999999 * 24, time.Time{}, false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ts, ok := maxAgeCutoff(now, tc.hours)

			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v (ts %d)", ok, tc.wantOK, ts)
			}
			if !ok {
				return
			}
			if ts != tc.want.UnixMilli() {
				t.Errorf("ts = %d, want %d", ts, tc.want.UnixMilli())
			}
			if ts >= now.UnixMilli() {
				t.Errorf("cutoff %s is not in the past", time.UnixMilli(ts).UTC())
			}
		})
	}
}

func remainingIDs(t *testing.T) []string {
	t.Helper()

	rows, err := db.Query(`SELECT ID FROM ` + tenant("mailbox") + ` ORDER BY Created DESC`)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = rows.Close() }()

	ids := []string{}

	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}

		ids = append(ids, id)
	}

	return ids
}

func countRows(t *testing.T, table string) int {
	t.Helper()

	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM ` + tenant(table)).Scan(&n); err != nil {
		t.Fatal(err)
	}

	return n
}

func TestPruneKeepsTheNewestMessages(t *testing.T) {
	setup("")
	t.Cleanup(func() { config.MaxMessages = 0 })

	orig := pruneBatchSize
	pruneBatchSize = 4
	t.Cleanup(func() { pruneBatchSize = orig })

	ids := seedMessages(t, 30, false)

	config.MaxMessages = 10
	pruneMessages()

	if got, want := remainingIDs(t), ids[:10]; !slices.Equal(got, want) {
		t.Errorf("remaining %v, want %v", got, want)
	}

	if got := countRows(t, "mailbox_data"); got != 10 {
		t.Errorf("%d mailbox_data rows are left, want 10", got)
	}
}

// Each batch is its own transaction, so a failing batch keeps the batches before it deleted.
func TestPruneCommitsEachBatch(t *testing.T) {
	setup("")
	t.Cleanup(func() { config.MaxMessages = 0 })

	orig := pruneBatchSize
	pruneBatchSize = 4
	t.Cleanup(func() { pruneBatchSize = orig })

	ids := seedMessages(t, 30, false)

	// the oldest 20 are pruned in batches of 4, and the fourth batch (ids 17 to 14) fails
	if _, err := db.Exec(`CREATE TEMP TRIGGER fail_prune BEFORE DELETE ON ` + tenant("mailbox") + ` WHEN old.ID = '` + ids[15] + `' BEGIN SELECT RAISE(ABORT, 'refused'); END`); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _, _ = db.Exec(`DROP TRIGGER IF EXISTS temp.fail_prune`) })

	config.MaxMessages = 10
	pruneMessages()

	if got, want := remainingIDs(t), ids[:18]; !slices.Equal(got, want) {
		t.Errorf("remaining %v, want %v", got, want)
	}
}
