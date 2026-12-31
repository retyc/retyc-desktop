//go:build !darwin

package ui

import "github.com/retyc/retyc-desktop/internal/lang"

// osName is the system, in the messages about what it refuses.
const osName = "Windows"

// The texts that name the system or a part of it, for Windows (texts_darwin.go
// has the ones of macOS).
var (
	// txtStaysInTray is the note of the status screen: closing the window
	// does not stop the agent.
	txtStaysInTray = lang.T("Retyc reste actif dans la zone de notification : fermer cette fenêtre ne l'arrête pas.",
		"Retyc keeps running in the notification area: closing this window does not stop it.")
	// txtAutostart is the setting of the launch at session start.
	txtAutostart = lang.T("Lancer au démarrage de Windows", "Start with Windows")
)

// shellReadsFiles is whether showing a folder is enough for the system to follow
// what its shortcuts name: Explorer does.
const shellReadsFiles = true
