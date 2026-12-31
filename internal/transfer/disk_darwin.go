package transfer

import (
	"fmt"
	"math"
	"time"

	"golang.org/x/sys/unix"
)

// freeSpace returns the space left for the user in dir; ok is false when
// unknown.
func freeSpace(dir string) (free uint64, ok bool) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return 0, false
	}
	size := uint64(st.Bsize)
	if size != 0 && st.Bavail > math.MaxUint64/size {
		return math.MaxUint64, true
	}

	return st.Bavail * size, true
}

// markDownloaded puts the file path in quarantine, as browsers do: Gatekeeper
// then checks a program before it runs, and Finder says that it was downloaded.
// The mark holds the date and the name of the agent, no address: it would keep
// the link of the transfer.
func markDownloaded(path string) error {
	return unix.Setxattr(path, quarantineAttr, []byte(quarantine(time.Now())), 0)
}

// markFolder puts the folder path in quarantine: its name may make it a program
// (.app, .prefPane, .workflow).
func markFolder(path string) error { return markDownloaded(path) }

const quarantineAttr = "com.apple.quarantine"

// quarantine is the mark of a file downloaded at now: flags (0x0081, a download
// not opened yet), date, application, and the empty identifier of an event of
// the quarantine database, which would hold the address.
func quarantine(now time.Time) string { return fmt.Sprintf("0081;%08x;Retyc;", now.Unix()) }
