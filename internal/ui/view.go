// Package ui is the interface of the agent: an icon in the notification area
// with its menu, and one small window for the login, the passphrase and the
// problems. It follows the agent (package agent) and calls it; it holds no
// state of its own but the confirmation of a logout.
//
// This file, the view model, is the same on every platform and holds every
// text of the interface (French only for now; spec § 5 wants French or
// English after the language of the system). The glue with Wails is
// Windows only (app_windows.go).
package ui

import (
	"github.com/retyc/retyc-desktop/internal/agent"
)

// Overlay is a screen of the window that is not a state of the agent: the
// steps of a logout.
type Overlay int

// The overlays.
const (
	NoOverlay Overlay = iota
	// ConfirmLogout asks whether to log out.
	ConfirmLogout
	// BusyLogout says that files are open for writing and offers to force.
	BusyLogout
)

// Action IDs, sent back by the window.
const (
	ActLogin         = "login"
	ActCancelLogin   = "cancel-login"
	ActReopenBrowser = "reopen-browser"
	ActUnlock        = "unlock"
	ActRetry         = "retry"
	ActOpenWeb       = "open-web"
	ActOpenDrive     = "open-drive"
	ActClose         = "close"
	ActLogout        = "logout"
	ActLogoutConfirm = "logout-confirm"
	ActLogoutForce   = "logout-force"
	ActLogoutCancel  = "logout-cancel"
)

// Button is a button of the window.
type Button struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Primary bool   `json:"primary"`
}

// View is what the window shows. Its fields are JSON for the page.
type View struct {
	// Screen names the layout: "welcome", "waiting", "passphrase", "busy",
	// "message".
	Screen string `json:"screen"`
	// Tone colours the message: "", "warning", "error", "success".
	Tone    string `json:"tone"`
	Title   string `json:"title"`
	Message string `json:"message"`
	// Code is the code of the device login, to compare in the browser.
	Code string `json:"code,omitempty"`
	// Error is shown under the passphrase field.
	Error string `json:"error,omitempty"`
	// Passphrase shows the passphrase field.
	Passphrase bool `json:"passphrase"`
	// Spinner shows that something is running.
	Spinner bool     `json:"spinner"`
	Buttons []Button `json:"buttons"`
	// Hint is a small line at the bottom.
	Hint string `json:"hint,omitempty"`
}

// The texts of the interface.
const (
	appName = "Retyc"
	tagline = "Vos datarooms chiffrées de bout en bout, directement dans l'Explorateur."

	txtLogin         = "Se connecter"
	txtCancel        = "Annuler"
	txtReopenBrowser = "Rouvrir le navigateur"
	txtUnlock        = "Déverrouiller"
	txtRetry         = "Réessayer"
	txtOpenWeb       = "Ouvrir l'application web"
	txtOpenDrive     = "Ouvrir le lecteur"
	txtClose         = "Fermer"
	txtLogout        = "Se déconnecter"
	txtLogoutForce   = "Forcer la déconnexion"
)

// The items of the menu of the notification area icon.
const (
	MenuOpenDrive = "Ouvrir le lecteur"
	MenuShowLogin = "Se connecter…"
	MenuShowLock  = "Saisir la passphrase…"
	MenuShowError = "Afficher le problème…"
	MenuLogout    = "Se déconnecter"
	MenuQuit      = "Quitter"
)

// NotifyTitle is the title of the notifications.
const NotifyTitle = "Retyc"

// problemText explains a problem: a title and a message.
func problemText(p agent.Problem) (title, message string) {
	switch p {
	case agent.ProblemVault:
		return "Coffre inaccessible",
			"Retyc n'a pas pu lire ses informations de connexion protégées sur ce poste. " +
				"Rien n'a été effacé. Réessayez ; si le problème persiste, déconnectez-vous puis reconnectez-vous."
	case agent.ProblemNoKey:
		return "Aucune clé de chiffrement",
			"Votre compte n'a pas encore de clé de chiffrement. Créez-la dans l'application web Retyc, " +
				"puis revenez ici et cliquez sur « Réessayer »."
	case agent.ProblemSessionEnded:
		return "Session terminée", "Votre session Retyc a pris fin. Reconnectez-vous pour retrouver votre lecteur."
	case agent.ProblemLoginExpired:
		return "Connexion expirée", "La connexion n'a pas été validée à temps dans le navigateur. Recommencez."
	case agent.ProblemLoginDenied:
		return "Connexion refusée", "La connexion a été refusée dans le navigateur."
	case agent.ProblemLoginFailed:
		return "Connexion impossible", "La connexion n'a pas abouti. Réessayez dans un instant."
	case agent.ProblemUnreachable:
		return "Retyc injoignable", "Le service Retyc ne répond pas. Vérifiez votre connexion à Internet ; " +
			"Retyc réessaie automatiquement."
	case agent.ProblemUpgrade:
		return "Mise à jour requise", "Cette version de Retyc Desktop n'est plus acceptée par le service. " +
			"Installez la dernière version."
	case agent.ProblemDriver:
		return "WinFsp manquant", "Le composant WinFsp, nécessaire au lecteur Retyc, n'est pas installé sur ce poste. " +
			"Réinstallez Retyc Desktop ou demandez à votre administrateur."
	case agent.ProblemMount:
		return "Lecteur non monté", "Le lecteur Retyc n'a pas pu être monté. Réessayez dans un instant."
	case agent.ProblemKeyChanged:
		return "Passphrase à saisir de nouveau",
			"Votre passphrase ou votre clé a changé dans l'application web. Saisissez votre passphrase actuelle."
	case agent.ProblemFilesOpen:
		return "Fichiers ouverts", "Retyc doit démonter le lecteur, mais des fichiers y sont encore ouverts " +
			"en écriture. Enregistrez et fermez-les ; Retyc réessaie automatiquement."
	case agent.ProblemWrongPassphrase:
		return "Passphrase incorrecte", "Cette passphrase ne déverrouille pas votre clé."
	case agent.ProblemInternal, agent.NoProblem:
	}

	return "Un problème est survenu", "Retyc a rencontré une erreur inattendue. Réessayez dans un instant."
}

