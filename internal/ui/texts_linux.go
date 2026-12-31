package ui

import "github.com/retyc/retyc-desktop/internal/lang"

// osName is the system, in the messages about what it refuses.
const osName = "Linux"

// The texts that name the system or a part of it, for Linux (texts_other.go has
// the ones of Windows).
var (
	// txtStaysInTray is the note of the status screen: closing the window
	// does not stop the agent. WithoutTray has the one of a desktop without
	// icons.
	txtStaysInTray = lang.T("Retyc reste actif dans la zone de notification : fermer cette fenêtre ne l'arrête pas.",
		"Retyc keeps running in the notification area: closing this window does not stop it.")
	// txtAutostart is the setting of the launch at session start.
	txtAutostart = lang.T("Lancer à l'ouverture de la session", "Start when you log in to your session")
)

// shellReadsFiles is whether showing a folder is enough for the system to follow
// what its shortcuts name: the file managers of Linux run nothing for that.
const shellReadsFiles = false

// marksSecrets is whether a passphrase can be copied with the mark that keeps it
// out of the history of the clipboard: GTK 4 cannot give that mark
// (setSecretText). The window has no button for it then; the user can still
// select the passphrase.
const marksSecrets = false

// txtVault explains agent.ProblemVault: on Linux, the keyring is locked, or its
// service cannot ask for the password.
var txtVault = [2]lang.Text{
	lang.T("Trousseau de clés inaccessible", "Keyring not accessible"),
	lang.T("Retyc garde votre connexion dans le trousseau de clés de votre session, qui est verrouillé ou "+
		"indisponible. Rien n'a été effacé. Déverrouillez-le, par exemple en ouvrant votre session avec votre "+
		"mot de passe, puis réessayez.",
		"Retyc keeps your login in the keyring of your session, which is locked or not available. Nothing was "+
			"deleted. Unlock it, for example by logging in to your session with your password, then try again."),
}
