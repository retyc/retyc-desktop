//go:build !windows

package transfer

import (
	"math"
	"os"
	"strconv"
	"syscall"
)

// openFlags refuse a link, and do not wait for the writer of a pipe.
const openFlags = syscall.O_NOFOLLOW | syscall.O_NONBLOCK

// spareFiles are the descriptors left to the rest of the application.
const spareFiles = 256

// corePath names the file behind f rather than path: the core then reads the
// file checked, whatever path names by then.
func corePath(f *os.File, _ string) string {
	return "/dev/fd/" + strconv.FormatUint(uint64(f.Fd()), 10)
}

// maxHeld is how many files may stay open during a send.
func maxHeld() int {
	var l syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &l); err != nil || l.Cur <= spareFiles {
		return 0
	}

	return int(min(l.Cur-spareFiles, math.MaxInt32))
}
