//go:build !windows && !darwin

package transfer

// markDownloaded marks a file as coming from someone else: Windows and macOS
// only.
func markDownloaded(string) error { return nil }

// markFolder marks a folder as coming from someone else: macOS only.
func markFolder(string) error { return nil }
