//go:build !windows

package dump

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A symlink in the output directory with the name of a message was written through, so whoever could write to the
// directory could have any file of the user's overwritten with a message. It is now reported and left as it is.
// The controls are a message which is saved (readable by the user only) and one already saved, which is kept.
func TestSyncDoesNotWriteThroughASymlink(t *testing.T) {
	var hits int64
	srv := newServer(&hits, 3, pager(3, 100), nil)
	defer srv.Close()
	resetState(srv.URL)

	parent := t.TempDir()
	victim := filepath.Join(parent, "victim")
	if err := os.WriteFile(victim, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}

	dir := filepath.Join(parent, "out")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "id00000000.eml")
	if err := os.Symlink(victim, link); err != nil {
		t.Fatal(err)
	}
	kept := filepath.Join(dir, "id00000002.eml")
	if err := os.WriteFile(kept, []byte("saved before"), 0o644); err != nil {
		t.Fatal(err)
	}

	err := Sync(dir)
	if err == nil || !strings.Contains(err.Error(), "1 of 3") {
		t.Errorf("Sync returned %v, want 1 of 3 messages not saved", err)
	}

	// exploit: the link is not followed, and is left
	if b, _ := os.ReadFile(victim); string(b) != "original" {
		t.Errorf("the symlink was written through: the file it points to is %q", b)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the symlink was replaced: %v, %v", fi, err)
	}

	// control: a message is saved, readable by the user only
	fi, err := os.Stat(filepath.Join(dir, "id00000001.eml"))
	if err != nil {
		t.Fatalf("the message was not saved: %v", err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("a saved message has mode %v, want 0600", fi.Mode().Perm())
	}

	// control: a message saved before is kept
	if b, _ := os.ReadFile(kept); string(b) != "saved before" {
		t.Errorf("a message saved before was changed to %q", b)
	}
}

// A directory which is made for the messages is for the user only, as they are. One which is there already is left
// as it is (the control).
func TestSyncMakesAPrivateDirectory(t *testing.T) {
	var hits int64
	srv := newServer(&hits, 1, pager(1, 100), nil)
	defer srv.Close()

	made := filepath.Join(t.TempDir(), "new", "out")
	resetState(srv.URL)
	if err := Sync(made); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(made); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("the directory made has mode %v (%v), want 0700", fi.Mode().Perm(), err)
	}

	existing := t.TempDir()
	if err := os.Chmod(existing, 0o750); err != nil {
		t.Fatal(err)
	}
	resetState(srv.URL)
	if err := Sync(existing); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(existing); err != nil || fi.Mode().Perm() != 0o750 {
		t.Errorf("an existing directory has mode %v (%v), want it left at 0750", fi.Mode().Perm(), err)
	}
}

// writeNewFile is what stops a symlink which is put there after the check (or a file saved by another run in the
// meantime) being written to. The control is a new file.
func TestWriteNewFile(t *testing.T) {
	dir := t.TempDir()
	victim := filepath.Join(dir, "victim")
	if err := os.WriteFile(victim, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}

	// a symlink, to a file and to nothing
	for _, target := range []string{victim, filepath.Join(dir, "missing")} {
		link := filepath.Join(dir, "link-"+filepath.Base(target))
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		if saved, err := writeNewFile(link, []byte("message")); saved || err == nil {
			t.Errorf("symlink to %s: saved %v, err %v, want an error", target, saved, err)
		}
	}
	if b, _ := os.ReadFile(victim); string(b) != "original" {
		t.Errorf("the symlink was written through: %q", b)
	}
	if _, err := os.Lstat(filepath.Join(dir, "missing")); err == nil {
		t.Error("a symlink to nothing made its target")
	}

	// a file which is there already is kept
	if saved, err := writeNewFile(victim, []byte("message")); saved || err != nil {
		t.Errorf("existing file: saved %v, err %v, want neither", saved, err)
	}
	if b, _ := os.ReadFile(victim); string(b) != "original" {
		t.Errorf("an existing file was written to: %q", b)
	}

	// control: a new file
	path := filepath.Join(dir, "new.eml")
	if saved, err := writeNewFile(path, []byte("message")); !saved || err != nil {
		t.Fatalf("new file: saved %v, err %v", saved, err)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("new file: mode %v (%v), want 0600", fi.Mode().Perm(), err)
	}
	if b, _ := os.ReadFile(path); string(b) != "message" {
		t.Errorf("new file has %q", b)
	}
}
