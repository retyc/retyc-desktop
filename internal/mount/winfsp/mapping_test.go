package winfsp

import (
	"math"
	"testing"
	"time"

	"github.com/retyc/retyc-desktop/internal/mount/fusefs"
)

// windowsConsts are the values cgofuse defines on Windows without cgo
// (fuse/fsop_nocgo_windows.go, v1.6.0), copied: the package cannot import
// cgofuse on Linux. glue_windows.go builds the same table from cgofuse;
// TestErrnoTableComplete checks that every errno of fusefs is in this one
// (the table of glue_windows.go lists them in the same order, to compare by
// eye when an errno is added).
func windowsConsts() *fuseConsts {
	return &fuseConsts{
		errnos: map[fusefs.Errno]int{
			fusefs.EPERM: 1, fusefs.ENOENT: 2, fusefs.EIO: 5, fusefs.EBADF: 9, fusefs.EACCES: 13,
			fusefs.EBUSY: 16, fusefs.EEXIST: 17, fusefs.EXDEV: 18, fusefs.ENOTDIR: 20, fusefs.EISDIR: 21,
			fusefs.EINVAL: 22, fusefs.ENOSPC: 28, fusefs.EROFS: 30, fusefs.ENAMETOOLONG: 38,
			fusefs.ENOTEMPTY: 41, fusefs.ENOTSUP: 129, fusefs.EINTR: 4, fusefs.ENOTCONN: 126,
			fusefs.EMFILE: 24,
		},
		eio:      5,
		oAccMode: 0x3, oRdOnly: 0, oAppend: 0x8, oTrunc: 0x200, oExcl: 0x400,
		sIFDIR: 0o040000, sIFREG: 0o100000,
	}
}

func TestErrnoTableComplete(t *testing.T) {
	c := windowsConsts()
	for e := fusefs.OK + 1; e.String() != "EUNKNOWN"; e++ {
		if _, ok := c.errnos[e]; !ok {
			t.Errorf("%v has no cgofuse value", e)
		}
	}
}

func TestRc(t *testing.T) {
	c := windowsConsts()
	for _, tc := range []struct {
		e    fusefs.Errno
		want int
	}{{fusefs.OK, 0}, {fusefs.ENOENT, -2}, {fusefs.EACCES, -13}, {fusefs.EROFS, -30}, {fusefs.Errno(999), -5}} {
		if got := c.rc(tc.e); got != tc.want {
			t.Errorf("rc(%v) = %d, want %d", tc.e, got, tc.want)
		}
	}
	if c.rcCount(42) != 42 || c.rcCount(-int(fusefs.EBADF)) != -9 {
		t.Error("rcCount")
	}
}

func TestFlags(t *testing.T) {
	c := windowsConsts()
	for _, tc := range []struct {
		in, want int
	}{
		{0, 0},
		{0x2, fusefs.FlagWrite},
		{0x1 | 0x8, fusefs.FlagWrite | fusefs.FlagAppend},
		// What WinFsp asks for a new file.
		{0x100 | 0x400 | 0x2, fusefs.FlagWrite | fusefs.FlagExcl},
		{0x200, fusefs.FlagTrunc},
	} {
		if got := c.flags(tc.in); got != tc.want {
			t.Errorf("flags(%#x) = %#x, want %#x", tc.in, got, tc.want)
		}
	}
}

func TestStatOf(t *testing.T) {
	c := windowsConsts()
	now := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	mtime := now.Add(-time.Hour)
	f := c.statOf(&fusefs.Stat{Perm: 0o700, Size: 1000, Mtime: mtime}, now)
	if f.mode != 0o100700 || f.nlink != 1 || f.size != 1000 || f.blocks != 2 || !f.mtime.Equal(mtime) ||
		!f.btime.Equal(mtime) {
		t.Fatalf("file stat = %+v", f)
	}
	if huge := c.statOf(&fusefs.Stat{Size: math.MaxInt64}, now); huge.blocks != math.MaxInt64/512+1 {
		t.Fatalf("blocks of a huge file = %d", huge.blocks)
	}
	d := c.statOf(&fusefs.Stat{Dir: true, Perm: 0o700}, now)
	if d.mode != 0o040700 || d.nlink != 2 || !d.mtime.Equal(now) {
		t.Fatalf("folder stat = %+v", d)
	}
}
