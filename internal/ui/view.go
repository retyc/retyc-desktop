// Package ui is the interface of the agent: an icon in the notification area,
// or in the menu bar of macOS, with its menu, and one small window for the
// login, the passphrase, the problems, the status of the agent and the
// transfers (package transfer). It follows the agent (package agent) and calls
// it; it holds no state of its own but the confirmation of a logout.
//
// This file and transferview.go, the view model, are the same on every
// platform and hold the texts of the interface, but the ones that name the
// system (texts_*.go). They are in French and in English, after the language of
// the system (package lang). The glue with Wails (app.go) is built on
// these systems only.
package ui

import (
	"slices"
	"strings"

	"github.com/retyc/retyc-desktop/internal/agent"
	"github.com/retyc/retyc-desktop/internal/buildinfo"
	"github.com/retyc/retyc-desktop/internal/lang"
	"github.com/retyc/retyc-desktop/internal/settings"
	"github.com/retyc/retyc-desktop/internal/transfer"
)

// Overlay is a screen of the window that is not a state of the agent.
type Overlay int

// The overlays.
const (
	NoOverlay Overlay = iota
	// ConfirmLogout asks whether to log out.
	ConfirmLogout
	// SettingsOverlay shows the settings screen.
	SettingsOverlay
)

// Action IDs, sent back by the window.
const (
	ActLogin         = "login"
	ActCancelLogin   = "cancel-login"
	ActReopenBrowser = "reopen-browser"
	ActUnlock        = "unlock"
	ActRetry         = "retry"
	ActOpenWeb       = "open-web"
	ActClose         = "close"
	ActLogout        = "logout"
	ActLogoutConfirm = "logout-confirm"
	ActLogoutCancel  = "logout-cancel"
	ActSettings      = "settings"
	ActCancel        = "cancel"
	ActQuit          = "quit"
	// ActRestart starts the program that an upgrade installed.
	ActRestart = "restart"
	// ActRestartFiles ends the file manager, for it to read the extension.
	ActRestartFiles = "restart-files"
	ActOpenRetyc    = "open-retyc"
	// ActShowState leaves the screen for the one of the state of the agent, as
	// MenuIDShow does. Only a window without a tray icon has it.
	ActShowState = "show-state"
	// ActUpdate opens the page to download the newer release from.
	ActUpdate = "update"
)

// ActionMenuID returns the menu item an action of the window does the same
// as (the status screen offers some of the items of the menu), and whether
// there is one.
func ActionMenuID(id string) (string, bool) {
	switch id {
	case ActTransfer:
		return MenuIDTransfer, true
	case ActSent:
		return MenuIDSent, true
	case ActReceived:
		return MenuIDReceived, true
	case ActSettings:
		return MenuIDSettings, true
	case ActLogout:
		return MenuIDLogout, true
	case ActQuit:
		return MenuIDQuit, true
	case ActOpenRetyc:
		return MenuIDOpenRetyc, true
	case ActShowState:
		return MenuIDShow, true
	case ActUpdate:
		return MenuIDUpdate, true
	}

	return "", false
}

// Button is a button of the window.
type Button struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Primary bool   `json:"primary"`
}

// View is what the window shows. Its fields are JSON for the page.
type View struct {
	// Draft numbers the transfers being prepared, whatever the screen: the page
	// empties the form, seen or not, when it changes.
	Draft uint64 `json:"draft"`
	// Screen names the layout: "welcome", "waiting", "passphrase", "busy",
	// "message", "status", "menu", "settings", "transfer", "sent",
	// "received".
	Screen string `json:"screen"`
	// Tone colours the message: "", "warning", "error", "success".
	Tone    string `json:"tone"`
	Title   string `json:"title"`
	Message string `json:"message"`
	// Account names the logged-in account (status screen).
	Account string `json:"account,omitempty"`
	// Code is the code of the device login, to compare in the browser.
	Code string `json:"code,omitempty"`
	// Error is shown under the passphrase field.
	Error string `json:"error,omitempty"`
	// Passphrase shows the passphrase field.
	Passphrase bool `json:"passphrase"`
	// Reveal names the button that shows what is typed there.
	Reveal string `json:"reveal,omitempty"`
	// Spinner shows that something is running.
	Spinner bool     `json:"spinner"`
	Buttons []Button `json:"buttons"`
	// Hint is a small line at the bottom.
	Hint string `json:"hint,omitempty"`
	// Gear is the action of the gear in the corner (status screen).
	Gear *Button `json:"gear,omitempty"`
	// Footer holds the discreet actions under everything else (status
	// screen).
	Footer []Button `json:"footer,omitempty"`
	// Version names the build, under the footer (status screen).
	Version string `json:"version,omitempty"`
	// Transfer is set on the transfer screen.
	Transfer *TransferView `json:"transfer,omitempty"`
	// Sent is set on the screen of the sent transfers.
	Sent *SentView `json:"sent,omitempty"`
	// Received is set on the screen of the received transfers.
	Received *ReceivedView `json:"received,omitempty"`
	// Seq orders the views sent to the page: the answer to its first
	// request may arrive after an event carrying a newer view.
	Seq uint64 `json:"seq"`
	// Lang is the language of the texts, for the page to declare.
	Lang string `json:"lang"`
}

