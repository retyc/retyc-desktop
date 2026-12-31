package settings

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Erase removes what the agent keeps for the user, for the uninstaller: the
// sealed secrets, the decrypted files being written, the data of the window,
// the logs and the state. The settings stay (config.yaml, which holds no
// secret), for an installation to come. spoolDir is the spool directory of the
// settings, "" for the default one: it may hold other files, so only the ones
// of the agent go.
//
// It removes all it can: its error, which names no user path, tells what is
// left.
func (p Paths) Erase(spoolDir string) error {
	var errs []error
	// The secrets first: the rest may be held by a process about to end.
	for _, path := range []string{
		p.Vault(), p.Spool(), p.WebView(), p.Logs(), p.State(),
		p.LegacyConfig(), p.LegacyConfig() + ".old",
	} {
		if err := os.RemoveAll(path); err != nil {
			errs = append(errs, fmt.Errorf("removing %s: %w", filepath.Base(path), pathless(err)))
		}
	}
	if spoolDir != "" {
		PurgeSpool(spoolDir)
	}
	_ = os.Remove(p.Root) // only when nothing is left in it

	return errors.Join(errs...)
}
