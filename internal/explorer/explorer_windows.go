//go:build windows

package explorer

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/registry"
)

// Enable registers the running executable, or updates the verb when the
// executable moved.
func Enable() error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("explorer menu: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	for _, v := range values(exe) {
		if err := set(v); err != nil {
			return fmt.Errorf("explorer menu: %w", err)
		}
	}

	return nil
}

// set writes v unless the registry already holds it.
func set(v value) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, v.key, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer func() { _ = k.Close() }()
	if got, _, err := k.GetStringValue(v.name); err == nil && got == v.data {
		return nil
	}

	return k.SetStringValue(v.name, v.data)
}

// Disable removes the verb; none is no error.
func Disable() error {
	for _, key := range []string{commandKey, verbKey} {
		if err := registry.DeleteKey(registry.CURRENT_USER, key); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return fmt.Errorf("explorer menu: %w", err)
		}
	}

	return nil
}