const appName = "Retyc"

// The texts of the interface.
var (
	tagline = lang.T("Vos échanges de fichiers, chiffrés de bout en bout.",
		"Your file exchanges, end-to-end encrypted.")

	// txtReady is the title of the status screen.
	txtReady = lang.T("Prêt", "Ready")

	txtLogin         = lang.T("Se connecter", "Log in")
	txtCancel        = lang.T("Annuler", "Cancel")
	txtReopenBrowser = lang.T("Rouvrir le navigateur", "Reopen the browser")
	txtUnlock        = lang.T("Déverrouiller", "Unlock")
	txtRetry         = lang.T("Réessayer", "Try again")
	txtOpenWeb       = lang.T("Ouvrir l'application web", "Open the web app")
	txtClose         = lang.T("Fermer", "Close")
	txtLogout        = lang.T("Se déconnecter", "Log out")
	txtGetLatest     = lang.T("Télécharger la dernière version", "Download the latest version")
)

// The items of the menu of the notification area icon.
var (
	// MenuOpenRetyc opens the web application, which does what the agent
	// does not (sharing, transfers, administration).
	MenuOpenRetyc = lang.T("Accéder à Retyc", "Open Retyc on the web")
	MenuShowLogin = lang.T("Se connecter…", "Log in…")
	MenuShowError = lang.T("Afficher le problème…", "Show the problem…")
	// MenuShowStatus opens the status screen.
	MenuShowStatus = lang.T("Afficher l'état…", "Show the status…")
	MenuLogout     = lang.T("Se déconnecter", "Log out")
	MenuQuit       = lang.T("Quitter", "Quit")
)

// NotifyTitle is the title of the notifications.
const NotifyTitle = "Retyc"

// WindowFailedNotice tells that the window could not be opened.
var WindowFailedNotice = lang.T("La fenêtre n'a pas pu s'ouvrir. Retyc reste actif : réessayez dans un instant, "+
	"puis redémarrez l'ordinateur si le problème persiste.",
	"The window could not be opened. Retyc is still running: try again in a moment, then restart the "+
		"computer if the problem persists.")

