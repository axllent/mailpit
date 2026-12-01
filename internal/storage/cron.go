package storage

import (
	"context"
	"database/sql"
	"math"
	"time"

	"github.com/axllent/mailpit/config"
	"github.com/axllent/mailpit/internal/logger"
	"github.com/axllent/mailpit/server/websockets"
	"github.com/leporo/sqlf"
)

// Database cron runs every minute
func dbCron(ctx context.Context) {
	if config.DisableAutoVACUUM {
		if sqlDriver == "rqlite" {
			logger.Log().Warn("[db] disable-auto-vacuum has no effect as rqlite handles vacuuming automatically")
		} else {
			logger.Log().Infof("[db] auto-VACUUM is disabled")
		}
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(60 * time.Second):
		}

		sinceLastDbAction := dbLastAction.since()

		// only run the database has been idle for 5 minutes
		if math.Floor(sinceLastDbAction.Minutes()) == 5 {
			deletedSize := getDeletedSize()

			if deletedSize > 0 {
				total := totalMessagesSize()
				var deletedPercent float64
				if total == 0 {
					deletedPercent = 100
				} else {
					deletedPercent = float64(deletedSize * 100 / total)
				}
				// only vacuum the DB if at least 1% of mail storage size has been deleted
				if !config.DisableAutoVACUUM && deletedPercent >= 1 {
					logger.Log().Info("[db] auto-vacuuming database to reclaim space from deleted messages")
					vacuumDb()
				}
			}
		}

		pruneMessages()
	}
}

// PruneMessages will auto-delete the oldest messages if messages > config.MaxMessages.
// Set config.MaxMessages to 0 to disable.
// maxAgeCutoff returns the Unix timestamp (in milliseconds) before which messages are
// older than the given number of hours. ok is false when hours is not positive, or is
// too large to represent as a time.Duration: an overflowed duration can put the cutoff
// in the future, which would delete every message.
func maxAgeCutoff(now time.Time, hours int) (ts int64, ok bool) {
	if hours <= 0 || int64(hours) > math.MaxInt64/int64(time.Hour) {
		return 0, false
	}

	return now.Add(-time.Duration(hours) * time.Hour).UnixMilli(), true
}

const prunePassLimit = 5000

// pruneBatchSize is how many messages one prune transaction deletes. The database has a single
// connection, and every other query waits while a transaction holds it, so a pass commits in
// batches to let them run in between. It is a variable for the tests.
var pruneBatchSize = 250

type pruneCandidate struct {
	id   string
	size uint64
}

func pruneMessages() {
	if config.MaxMessages < 1 && config.MaxAgeInHours == 0 {
		return
	}

	start := time.Now()

	candidates := []pruneCandidate{}
	seen := make(map[string]bool)

	addCandidates := func(q *sqlf.Stmt) error {
		return q.QueryAndClose(context.TODO(), db, func(row *sql.Rows) {
			var id string
			var size float64 // use float64 for rqlite compatibility

			if err := row.Scan(&id, &size); err != nil {
				logger.Log().Errorf("[db] %s", err.Error())
				return
			}

			if seen[id] {
				return
			}

			seen[id] = true
			candidates = append(candidates, pruneCandidate{id: id, size: uint64(size)})
		})
	}

	// prune using `--max` if set
	if config.MaxMessages > 0 {
		keep := uint64(config.MaxMessages)
		if config.DemoMode {
			keep = 500
		}

		if total := CountTotal(); total > uint64(config.MaxMessages) && total > keep {
			q := sqlf.Select("ID, Size").
				From(tenant("mailbox")).
				OrderBy("Created ASC").
				Limit(min(total-keep, prunePassLimit))

			if err := addCandidates(q); err != nil {
				logger.Log().Errorf("[db] %s", err.Error())
				return
			}
		}
	}

	// prune using `--max-age` if set
	ts, maxAgeOK := maxAgeCutoff(time.Now(), config.MaxAgeInHours)
	if config.MaxAgeInHours > 0 && !maxAgeOK {
		logger.Log().Errorf("[db] max-age of %d hours is out of range, skipping age-based pruning", config.MaxAgeInHours)
	}
	if maxAgeOK {
		q := sqlf.Select("ID, Size").
			From(tenant("mailbox")).
			Where("Created < ?", ts).
			Limit(prunePassLimit)

		if err := addCandidates(q); err != nil {
			logger.Log().Errorf("[db] %s", err.Error())
			return
		}
	}

	deleted := 0
	var prunedSize uint64

	for _, batch := range chunkBy(candidates, pruneBatchSize) {
		ids := make([]string, len(batch))
		for i, c := range batch {
			ids[i] = c.id
		}

		if err := deletePrunedMessages(ids); err != nil {
			logger.Log().Errorf("[db] %s", err.Error())
			break
		}

		for _, c := range batch {
			invalidateEnvelopeCache(c.id)
			prunedSize += c.size
		}

		deleted += len(batch)
	}

	if deleted == 0 {
		return
	}

	if err := pruneUnusedTags(); err != nil {
		logger.Log().Errorf("[db] %s", err.Error())
	}

	addDeletedSize(prunedSize)
	dbLastAction.touch()

	elapsed := time.Since(start)
	logger.Log().Debugf("[db] auto-pruned %d messages in %s", deleted, elapsed)

	logMessagesDeleted(deleted)

	if config.DemoMode {
		vacuumDb()
	}

	websockets.Broadcast("prune", nil)
}

func deletePrunedMessages(ids []string) error {
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}

	// roll back if it fails
	defer func() { _ = tx.Rollback() }()

	// the IDs are deleted in parts, as a statement can only have so many placeholders
	for _, chunk := range chunkBy(ids, maxSQLVariables) {
		args := idArgs(chunk)

		for _, table := range []string{"mailbox_data", "message_tags", "mailbox"} {
			if _, err := tx.Exec(`DELETE FROM `+tenant(table)+` WHERE ID IN `+inPlaceholders(len(chunk)), args...); err != nil { // #nosec
				return err
			}
		}
	}

	return tx.Commit()
}

// Vacuum the database to reclaim space from deleted messages
func vacuumDb() {
	if sqlDriver == "rqlite" {
		// let rqlite handle vacuuming
		return
	}

	start := time.Now()

	// set WAL file checkpoint
	if _, err := db.Exec("PRAGMA wal_checkpoint"); err != nil {
		logger.Log().Errorf("[db] %s", err.Error())
		return
	}

	// vacuum database
	if _, err := db.Exec("VACUUM"); err != nil {
		logger.Log().Errorf("[db] VACUUM: %s", err.Error())
		return
	}

	// truncate WAL file
	if _, err := db.Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		logger.Log().Errorf("[db] %s", err.Error())
		return
	}

	if err := SettingPut("DeletedSize", "0"); err != nil {
		logger.Log().Errorf("[db] %s", err.Error())
	}

	elapsed := time.Since(start)
	logger.Log().Debugf("[db] vacuum completed in %s", elapsed)
}
