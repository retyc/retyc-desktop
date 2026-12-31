// Command retyc-desktop is the desktop client for the Retyc platform: an
// agent in the notification area (Windows, Linux) or the menu bar (macOS) that
// sends and receives transfers, and may mount the user's datarooms as a drive
// on Windows (see docs/specs).
//
// Its arguments: --version prints the version; --autostart is the launch at
// session start (autostart.Flag), which starts without its window; --send opens
// a transfer with the paths that follow it (transfer.Flag), in the agent that
// already runs if any; --uninstall removes what the agent leaves for the user
// (what it registered in Windows, its login and its files but the settings) and
// exits. Any other argument is ignored: Windows starts the agent with its own
// ones (a notification clicked while it does not run adds -Embedding).
package main

import (
	"fmt"
	"os"

	"github.com/retyc/retyc-desktop/internal/autostart"
	"github.com/retyc/retyc-desktop/internal/buildinfo"
	"github.com/retyc/retyc-desktop/internal/lang"
	"github.com/retyc/retyc-desktop/internal/transfer"
)

func main() {
	lang.Set(lang.System())
	dir, err := os.Getwd()
	if err != nil {
		dir = "" // only a relative path needs it
	}
	options, paths, send := transfer.SplitArgs(os.Args[1:], dir)
	for _, arg := range options {
		switch arg {
		case "--version", "-version":
			printVersion(buildinfo.Version)

			return
		case uninstallFlag:
			os.Exit(uninstall())
		}
	}
	os.Exit(run(launch{hidden: !send && autostart.Requested(options), send: send, paths: paths, dir: dir}))
}

// uninstallFlag is the argument the uninstaller runs the agent with
// (packaging/windows).
const uninstallFlag = "--uninstall"

// launch is how the agent is started.
type launch struct {
	// hidden is the launch at session start: the window stays hidden unless
	// the agent needs the user.
	hidden bool
	// send is a launch that sends paths, which may be empty.
	send  bool
	paths []string
	// dir is the working directory of the launch.
	dir string
}

// versionLine is what --version prints.
func versionLine(version string) string { return version + "\n" }

// printTo writes the version to f.
func printTo(f *os.File, version string) {
	fmt.Fprint(f, versionLine(version))
}
