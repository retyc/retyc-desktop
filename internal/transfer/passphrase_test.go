package transfer

import (
	"regexp"
	"testing"
)

func TestNewPassphrase(t *testing.T) {
	format := regexp.MustCompile(`^([a-km-np-zA-HJ-NP-Z2-9]{4}-){4}[a-km-np-zA-HJ-NP-Z2-9]{4}$`)
	seen := map[string]bool{}
	for range 200 {
		p := newPassphrase()
		if !format.MatchString(p) {
			t.Fatalf("passphrase %q", p)
		}
		if seen[p] {
			t.Fatal("the same passphrase twice")
		}
		seen[p] = true
	}
}
