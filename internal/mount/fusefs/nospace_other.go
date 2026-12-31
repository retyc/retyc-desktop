//go:build !windows

package fusefs

// diskFull: the core gives vfs.ErrSpoolFull itself.
func diskFull(error) bool { return false }
