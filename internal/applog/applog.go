// Package applog opens the log file of the agent. A release build runs
// without a console (Windows GUI subsystem): the file is where its messages
// go.
//
// What is logged follows spec § 8.3: no passphrase, identity or token, no
// file or dataroom name. The callers log states, IDs and error classes; the
// filesystem's messages go through fusefs.SafeLogf and the core's
// diagnostic output is discarded.
package applog

import (
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
)

// FileName is the name of the log file in its directory.
const FileName = "agent.log"

// maxSize is the size from which the log is moved aside, at the next start,
// to FileName + ".1" (the previous one is dropped).
const maxSize = 5 << 20

// Open opens the log of dir for appending, after moving it aside when it has
// grown past maxSize. The logger prefixes each line with the date and time.
func Open(dir string) (*log.Logger, io.Closer, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, nil, fmt.Errorf("creating the log directory: %w", err)
	}
	path := filepath.Join(dir, FileName)
	if fi, err := os.Stat(path); err == nil && fi.Size() > maxSize {
		old := path + ".1"
		if err := os.Remove(old); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, nil, fmt.Errorf("rotating the log: %w", err)
		}
		if err := os.Rename(path, old); err != nil {
			return nil, nil, fmt.Errorf("rotating the log: %w", err)
		}
	}
	//nolint:gosec // G304: the agent's own log file
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, nil, fmt.Errorf("opening the log: %w", err)
	}

	return log.New(f, "", log.LstdFlags|log.Lmsgprefix), f, nil
}
