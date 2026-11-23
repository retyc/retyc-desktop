//go:build windows

package ui

import (
	"errors"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// notifyIconSettingsKey holds, on Windows 11, one subkey per icon of the
// notification area; IsPromoted=1 shows the icon next to the clock rather
// than in the overflow behind the chevron.
const notifyIconSettingsKey = `Control Panel\NotifyIconSettings`

// The attempts of promoteTrayIcon: the entry of a new icon appears a moment
// after the icon.
const (
	promoteAttempts = 6
	promoteGap      = 2 * time.Second
)

// promoteTrayIcon makes the icon visible next to the clock the first time
// the agent runs on a Windows 11 session: Windows puts a new icon in the
// overflow. A value IsPromoted already there is left alone (the user chose
// it, maybe to hide the icon). Best effort; the log names no path.
func promoteTrayIcon(logf func(format string, args ...any)) {
	exe, err := os.Executable()
	if err != nil {
		logf("ui: tray icon promotion: executable unknown")

		return
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	folders := knownFolders()
	for i := range promoteAttempts {
		if i > 0 {
			time.Sleep(promoteGap)
		}
		done, err := promoteOnce(exe, folders)
		switch {
		case errors.Is(err, registry.ErrNotExist):
			return // not Windows 11: nothing to do
		case err != nil:
			logf("ui: tray icon promotion failed: %v", errors.Unwrap(err))

			return
		case done:
			return
		}
	}
	logf("ui: tray icon promotion: no entry for the agent")
}

// promoteOnce looks for the entry of exe and promotes it when IsPromoted is
// not set. done reports that the entry was found (promoted now or before).
// An error wraps the Win32 error alone (no path).
func promoteOnce(exe string, folders map[string]string) (done bool, err error) {
	root, err := registry.OpenKey(registry.CURRENT_USER, notifyIconSettingsKey, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return false, err
	}
	defer func() { _ = root.Close() }()
	names, err := root.ReadSubKeyNames(-1)
	if err != nil {
		return false, &promoteError{err}
	}
	for _, name := range names {
		found, err := promoteEntry(root, name, exe, folders)
		if found || err != nil {
			return found, err
		}
	}

	return false, nil
}

// promoteEntry promotes the entry name when it is the one of exe.
func promoteEntry(root registry.Key, name, exe string, folders map[string]string) (bool, error) {
	k, err := registry.OpenKey(root, name, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return false, nil // another icon's entry: skipped
	}
	defer func() { _ = k.Close() }()
	path, _, err := k.GetStringValue("ExecutablePath")
	if err != nil || !iconEntryMatches(path, exe, folders) {
		return false, nil // not ours
	}
	if _, _, err := k.GetIntegerValue("IsPromoted"); !errors.Is(err, registry.ErrNotExist) {
		return true, nil // set already (or unreadable): the user's choice stands
	}
	if err := k.SetDWordValue("IsPromoted", 1); err != nil {
		return true, &promoteError{err}
	}

	return true, nil
}

// promoteError carries a registry failure; Unwrap gives the Win32 error.
type promoteError struct{ err error }

func (e *promoteError) Error() string { return "notify icon settings: " + e.err.Error() }
func (e *promoteError) Unwrap() error { return e.err }

// knownFolders returns the folders Windows writes as a GUID at the start of
// ExecutablePath, by GUID.
func knownFolders() map[string]string {
	m := map[string]string{}
	for _, id := range []*windows.KNOWNFOLDERID{
		windows.FOLDERID_ProgramFilesX64, windows.FOLDERID_ProgramFilesX86, windows.FOLDERID_ProgramFiles,
		windows.FOLDERID_UserProgramFiles, windows.FOLDERID_LocalAppData, windows.FOLDERID_System,
		windows.FOLDERID_SystemX86, windows.FOLDERID_Windows,
	} {
		if dir, err := windows.KnownFolderPath(id, 0); err == nil && dir != "" {
			m[(*windows.GUID)(id).String()] = dir
		}
	}

	return m
}
