package main

import "testing"

func TestVersionLine(t *testing.T) {
	if got := versionLine("1.2.3"); got != "1.2.3\n" {
		t.Fatalf("versionLine = %q", got)
	}
}
