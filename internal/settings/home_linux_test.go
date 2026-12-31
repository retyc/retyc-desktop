package settings

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestDefaultPathsLinux(t *testing.T) {
	t.Setenv("HOME", "/home/u")
	for value, want := range map[string]string{
		"": "/home/u/.local/share/retyc-desktop", "data": "/home/u/.local/share/retyc-desktop",
		"/data/": "/data/retyc-desktop",
	} {
		t.Setenv("XDG_DATA_HOME", value)
		if p, err := DefaultPaths(); err != nil || p.Root != want {
			t.Errorf("XDG_DATA_HOME=%q: %q, %v; want %q", value, p.Root, err, want)
		}
	}
}

func TestEraseLeavesNothing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, name := range []string{"XDG_DATA_HOME", "XDG_CACHE_HOME"} {
		t.Setenv(name, "")
	}
	before := runtimeDir
	t.Cleanup(func() { runtimeDir = before })
	runtimeDir = func() string { return filepath.Join(home, "run") }
	if err := os.Mkdir(filepath.Join(home, "run"), 0o700); err != nil {
		t.Fatal(err)
	}
	p, err := DefaultPaths()
	if err != nil {
		t.Fatal(err)
	}
	dirs := []string{
		p.Vault(), p.Logs(),
		filepath.Join(home, ".cache/com.retyc.desktop/x"), filepath.Join(home, ".local/share/com.retyc.desktop/y"),
	}
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{
		p.Lock(), p.Lock() + ".state", p.SessionLock(), p.SessionLock() + ".state", p.Config(),
	} {
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.Erase(""); err != nil {
		t.Fatal(err)
	}
	var left []string
	err = filepath.WalkDir(home, func(path string, e fs.DirEntry, err error) error {
		if err == nil && !e.IsDir() {
			left = append(left, path)
		}

		return err
	})
	if err != nil || !slices.Equal(left, []string{p.Config()}) {
		t.Errorf("left %q, %v; want the settings only", left, err)
	}
	if _, err := os.Stat(filepath.Join(home, ".cache/com.retyc.desktop")); !os.IsNotExist(err) {
		t.Errorf("the cache of the window is left: %v", err)
	}
}
