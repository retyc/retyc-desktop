package transfer

import (
	"os"

	"golang.org/x/sys/unix"
)

// volumeKeepsIDs reports whether f is on APFS or HFS+: the other volumes do not
// declare persistent identifiers (getattrlist(2),
// VOL_CAP_FMT_PERSISTENTOBJECTIDS).
func volumeKeepsIDs(f *os.File) bool {
	var st unix.Statfs_t
	if err := unix.Fstatfs(int(f.Fd()), &st); err != nil {
		return false
	}
	name := unix.ByteSliceToString(st.Fstypename[:])

	return name == "apfs" || name == "hfs"
}
