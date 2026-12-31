package settings

import (
	"os"
	"path/filepath"
	"testing"
)

func TestErase(t *testing.T) {
	root, custom := filepath.Join(t.TempDir(), "Retyc"), t.TempDir()
	p := Paths{Root: root}
	write := func(path string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gone := []string{
		filepath.Join(p.Vault(), "token.sealed"), filepath.Join(p.Vault(), "identity.sealed"),
		filepath.Join(p.Vault(), ".token.sealed-1"), filepath.Join(p.Spool(), "retyc-spool-1"),
		filepath.Join(p.WebView(), "EBWebView", "Cookies"), filepath.Join(p.Logs(), "agent.log"),
		p.State(), p.LegacyConfig() + ".old", filepath.Join(PrivateSpoolDir(custom), "retyc-spool-2"),
	}
	kept := []string{
		p.Config(), filepath.Join(custom, "mine.txt"),
		filepath.Join(custom, "retyc-spool-3"), // of a retyc-cli
	}
	for _, path := range append(append([]string{}, gone...), kept...) {
		write(path)
	}
	if err := p.Erase(custom); err != nil {
		t.Fatal(err)
	}
	for _, path := range gone {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%s is left", path)
		}
	}
	for _, path := range kept {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("%s is gone", path)
		}
	}

	// Without settings nothing is left, and a second run finds nothing to do.
	if err := os.Remove(p.Config()); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := p.Erase(""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Error("the empty directory is left")
	}
}
