package ui

import "testing"

func TestNamespaceDenied(t *testing.T) {
	for output, want := range map[string]bool{
		"bwrap: setting up uid map: Permission denied\n":                         true,
		"bwrap: No permissions to create new namespace":                          true,
		"bwrap: Creating new namespace failed: Operation not permitted":          true,
		"bwrap: Creating new namespace failed: Resource temporarily unavailable": false,
		"bwrap: Can't mount proc on /newroot/proc: Operation not permitted":      false,
		"": false,
	} {
		if got := namespaceDenied(output); got != want {
			t.Errorf("%q = %t", output, got)
		}
	}
}