// problemTexts explain the problems: a title and a message.
var problemTexts = map[agent.Problem][2]lang.Text{
	agent.ProblemVault: txtVault,
	agent.ProblemKeyring: {
		lang.T("Trousseau de clés manquant", "Keyring missing"),
		lang.T("Retyc protège votre connexion avec le trousseau de clés de votre session (Secret Service), et n'en "+
			"trouve aucun. Installez ou démarrez-en un, par exemple GNOME Keyring, oo7 ou KWallet, rouvrez votre "+
			"session, puis réessayez.",
			"Retyc protects your login with the keyring of your session (Secret Service), and cannot find one. "+
				"Install or start one, for example GNOME Keyring, oo7 or KWallet, log in to your session again, "+
				"then try again."),
	},
	agent.ProblemOtherKeyring: {
		lang.T("Connexion enregistrée illisible", "Saved login not readable"),
		lang.T("La clé qui protège votre connexion n'est pas dans le trousseau de clés de cette session : il est "+
			"nouveau, ou ce n'est pas celui que vous utilisez d'habitude. Rien n'a été effacé. Ouvrez votre session "+
			"habituelle, puis réessayez, ou connectez-vous à nouveau : cette connexion remplacera l'ancienne, qui "+
			"restera valide sur le serveur jusqu'à son expiration.",
			"The key that protects your login is not in the keyring of this session: it is new, or not the one "+
				"you usually use. Nothing was deleted. Open your usual session, then try again, or log in again: "+
				"this login will replace the former one, which stays valid on the server until it expires."),
	},
	agent.ProblemNoKey: {
		lang.T("Aucune clé de chiffrement", "No encryption key"),
		lang.T("Votre compte n'a pas encore de clé de chiffrement. Créez-la dans l'application web Retyc, "+
			"puis revenez ici et cliquez sur « Réessayer ».",
			"Your account does not have an encryption key yet. Create it in the Retyc web app, then come back "+
				"here and click \"Try again\"."),
	},
	agent.ProblemSessionEnded: {
		lang.T("Session terminée", "Session ended"),
		lang.T("Votre session Retyc a pris fin. Reconnectez-vous pour continuer.",
			"Your Retyc session has ended. Log in again to continue."),
	},
	agent.ProblemLoginExpired: {
		lang.T("Connexion expirée", "Login expired"),
		lang.T("La connexion n'a pas été validée à temps dans le navigateur. Recommencez.",
			"The login was not approved in the browser in time. Start again."),
	},
	agent.ProblemLoginDenied: {
		lang.T("Connexion refusée", "Login denied"),
		lang.T("La connexion a été refusée dans le navigateur.", "The login was denied in the browser."),
	},
	agent.ProblemLoginFailed: {
		lang.T("Connexion impossible", "Login failed"),
		lang.T("La connexion n'a pas abouti. Réessayez dans un instant.",
			"The login did not complete. Try again in a moment."),
	},
	agent.ProblemUnreachable: {
		lang.T("Retyc injoignable", "Retyc unreachable"),
		lang.T("Le service Retyc ne répond pas. Vérifiez votre connexion à Internet ; "+
			"Retyc réessaie automatiquement.",
			"The Retyc service is not responding. Check your Internet connection; Retyc tries again "+
				"automatically."),
	},
	agent.ProblemUpgrade: {
		lang.T("Mise à jour requise", "Update required"),
		lang.T("Cette version de Retyc Desktop n'est plus acceptée par le service. "+
			"Installez la dernière version.",
			"This version of Retyc Desktop is no longer accepted by the service. Install the latest version."),
	},
	agent.ProblemRevoke: {
		lang.T("Déconnecté de ce poste seulement", "Logged out of this computer only"),
		lang.T("Votre connexion a été effacée de ce poste, mais le serveur n'a pas pu en être averti : elle peut y "+
			"rester valide jusqu'à son expiration. Vous n'avez rien à faire.",
			"Your login was deleted from this computer, but the server could not be told: it may remain valid "+
				"there until it expires. You do not need to do anything."),
	},
	agent.ProblemForbidden: {
		lang.T("Accès refusé", "Access denied"),
		lang.T("Le service Retyc refuse l'accès à votre compte. Contactez votre administrateur, "+
			"ou déconnectez-vous puis reconnectez-vous.",
			"The Retyc service denies access to your account. Contact your administrator, or log out then log "+
				"in again."),
	},
}

// problemText explains a problem: a title and a message.
func problemText(p agent.Problem) (title, message string) {
	if t, ok := problemTexts[p]; ok {
		return t[0].String(), t[1].String()
	}

	return lang.Say("Un problème est survenu", "Something went wrong"), lang.Say(
		"Retyc a rencontré une erreur inattendue. Réessayez dans un instant.",
		"Retyc ran into an unexpected error. Try again in a moment.")
}

// Describe returns what the window shows for st and the overlay.
func Describe(st agent.Status, overlay Overlay) View {
	switch overlay {
	case ConfirmLogout:
		return describeLogout()
	case SettingsOverlay:
		return View{Screen: "settings", Title: txtSettings.String()}
	default:
	}
	if v, ok := describeActivity(st); ok {
		return v
	}

	switch st.State {
	case agent.Disconnected:
		return describeDisconnected(st)
	case agent.Ready:
		return describeReady(st)
	case agent.Offline:
		v := message("warning", agent.ProblemUnreachable, ActRetry, txtRetry.String())
		v.Buttons = append(v.Buttons, Button{ActClose, txtClose.String(), false})

		return v
	case agent.Error:
		return describeError(st)
	}

	return message("error", agent.ProblemInternal, ActRetry, txtRetry.String())
}

