package autostart

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestEntryFile(t *testing.T) {
	config := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config)
	path := filepath.Join(config, "autostart", "com.retyc.desktop.desktop")
	if err := Disable(); err != nil {
		t.Errorf("Disable without an entry: %v", err)
	}
	if err := Enable(); err != nil {
		t.Fatal(err)
	}
	right, err := os.ReadFile(path) //nolint:gosec // G304: test
	if err != nil || !strings.Contains(string(right), Flag) {
		t.Fatalf("the launch does not pass %s (%v)", Flag, err)
	}
	if tool, err := exec.LookPath("desktop-file-validate"); err == nil {
		//nolint:gosec // G204: a test
		if out, err := exec.CommandContext(t.Context(), tool, path).CombinedOutput(); err != nil {
			t.Errorf("desktop-file-validate: %v: %s", err, out)
		}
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
	if b, err := os.ReadFile(path); err != nil || string(b) != string(right) { //nolint:gosec // G304: test
		t.Errorf("another file was left (%v)", err)
	}
	off := strings.Replace(string(right), "enabled=true", "enabled=false", 1)
	if err := os.WriteFile(path, []byte(off), 0o600); err != nil { //nolint:gosec // G703: a test
		t.Fatal(err)
	}
	if err := Enable(); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != off { //nolint:gosec // G304: test
		t.Errorf("an entry the user turned off was written again (%v)", err)
	}
	if err := Disable(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the entry is still there: %v", err)
	}
}

func TestEntryQuotes(t *testing.T) {
	for exe, want := range map[string]string{
		"/usr/bin/retyc-desktop": `Exec="/usr/bin/retyc-desktop" --autostart`,
		"/a b/100%/$x`\"":        "Exec=\"/a b/100%%/\\\\$x\\\\`\\\\\"\" --autostart",
		`/a\b`:                   `Exec="/a\\\\b" --autostart`,
	} {
		got, err := entry(exe)
		if err != nil || !strings.Contains(got, "\n"+want+"\n") {
			t.Errorf("entry(%q) = %v\n%s", exe, err, got)
		}
	}
	for _, exe := range []string{"retyc-desktop", "/a\nExec=/bin/sh"} {
		if _, err := entry(exe); err == nil {
			t.Errorf("entry(%q) is accepted", exe)
		}
	}
}
