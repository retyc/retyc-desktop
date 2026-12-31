package winfsp

import (
	"time"

	"github.com/retyc/retyc-desktop/internal/mount/fusefs"
)

// The translations between fusefs and cgofuse, written against the
// constants of cgofuse given as values (fuseConsts) rather than imported:
// cgofuse needs cgo and the FUSE headers on Linux, so the package imports
// it on Windows only, and this file is what the tests on Linux can reach.
// glue_windows.go builds the constants from cgofuse.

// fuseConsts are the constants of cgofuse the translations use.
type fuseConsts struct {
	// errnos maps every fusefs errno to its cgofuse value; eio is EIO.
	errnos map[fusefs.Errno]int
	eio    int
	// The open flags.
	oAccMode, oRdOnly, oAppend, oTrunc, oExcl int
	// The file types of a mode.
	sIFDIR, sIFREG uint32
}

// rc returns the result cgofuse expects for e: 0, or a negative errno. An
// errno without a value (none: see the test) is EIO.
func (c *fuseConsts) rc(e fusefs.Errno) int {
	if e == fusefs.OK {
		return 0
	}
	if v, ok := c.errnos[e]; ok {
		return -v
	}

	return -c.eio
}

// rcCount is rc for an operation that returns a count or a negative fusefs
// errno (Read, Write).
func (c *fuseConsts) rcCount(n int) int {
	if n < 0 {
		return c.rc(fusefs.Errno(-n))
	}

	return n
}

// flags translates the open flags of cgofuse.
func (c *fuseConsts) flags(f int) int {
	var out int
	if f&c.oAccMode != c.oRdOnly {
		out |= fusefs.FlagWrite
	}
	if f&c.oAppend != 0 {
		out |= fusefs.FlagAppend
	}
	if f&c.oTrunc != 0 {
		out |= fusefs.FlagTrunc
	}
	if f&c.oExcl != 0 {
		out |= fusefs.FlagExcl
	}

	return out
}

// stat is a stat of cgofuse, its times not yet in its Timespec.
type stat struct {
	mode, nlink                uint32
	size, blksize, blocks      int64
	mtime, atime, ctime, btime time.Time
}

// statOf translates the attributes of fusefs. The owner is left to WinFsp:
// the mount is made with uid=-1,gid=-1, which makes every file the mounting
// user's. now is the time of a folder that has none of its own.
func (c *fuseConsts) statOf(st *fusefs.Stat, now time.Time) stat {
	out := stat{mode: c.sIFREG | st.Perm, nlink: 1, size: st.Size, blksize: 4096, blocks: st.Size / 512}
	if st.Size%512 > 0 {
		out.blocks++ // not (size+511)/512, which overflows on an absurd size
	}
	if st.Dir {
		out.mode, out.nlink = c.sIFDIR|st.Perm, 2
	}
	mtime := st.Mtime
	if mtime.IsZero() {
		// A folder has no time of its own at the API (the dataroom roots,
		// a folder just created): the epoch would show 1970 in Explorer.
		mtime = now
	}
	out.mtime, out.atime, out.ctime, out.btime = mtime, mtime, mtime, st.Birthtime
	if out.btime.IsZero() {
		out.btime = mtime
	}

	return out
}
