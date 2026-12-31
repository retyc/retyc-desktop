package fusefs

import (
	"errors"

	"golang.org/x/sys/windows"
)

// diskFull reports whether err is the refusal of a full volume, or of a quota.
// The core knows the errors of Unix only, and gives those of Windows as they
// are, without vfs.ErrSpoolFull.
func diskFull(err error) bool {
	return errors.Is(err, windows.ERROR_DISK_FULL) || errors.Is(err, windows.ERROR_HANDLE_DISK_FULL) ||
		errors.Is(err, windows.ERROR_DISK_QUOTA_EXCEEDED)
}
