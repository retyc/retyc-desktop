package settings

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/retyc/retyc-desktop/internal/unsent"
)

// ErrSpoolDir wraps a spool directory that cannot hold the files being
// written: every write of the drive would fail.
var ErrSpoolDir = errors.New("spool directory unusable")

// PrivateSpoolDir returns the directory of the agent in a chosen spool_dir,
// which may be shared with other accounts or hold the files of other programs
// (retyc-cli names its spool files as the agent does).
func PrivateSpoolDir(chosen string) string {
	return filepath.Join(chosen, "retyc-desktop-spool-"+spoolUser())
}

// SpoolDirs returns the directories that may hold spools of the agent: the
// default one, the one in chosen, the spool_dir of the settings ("" for none),
// and those of former settings. A directory of another account, or a link, is
// left out: what it holds was not written by the agent.
func (p Paths) SpoolDirs(chosen string) []string {
	dirs := []string{p.Spool()}
	if chosen != "" {
		dirs = append(dirs, PrivateSpoolDir(chosen))
	}
	for _, dir := range LoadState(p.State()).SpoolDirs {
		if filepath.IsAbs(dir) && dir == PrivateSpoolDir(filepath.Dir(dir)) && !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
	}

	return slices.DeleteFunc(dirs, func(dir string) bool { return checkOwnDir(dir) != nil })
}

// CheckSpoolDir readies dir, a directory of the agent alone (the default one,
// or PrivateSpoolDir): created when missing, owned by the user, closed to the
// other accounts, and writable. Its errors name the directory by its last
// element only: the logs carry no user path.
func CheckSpoolDir(dir string) error {
	name := filepath.Base(dir)
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return fmt.Errorf("%w: %s: %w", ErrSpoolDir, name, pathless(err))
	}
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%w: %s: %w", ErrSpoolDir, name, pathless(err))
	}
	if err := checkOwnDir(dir); err != nil {
		return fmt.Errorf("%w: %s: %w", ErrSpoolDir, name, err)
	}
	if err := restrictDir(dir); err != nil {
		return fmt.Errorf("%w: %s: %w", ErrSpoolDir, name, err)
	}
	probe, err := os.CreateTemp(dir, ".retyc-spool-check-*")
	if err != nil {
		return fmt.Errorf("%w: %s is not writable: %w", ErrSpoolDir, name, pathless(err))
	}
	_ = probe.Close()
	_ = os.Remove(probe.Name())

	return nil
}

// spoolPrefix starts the name of the spool files of the core (vfs).
const spoolPrefix = "retyc-spool-"

// PurgeSpool removes from dir the spool files a crash left: they hold the
// decrypted content of files that were being written. dir is a directory of the
// agent alone, as for CheckSpoolDir; nothing is removed from one of another
// account or behind a link, nor while it holds files that could not be sent
// (unsent.Recover comes first). Call it before any mount of this agent; it
// returns how many it removed.
func PurgeSpool(dir string) int {
	if checkOwnDir(dir) != nil || unsent.HoldsSpools(dir) {
		return 0
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		if e.Type().IsRegular() && strings.HasPrefix(e.Name(), spoolPrefix) {
			if os.Remove(filepath.Join(dir, e.Name())) == nil {
				n++
			}
		}
	}

	return n
}

// pathless returns the cause of a file error without the path it quotes.
func pathless(err error) error {
	if pe, ok := errors.AsType[*os.PathError](err); ok {
		return pe.Err
	}
	if le, ok := errors.AsType[*os.LinkError](err); ok {
		return le.Err
	}

	return err
}
