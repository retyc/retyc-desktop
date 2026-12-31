package main

import (
	"os"
	"path/filepath"
	"testing"
)

// There is one agent in a session, wherever a launch looks for its data.
func TestOneAgentWhateverTheData(t *testing.T) {
	run := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", run)
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	first, err := newGate(launch{})
	if err != nil || !first.Claim() {
		t.Fatalf("the first launch is not the agent: %v", err)
	}
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	if !agentRuns() {
		t.Error("a launch with other data does not see the agent")
	}
	locks, _ := filepath.Glob(filepath.Join(run, "*"))
	if len(locks) != 2 {
		t.Fatalf("files in the runtime directory: %q", locks)
	}
	for _, file := range locks {
		if info, err := os.Stat(file); err != nil || info.Mode() != 0o600|os.ModeSticky {
			t.Errorf("%s: %v, %v", file, info, err)
		}
	}
	first.Release()
	if agentRuns() {
		t.Error("the agent is seen after its end")
	}
}
