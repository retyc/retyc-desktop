// Package settings holds where the agent keeps its files and its settings
// (spec § 8.5), which the « Réglages » screen edits.
//
// Everything lives in one directory per user, %LOCALAPPDATA%\Retyc on
// Windows, ~/Library/Application Support/Retyc on macOS,
// $XDG_DATA_HOME/retyc-desktop (~/.local/share/retyc-desktop) on Linux:
//
//	config.yaml  the settings (optional; see Config)
//	state.json   what the agent remembers by itself (the drive letter)
//	vault\       the login token and the key identity, sealed (package vault)
//	logs\        the agent's log (no secret, no file or dataroom name)
//	spool\       the files being written, by default
//	Unsent\      the files of the drive that could not be sent, in clear; the
//	             user's: neither a logout nor the uninstaller removes it
//	webview\     the data of the WebView2 of the agent's window
//	agent.lock   held by the running agent (macOS, Linux; package handover)
//
// The settings use the key names of retyc-cli (its doc/configuration.md),
// for the keys that make sense for the desktop, plus a desktop section.
package settings

import "path/filepath"

// Paths are the places of the agent's files under one root directory.
type Paths struct {
	Root string
	// Extra are the files and directories of the agent that only the
	// uninstallation removes, some of them outside Root (Linux).
	Extra []string
}

// DefaultPaths returns the directory of the current user.
func DefaultPaths() (Paths, error) {
	base, name, err := dataHome()
	if err != nil {
		return Paths{}, err
	}

	p := Paths{Root: filepath.Join(base, name)}
	p.Extra = extraPaths(p)

	return p, nil
}

// Config is the settings file.
func (p Paths) Config() string { return filepath.Join(p.Root, "config.yaml") }

// LegacyConfig is the settings file of the first version (key = value),
// migrated to Config.
func (p Paths) LegacyConfig() string { return filepath.Join(p.Root, "config") }

// State is the file of what the agent remembers by itself.
func (p Paths) State() string { return filepath.Join(p.Root, "state.json") }

// Lock is the file the running agent holds on macOS; Linux has SessionLock.
func (p Paths) Lock() string { return filepath.Join(p.Root, "agent.lock") }

// Vault is the directory of the sealed secrets.
func (p Paths) Vault() string { return filepath.Join(p.Root, "vault") }

// Logs is the directory of the log files.
func (p Paths) Logs() string { return filepath.Join(p.Root, "logs") }

// Spool is the default directory of the files being written.
func (p Paths) Spool() string { return filepath.Join(p.Root, "spool") }

// Unsent is the folder of the files of the drive that could not be sent
// (package unsent). It is beside Spool, on the same volume by default, and
// neither roams nor synchronizes, as Documents may. Its name is the same in
// every language: a change of language must not lose sight of the files.
func (p Paths) Unsent() string { return filepath.Join(p.Root, "Unsent") }

// WebView is the user data directory of the WebView2 of the window (Windows).
func (p Paths) WebView() string { return filepath.Join(p.Root, "webview") }