// Describe returns what the window shows for st and the overlay.
func Describe(st agent.Status, overlay Overlay) View {
	if v, ok := describeOverlay(overlay); ok {
		return v
	}
	if v, ok := describeActivity(st); ok {
		return v
	}

	switch st.State {
	case agent.Disconnected:
		return describeDisconnected(st.Problem)
	case agent.Locked:
		return describeLocked(st.Problem)
	case agent.Mounted:
		if st.Problem == agent.ProblemFilesOpen {
			return message("warning", st.Problem, ActOpenDrive, txtOpenDrive)
		}

		return View{
			Screen: "message", Tone: "success", Title: "Votre lecteur est prêt",
			Message: "Vos datarooms sont disponibles sur le lecteur " + st.Drive + " (un dossier par dataroom).",
			Buttons: []Button{{ActOpenDrive, txtOpenDrive, true}, {ActClose, txtClose, false}},
		}
	case agent.Offline:
		v := message("warning", agent.ProblemUnreachable, ActRetry, txtRetry)
		v.Buttons = append(v.Buttons, Button{ActClose, txtClose, false})

		return v
	case agent.Error:
		return describeError(st)
	}

	return message("error", agent.ProblemInternal, ActRetry, txtRetry)
}

// describeOverlay returns the screen of a logout step.
func describeOverlay(overlay Overlay) (View, bool) {
	switch overlay {
	case ConfirmLogout:
		return View{
			Screen: "message", Tone: "warning", Title: "Se déconnecter ?",
			Message: "Le lecteur Retyc sera retiré de ce poste. Pour le retrouver, il faudra vous reconnecter " +
				"et saisir de nouveau la passphrase de votre clé.",
			Buttons: []Button{{ActLogoutConfirm, txtLogout, true}, {ActLogoutCancel, txtCancel, false}},
		}, true
	case BusyLogout:
		return View{
			Screen: "message", Tone: "warning", Title: "Des fichiers sont ouverts",
			Message: "Des fichiers du lecteur Retyc sont encore ouverts en écriture. Enregistrez et fermez-les, " +
				"puis réessayez. Si vous forcez la déconnexion, leur contenu actuel est envoyé avant le démontage.",
			Buttons: []Button{
				{ActLogoutConfirm, txtRetry, true},
				{ActLogoutForce, txtLogoutForce, false},
				{ActLogoutCancel, txtCancel, false},
			},
		}, true
	case NoOverlay:
	}

	return View{}, false
}

// describeActivity returns the screen of something running.
func describeActivity(st agent.Status) (View, bool) {
	switch st.Activity {
	case agent.WaitingLogin:
		v := View{
			Screen: "waiting", Spinner: true, Title: "En attente de validation dans le navigateur…",
			Message: "Identifiez-vous dans la page qui vient de s'ouvrir. Vérifiez que le code affiché " +
				"correspond à celui-ci :",
			Buttons: []Button{{ActReopenBrowser, txtReopenBrowser, false}, {ActCancelLogin, txtCancel, false}},
			Hint:    "Cette fenêtre continue toute seule une fois la connexion validée.",
		}
		if st.Login != nil {
			v.Code = st.Login.UserCode
		}

		return v, true
	case agent.Starting:
		return busy("Connexion à Retyc…"), true
	case agent.Unlocking:
		return busy("Déverrouillage de votre clé…"), true
	case agent.Mounting:
		return busy("Montage du lecteur Retyc…"), true
	case agent.Unmounting:
		return busy("Démontage du lecteur…"), true
	case agent.Idle:
	}

	return View{}, false
}

