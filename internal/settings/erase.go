package settings

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/retyc/retyc-desktop/internal/unsent"
)

// Erase removes what the agent keeps for the user, for the uninstaller: the
// sealed secrets, the decrypted files being written, the data of the window,
// the logs and the state. The settings stay (config.yaml, which holds no
// secret), for an installation to come, and so do the files that could not be
// sent (Paths.Unsent), which are the user's. spoolDir is the spool directory of
// the settings, "" for the default one: it may hold other files, so only the
// directory of the agent in it is emptied, and removed.
//
// It removes all it can: its error, which names no user path, tells what is
// left.
func (p Paths) Erase(spoolDir string) error {
	var errs []error
	paths := []string{
		// The secrets first: the rest may be held by a process about to end.
		p.Vault(), p.WebView(), p.Logs(), p.LegacyConfig(), p.LegacyConfig() + ".old",
	}
	// What a directory still holds after the recovery is the only copy of a
	// file: it stays, and so does the state, which tells where it is.
	keepSpool, keepState := false, false
	for _, dir := range p.SpoolDirs(spoolDir) {
		unsent.Recover(p.Unsent(), dir)
		held := unsent.HoldsSpools(dir)
		if dir == p.Spool() {
			keepSpool = held

			continue
		}
		keepState = keepState || held
		PurgeSpool(dir)
		_ = os.Remove(dir) // only when empty
	}
	if !keepSpool {
		paths = append(paths, p.Spool())
	}
	if !keepState {
		paths = append(paths, p.State())
	}
	for _, path := range append(paths, p.Extra...) {
		if err := os.RemoveAll(path); err != nil {
			errs = append(errs, fmt.Errorf("removing %s: %w", filepath.Base(path), pathless(err)))
		}
	}
	_ = os.Remove(p.Root) // only when nothing is left in it

	return errors.Join(errs...)
}
