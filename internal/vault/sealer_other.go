//go:build !windows && !darwin

package vault

import (
	"errors"
	"runtime"
)

// DefaultSealer returns the Sealer of the platform. Windows (DPAPI) and macOS
// (keychain) have one so far; the Linux Secret Service comes with lot 5.
func DefaultSealer() (Sealer, error) {
	return nil, errors.New("no vault on " + runtime.GOOS + " yet")
}