// txtStaysHidden is txtStaysInTray on a desktop that shows no icon.
var txtStaysHidden = lang.T("Retyc reste actif une fois cette fenêtre fermée. Lancez-le de nouveau pour la rouvrir.",
	"Retyc keeps running once this window is closed. Start it again to reopen it.")

// WithoutTray adds to v what the menu of the icon offers, for a desktop that
// shows no icon (GNOME without an extension): the window is then the only way
// to it. st is the status that v describes.
func WithoutTray(v View, st agent.Status) View {
	switch v.Screen {
	case "status":
		v.Hint = txtStaysHidden.String()
	case "transfer", "sent", "received", "menu":
		v.Footer = []Button{{ActShowState, ShowLabel(st), false}, {ActQuit, MenuQuit.String(), false}}
	case "welcome", "waiting", "passphrase", "busy":
		outOfTray(&v, st)
	case "message":
		// The questions have their own ways out; their answers come first.
		for _, b := range v.Buttons {
			if b.ID == ActRetry || b.ID == ActClose {
				outOfTray(&v, st)

				break
			}
		}
	}

	return v
}

// WithStaleFileManager offers on the status screen to restart the file manager of
// this command, "" for none, which must start again to show "Send with Retyc": it was running
// when the package was installed.
func WithStaleFileManager(v View, command string) View {
	if command == "" || v.Screen != "status" {
		return v
	}
	v.Buttons = append(slices.Clone(v.Buttons), Button{
		ActRestartFiles, lang.Say("Redémarrer le gestionnaire de fichiers", "Restart the file manager"), false,
	})
	v.Hint = lang.Say("Pour avoir « Envoyer avec Retyc » dans le menu de vos fichiers. Leurs fenêtres se fermeront, "+
		"et une copie en cours s'arrêtera.",
		"To have \"Send with Retyc\" in the menu of your files. Their windows will close, and a copy in progress "+
			"will stop.")

	return v
}

// The notices of a program replaced, or removed, under the agent.
var (
	ReplacedNotice = lang.T("Retyc a été mis à jour. Redémarrez-le depuis sa fenêtre pour utiliser la nouvelle version.",
		"Retyc was updated. Restart it from its window to use the new version.")
	RemovedNotice = lang.T("Retyc a été désinstallé : il se ferme.", "Retyc was uninstalled: it is closing.")
)

// WithRestart offers, on the screens of the agent at rest, to start the version
// that an upgrade installed.
func WithRestart(v View) View {
	if v.Screen != "status" && v.Screen != "welcome" {
		return v
	}
	v.Buttons = append(slices.Clone(v.Buttons),
		Button{ActRestart, lang.Say("Redémarrer Retyc", "Restart Retyc"), false})
	v.Hint = lang.Say("Retyc a été mis à jour. Redémarrez-le pour utiliser la nouvelle version.",
		"Retyc was updated. Restart it to use the new version.")

	return v
}

// UpdateNotice is the notification of a newer release.
func UpdateNotice(version string) string {
	return lang.Say("Retyc "+version+" est disponible.", "Retyc "+version+" is available.")
}

// updateLabel names the download of the newer release.
func updateLabel(version string) string {
	return lang.Say("Télécharger la version "+version, "Download version "+version)
}

// WithUpdate offers, on the screens of the agent at rest, to download the newer
// release version, "" for none.
func WithUpdate(v View, version string) View {
	if version == "" || (v.Screen != "status" && v.Screen != "welcome") ||
		slices.ContainsFunc(v.Buttons, func(b Button) bool { return b.ID == ActUpdate }) {
		return v
	}
	v.Buttons = append(slices.Clone(v.Buttons), Button{ActUpdate, updateLabel(version), false})

	return v
}

