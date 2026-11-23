// Command retyc-desktop is the desktop client for the Retyc platform: an
// agent in the notification area that mounts the user's datarooms as a
// drive (Windows first; see docs/specs).
//
// It takes two arguments: --version prints the version; --autostart is the
// launch at session start (autostart.Flag), which starts without its window.
// Any other argument is ignored: Windows starts the agent with its own ones
// (a notification clicked while it does not run adds -Embedding).
package main

import (
	"fmt"
	"os"

	"github.com/retyc/retyc-desktop/internal/autostart"
	"github.com/retyc/retyc-desktop/internal/buildinfo"
)

func main() {
	for _, arg := range os.Args[1:] {
		if arg == "--version" || arg == "-version" {
			printVersion(buildinfo.Version)

			return
		}
	}
	os.Exit(run(autostart.Requested(os.Args[1:])))
}

// versionLine is what --version prints.
func versionLine(version string) string { return version + "\n" }

// printTo writes the version to f.
func printTo(f *os.File, version string) {
	fmt.Fprint(f, versionLine(version))
}
