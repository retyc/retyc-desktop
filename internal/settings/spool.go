package settings

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/retyc/retyc-desktop/internal/unsent"
)

// ErrSpoolDir wraps a spool directory that cannot hold the files being
// written: every write of the drive would fail.
var ErrSpoolDir = errors.New("spool directory unusable")

// CheckSpoolDir creates dir when it is missing and checks that a file can be
// written there, as retyc-cli does before a mount. Its errors name the
// directory by its last element only: the logs carry no user path.
func CheckSpoolDir(dir string) error {
	name := filepath.Base(dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("%w: %s: %w", ErrSpoolDir, name, pathless(err))
	}
	info, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("%w: %s: %w", ErrSpoolDir, name, pathless(err))
	}
	if !info.IsDir() {
		return fmt.Errorf("%w: %s is not a directory", ErrSpoolDir, name)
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
// decrypted content of files that were being written. Call it before any
// mount of this agent; it returns how many it removed: none while the directory
// holds files that could not be sent (unsent.Recover comes first).
func PurgeSpool(dir string) int {
	if unsent.HoldsSpools(dir) {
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
