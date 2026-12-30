//go:build windows

package transfer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMarkDownloaded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.exe")
	if err := os.WriteFile(path, []byte("content"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := markDownloaded(path); err != nil {
		t.Fatal(err)
	}
	zone, err := os.ReadFile(path + ":Zone.Identifier") //nolint:gosec // G304: a file of the test
	if err != nil || !strings.Contains(string(zone), "ZoneId=3") {
		t.Errorf("zone = %q, %v", zone, err)
	}
	//nolint:gosec // G304: a file of the test
	if b, err := os.ReadFile(path); err != nil || string(b) != "content" {
		t.Errorf("content = %q, %v", b, err)
	}
}

func TestFreeSpace(t *testing.T) {
	if free, ok := freeSpace(t.TempDir()); !ok || free == 0 {
		t.Errorf("free space = %d, %t", free, ok)
	}
}
