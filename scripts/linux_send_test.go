package scripts_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// activate runs an extension with a stand-in for the API of its file manager:
// it activates the entry for one file, then runs the main loop for a while.
const activate = `
import importlib, sys, types
import gi.repository
from gi.repository import Gio, GLib

class MenuItem:
    def __init__(self, name, label): pass
    def connect(self, signal, call, *args): self.activate = lambda: call(self, *args)

class File:
    def get_uri_scheme(self): return "file"
    def get_location(self): return Gio.File.new_for_path("/tmp/a 'file")

api = types.SimpleNamespace(MenuItem=MenuItem, MenuProvider=type("MenuProvider", (), {}))
gi.repository.Nautilus = gi.repository.Caja = api
sys.path.insert(0, sys.argv[1])
extension = importlib.import_module(sys.argv[2])
extension.AGENT = sys.argv[3]
items = extension.RetycSendExtension().get_file_items([File()])
if not items: sys.exit("no entry")
items[0].activate()
loop = GLib.MainLoop()
GLib.timeout_add(3000, loop.quit)
loop.run()
`

// TestLinuxSendLaunchesOnce: the agent is launched once, whether systemd-run
// works or not, and whatever the agent itself ends with.
func TestLinuxSendLaunchesOnce(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "linux" {
		t.Skip("for Linux")
	}
	python, err := exec.LookPath("python3")
	//nolint:gosec // G204: a test
	if err != nil || exec.CommandContext(t.Context(), python, "-c", "from gi.repository import Gio").Run() != nil {
		t.Skip("python3 with PyGObject is not installed")
	}
	extensions, err := filepath.Abs("../packaging/linux")
	if err != nil {
		t.Fatal(err)
	}
	const scope = `while [ "$1" != -- ]; do shift; done; shift; echo scope >>"$OUT"; exec "$@"`
	const direct, scoped = "--send|/tmp/a 'file|\n", "scope\n--send|/tmp/a 'file|\n"
	for name, c := range map[string]struct {
		systemd string // the script of systemd-run, "" for a session without systemd
		status  string // of the agent
		want    string
	}{
		"no systemd":         {"", "0", direct},
		"scope":              {scope, "0", scoped},
		"the agent fails":    {scope, "1", scoped},
		"systemd-run fails":  {"exit 1", "0", direct},
		"it fails late":      {"sleep 0.5; echo Failed >&2; exit 1", "0", direct},
		"both fail":          {"exit 1", "1", direct},
		"it is killed":       {"kill -9 $$", "0", direct},
		"the scope is late":  {"sleep 0.5; " + scope, "0", scoped},
		"the agent stays on": {scope, "0); (sleep 3", scoped},
	} {
		for _, extension := range []string{"retyc_send", "retyc_send_caja"} {
			t.Run(name+"/"+extension, func(t *testing.T) {
				t.Parallel()
				dir := t.TempDir()
				script := func(name, text string) string {
					path := filepath.Join(dir, name)
					//nolint:gosec // G306: a program
					if err := os.WriteFile(path, []byte("#!/bin/sh\n"+text+"\n"), 0o700); err != nil {
						t.Fatal(err)
					}

					return path
				}
				agent := script("agent", `{ printf '%s|' "$@"; echo; } >>"$OUT"; echo noise; (exit `+c.status+`)`)
				if c.systemd != "" {
					script("systemd-run", c.systemd)
					if err := os.MkdirAll(filepath.Join(dir, "systemd", "private"), 0o700); err != nil {
						t.Fatal(err)
					}
				}
				out := filepath.Join(dir, "out")
				//nolint:gosec // G204: a test
				cmd := exec.CommandContext(t.Context(), python, "-c", activate, extensions, extension, agent)
				cmd.Env = append(os.Environ(), "PATH="+dir+":/usr/bin:/bin", "XDG_RUNTIME_DIR="+dir, "OUT="+out,
					"PYTHONDONTWRITEBYTECODE=1", "DBUS_SESSION_BUS_ADDRESS=unix:path=/nowhere")
				if text, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("%v: %s", err, text)
				}
				if got, _ := os.ReadFile(out); string(got) != c.want { //nolint:gosec // G304: a test
					t.Errorf("launched %q, want %q", got, c.want)
				}
			})
		}
	}
}

// TestLinuxSendHidesWithoutAgent: a file manager that outlives the package offers
// nothing that would not start.
func TestLinuxSendHidesWithoutAgent(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "linux" {
		t.Skip("for Linux")
	}
	python, err := exec.LookPath("python3")
	//nolint:gosec // G204: a test
	if err != nil || exec.CommandContext(t.Context(), python, "-c", "from gi.repository import Gio").Run() != nil {
		t.Skip("python3 with PyGObject is not installed")
	}
	extensions, err := filepath.Abs("../packaging/linux")
	if err != nil {
		t.Fatal(err)
	}
	for _, extension := range []string{"retyc_send", "retyc_send_caja"} {
		//nolint:gosec // G204: a test
		cmd := exec.CommandContext(t.Context(), python, "-c", activate, extensions, extension, t.TempDir()+"/agent")
		cmd.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1", "DBUS_SESSION_BUS_ADDRESS=unix:path=/nowhere")
		if out, err := cmd.CombinedOutput(); err == nil || strings.TrimSpace(string(out)) != "no entry" {
			t.Errorf("%s: %v: %s", extension, err, out)
		}
	}
}
