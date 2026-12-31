package transfer

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIsCompanion(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.txt", "._a.txt", "._alone", "._"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]bool{"._a.txt": true, "a.txt": false, "._alone": false, "._": false} {
		if got := isCompanion("darwin", filepath.Join(dir, name)); got != want {
			t.Errorf("isCompanion(%q) = %t", name, got)
		}
	}
	if isCompanion("windows", filepath.Join(dir, "._a.txt")) {
		t.Error("a file of the transfer is left out where macOS wrote none")
	}
}
