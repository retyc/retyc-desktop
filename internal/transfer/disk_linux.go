package transfer

import (
	"math"

	"golang.org/x/sys/unix"
)

// freeSpace returns the space left for the user in dir; ok is false when
// unknown.
func freeSpace(dir string) (free uint64, ok bool) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil || st.Frsize <= 0 ||
		st.Blocks == 0 { // a FUSE volume that does not tell
		return 0, false
	}
	size := uint64(st.Frsize)
	if st.Bavail > math.MaxUint64/size {
		return math.MaxUint64, true
	}

	return st.Bavail * size, true
}
