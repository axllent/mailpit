// Package storage handles all database actions
package storage

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/axllent/mailpit/config"
	"github.com/axllent/mailpit/internal/logger"
	"github.com/klauspost/compress/zstd"
	"github.com/leporo/sqlf"

	// sqlite - https://gitlab.com/cznic/sqlite
	_ "modernc.org/sqlite"

	// rqlite - https://github.com/rqlite/gorqlite | https://rqlite.io/
	_ "github.com/rqlite/gorqlite/stdlib"
)

// dbEpoch is the reference point for lastAction, so that it measures time with the monotonic
// clock, unaffected by changes to the system time.
var dbEpoch = time.Now()

// lastAction records when the database was last used. It is updated by every database
// operation, from any goroutine, so it is safe for concurrent use.
type lastAction struct {
	// nanoseconds since dbEpoch, plus one so that the zero value means it has never been used
	nanos atomic.Int64
}

// touch records that the database has just been used.
func (l *lastAction) touch() {
	l.nanos.Store(int64(time.Since(dbEpoch)) + 1)
}

// since returns how long ago the database was last used, or the largest duration if it has not been.
func (l *lastAction) since() time.Duration {
	n := l.nanos.Load()
	if n == 0 {
		return time.Duration(math.MaxInt64)
	}

	return time.Since(dbEpoch) - time.Duration(n-1)
}

var (
	db           *sql.DB
	sqlDriver    string
	dbLastAction lastAction

	// zstd compression encoder & decoder
	dbEncoder    *zstd.Encoder
	dbDecoder, _ = zstd.NewReader(nil)

	temporaryFiles = []string{}

	// signalOnce makes sure only one goroutine handles the exit signals, however many times InitDB is called
	signalOnce sync.Once

	// background goroutines (the cron job, data migrations and delayed stats broadcasts) use the database
	// and the configuration, so they are stopped, and waited for, before InitDB or Close change them
	bgMu     sync.Mutex
	bgCtx    context.Context
	bgCancel context.CancelFunc
	bgWG     sync.WaitGroup
)

// goBackground runs fn in a goroutine which stopBackground stops and waits for.
func goBackground(fn func(ctx context.Context)) {
	bgMu.Lock()
	defer bgMu.Unlock()

	if bgCtx == nil {
		bgCtx, bgCancel = context.WithCancel(context.Background())
	}

	ctx := bgCtx

	bgWG.Add(1)

	go func() {
		defer bgWG.Done()

		fn(ctx)
	}()
}

// stopBackground stops the goroutines started by goBackground and waits until they have finished. Goroutines
// which are started later are not affected.
func stopBackground() {
	bgMu.Lock()
	cancel := bgCancel
	bgCtx, bgCancel = nil, nil
	bgMu.Unlock()

	if cancel != nil {
		cancel()
	}

	bgWG.Wait()
}

// InitDB will initialise the database
func InitDB() error {
	// anything left running by an earlier call must be finished with the database and configuration
	stopBackground()

	// dbEncoder
	var (
		dsn string
		err error
	)

	if config.Compression > 0 {
		var compression zstd.EncoderLevel
		switch config.Compression {
		case 1:
			compression = zstd.SpeedFastest
		case 2:
			compression = zstd.SpeedDefault
		case 3:
			compression = zstd.SpeedBestCompression
		}
		dbEncoder, err = zstd.NewWriter(nil, zstd.WithEncoderLevel(compression))
		if err != nil {
			return err
		}
		logger.Log().Debugf("[db] storing messages with compression: %s", compression.String())
	} else {
		logger.Log().Debug("[db] storing messages with no compression")
	}

	p := config.Database

	if p == "" {
		// When no path is provided then we create a temporary file, which will get deleted on Close(), SIGINT or
		// SIGTERM. It is in the shared temporary directory, so only this user can read it (SQLite gives its -wal and
		// -shm files the same permissions), as it holds all the mail. It was readable by every user, and as its name
		// could be guessed, a file (or a link) another user made there first would have been used.
		f, err := os.CreateTemp("", "mailpit-*.db")
		if err != nil {
			return fmt.Errorf("[db] %s", err.Error())
		}
		_ = f.Close()
		p = f.Name()
		AddTempFile(p)
		sqlDriver = "sqlite"
		dsn = p
		logger.Log().Debugf("[db] using temporary database: %s", p)
	} else if strings.HasPrefix(p, "http://") || strings.HasPrefix(p, "https://") {
		sqlDriver = "rqlite"
		dsn = p
		logger.Log().Debugf("[db] opening rqlite database %s", p)
	} else {
		p = filepath.Clean(p)
		sqlDriver = "sqlite"
		dsn = fmt.Sprintf("file:%s?cache=shared", p)
		logger.Log().Debugf("[db] opening database %s", p)
	}

	config.Database = p

	if sqlDriver == "sqlite" {
		if !isFile(p) {
			// try create a file to ensure permissions
			f, err := os.Create(p)
			if err != nil {
				return fmt.Errorf("[db] %s", err.Error())
			}
			_ = f.Close()
		}
	}

	db, err = sql.Open(sqlDriver, dsn)
	if err != nil {
		return err
	}

	for i := 1; i < 6; i++ {
		if err := Ping(); err != nil {
			logger.Log().Errorf("[db] %s", err.Error())
			logger.Log().Infof("[db] reconnecting in 5 seconds (attempt %d/5)", i)
			time.Sleep(5 * time.Second)
		} else {
			break
		}
	}

	// prevent "database locked" errors
	// @see https://github.com/mattn/go-sqlite3#faq
	db.SetMaxOpenConns(1)

	if sqlDriver == "sqlite" {
		if config.DisableWAL {
			// disable WAL mode for SQLite, allows NFS mounted DBs
			_, err = db.Exec("PRAGMA journal_mode=DELETE; PRAGMA synchronous=NORMAL;")
		} else {
			// SQLite performance tuning (https://phiresky.github.io/blog/2020/sqlite-performance-tuning/)
			_, err = db.Exec("PRAGMA journal_mode=WAL; PRAGMA synchronous=NORMAL;")
		}
		if err != nil {
			return err
		}
	}

	// create tables if necessary & apply migrations
	if err := dbApplySchemas(); err != nil {
		return err
	}

	LoadTagFilters()

	dbLastAction.touch()

	signalOnce.Do(func() {
		sigs := make(chan os.Signal, 1)
		// catch all signals since not explicitly listing
		// Program that will listen to the SIGINT and SIGTERM
		// SIGINT will listen to CTRL-C.
		// SIGTERM will be caught if kill command executed
		signal.Notify(sigs, os.Interrupt, syscall.SIGTERM)
		// method invoked upon seeing signal
		go func() {
			s := <-sigs
			fmt.Printf("[db] got %s signal, shutting down\n", s)
			Close()
			os.Exit(0)
		}()
	})

	// auto-prune & delete
	goBackground(dbCron)

	goBackground(dataMigrations)

	return nil
}

