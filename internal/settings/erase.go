package settings

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

// Erase removes what the agent keeps for the user, for the uninstaller: the
// sealed secrets, the data of the window and the logs. The settings stay
// (config.yaml, which holds no secret), for an installation to come.
//
// It removes all it can: its error, which names no user path, tells what is
// left.
func (p Paths) Erase() error {
	var errs []error
	// The secrets first: the rest may be held by a process about to end.
	paths := slices.Concat([]string{
		p.Vault(), p.WebView(), p.Logs(), p.LegacyConfig(), p.LegacyConfig() + ".old",
	}, p.Extra)
	for _, path := range paths {
		if err := os.RemoveAll(path); err != nil {
			errs = append(errs, fmt.Errorf("removing %s: %w", filepath.Base(path), pathless(err)))
		}
	}
	_ = os.Remove(p.Root) // only when nothing is left in it

	return errors.Join(errs...)
}
