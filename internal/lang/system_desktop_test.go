//go:build windows || darwin

package lang

import "testing"

// TestPreferred: Windows and macOS always have a language.
func TestPreferred(t *testing.T) {
	if got := preferred(); len(got) == 0 || got[0] == "" {
		t.Errorf("preferred = %q", got)
	}
}
