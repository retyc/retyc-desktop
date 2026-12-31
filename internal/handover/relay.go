package handover

// The bounds of what another launch may give. Windows holds a command line in
// 32767 characters: no real launch reaches either of them.
const (
	// maxMessage is the size of a message in bytes: a command line and a
	// folder, where JSON may write a character in 6, of 2 bytes each.
	maxMessage = 1 << 20
	// MaxArgs is how many arguments a command line can hold, each with the
	// space before it.
	MaxArgs = 1 << 14
)

// acceptable reports whether a message of size bytes can be read as a text that
// ends within it. char returns its character i. The size may be odd: Wails
// counts one byte too many.
func acceptable(size uint32, char func(i uint32) uint16) bool {
	return size >= 2 && size <= maxMessage && char(size/2-1) == 0
}
