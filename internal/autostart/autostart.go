// Package autostart launches the agent when the user logs in (spec § 8.5): a
// value of HKCU\Software\Microsoft\Windows\CurrentVersion\Run (Windows), a
// launch agent of the user (macOS), or a file of the autostart folder of the
// user (Linux). All pass Flag.
package autostart

import "slices"

// Flag is the argument of the launch at session start: that launch alone
// starts without its window (the agent settles in the notification area, or in
// the menu bar).
const Flag = "--autostart"

// Command returns the command line the Run value holds for exe (Windows).
func Command(exe string) string { return `"` + exe + `" ` + Flag }

// Requested reports whether args (without the program name) hold Flag.
func Requested(args []string) bool { return slices.Contains(args, Flag) }
