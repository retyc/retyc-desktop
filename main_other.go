//go:build !windows && !darwin && !linux

package main

import (
	"fmt"
	"os"
	"runtime"
)

// printVersion prints the version on the standard output.
func printVersion(version string) { printTo(os.Stdout, version) }

// uninstall does nothing: there is no agent here.
func uninstall() int { return 0 }

// run explains that the agent does not run here.
func run(launch) int {
	fmt.Fprintf(os.Stderr, "retyc-desktop: the agent runs on Windows, macOS and Linux only, not on %s\n", runtime.GOOS)

	return 1
}
