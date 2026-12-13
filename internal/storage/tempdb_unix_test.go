//go:build !windows

package storage

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/axllent/mailpit/config"
)

// The temporary database (used when no database is set) is only readable by the user Mailpit runs as. It was made
// with the permissions of the umask (usually readable by every user) in the shared temporary directory, so other
// users of the machine could read all the mail. A database at a path which is set is made as it was (the control).
func TestTemporaryDatabaseIsPrivate(t *testing.T) {
	old := syscall.Umask(0o002)
	t.Cleanup(func() { syscall.Umask(old); setup("") })

	open := func(t *testing.T, database string) string {
		t.Helper()

		stopBackground()
		Close()
		config.Database = database
		config.TenantID = ""
		if err := InitDB(); err != nil {
			t.Fatal(err)
		}

		// a message is stored, so the -wal and -shm files are made
		b := []byte("From: a@b.test\r\nTo: c@d.test\r\nSubject: private\r\n\r\nbody\r\n")
		if _, err := Store(&b, nil); err != nil {
			t.Fatal(err)
		}

		return config.Database
	}

	modes := func(t *testing.T, p string) map[string]os.FileMode {
		t.Helper()

		got := map[string]os.FileMode{}
		for _, f := range []string{p, p + "-wal", p + "-shm"} {
			info, err := os.Stat(f)
			if err != nil {
				t.Fatal(err)
			}
			got[filepath.Base(f)] = info.Mode().Perm()
		}

		return got
	}

	t.Run("exploit: the temporary database", func(t *testing.T) {
		p := open(t, "")
		if !strings.HasPrefix(p, os.TempDir()) || !strings.HasPrefix(filepath.Base(p), "mailpit-") {
			t.Errorf("the temporary database is %s", p)
		}
		for f, mode := range modes(t, p) {
			if mode != 0o600 {
				t.Errorf("%s has mode %o, want 600", f, mode)
			}
		}

		Close()
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("the temporary database was not removed: %v", err)
		}
	})

	t.Run("control: a database which is set", func(t *testing.T) {
		p := open(t, filepath.Join(t.TempDir(), "set.db"))
		for f, mode := range modes(t, p) {
			if mode != 0o664 {
				t.Errorf("%s has mode %o, want 664 (as the umask has it)", f, mode)
			}
		}
		Close()
	})
}
