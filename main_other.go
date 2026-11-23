//go:build !windows

package main

import (
	"fmt"
	"os"
	"runtime"
)

// printVersion prints the version on the standard output.
func printVersion(version string) { printTo(os.Stdout, version) }

// run explains that the agent runs on Windows only so far: macOS and Linux
// come with lots 4 and 5 of the spec.
func run(bool) int {
	fmt.Fprintf(os.Stderr, "retyc-desktop: the agent runs on Windows only for now, not on %s\n", runtime.GOOS)

	return 1
}
