package autostart

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLaunchAgent(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, "Library", "LaunchAgents", label+".plist")
	if err := Disable(); err != nil {
		t.Errorf("Disable without a launch agent: %v", err)
	}
	if err := Enable(); err != nil {
		t.Fatal(err)
	}
	lint := exec.CommandContext(context.Background(), "/usr/bin/plutil", "-lint", path) //nolint:gosec // G204: test
	if out, err := lint.CombinedOutput(); err != nil {
		t.Errorf("plutil: %v: %s", err, out)
	}
	if b, err := os.ReadFile(path); err != nil || !strings.Contains(string(b), Flag) { //nolint:gosec // G304: test
		t.Errorf("the launch does not pass %s (%v)", Flag, err)
	}

	past := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(path, past, past); err != nil {
		t.Fatal(err)
	}
	if err := Enable(); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || !info.ModTime().Equal(past) {
		t.Errorf("the right file was written again (%v)", err)
	}
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Enable(); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != launchAgent { //nolint:gosec // G304: test
		t.Errorf("another file was left (%v)", err)
	}
	if err := Disable(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the launch agent is still there: %v", err)
	}
}
