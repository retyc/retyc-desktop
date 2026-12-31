//go:build !windows && !darwin

package transfer

import "os"

// volumeKeepsIDs is true: Linux is for development only.
func volumeKeepsIDs(*os.File) bool { return true }
