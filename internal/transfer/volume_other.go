//go:build !windows && !darwin && !linux

package transfer

import "os"

// volumeKeepsIDs is false: nothing tells here.
func volumeKeepsIDs(*os.File) bool { return false }
