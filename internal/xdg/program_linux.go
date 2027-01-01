package xdg

import (
	"os"
	"strings"
	"syscall"
)

// InstalledProgram is the agent, where the packages put it.
const InstalledProgram = "/usr/bin/retyc-desktop"

// Program tells what became of the file that this process runs: Linux lets a
// package replace it, or remove it, under a program that runs.
type Program int

// The states of the program.
const (
	// ProgramCurrent: it is the one of this process, or this process is not from
	// a package.
	ProgramCurrent Program = iota
	// ProgramReplaced: another version, or the same one again, took its place.
	ProgramReplaced
	// ProgramRemoved: there is none any more.
	ProgramRemoved
)

// packaged is whether this process started from the program of the packages, and
// running the file it runs, which stays there once it is removed.
var packaged, running = func() (bool, os.FileInfo) {
	info, err := os.Stat("/proc/self/exe")
	if err != nil {
		return false, nil
	}
	path, err := os.Readlink("/proc/self/exe")

	return err == nil && path == InstalledProgram, info
}()

// InstalledState returns the state of the program of this process.
func InstalledState() Program {
	if !packaged {
		return ProgramCurrent
	}

	return programState(InstalledProgram, running)
}

func programState(path string, running os.FileInfo) Program {
	info, err := os.Stat(path)
	switch {
	case os.IsNotExist(err):
		return ProgramRemoved
	case err != nil || os.SameFile(info, running):
		return ProgramCurrent
	}

	return ProgramReplaced
}

// Restart gives this process to the installed program, which starts as if the
// user had launched it. It returns only when it fails.
func Restart() error { return become(InstalledProgram) }

func become(program string) error {
	env := make([]string, 0, len(os.Environ()))
	for _, v := range os.Environ() {
		// The token of a launch serves once.
		if !isLaunchToken(v) {
			env = append(env, v)
		}
	}

	return syscall.Exec(program, []string{program}, env) //nolint:gosec // G204: InstalledProgram
}

func isLaunchToken(variable string) bool {
	name, _, _ := strings.Cut(variable, "=")

	return name == "XDG_ACTIVATION_TOKEN" || name == "DESKTOP_STARTUP_ID"
}
