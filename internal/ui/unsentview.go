package ui

import (
	"strconv"
	"strings"

	"github.com/retyc/retyc-desktop/internal/lang"
	"github.com/retyc/retyc-desktop/internal/unsent"
)

// ActOpenUnsent opens the folder of the files that could not be sent.
const ActOpenUnsent = "open-unsent"

var (
	txtOpenUnsent = lang.T("Fichiers non envoyés", "Unsent files")
	txtUnsent     = lang.T(
		"Des fichiers du lecteur n'ont pas pu être envoyés. Une copie est gardée sur ce poste, dans le "+
			"dossier « Unsent » : recopiez-les sur le lecteur, puis supprimez-les de ce dossier.",
		"Files on the drive could not be sent. A copy is kept on this computer, in the \"Unsent\" folder: "+
			"copy them back to the drive, then delete them from this folder.")
	txtUnsentHeld = lang.T("Des fichiers du lecteur n'ont pu être ni envoyés, ni copiés dans le dossier « Unsent ». "+
		"Libérez de l'espace disque, puis relancez Retyc : il les y placera.",
		"Files on the drive could be neither sent nor copied to the \"Unsent\" folder. Free up disk "+
			"space, then restart Retyc: it will put them there.")
)

// UnsentNotice is the notification of files that could not be sent. It names
// none: a notification may show on a locked screen.
func UnsentNotice(b unsent.Batch) string {
	count := func(n int, one, many, en string) string {
		if n == 1 {
			return lang.Say("Un fichier "+one, "One file "+en)
		}

		return strconv.Itoa(n) + lang.Say(" fichiers "+many, " files "+en)
	}
	var parts []string
	if b.Saved > 0 {
		parts = append(parts, count(b.Saved, "n'a pas pu être envoyé.", "n'ont pas pu être envoyés.", "could not be sent.")+
			lang.Say(" Une copie est gardée dans le dossier « Unsent » : ouvrez Retyc.",
				" A copy is kept in the \"Unsent\" folder: open Retyc."))
	}
	if b.Held > 0 {
		parts = append(parts, count(b.Held, "n'a pu être ni envoyé, ni copié.", "n'ont pu être ni envoyés, ni copiés.",
			"could be neither sent nor copied.")+
			lang.Say(" Libérez de l'espace disque, puis relancez Retyc.",
				" Free up disk space, then restart Retyc."))
	}
	if b.Exposed > 0 {
		parts = append(parts, count(b.Exposed, "n'a pu être ni envoyé, ni gardé.", "n'ont pu être ni envoyés, ni gardés.",
			"could be neither sent nor kept.")+
			lang.Say(" Enregistrez de nouveau votre travail ailleurs que sur le lecteur.",
				" Save your work again somewhere other than the drive."))
	}
	if b.Unchanged > 0 {
		parts = append(parts, count(b.Unchanged, "n'a pas pu être redimensionné.", "n'ont pas pu être redimensionnés.",
			"could not be resized.")+
			lang.Say(" Sur Retyc, rien n'a changé : aucun contenu n'est perdu.",
				" Nothing changed on Retyc: no content is lost."))
	}

	return strings.Join(parts, " ")
}

// WithUnsent adds to v, the screen of the state of the agent, the files that
// could not be sent, until the user empties their folder.
func WithUnsent(v View, overlay Overlay, st unsent.State) View {
	if overlay != NoOverlay || !st.Files && st.Held == 0 {
		return v
	}
	switch v.Screen {
	case "status":
		v.Tone, v.Message = "warning", txtUnsent.String()
		if st.Held > 0 {
			v.Message = txtUnsentHeld.String()
		}
	case "welcome", "message", "passphrase":
	default:
		return v
	}
	if st.Files {
		v.Buttons = append(v.Buttons, Button{ActOpenUnsent, txtOpenUnsent.String(), false})
	}

	return v
}
