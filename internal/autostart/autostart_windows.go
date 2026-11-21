//go:build windows

// Package autostart launches the agent when the user logs in (spec § 8.5):
// a value of HKCU\Software\Microsoft\Windows\CurrentVersion\Run.
package autostart

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/registry"
)

const (
	runKey    = `Software\Microsoft\Windows\CurrentVersion\Run`
	valueName = "Retyc"
)

// Command returns the command line the Run value holds for exe.
func Command(exe string) string { return `"` + exe + `"` }

// Enable registers the running executable, or updates its path.
func Enable() error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("autostart: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("autostart: %w", err)
	}
	defer func() { _ = k.Close() }()
	want := Command(exe)
	if got, _, err := k.GetStringValue(valueName); err == nil && got == want {
		return nil
	}
	if err := k.SetStringValue(valueName, want); err != nil {
		return fmt.Errorf("autostart: %w", err)
	}

	return nil
}

// Disable removes the registration; none is no error.
func Disable() error {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("autostart: %w", err)
	}
	defer func() { _ = k.Close() }()
	if err := k.DeleteValue(valueName); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return fmt.Errorf("autostart: %w", err)
	}

	return nil
}
