//go:build !windows && !darwin && !linux

package vault

import (
	"errors"
	"runtime"
)

// DefaultSealer returns the Sealer of the platform: the agent has none here.
func DefaultSealer() (Sealer, error) {
	return nil, errors.New("no vault on " + runtime.GOOS)
}
