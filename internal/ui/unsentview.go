package ui

import (
	"fmt"
	"strings"

	"github.com/retyc/retyc-desktop/internal/unsent"
)

// ActOpenUnsent opens the folder of the files that could not be sent.
const ActOpenUnsent = "open-unsent"

const (
	txtOpenUnsent = "Fichiers non envoyés"
	txtUnsent     = "Des fichiers du lecteur n'ont pas pu être envoyés. Une copie est gardée sur ce poste, dans le " +
		"dossier « Non envoyés » : recopiez-les sur le lecteur, puis supprimez-les de ce dossier."
	txtUnsentHeld = "Des fichiers du lecteur n'ont pu être ni envoyés, ni copiés dans le dossier « Non envoyés ». " +
		"Libérez de l'espace disque, puis relancez Retyc : il les y placera."
)

// UnsentNotice is the notification of files that could not be sent. It names
// none: a notification may show on a locked screen.
func UnsentNotice(b unsent.Batch) string {
	count := func(n int, one, many string) string {
		if n == 1 {
			return "Un fichier " + one
		}

		return fmt.Sprintf("%d fichiers %s", n, many)
	}
	var parts []string
	if b.Saved > 0 {
		parts = append(parts, count(b.Saved, "n'a pas pu être envoyé.", "n'ont pas pu être envoyés.")+
			" Une copie est gardée dans le dossier « Non envoyés » : ouvrez Retyc.")
	}
	if b.Held > 0 {
		parts = append(parts, count(b.Held, "n'a pu être ni envoyé, ni copié.", "n'ont pu être ni envoyés, ni copiés.")+
			" Libérez de l'espace disque, puis relancez Retyc.")
	}
	if b.Exposed > 0 {
		parts = append(parts, count(b.Exposed, "n'a pu être ni envoyé, ni gardé.", "n'ont pu être ni envoyés, ni gardés.")+
			" Enregistrez de nouveau votre travail ailleurs que sur le lecteur.")
	}
	if b.Unchanged > 0 {
		parts = append(parts, count(b.Unchanged, "n'a pas pu être redimensionné.", "n'ont pas pu être redimensionnés.")+
			" Sur Retyc, rien n'a changé : aucun contenu n'est perdu.")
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
		v.Tone, v.Message = "warning", txtUnsent
		if st.Held > 0 {
			v.Message = txtUnsentHeld
		}
	case "welcome", "message", "passphrase":
	default:
		return v
	}
	if st.Files {
		v.Buttons = append(v.Buttons, Button{ActOpenUnsent, txtOpenUnsent, false})
	}

	return v
}