func busy(title string) View {
	return View{Screen: "busy", Spinner: true, Title: title}
}

// message is a screen that explains problem with one primary action.
func message(tone string, problem agent.Problem, action, label string) View {
	title, msg := problemText(problem)

	return View{Screen: "message", Tone: tone, Title: title, Message: msg, Buttons: []Button{{action, label, true}}}
}

func describeDisconnected(p agent.Problem) View {
	v := View{
		Screen: "welcome", Title: "Bienvenue sur Retyc", Message: tagline,
		Buttons: []Button{{ActLogin, txtLogin, true}},
		Hint:    "La connexion se fait dans votre navigateur.",
	}
	if p != agent.NoProblem {
		title, msg := problemText(p)
		v.Tone, v.Title, v.Message = "warning", title, msg
	}

	return v
}

func describeLocked(p agent.Problem) View {
	v := View{
		Screen: "passphrase", Title: "Saisissez la passphrase de votre clé",
		Message: "Elle déverrouille votre clé de chiffrement sur ce poste. " +
			"Elle n'est demandée qu'une fois et n'est jamais enregistrée.",
		Passphrase: true,
		Buttons:    []Button{{ActUnlock, txtUnlock, true}},
		Hint:       "C'est la passphrase choisie à la création de votre clé dans l'application web.",
	}
	switch p {
	case agent.ProblemWrongPassphrase:
		v.Error = "Passphrase incorrecte. Vérifiez la saisie et réessayez."
	case agent.ProblemUnreachable:
		v.Error = "Retyc ne répond pas. Vérifiez votre connexion à Internet et réessayez."
	case agent.ProblemKeyChanged:
		_, v.Message = problemText(p)
	default:
	}

	return v
}

func describeError(st agent.Status) View {
	switch st.Problem {
	case agent.ProblemNoKey:
		v := message("warning", st.Problem, ActRetry, txtRetry)
		if st.WebURL != "" {
			v.Buttons = []Button{{ActOpenWeb, txtOpenWeb, true}, {ActRetry, txtRetry, false}}
		}

		return v
	case agent.ProblemUpgrade:
		v := message("error", st.Problem, ActClose, txtClose)

		return v
	default:
		return message("error", st.Problem, ActRetry, txtRetry)
	}
}

// Tooltip returns the tooltip of the notification area icon.
func Tooltip(st agent.Status) string {
	return appName + " — " + StatusLine(st)
}

// StatusLine says in a few words where the agent stands, for the tooltip
// and the first line of the menu.
func StatusLine(st agent.Status) string {
	switch st.Activity {
	case agent.WaitingLogin:
		return "Connexion en cours"
	case agent.Starting:
		return "Démarriage"
	case agent.Unlocking:
		return "Déverrouillage"
	case agent.Mounting:
		return "Montage du lecteur"
	case agent.Unmounting:
		return "Démontage du lecteur"
	case agent.Idle:
	}
	switch st.State {
	case agent.Mounted:
		if st.Problem == agent.ProblemFilesOpen {
			return "Fermez les fichiers ouverts"
		}

		return "Lecteur monté sur " + st.Drive
	case agent.Offline:
		return "Hors ligne"
	case agent.Locked:
		return "Passphrase requise"
	case agent.Disconnected:
		return "Déconnecté"
	case agent.Error:
		title, _ := problemText(st.Problem)

		return title
	}

	return ""
}

// MountedNotice is the notification of a drive mounted after the user
// logged in or unlocked.
func MountedNotice(drive string) string {
	return "Lecteur Retyc monté sur " + drive
}

// AttentionNotice is the notification of a state that needs the user, when
// the window opens without being asked (key changed, session ended).
func AttentionNotice(st agent.Status) string {
	title, _ := problemText(st.Problem)

	return title
}

// ShowLabel is the label of the menu item that opens the window, "" when
// the window has nothing to offer (the drive is mounted).
func ShowLabel(st agent.Status) string {
	switch {
	case st.State == agent.Mounted && st.Problem != agent.ProblemFilesOpen:
		return ""
	case st.State == agent.Disconnected:
		return MenuShowLogin
	case st.State == agent.Locked:
		return MenuShowLock
	default:
		return MenuShowError
	}
}

// NeedsWindow reports whether the window should open by itself when the
// agent moves from before to st: when it needs the user and did not before,
// or needs something else (the passphrase once the login is approved in the
// browser, a new problem).
func NeedsWindow(before, st agent.Status) bool {
	if st.Activity != agent.Idle {
		return false
	}
	need := func(s agent.Status) bool {
		return s.State == agent.Disconnected || s.State == agent.Locked || s.State == agent.Error ||
			s.Problem == agent.ProblemFilesOpen
	}

	return need(st) && (!need(before) || before.State != st.State ||
		before.Problem != st.Problem && st.Problem != agent.NoProblem)
}
