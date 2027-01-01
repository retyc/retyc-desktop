package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/retyc/retyc-desktop/internal/handover"
	"github.com/retyc/retyc-desktop/internal/settings"
	"github.com/retyc/retyc-desktop/internal/ui"
	"github.com/retyc/retyc-desktop/internal/xdg/bustest"
)

// useLock makes the next launches use the lock of dir, with data of their own.
// Never the lock of the real session.
func useLock(t *testing.T, dir string) (data string) {
	t.Helper()
	data = t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	before := sessionLock
	t.Cleanup(func() { sessionLock = before })
	sessionLock = func(settings.Paths) string { return filepath.Join(dir, "lock") }

	return data
}

// There is one agent in a session, wherever a launch looks for its data.
func TestOneAgentWhateverTheData(t *testing.T) {
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/nowhere")
	dir := t.TempDir()
	useLock(t, dir)
	first, err := newGate(launch{})
	if err != nil || !first.Claim() {
		t.Fatalf("the first launch is not the agent: %v", err)
	}
	useLock(t, dir)
	if !agentRuns() {
		t.Error("a launch with other data does not see the agent")
	}
	locks, _ := filepath.Glob(filepath.Join(dir, "*"))
	if len(locks) != 2 {
		t.Fatalf("locks: %q", locks)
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

// A launch that sees another runtime directory gives its request to the agent
// and ends, and the uninstallation refuses: neither touches the data.
func TestOneAgentWhateverTheLock(t *testing.T) {
	bustest.Start(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	useLock(t, t.TempDir())
	agent, err := newGate(launch{})
	if err != nil || !agent.Claim() {
		t.Fatalf("the first launch is not the agent: %v", err)
	}
	t.Cleanup(agent.Release)
	shown := make(chan struct{}, 1)
	if err := handover.Serve(ui.UniqueID, handover.Receiver{Show: func(string) { shown <- struct{}{} }}); err != nil {
		t.Fatal(err)
	}
	agent.SetListening()

	for name, dir := range map[string]string{"other lock": t.TempDir(), "no lock": "/proc/nowhere"} {
		data := useLock(t, dir)
		secret := filepath.Join(data, "retyc-desktop", "vault", "token.sealed")
		if err := os.MkdirAll(filepath.Dir(secret), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(secret, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if code := uninstall(); code != 1 {
			t.Errorf("%s: --uninstall under the agent = %d, want 1", name, code)
		}
		if name == "other lock" {
			if code := run(launch{}); code != 0 || len(shown) != 1 {
				t.Errorf("%s: a second launch = %d, %d requests", name, code, len(shown))
			}
		}
		if _, err := os.Stat(secret); err != nil {
			t.Errorf("%s: the vault is touched: %v", name, err)
		}
		if made, _ := os.ReadDir(filepath.Join(data, "retyc-desktop")); len(made) != 1 {
			t.Errorf("%s: the data is touched: %v", name, made)
		}
	}
}