// Tenant applies an optional prefix to the table name
func tenant(table string) string {
	return fmt.Sprintf("%s%s", config.TenantID, table)
}

// Close will close the database, and delete if temporary
func Close() {
	// on a fatal exit (eg: ports blocked), allow Mailpit to run migration tasks before closing the DB
	time.Sleep(200 * time.Millisecond)

	stopBackground()

	if db != nil {
		if err := db.Close(); err != nil {
			logger.Log().Warn("[db] error closing database, ignoring")
		}
	}

	// allow SQLite to finish closing DB & write WAL logs if local
	time.Sleep(100 * time.Millisecond)

	// delete all temporary files
	deleteTempFiles()
}

// Ping the database connection and return an error if unsuccessful
func Ping() error {
	return db.Ping()
}

// StatsGet returns the total/unread statistics for a mailbox
func StatsGet() MailboxStats {
	var (
		total  = CountTotal()
		unread = CountUnread()
		tags   = GetAllTags()
	)

	dbLastAction.touch()

	return MailboxStats{
		Total:  total,
		Unread: unread,
		Tags:   tags,
	}
}

// CountTotal returns the number of emails in the database
func CountTotal() uint64 {
	var total float64 // use float64 for rqlite compatibility

	_ = sqlf.From(tenant("mailbox")).
		Select("COUNT(*)").To(&total).
		QueryRowAndClose(context.TODO(), db)

	return uint64(total)
}

// CountUnread returns the number of emails in the database that are unread.
func CountUnread() uint64 {
	var total float64 // use float64 for rqlite compatibility

	_ = sqlf.From(tenant("mailbox")).
		Select("COUNT(*)").To(&total).
		Where("Read = ?", 0).
		QueryRowAndClose(context.TODO(), db)

	return uint64(total)
}

// CountUnreadSMS counts captured SMS independently of editable tags.
func CountUnreadSMS() uint64 {
	if !config.EnableSMS {
		return 0
	}
	var total float64
	_ = sqlf.From(tenant("mailbox")).
		Select("COUNT(*)").To(&total).
		Where("Read = 0 AND json_extract(Metadata, '$.SMS') = 1").
		QueryRowAndClose(context.TODO(), db)
	return uint64(total)
}

// CountRead returns the number of emails in the database that are read.
func CountRead() uint64 {
	var total float64 // use float64 for rqlite compatibility

	_ = sqlf.From(tenant("mailbox")).
		Select("COUNT(*)").To(&total).
		Where("Read = ?", 1).
		QueryRowAndClose(context.TODO(), db)

	return uint64(total)
}

// DbSize returns the size of the SQLite database.
func DbSize() uint64 {
	var total sql.NullFloat64 // use float64 for rqlite compatibility

	err := db.QueryRow("SELECT page_count * page_size AS size FROM pragma_page_count(), pragma_page_size()").Scan(&total)

	if err != nil {
		logger.Log().Errorf("[db] %s", err.Error())
	}

	return uint64(total.Float64)
}

// MessageIDExists checks whether a Message-ID exists in the DB
func MessageIDExists(id string) bool {
	var total int

	_ = sqlf.From(tenant("mailbox")).
		Select("COUNT(*)").To(&total).
		Where("MessageID = ?", id).
		QueryRowAndClose(context.TODO(), db)

	return total != 0
}
