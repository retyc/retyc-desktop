package transfer

import (
	"math"
	"os"
)

const openFlags = 0

// corePath is path itself: a file that Go holds open cannot be renamed, deleted
// nor replaced on Windows (no FILE_SHARE_DELETE), nor can the folders above it.
func corePath(_ *os.File, path string) string { return path }

// maxHeld is how many files may stay open during a send.
func maxHeld() int { return math.MaxInt }
