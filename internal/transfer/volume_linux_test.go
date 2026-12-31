package transfer

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestVolumeKeepsIDs(t *testing.T) {
	for dir, magic := range map[string]uint32{"/dev/shm": unix.TMPFS_MAGIC, "/proc": unix.PROC_SUPER_MAGIC} {
		var st unix.Statfs_t
		if err := unix.Statfs(dir, &st); err != nil || uint32(st.Type) != magic { //nolint:gosec // G115: 32 bits
			t.Logf("%s is another volume here", dir)

			continue
		}
		f, err := os.Open(dir) //nolint:gosec // G304: a test
		if err != nil {
			t.Fatal(err)
		}
		if got := volumeKeepsIDs(f); got != (magic == unix.TMPFS_MAGIC) {
			t.Errorf("%s keeps the identities = %t", dir, got)
		}
		_ = f.Close()
	}
	closed, err := os.Create(filepath.Join(t.TempDir(), "a"))
	if err != nil {
		t.Fatal(err)
	}
	_ = closed.Close()
	if volumeKeepsIDs(closed) {
		t.Error("an unknown volume keeps the identities")
	}
}
