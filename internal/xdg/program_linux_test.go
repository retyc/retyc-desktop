package xdg

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestProgramState(t *testing.T) {
	dir := t.TempDir()
	path, next := filepath.Join(dir, "agent"), filepath.Join(dir, "next")
	for _, f := range []string{path, next} {
		if err := os.WriteFile(f, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Open, as a program that runs: its inode is not given to another file.
	f, err := os.Open(path) //nolint:gosec // G304: the test's own file
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	running, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	want := func(what string, want Program) {
		t.Helper()
		if got := programState(path, running); got != want {
			t.Errorf("%s: %d, want %d", what, got, want)
		}
	}
	want("as installed", ProgramCurrent)
	if err := os.Rename(next, path); err != nil {
		t.Fatal(err)
	}
	want("upgraded", ProgramReplaced)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	want("removed", ProgramRemoved)
	if InstalledState() != ProgramCurrent {
		t.Error("a program that is not from a package has a state")
	}
}

func TestIsLaunchToken(t *testing.T) {
	for v, want := range map[string]bool{
		"XDG_ACTIVATION_TOKEN=a": true, "DESKTOP_STARTUP_ID=": true, "HOME=/h": false, "DESKTOP_STARTUP_IDS=a": false,
	} {
		if isLaunchToken(v) != want {
			t.Errorf("%q: %t", v, !want)
		}
	}
}

// TestBecome runs itself: the process that becomes another program is its child.
func TestBecome(t *testing.T) {
	const program = "RETYC_TEST_BECOME"
	if path := os.Getenv(program); path != "" {
		t.Fatal(become(path))
	}
	path := filepath.Join(t.TempDir(), "agent")
	script := "#!/bin/sh\necho \"pid $$ args $# token ${XDG_ACTIVATION_TOKEN-none} home $HOME\"\n"
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil { //nolint:gosec // G306: a program
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestBecome$") //nolint:gosec // G204: this test
	cmd.Env = append(os.Environ(), program+"="+path, "XDG_ACTIVATION_TOKEN=old", "HOME=/h")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("pid %d args 0 token none home /h", cmd.Process.Pid)
	if got := strings.TrimSpace(string(out)); got != want {
		t.Errorf("%q, want %q", got, want)
	}
}
