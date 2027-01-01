//go:build !darwin && !linux

package ui

import "github.com/retyc/retyc-desktop/internal/lang"

// osName is the system, in the messages about what it refuses.
const osName = "Windows"

// The texts that name the system or a part of it, for Windows (texts_darwin.go
// and texts_linux.go have the others).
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

// marksSecrets is whether a passphrase can be copied with the mark that keeps it
// out of the history of the clipboard.
const marksSecrets = true

// txtVault explains agent.ProblemVault.
var txtVault = [2]lang.Text{
	lang.T("Coffre inaccessible", "Vault not accessible"),
	lang.T("Retyc n'a pas pu lire ses informations de connexion protégées sur ce poste. "+
		"Rien n'a été effacé. Réessayez ; si le problème persiste, déconnectez-vous puis reconnectez-vous.",
		"Retyc could not read its protected login information on this computer. Nothing was deleted. Try "+
			"again; if the problem persists, log out then log in again."),
}
