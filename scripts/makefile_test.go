package scripts_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestMakefileVersion: VERSION comes from a tag name, which may hold anything.
// The Makefile must refuse it rather than give it to make or to the shell.
func TestMakefileVersion(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("run on Linux only")
	}
	// Read here too, so that a change to it invalidates the cached result.
	if _, err := os.ReadFile("../Makefile"); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(t.TempDir(), "run")
	// run does a dry run of a target that gives VERSION to a script.
	run := func(version string, fromEnv bool) (string, error) {
		args := []string{"-C", "..", "-n", "macos-app"}
		// Without what a parent make hands down, under `make test`.
		env := []string{"PATH=" + os.Getenv("PATH")}
		if fromEnv {
			env = append(env, "VERSION="+version)
		} else {
			args = append(args, "VERSION="+version)
		}
		cmd := exec.CommandContext(t.Context(), "make", args...)
		cmd.Env = env
		out, err := cmd.CombinedOutput()

		return string(out), err
	}

	for _, version := range []string{
		"1;touch " + marker,
		"$(shell touch " + marker + ")",
		"`touch " + marker + "`",
		"1'; touch " + marker + "; '",
		"1 2",
		"-x",
		"1é",
		"1\nx",
	} {
		for _, fromEnv := range []bool{false, true} {
			out, err := run(version, fromEnv)
			if err == nil {
				t.Errorf("VERSION %q (environment: %t) accepted:\n%s", version, fromEnv, out)
			}
			from := map[bool]string{false: "from the command line", true: "from the environment"}[fromEnv]
			if !strings.Contains(out, from) || !strings.Contains(out, "unset it") {
				t.Errorf("VERSION %q (environment: %t): the refusal does not tell what to do:\n%s", version, fromEnv, out)
			}
			if _, err := os.Stat(marker); err == nil {
				t.Fatalf("VERSION %q (environment: %t) ran a command", version, fromEnv)
			}
		}
	}

	// Empty is unset: git describe, or "dev".
	for _, fromEnv := range []bool{false, true} {
		if out, err := run("", fromEnv); err != nil || strings.Contains(out, `make-macos-app.sh ""`) {
			t.Errorf("an empty VERSION (environment: %t): %v\n%s", fromEnv, err, out)
		}
	}

	out, err := run("v1.2.3-rc1+b.1", false)
	if err != nil || !strings.Contains(out, `"1.2.3-rc1+b.1"`) {
		t.Errorf("a valid VERSION: %v\n%s", err, out)
	}
}
