//go:build !windows

package tools

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// Only a regular file or directory was left alone, so anything else which could not be dialled was removed: a
// symlink (to a file, a directory, a stale socket or nothing) or a named pipe. They are all left now. The control is
// a stale socket, which is removed.
func TestPrepareSocketLeavesWhatIsNotASocketAlone(t *testing.T) {
	dir := socketDir(t)

	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(dir, "stale.sock")
	ln, err := net.Listen("unix", stale)
	if err != nil {
		t.Fatal(err)
	}
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	_ = ln.Close()

	paths := map[string]func(string) error{
		"symlink to a file":         func(p string) error { return os.Symlink(file, p) },
		"symlink to a directory":    func(p string) error { return os.Symlink(dir, p) },
		"symlink to a stale socket": func(p string) error { return os.Symlink(stale, p) },
		"symlink to nothing":        func(p string) error { return os.Symlink(filepath.Join(dir, "missing"), p) },
		"named pipe":                func(p string) error { return syscall.Mkfifo(p, 0o600) },
	}

	i := 0
	for name, create := range paths {
		i++
		p := filepath.Join(dir, "p"+string(rune('0'+i)))
		if err := create(p); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if err := PrepareSocket(p); err == nil || !strings.Contains(err.Error(), "not a socket") {
			t.Errorf("%s: error %v, want not a socket", name, err)
		}
		if !exists(p) {
			t.Errorf("%s: it was removed", name)
		}
	}
	if !exists(file) || !exists(stale) {
		t.Error("what a symlink points to was removed")
	}

	// control: the stale socket itself is removed
	if err := PrepareSocket(stale); err != nil {
		t.Fatalf("a stale socket: %v", err)
	}
	if exists(stale) {
		t.Error("the stale socket was not removed")
	}
}
