package main

import (
	"cmp"
	"fmt"
	"log"
	"os"

	"github.com/retyc/retyc-desktop/internal/handover"
	"github.com/retyc/retyc-desktop/internal/lang"
	"github.com/retyc/retyc-desktop/internal/settings"
	"github.com/retyc/retyc-desktop/internal/ui"
	"github.com/retyc/retyc-desktop/internal/xdg"
)

// fatalBox shows an error the agent cannot start with. There may be nothing to
// open a window with: it goes to the standard error, and to a notification when
// the desktop shows them.
func fatalBox(msg string) {
	fmt.Fprintln(os.Stderr, "retyc-desktop: "+msg)
	_ = xdg.Alert("Retyc", msg)
}

// printVersion prints the version on the standard output.
func printVersion(version string) { printTo(os.Stdout, version) }

// desktopProblem returns why the interface cannot run on this desktop, or "".
func desktopProblem() string { return ui.CheckDesktop() }

// sessionLock is replaced by the tests: the lock is the one of the real session.
var sessionLock = settings.Paths.SessionLock

// newGate returns the gate of the launch l, with the token that the launcher
// gave it for its window.
func newGate(l launch) (*handover.Gate, error) {
	paths, err := settings.DefaultPaths()
	if err != nil {
		return nil, err
	}

	lock := sessionLock(paths)
	gate, err := handover.NewGate(lock, ui.UniqueID, handover.Launch{
		Hidden: l.hidden, Send: l.send, Paths: l.paths,
		Token: cmp.Or(os.Getenv("XDG_ACTIVATION_TOKEN"), os.Getenv("DESKTOP_STARTUP_ID")),
	})
	if err != nil {
		return nil, err
	}
	// Without the sticky bit, the system may remove an old file of the runtime
	// directory (XDG Base Directory Specification).
	for _, file := range []string{lock, lock + ".state"} {
		_ = os.Chmod(file, 0o600|os.ModeSticky)
	}

	return gate, nil
}

// agentRuns reports whether the agent runs: nothing closed it before an
// uninstallation, which the user starts by hand here.
func agentRuns() bool {
	gate, err := newGate(launch{})
	if err != nil {
		return handover.Running(ui.UniqueID)
	}

	return !gate.Claim()
}

// restart gives this process to the program that an upgrade installed, and the
// session with it.
func restart(gate *handover.Gate) {
	gate.Release()
	if err := xdg.Restart(); err != nil {
		fatalBox(lang.Say("Retyc n'a pas pu redémarrer : lancez-le de nouveau.", "Retyc could not restart: start it again."))
	}
}

// setExplorerMenu does nothing: the packages install the entries of the file
// managers, which the setting does not show.
func setExplorerMenu(bool, *log.Logger) error { return nil }

// removeExplorerMenu does nothing, see setExplorerMenu.
func removeExplorerMenu() error { return nil }
