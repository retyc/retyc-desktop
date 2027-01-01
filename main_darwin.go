package main

import (
	"context"
	"log"
	"os"
	"os/exec"

	"github.com/retyc/retyc-desktop/internal/handover"
	"github.com/retyc/retyc-desktop/internal/settings"
	"github.com/retyc/retyc-desktop/internal/ui"
)

// fatalBox shows an error the agent cannot start with. The message is an
// argument of the script, never a part of it.
func fatalBox(msg string) {
	_ = exec.CommandContext(context.Background(), "/usr/bin/osascript", //nolint:gosec // G204: msg is only data
		"-e", "on run argv",
		"-e", `display alert "Retyc" message (item 1 of argv) as critical`,
		"-e", "end run", "--", msg).Run()
}

// printVersion prints the version on the standard output.
func printVersion(version string) { printTo(os.Stdout, version) }

// desktopProblem returns why the interface cannot run, or "": nothing to check
// here.
func desktopProblem() string { return "" }

// newGate returns the gate of the launch l.
func newGate(l launch) (*handover.Gate, error) {
	paths, err := settings.DefaultPaths()
	if err != nil {
		return nil, err
	}

	return handover.NewGate(paths.Lock(), ui.UniqueID, handover.Launch{Hidden: l.hidden, Paths: l.paths})
}

// agentRuns is false: what uninstalls the agent closes it first.
func agentRuns() bool { return false }

// setExplorerMenu does nothing: the application declares its service of the
// Finder in its Info.plist, and the user turns it off in the System Settings
// (spec § 15.3).
func setExplorerMenu(bool, *log.Logger) error { return nil }

// removeExplorerMenu does nothing, see setExplorerMenu.
func removeExplorerMenu() error { return nil }

// restart does nothing: no upgrade leaves the former agent running here.
func restart(*handover.Gate) {}
