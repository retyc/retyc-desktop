//go:build !windows

package settings

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrivateSpoolDir(t *testing.T) {
	// A shared directory, with the spool file of a running retyc-cli.
	shared := t.TempDir()
	if err := os.Chmod(shared, 0o777); err != nil { //nolint:gosec // G302: what the test is about
		t.Fatal(err)
	}
	other := filepath.Join(shared, "retyc-spool-1")
	write(t, other, "x")
	own := PrivateSpoolDir(shared)
	if filepath.Dir(own) != shared {
		t.Fatalf("PrivateSpoolDir = %s", own)
	}
	check := func() {
		t.Helper()
		if err := CheckSpoolDir(own); err != nil {
			t.Fatal(err)
		}
		if fi, err := os.Stat(own); err != nil || fi.Mode().Perm() != 0o700 {
			t.Fatalf("mode %v, %v", fi.Mode(), err)
		}
	}
	check()
	if err := os.Chmod(own, 0o755); err != nil { //nolint:gosec // G302: to be tightened
		t.Fatal(err)
	}
	check()

	write(t, filepath.Join(own, "retyc-spool-2"), "plaintext")
	if n := PurgeSpool(own); n != 1 {
		t.Fatalf("PurgeSpool = %d", n)
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatal("the spool file of another program is gone")
	}
}

func TestSpoolDirBehindALink(t *testing.T) {
	target := t.TempDir()
	write(t, filepath.Join(target, "retyc-spool-1"), "x")
	own := PrivateSpoolDir(t.TempDir())
	if err := os.Symlink(target, own); err != nil {
		t.Fatal(err)
	}
	if err := CheckSpoolDir(own); !errors.Is(err, ErrSpoolDir) {
		t.Fatalf("CheckSpoolDir of a link = %v", err)
	}
	if n := PurgeSpool(own); n != 0 {
		t.Fatalf("PurgeSpool through a link = %d", n)
	}
}

func TestSpoolDirOfAnotherAccount(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root owns /")
	}
	// /usr is not writable either: the refusal must come from its owner.
	err := CheckSpoolDir("/usr")
	if !errors.Is(err, ErrSpoolDir) || !strings.Contains(err.Error(), "owned by another account") {
		t.Fatalf("CheckSpoolDir of a directory of root = %v", err)
	}
}

func TestCheckClosed(t *testing.T) {
	dir := t.TempDir()
	for mode, closed := range map[os.FileMode]bool{0o700: true, 0o750: false, 0o701: false} {
		if err := os.Chmod(dir, mode); err != nil {
			t.Fatal(err)
		}
		if err := checkClosed(dir); (err == nil) != closed {
			t.Errorf("mode %v: %v, want closed: %t", mode, err, closed)
		}
	}
}
