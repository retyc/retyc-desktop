//go:build !windows

package transfer

import (
	"errors"
	"syscall"
)

// isDiskFull reports whether err is a write refused for lack of space.
func isDiskFull(err error) bool {
	return errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT)
}

// isNameRefused reports whether err is about the name of a file, too long or
// already taken, rather than about its folder.
func isNameRefused(err error) bool {
	return errors.Is(err, syscall.ENAMETOOLONG) || errors.Is(err, syscall.EEXIST)
}

// freeSpace returns the space left for the user in dir; ok is false when
// unknown.
func freeSpace(string) (free uint64, ok bool) { return 0, false }

// markDownloaded marks a file as coming from someone else: Windows only.
func markDownloaded(string) error { return nil }
