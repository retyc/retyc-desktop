//go:build !windows && !darwin

package transfer

// freeSpace returns the space left for the user in dir; ok is false when
// unknown.
func freeSpace(string) (free uint64, ok bool) { return 0, false }

// markDownloaded marks a file as coming from someone else: Windows and macOS
// only.
func markDownloaded(string) error { return nil }

// markFolder marks a folder as coming from someone else: macOS only.
func markFolder(string) error { return nil }
