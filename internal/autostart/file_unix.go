//go:build darwin || linux

package autostart

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// writeFile gives content to the file path, unless it has it already. The file
// is written whole or not at all: the system would refuse half of one.
func writeFile(path string, content []byte) error {
	got, err := os.ReadFile(path) //nolint:gosec // G304: our own file
	if err == nil && bytes.Equal(got, content) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("autostart: %w", pathless(err))
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, content, 0o600); err != nil {
		return fmt.Errorf("autostart: %w", pathless(err))
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)

		return fmt.Errorf("autostart: %w", pathless(err))
	}

	return nil
}

// removeFile removes the file path; none is no error.
func removeFile(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("autostart: %w", pathless(err))
	}

	return nil
}

// pathless returns err without the path, which names the user: it is logged.
func pathless(err error) error {
	if p, ok := errors.AsType[*fs.PathError](err); ok {
		return p.Err
	}
	if l, ok := errors.AsType[*os.LinkError](err); ok {
		return l.Err
	}

	return err
}
