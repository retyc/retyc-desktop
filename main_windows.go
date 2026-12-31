//go:build windows

package main

import (
	"os"

	"golang.org/x/sys/windows"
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
