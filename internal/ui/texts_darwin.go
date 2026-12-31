package ui

import "github.com/retyc/retyc-desktop/internal/lang"

// osName is the system, in the messages about what it refuses.
const osName = "macOS"

// The texts that name the system or a part of it, for macOS (texts_other.go
// has the ones of Windows).
var (
	// txtStaysInTray is the note of the status screen: closing the window
	// does not stop the agent.
	txtStaysInTray = lang.T("Retyc reste actif dans la barre des menus : fermer cette fenêtre ne l'arrête pas.",
		"Retyc keeps running in the menu bar: closing this window does not stop it.")
	// txtAutostart is the setting of the launch at session start, in the words
	// of the System Settings.
	txtAutostart = lang.T("Ouvrir à la connexion", "Open at login")
)

// shellReadsFiles is whether showing a folder is enough for the system to follow
// what its shortcuts name: the Finder does not.
const shellReadsFiles = false
