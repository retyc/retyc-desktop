//go:build !linux

package settings

import (
	"os"
	"runtime"
)

// dataHome returns where the directory of the agent is, and its name:
// %LOCALAPPDATA% on Windows, the user config directory elsewhere.
func dataHome() (base, name string, err error) {
	const dirName = "Retyc"
	if runtime.GOOS == "windows" {
		if base := os.Getenv("LOCALAPPDATA"); base != "" {
			return base, dirName, nil
		}
	}
	base, err = os.UserConfigDir()

	return base, dirName, err
}

// extraPaths returns nothing: Root holds all there is.
func extraPaths(Paths) []string { return nil }