// outOfTray adds the settings, the transfers, the logout and the exit to a
// screen of the state of the agent.
func outOfTray(v *View, st agent.Status) {
	v.Gear = &Button{ActSettings, txtSettings.String(), false}
	if st.Activity == agent.Idle && ShowsTransfer(st) {
		v.Footer = append(v.Footer, Button{ActTransfer, MenuNewTransfer.String(), false},
			Button{ActTransfers, txtTransfers.String(), false})
	}
	loggedOut := st.State == agent.Disconnected
	for _, b := range v.Buttons {
		loggedOut = loggedOut || b.ID == ActLogout
	}
	if !loggedOut {
		v.Footer = append(v.Footer, Button{ActLogout, txtLogout.String(), false})
	}
	v.Footer = append(v.Footer, Button{ActQuit, MenuQuit.String(), false})
}

// describeReady is the status screen: the account, the actions of every day, the
// gear of the settings, and the ways out at the bottom.
func describeReady(st agent.Status) View {
	v := View{
		Screen: "status", Tone: "success", Title: txtReady.String(),
		Message: lang.Say("Vous êtes connecté à Retyc sur ce poste.",
			"You are logged in to Retyc on this computer."),
		Buttons: []Button{
			{ActTransfer, MenuNewTransfer.String(), true},
			{ActTransfers, txtTransfers.String(), false},
			{ActOpenRetyc, MenuOpenRetyc.String(), false},
		},
		Hint:    txtStaysInTray.String(),
		Gear:    &Button{ActSettings, txtSettings.String(), false},
		Footer:  []Button{{ActLogout, txtLogout.String(), false}, {ActQuit, MenuQuit.String(), false}},
		Version: "Version " + buildinfo.Version,
	}
	if st.Account != "" {
		v.Account = lang.Say("Connecté en tant que "+st.Account, "Logged in as "+st.Account)
	}

	return v
}

// describeLogout asks whether to log out.
func describeLogout() View {
	return View{
		Screen: "message", Tone: "warning", Title: lang.Say("Se déconnecter ?", "Log out?"),
		Message: lang.Say("Pour utiliser de nouveau Retyc sur ce poste, il faudra vous reconnecter.",
			"To use Retyc on this computer again, you will have to log in again."),
		Buttons: []Button{{ActLogoutConfirm, txtLogout.String(), true}, {ActLogoutCancel, txtCancel.String(), false}},
	}
}

