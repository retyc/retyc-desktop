//go:build !darwin

package ui

// The texts that name the system or a part of it, for Windows (texts_darwin.go
// has the ones of macOS).
const (
	// osName is the system, in the messages about what it refuses.
	osName = "Windows"
	// txtStaysInTray is the note of the status screen: closing the window
	// does not stop the agent.
	txtStaysInTray = "Retyc reste actif dans la zone de notification : fermer cette fenêtre ne l'arrête pas."
	// txtAutostart is the setting of the launch at session start.
	txtAutostart = "Lancer au démarrage de Windows"
)

// shellReadsFiles is whether showing a folder is enough for the system to follow
// what its shortcuts name: Explorer does.
const shellReadsFiles = true
