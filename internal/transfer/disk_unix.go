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