// describeActivity returns the screen of something running.
func describeActivity(st agent.Status) (View, bool) {
	switch st.Activity {
	case agent.WaitingLogin:
		v := View{
			Screen: "waiting", Spinner: true, Title: lang.Say("En attente de validation dans le navigateur…",
				"Waiting for approval in the browser…"),
			Message: lang.Say("Identifiez-vous dans la page qui vient de s'ouvrir. Vérifiez que le code affiché "+
				"correspond à celui-ci :",
				"Log in on the page that just opened. Check that the code shown there matches this one:"),
			Buttons: []Button{
				{ActReopenBrowser, txtReopenBrowser.String(), false},
				{ActCancelLogin, txtCancel.String(), false},
			},
			Hint: lang.Say("Cette fenêtre continue toute seule une fois la connexion validée.",
				"This window continues by itself once the login is approved."),
		}
		if st.Login != nil {
			v.Code = st.Login.UserCode
		}

		return v, true
	case agent.Starting:
		return busy(lang.Say("Connexion à Retyc…", "Connecting to Retyc…")), true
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

func describeDisconnected(st agent.Status) View {
	v := View{
		Screen: "welcome", Title: lang.Say("Bienvenue sur Retyc", "Welcome to Retyc"), Message: tagline.String(),
		Buttons: []Button{{ActLogin, txtLogin.String(), true}},
		Hint:    lang.Say("La connexion se fait dans votre navigateur.", "You log in from your browser."),
	}
	if st.Problem != agent.NoProblem {
		title, msg := problemText(st.Problem)
		v.Tone, v.Title, v.Message = "warning", title, msg
	}
	if st.Problem == agent.ProblemUpgrade {
		v.Buttons = append(v.Buttons, Button{ActUpdate, txtGetLatest.String(), false})
	}

	return v
}

func describeError(st agent.Status) View {
	switch st.Problem {
	case agent.ProblemNoKey:
		v := message("warning", st.Problem, ActRetry, txtRetry.String())
		if st.WebURL != "" {
			v.Buttons = []Button{{ActOpenWeb, txtOpenWeb.String(), true}, {ActRetry, txtRetry.String(), false}}
		}

		return v
	case agent.ProblemUpgrade:
		v := message("error", st.Problem, ActUpdate, txtGetLatest.String())
		v.Buttons = append(v.Buttons, Button{ActClose, txtClose.String(), false})

		return v
	case agent.ProblemOtherKeyring:
		v := message("warning", st.Problem, ActLogin, txtLogin.String())
		v.Buttons = append(v.Buttons, Button{ActRetry, txtRetry.String(), false},
			Button{ActLogout, txtLogout.String(), false})
		if st.LoginProblem != agent.NoProblem {
			v.Title, v.Message = problemText(st.LoginProblem)
			v.Hint = lang.Say("L'ancienne connexion est toujours enregistrée sur ce poste, mais sa clé n'est pas dans "+
				"le trousseau de clés de cette session.",
				"The former login is still saved on this computer, but its key is not in the keyring of this session.")
		}

		return v
	case agent.ProblemForbidden:
		v := message("error", st.Problem, ActRetry, txtRetry.String())
		v.Buttons = append(v.Buttons, Button{ActLogout, txtLogout.String(), false})

		return v
	default:
		return message("error", st.Problem, ActRetry, txtRetry.String())
	}
}

// Tooltip returns the tooltip of the notification area icon.
func Tooltip(st agent.Status) string {
	return appName + " — " + StatusLine(st)
}

// TrayBadge is the status dot of the tray icon.
type TrayBadge int

// The tray icons, one per status dot (internal/ui/icons/tray-*.ico).
const (
	// BadgeOK: the agent is Ready, and all is well (blue, green dot).
	BadgeOK TrayBadge = iota
	// BadgeWarn: the user is expected, or the agent is at work (blue,
	// orange dot).
	BadgeWarn
	// BadgeOff: disconnected (blue, red dot).
	BadgeOff
	// BadgeOffline: the API cannot be reached (grey, orange dot).
	BadgeOffline
	// BadgeError: the agent is stuck on an error (grey, red dot).
	BadgeError
)

// TrayIcon is the status dot shown on the tray icon for st.
func TrayIcon(st agent.Status) TrayBadge {
	switch st.State {
	case agent.Offline:
		return BadgeOffline
	case agent.Error:
		return BadgeError
	case agent.Disconnected:
		if st.Activity == agent.Idle {
			return BadgeOff
		}
	case agent.Ready:
		if st.Activity == agent.Idle && st.Problem == agent.NoProblem {
			return BadgeOK
		}
	}

	return BadgeWarn
}

// StatusLine says in a few words where the agent stands, for the tooltip
// and the first line of the menu.
func StatusLine(st agent.Status) string {
	switch st.Activity {
	case agent.WaitingLogin:
		return lang.Say("Connexion en cours", "Logging in")
	case agent.Starting:
		return lang.Say("Démarrage", "Starting")
	case agent.Idle:
	}
	switch st.State {
	case agent.Ready:
		return txtReady.String()
	case agent.Offline:
		return lang.Say("Hors ligne", "Offline")
	case agent.Disconnected:
		return lang.Say("Déconnecté", "Logged out")
	case agent.Error:
		title, _ := problemText(st.Problem)

		return title
	}

	return ""
}

// ReadyNotice is the notification of an agent Ready, after the user
// logged in.
var ReadyNotice = lang.T("Retyc est prêt", "Retyc is ready")

// AttentionNotice is the notification of a state that needs the user, when
// the window opens without being asked (a problem, session ended).
func AttentionNotice(st agent.Status) string {
	title, _ := problemText(st.Problem)

	return title
}

// ShowLabel is the label of the menu item that opens the window.
func ShowLabel(st agent.Status) string {
	switch st.State {
	case agent.Ready:
		return MenuShowStatus.String()
	case agent.Disconnected:
		return MenuShowLogin.String()
	default:
		return MenuShowError.String()
	}
}

// NeedsWindow reports whether the window should open by itself when the
// agent moves from before to st: when it needs the user and did not before,
// or needs something else (a new problem).
func NeedsWindow(before, st agent.Status) bool {
	if st.Activity != agent.Idle {
		return false
	}
	need := func(s agent.Status) bool {
		return s.State == agent.Disconnected || s.State == agent.Error
	}

	return need(st) && (!need(before) || before.State != st.State ||
		before.Problem != st.Problem && st.Problem != agent.NoProblem)
}

// The texts of the settings screen (« Réglages »).

// MenuSettings is the menu item of the settings.
var MenuSettings = lang.T("Réglages…", "Settings…")

// txtSettings is the title of the settings screen, and the name of the gear.
var txtSettings = lang.T("Réglages", "Settings")

func settingsLabels() FormLabels {
	return FormLabels{
		Title:          txtSettings.String(),
		Save:           lang.Say("Enregistrer", "Save"),
		Cancel:         lang.Say("Annuler", "Cancel"),
		Defaults:       lang.Say("Valeurs par défaut", "Default values"),
		OpenLogs:       lang.Say("Ouvrir le dossier des journaux", "Open the log folder"),
		ConfirmRelogin: txtConfirmRelogBt.String(),
	}
}

func settingsSections() []SectionSpec {
	return []SectionSpec{
		{ID: "general", Title: lang.Say("Général", "General")},
		{ID: "network", Title: lang.Say("Réseau et performances", "Network and performance")},
		{ID: "advanced", Title: lang.Say("Avancé", "Advanced"), Collapsed: true},
	}
}

func settingsFields() []FieldSpec {
	conc := lang.Say("Requêtes simultanées, de 1 à 32.", "Simultaneous requests, from 1 to 32.")

	return []FieldSpec{
		{
			Key: "desktop.autostart", Section: "general", Kind: KindBool,
			Label: txtAutostart.String(),
		},
		{
			Key: "desktop.update_check", Section: "general", Kind: KindBool,
			Label: lang.Say("Vérifier les mises à jour", "Check for updates"),
			Hint: lang.Say("Une fois par jour, auprès de GitHub. Rien n'est installé sans vous.",
				"Once a day, from GitHub. Nothing is installed without you."),
		},
		{
			windowsOnly: true,
			Key:         "desktop.explorer_menu", Section: "general", Kind: KindBool,
			Label: lang.Say("« Envoyer avec Retyc » dans le menu de l'Explorateur",
				"\"Send with Retyc\" in the File Explorer menu"),
			Hint: lang.Say("Clic droit sur des fichiers ou des dossiers ; sous Windows 11, dans « Afficher d'autres options ».",
				"Right-click files or folders; on Windows 11, under \"Show more options\"."),
		},

		{
			Key: "api.concurrency.upload", Section: "network", Kind: KindNumber,
			Label: lang.Say("Envois en parallèle (par fichier)", "Parallel uploads (per file)"),
			Hint:  conc,
			Min:   1, Max: settings.MaxConcurrency,
		},
		{
			Key: "api.concurrency.download", Section: "network", Kind: KindNumber,
			Label: lang.Say("Téléchargements en parallèle (par fichier)", "Parallel downloads (per file)"),
			Hint: conc + lang.Say(" Chaque téléchargement garde jusqu'au double en mémoire (blocs de 8 Mo).",
				" Each download keeps up to twice that many blocks in memory (8 MB each)."),
			Min: 1, Max: settings.MaxConcurrency,
		},
		{
			Key: "api.retry.max_wait", Section: "network", Kind: KindDuration,
			Label: lang.Say("Attente maximale quand le service limite le débit",
				"Longest wait when the service limits the rate"),
			Hint: lang.Say("De 1s à 10m.", "From 1s to 10m."),
		},
		{
			Key: "api.retry.max_attempts", Section: "network", Kind: KindNumber,
			Label: lang.Say("Tentatives quand le service limite le débit",
				"Attempts when the service limits the rate"),
			Hint: lang.Say("De 1 à 100.", "From 1 to 100."),
			Min:  1, Max: settings.MaxRetryAttempt,
		},

		{
			Key: "api.base_url", Section: "advanced", Kind: KindURL,
			Label: lang.Say("Adresse du service Retyc", "Retyc service address"),
			Hint: lang.Say(
				"Changer de service vous déconnecte : il faudra vous reconnecter.",
				"Changing the service logs you out: you will have to log in again."),
		},
	}
}

// fieldErrorText words a setting that is not valid.
func fieldErrorText(e settings.FieldError) string {
	switch e.Kind {
	case settings.ErrRange:
		return lang.Say("Un nombre entre "+e.Min+" et "+e.Max+".", "A number between "+e.Min+" and "+e.Max+".")
	case settings.ErrNotNumber:
		return lang.Say("Un nombre entier.", "A whole number.")
	case settings.ErrDurationSpan:
		return lang.Say("Une durée entre "+e.Min+" et "+e.Max+".", "A duration between "+e.Min+" and "+e.Max+".")
	case settings.ErrNotDuration:
		return lang.Say("Une durée avec son unité : 30s, 5m, 1h.", "A duration with its unit: 30s, 5m, 1h.")
	case settings.ErrURL:
		return lang.Say("Une adresse https:// (http:// seulement pour localhost).",
			"An https:// address (http:// only for localhost).")
	}

	return lang.Say("Valeur invalide.", "Invalid value.")
}

// The texts of a change of API (texts_save.go has the ones of a save).
var (
	txtConfirmRelogin = lang.T("Changer l'adresse du service vous déconnecte de Retyc : "+
		"il faudra vous reconnecter. Continuer ?",
		"Changing the service address logs you out of Retyc: you will have to log in again. Continue?")
	txtConfirmRelogBt = lang.T("Changer de service", "Change service")
)

// ConfirmReloginText asks to confirm a change of API, which logs out.
func ConfirmReloginText(tr transfer.Snapshot) string {
	return strings.TrimSpace(logoutLoss(tr) + " " + txtConfirmRelogin.String())
}

// ActOpenLogs opens the folder of the logs (settings screen).
const ActOpenLogs = "open-logs"

// WindowState is where the window stands, for ReactTo.
type WindowState struct {
	// Started: the agent has settled after its start.
	Started bool
	// Shown: the window is on screen.
	Shown bool
}

// Reaction is what the interface does when the agent moves.
type Reaction struct {
	Show bool
	// Notice is a notification to show, "" for none.
	Notice string
}

// ReactTo returns what the interface does when the agent moves from before
// to st: a window on screen stays; a login that ends Ready with the window closed
// is told by a notification; a state that needs the user opens the window (with a
// notification when it was not on screen).
func ReactTo(before, st agent.Status, w WindowState) Reaction {
	switch {
	case st.State == agent.Ready && st.Activity == agent.Idle:
		if w.Started && !w.Shown && before.State == agent.Disconnected {
			return Reaction{Notice: ReadyNotice.String()}
		}
	case w.Started && NeedsWindow(before, st):
		r := Reaction{Show: true}
		if !w.Shown {
			r.Notice = AttentionNotice(st)
		}

		return r
	}

	return Reaction{}
}

// MenuEntry is an item of the menu of the notification area icon. The menu
// of Wails and the one shown from the keyboard are both made from it.
type MenuEntry struct {
	ID        string
	Label     string
	Enabled   bool
	Hidden    bool
	Separator bool
}

// The IDs of the menu items.
const (
	MenuIDStatus    = "status"
	MenuIDOpenRetyc = "open-retyc"
	MenuIDShow      = "show"
	MenuIDSettings  = "settings"
	MenuIDLogout    = "logout"
	MenuIDQuit      = "quit"
	MenuIDUpdate    = "update"
)

// MenuEntries returns the menu of the icon for st, the transfer and the newer
// release available, "" for none.
func MenuEntries(st agent.Status, tr transfer.Snapshot, update string) []MenuEntry {
	show := ShowLabel(st)

	return []MenuEntry{
		{ID: MenuIDStatus, Label: StatusLine(st)},
		{Separator: true},
		{ID: MenuIDTransfer, Label: TransferLabel(tr), Enabled: true},
		{ID: MenuIDReceived, Label: MenuReceived.String(), Enabled: true},
		{ID: MenuIDSent, Label: MenuSent.String(), Enabled: true},
		{ID: MenuIDOpenRetyc, Label: MenuOpenRetyc.String(), Enabled: true},
		{ID: MenuIDShow, Label: show, Enabled: true, Hidden: show == ""},
		{ID: MenuIDUpdate, Label: updateLabel(update), Enabled: true, Hidden: update == ""},
		{ID: MenuIDSettings, Label: MenuSettings.String(), Enabled: true},
		{
			ID: MenuIDLogout, Label: MenuLogout.String(),
			Enabled: st.State != agent.Disconnected || st.Activity == agent.WaitingLogin,
		},
		{Separator: true},
		{ID: MenuIDQuit, Label: MenuQuit.String(), Enabled: true},
	}
}
