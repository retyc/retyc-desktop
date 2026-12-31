package ui

// The texts that name the system or a part of it, for macOS (texts_other.go
// has the ones of Windows).
const (
	// osName is the system, in the messages about what it refuses.
	osName = "macOS"
	// txtStaysInTray is the note of the status screen: closing the window
	// does not stop the agent.
	txtStaysInTray = "Retyc reste actif dans la barre des menus : fermer cette fenêtre ne l'arrête pas."
	// txtAutostart is the setting of the launch at session start, in the words
	// of the System Settings.
	txtAutostart = "Ouvrir à la connexion"
)

// shellReadsFiles is whether showing a folder is enough for the system to follow
// what its shortcuts name: the Finder does not.
const shellReadsFiles = false
