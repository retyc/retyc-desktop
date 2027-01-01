//go:build !windows

package explorer

// Enable does nothing: the packages install the entries of the file managers on
// Linux, and the application declares its service of the Finder in its
// Info.plist on macOS (spec § 15.3). The setting is not shown there.
func Enable() error { return nil }

// Disable does nothing, see Enable.
func Disable() error { return nil }
