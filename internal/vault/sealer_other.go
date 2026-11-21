//go:build !windows

package vault

import (
	"errors"
	"runtime"
)

// DefaultSealer returns the Sealer of the platform. Only Windows has one so
// far (DPAPI); the macOS keychain and the Linux Secret Service come with
// lots 4 and 5.
func DefaultSealer() (Sealer, error) {
	return nil, errors.New("no vault on " + runtime.GOOS + " yet")
}
