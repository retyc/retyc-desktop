package xdg

import (
	"os"
	"path/filepath"
	"testing"
)

// FirstOwn is what RuntimeDir chooses with.
var FirstOwn = firstOwn

// FakeOpener takes the place of xdg-open for the test, and returns what gives
// the last thing it opened.
func FakeOpener(t *testing.T) func() string {
	t.Helper()
	dir := t.TempDir()
	out := filepath.Join(dir, "opened")
	script := filepath.Join(dir, "xdg-open")
	//nolint:gosec // G306: a program
	if err := os.WriteFile(script, []byte("#!/bin/sh\nprintf %s \"$*\" > '"+out+"'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	before := opener
	opener = script
	t.Cleanup(func() { opener = before })

	return func() string {
		b, _ := os.ReadFile(out) //nolint:gosec // G304: a test

		return string(b)
	}
}
