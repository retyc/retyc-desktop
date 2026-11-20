package main

import (
	"fmt"
	"net/http"

	"github.com/retyc/retyc-cli/pkg/dav"
)

// Authentication modes.
const (
	authNone  = "none"
	authBasic = "basic"
)

func parseAuthMode(s string) (string, error) {
	switch s {
	case authNone, authBasic:
		return s, nil
	default:
		return "", fmt.Errorf("-auth %q: want %s or %s", s, authNone, authBasic)
	}
}

// withAuth wraps next with the authentication of mode. For basic it uses
// the helpers of retyc-cli pkg/dav, so what is measured is the code the
// agent ships, and returns the random password of this start.
func withAuth(mode string, next http.Handler) (string, http.Handler, error) {
	if mode == authNone {
		return "", next, nil
	}
	password, err := dav.GeneratePassword()
	if err != nil {
		return "", nil, fmt.Errorf("basic auth: %w", err)
	}

	return password, dav.BasicAuth(next, dav.AuthUser, password), nil
}
