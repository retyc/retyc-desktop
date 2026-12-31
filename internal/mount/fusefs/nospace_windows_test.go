package fusefs

import (
	"os"
	"testing"

	"golang.org/x/sys/windows"
)

func TestDiskFullIsNoSpace(t *testing.T) {
	err := &os.PathError{Op: "write", Path: "spool", Err: windows.ERROR_DISK_FULL}
	if e := toErrno(err); e != ENOSPC {
		t.Fatalf("toErrno = %s, want ENOSPC", e)
	}
}
