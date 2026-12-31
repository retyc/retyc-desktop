package transfer

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"golang.org/x/sys/unix"
)

func TestMarkDownloaded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.command")
	if err := os.WriteFile(path, []byte("content"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := markDownloaded(path); err != nil {
		t.Fatal(err)
	}
	mark := make([]byte, 256)
	n, err := unix.Getxattr(path, quarantineAttr, mark)
	if err != nil || !regexp.MustCompile(`^0081;[0-9a-f]{8};Retyc;$`).Match(mark[:max(n, 0)]) {
		t.Errorf("quarantine = %q, %v", mark[:max(n, 0)], err)
	}
	folder := filepath.Join(t.TempDir(), "x.app")
	if err := errors.Join(os.Mkdir(folder, 0o700), markFolder(folder)); err != nil {
		t.Fatal(err)
	}
	if n, err := unix.Getxattr(folder, quarantineAttr, mark); err != nil || n == 0 {
		t.Errorf("quarantine of a folder: %d bytes, %v", n, err)
	}
	//nolint:gosec // G304: a file of the test
	if b, err := os.ReadFile(path); err != nil || string(b) != "content" {
		t.Errorf("content = %q, %v", b, err)
	}
}

func TestFreeSpace(t *testing.T) {
	if free, ok := freeSpace(t.TempDir()); !ok || free == 0 {
		t.Errorf("free space = %d, %t", free, ok)
	}
}
