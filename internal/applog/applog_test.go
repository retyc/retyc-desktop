package applog

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenAppendsAndRotates(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "logs")
	l, c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	l.Printf("first")
	_ = c.Close()

	path := filepath.Join(dir, FileName)
	b, err := os.ReadFile(path) //nolint:gosec // G304: the test's temporary directory
	if err != nil || !strings.Contains(string(b), "first") {
		t.Fatalf("log = %q, %v", b, err)
	}

	// A log past maxSize is moved aside at the next Open.
	if err := os.WriteFile(path, bytes.Repeat([]byte("x"), maxSize+1), 0o600); err != nil {
		t.Fatal(err)
	}
	l, c, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	l.Printf("second")
	_ = c.Close()
	if fi, err := os.Stat(path + ".1"); err != nil || fi.Size() != maxSize+1 {
		t.Fatalf("rotated log: %v, %v", fi, err)
	}
	b, _ = os.ReadFile(path) //nolint:gosec // G304: the test's temporary directory
	if !strings.Contains(string(b), "second") || len(b) > 100 {
		t.Fatalf("new log = %q", b)
	}
}
