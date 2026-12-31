package ui

import (
	"os"
	"strings"
	"testing"
)

// The page needs none of what these directives refuse, and default-src does not
// cover the first two.
func TestContentSecurityPolicy(t *testing.T) {
	page, err := os.ReadFile("frontend/index.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, directive := range []string{
		"default-src 'self'", "script-src 'self'", "base-uri 'none'", "form-action 'none'", "object-src 'none'",
	} {
		if !strings.Contains(string(page), directive) {
			t.Errorf("the policy of the page lacks %q", directive)
		}
	}
	for _, tag := range []string{"<base", "<object", "<embed", " action="} {
		if strings.Contains(string(page), tag) {
			t.Errorf("the page has %q, which its policy refuses", tag)
		}
	}
}
