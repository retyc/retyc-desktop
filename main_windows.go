//go:build windows

package main

import (
	"log"
	"os"

	"golang.org/x/sys/windows"

	"github.com/retyc/retyc-desktop/internal/buildinfo"
	"github.com/retyc/retyc-desktop/internal/explorer"
	"github.com/retyc/retyc-desktop/internal/handover"
	"github.com/retyc/retyc-desktop/internal/ui"
)

// fatalBox shows an error the agent cannot start with: a release build has
// no console.
func fatalBox(msg string) {
	text, err1 := windows.UTF16PtrFromString(msg)
	title, err2 := windows.UTF16PtrFromString("Retyc")
	if err1 != nil || err2 != nil {
		return
	}
	_, _ = windows.MessageBox(0, text, title, windows.MB_OK|windows.MB_ICONERROR)
}

// printVersion prints the version. A release build has no console of its
// own (GUI subsystem): when its standard output goes nowhere, it writes to
// the console of the parent (cmd, PowerShell), if any.
func printVersion(version string) {
	if h, err := windows.GetStdHandle(windows.STD_OUTPUT_HANDLE); err == nil && h != 0 && h != windows.InvalidHandle {
		printTo(os.Stdout, version)

		return
	}
	attach := windows.NewLazySystemDLL("kernel32.dll").NewProc("AttachConsole")
	const attachParentProcess = ^uintptr(0) // ATTACH_PARENT_PROCESS, (DWORD)-1
	if r, _, _ := attach.Call(attachParentProcess); r == 0 {
		return
	}
	out, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0)
	if err != nil {
		return
	}
	defer func() { _ = out.Close() }()
	printTo(out, version)
}

// desktopProblem returns why the interface cannot run, or "": nothing to check
// here.
func desktopProblem() string { return "" }

// newGate returns the gate of the launch l.
func newGate(l launch) (*handover.Gate, error) { return handover.NewGate(ui.UniqueID, os.Args, l.dir) }

// agentRuns is false: what uninstalls the agent closes it first.
func agentRuns() bool { return false }

// setExplorerMenu adds « Envoyer avec Retyc » to the menu of Explorer, or
// removes it, under the rule of setAutostart for a development build.
func setExplorerMenu(enabled bool, logger *log.Logger) error {
	if buildinfo.Version == "dev" {
		return nil
	}
	var err error
	if enabled {
		err = explorer.Enable()
	} else {
		err = explorer.Disable()
	}
	if err != nil {
		logger.Printf("%v", err)
	}

	return err
}

// removeExplorerMenu removes it at the uninstallation.
func removeExplorerMenu() error { return explorer.Disable() }

// restart does nothing: no upgrade leaves the former agent running here.
func restart(*handover.Gate) {}
