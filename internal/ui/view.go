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
	"github.com/retyc/retyc-desktop/internal/lang"
	"github.com/retyc/retyc-desktop/internal/settings"
	"github.com/retyc/retyc-desktop/internal/transfer"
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
	ActSettings      = "settings"
	ActQuit          = "quit"
	// ActRestart starts the program that an upgrade installed.
	ActRestart = "restart"
	// ActRestartFiles ends the file manager, for it to read the extension.
	ActRestartFiles = "restart-files"
	ActOpenRetyc    = "open-retyc"
	// ActShowState leaves the screen for the one of the state of the agent, as
	// MenuIDShow does. Only a window without a tray icon has it.
	ActShowState = "show-state"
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
	tagline = lang.T("Vos datarooms chiffrées de bout en bout, directement dans l'Explorateur.",
		"Your end-to-end encrypted datarooms, right in File Explorer.")
	// taglineNoMount is the tagline of an agent without the drive.
	taglineNoMount = lang.T("Vos échanges de fichiers, chiffrés de bout en bout.",
		"Your file exchanges, end-to-end encrypted.")

	// txtReady is the title of the status screen without the drive.
	txtReady = lang.T("Prêt", "Ready")

	txtLogin         = lang.T("Se connecter", "Log in")
	txtCancel        = lang.T("Annuler", "Cancel")
	txtReopenBrowser = lang.T("Rouvrir le navigateur", "Reopen the browser")
	txtUnlock        = lang.T("Déverrouiller", "Unlock")
	txtRetry         = lang.T("Réessayer", "Try again")
	txtOpenWeb       = lang.T("Ouvrir l'application web", "Open the web app")
	txtOpenDrive     = lang.T("Ouvrir le lecteur", "Open the drive")
	txtClose         = lang.T("Fermer", "Close")
	txtLogout        = lang.T("Se déconnecter", "Log out")
	txtLogoutForce   = lang.T("Forcer la déconnexion", "Force logout")
)

// The items of the menu of the notification area icon.
var (
	MenuOpenDrive = lang.T("Ouvrir le lecteur", "Open the drive")
	// MenuOpenRetyc opens the web application, which does what the agent
	// does not (sharing, transfers, administration).
	MenuOpenRetyc = lang.T("Accéder à Retyc", "Open Retyc on the web")
	MenuShowLogin = lang.T("Se connecter…", "Log in…")
	MenuShowLock  = lang.T("Saisir la passphrase…", "Enter the passphrase…")
	MenuShowError = lang.T("Afficher le problème…", "Show the problem…")
	// MenuShowStatus opens the status screen (drive mounted, or Ready).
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
	agent.ProblemSpool: {
		lang.T("Dossier d'écriture inaccessible", "Write folder not accessible"),
		lang.T("Le dossier des fichiers en cours d'écriture ne peut pas être créé ou n'accepte pas l'écriture. "+
			"Vérifiez-le dans les Réglages, puis réessayez.",
			"The folder for files being written cannot be created or is not writable. Check it in the "+
				"Settings, then try again."),
	},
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
		lang.T("Votre session Retyc a pris fin. Reconnectez-vous pour retrouver votre lecteur.",
			"Your Retyc session has ended. Log in again to get your drive back."),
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
	agent.ProblemDriver: {
		lang.T("WinFsp manquant", "WinFsp missing"),
		lang.T("Le composant WinFsp, nécessaire au lecteur Retyc, n'est pas installé sur ce poste. "+
			"Réinstallez Retyc Desktop ou demandez à votre administrateur.",
			"The WinFsp component, which the Retyc drive needs, is not installed on this computer. Reinstall "+
				"Retyc Desktop or ask your administrator."),
	},
	agent.ProblemMount: {
		lang.T("Lecteur non monté", "Drive not mounted"),
		lang.T("Le lecteur Retyc n'a pas pu être monté. Réessayez dans un instant.",
			"The Retyc drive could not be mounted. Try again in a moment."),
	},
	agent.ProblemKeyChanged: {
		lang.T("Passphrase à saisir de nouveau", "Passphrase needed again"),
		lang.T("Votre passphrase ou votre clé a changé dans l'application web. Saisissez votre passphrase actuelle.",
			"Your passphrase or your key changed in the web app. Enter your current passphrase."),
	},
	agent.ProblemFilesOpen: {
		lang.T("Fichiers ouverts", "Files open"),
		lang.T("Retyc doit démonter le lecteur, mais des fichiers y sont encore ouverts "+
			"en écriture. Enregistrez et fermez-les ; Retyc réessaie automatiquement.",
			"Retyc has to unmount the drive, but files on it are still open for writing. Save and close them; "+
				"Retyc tries again automatically."),
	},
	agent.ProblemWrongPassphrase: {
		lang.T("Passphrase incorrecte", "Incorrect passphrase"),
		lang.T("Cette passphrase ne déverrouille pas votre clé.",
			"This passphrase does not unlock your key."),
	},
	agent.ProblemUnmount: {
		lang.T("Lecteur non démonté", "Drive not unmounted"),
		lang.T("Le lecteur Retyc n'a pas pu être démonté : il est peut-être encore présent. "+
			"Retyc réessaie automatiquement.",
			"The Retyc drive could not be unmounted: it may still be there. Retyc tries again automatically."),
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

// txtSessionEndedNoMount is the message of ProblemSessionEnded without the
// drive, the only problem worded after it that can happen then.
var txtSessionEndedNoMount = lang.T("Votre session Retyc a pris fin. Reconnectez-vous pour continuer.",
	"Your Retyc session has ended. Log in again to continue.")

// Describe returns what the window shows for st and the overlay.
func Describe(st agent.Status, overlay Overlay) View {
	if st.NoMount && overlay == ConfirmLogout {
		return describeLogoutNoMount()
	}
	if v, ok := describeOverlay(overlay); ok {
		return v
	}
	if v, ok := describeSettingsOverlay(overlay); ok {
		return v
	}
	if v, ok := describeActivity(st); ok {
		return v
	}

	switch st.State {
	case agent.Disconnected:
		return describeDisconnected(st)
	case agent.Locked:
		return describeLocked(st.Problem)
	case agent.Mounted:
		if st.Problem == agent.ProblemFilesOpen {
			return message("warning", st.Problem, ActOpenDrive, txtOpenDrive.String())
		}

		return describeMounted(st)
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

// describeMounted is the status screen: the drive, the account, and the
// actions of every day.
func describeMounted(st agent.Status) View {
	v := View{
		Screen: "status", Tone: "success", Title: driveMounted(st.Drive),
		Message: lang.Say("Vos datarooms sont disponibles dans l'Explorateur, un dossier par dataroom.",
			"Your datarooms are available in File Explorer, one folder per dataroom."),
		Buttons: []Button{
			{ActOpenDrive, txtOpenDrive.String(), true},
			{ActOpenRetyc, MenuOpenRetyc.String(), false},
		},
	}
	statusCommon(&v, st)

	return v
}

// statusCommon adds what both status screens have: the account, the gear of
// the settings, and the ways out at the bottom.
func statusCommon(v *View, st agent.Status) {
	v.Hint = txtStaysInTray.String()
	v.Gear = &Button{ActSettings, txtSettings.String(), false}
	v.Footer = []Button{{ActLogout, txtLogout.String(), false}, {ActQuit, MenuQuit.String(), false}}
	if st.Account != "" {
		v.Account = lang.Say("Connecté en tant que "+st.Account, "Logged in as "+st.Account)
	}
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
			if b.ID == ActRetry || b.ID == ActClose || b.ID == ActOpenDrive {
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

// describeReady is the status screen without the drive: the account, and
// the actions of every day.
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
	}
	statusCommon(&v, st)

	return v
}

// describeLogoutNoMount asks whether to log out, without the drive.
func describeLogoutNoMount() View {
	return View{
		Screen: "message", Tone: "warning", Title: lang.Say("Se déconnecter ?", "Log out?"),
		Message: lang.Say("Pour utiliser de nouveau Retyc sur ce poste, il faudra vous reconnecter.",
			"To use Retyc on this computer again, you will have to log in again."),
		Buttons: []Button{{ActLogoutConfirm, txtLogout.String(), true}, {ActLogoutCancel, txtCancel.String(), false}},
	}
}

// OverlayLocal marks a logout, remount or exit refused because local files
// (mount.local_files) would be lost, rather than files open for writing:
// BusyLogout|OverlayLocal.
const OverlayLocal Overlay = 1 << 8

// describeLocal returns the warning of local files about to be lost; force
// is the action that goes on anyway.
func describeLocal(force, forceLabel string) View {
	return View{
		Screen: "message", Tone: "warning", Title: lang.Say("Fichiers gardés sur ce poste",
			"Files kept on this computer"),
		Message: lang.Say("Des fichiers gardés sur ce poste (réglage « Fichiers gardés sur ce poste ») n'ont jamais été "+
			"envoyés : ils seront perdus au démontage du lecteur.",
			"Files kept on this computer (the \"Files kept on this computer\" setting) were never sent: they "+
				"will be lost when the drive is unmounted."),
		Buttons: []Button{{ActCancel, txtCancel.String(), true}, {force, forceLabel, false}},
	}
}

// describeOverlay returns the screen of a logout step.
func describeOverlay(overlay Overlay) (View, bool) {
	if overlay&OverlayLocal != 0 {
		switch overlay &^ OverlayLocal {
		case BusyLogout:
			return describeLocal(ActLogoutForce, lang.Say("Se déconnecter quand même", "Log out anyway")), true
		case BusyRemount:
			return describeLocal(ActRemountForce, lang.Say("Remonter quand même", "Remount anyway")), true
		case BusyQuit:
			return describeLocal(ActQuitForce, lang.Say("Quitter quand même", "Quit anyway")), true
		}
	}
	switch overlay {
	case ConfirmLogout:
		return View{
			Screen: "message", Tone: "warning", Title: lang.Say("Se déconnecter ?", "Log out?"),
			Message: lang.Say("Le lecteur Retyc sera retiré de ce poste. Pour le retrouver, il faudra vous reconnecter "+
				"et saisir de nouveau la passphrase de votre clé.",
				"The Retyc drive will be removed from this computer. To get it back, you will have to log in "+
					"again and re-enter your key's passphrase."),
			Buttons: []Button{{ActLogoutConfirm, txtLogout.String(), true}, {ActLogoutCancel, txtCancel.String(), false}},
		}, true
	case BusyLogout:
		return View{
			Screen: "message", Tone: "warning", Title: lang.Say("Des fichiers sont ouverts", "Files are open"),
			Message: lang.Say("Des fichiers du lecteur Retyc sont encore ouverts en écriture. Enregistrez et fermez-les, "+
				"puis réessayez. Si vous forcez la déconnexion, leur contenu actuel est envoyé avant le démontage.",
				"Files on the Retyc drive are still open for writing. Save and close them, then try again. If you "+
					"force the logout, their current content is sent before the drive is unmounted."),
			Buttons: []Button{
				{ActLogoutConfirm, txtRetry.String(), true},
				{ActLogoutForce, txtLogoutForce.String(), false},
				{ActLogoutCancel, txtCancel.String(), false},
			},
		}, true
	case NoOverlay, SettingsOverlay, BusyRemount, BusyQuit:
	}

	return View{}, false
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
	case agent.Unlocking:
		return busy(lang.Say("Déverrouillage de votre clé…", "Unlocking your key…")), true
	case agent.Mounting:
		return busy(lang.Say("Montage du lecteur Retyc…", "Mounting the Retyc drive…")), true
	case agent.Unmounting:
		return busy(lang.Say("Démontage du lecteur…", "Unmounting the drive…")), true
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
	if st.NoMount {
		v.Message = taglineNoMount.String()
	}
	if st.Problem != agent.NoProblem {
		title, msg := problemText(st.Problem)
		if st.NoMount && st.Problem == agent.ProblemSessionEnded {
			msg = txtSessionEndedNoMount.String()
		}
		v.Tone, v.Title, v.Message = "warning", title, msg
	}

	return v
}

func describeLocked(p agent.Problem) View {
	v := View{
		Screen: "passphrase", Title: lang.Say("Saisissez la passphrase de votre clé",
			"Enter your key's passphrase"),
		Message: lang.Say("Elle déverrouille votre clé de chiffrement sur ce poste. "+
			"Elle n'est demandée qu'une fois et n'est jamais enregistrée.",
			"It unlocks your encryption key on this computer. It is asked for only once and is never saved."),
		Passphrase: true,
		Reveal:     lang.Say("Afficher la passphrase", "Show the passphrase"),
		Buttons:    []Button{{ActUnlock, txtUnlock.String(), true}},
		Hint: lang.Say("C'est la passphrase choisie à la création de votre clé dans l'application web.",
			"This is the passphrase you chose when you created your key in the web app."),
	}
	switch p {
	case agent.ProblemWrongPassphrase:
		v.Error = lang.Say("Passphrase incorrecte. Vérifiez la saisie et réessayez.",
			"Incorrect passphrase. Check what you typed and try again.")
	case agent.ProblemUnreachable:
		v.Error = lang.Say("Retyc ne répond pas. Vérifiez votre connexion à Internet et réessayez.",
			"Retyc is not responding. Check your Internet connection and try again.")
	case agent.ProblemKeyChanged:
		_, v.Message = problemText(p)
	default:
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
		v := message("error", st.Problem, ActClose, txtClose.String())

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
	// BadgeOK: the drive is mounted, or the agent Ready without it, and all
	// is well (blue, green dot).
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
	case agent.Mounted, agent.Ready:
		if st.Activity == agent.Idle && st.Problem == agent.NoProblem {
			return BadgeOK
		}
	case agent.Locked:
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
	case agent.Unlocking:
		return lang.Say("Déverrouillage", "Unlocking")
	case agent.Mounting:
		return lang.Say("Montage du lecteur", "Mounting the drive")
	case agent.Unmounting:
		return lang.Say("Démontage du lecteur", "Unmounting the drive")
	case agent.Idle:
	}
	switch st.State {
	case agent.Mounted:
		if st.Problem == agent.ProblemFilesOpen {
			return lang.Say("Fermez les fichiers ouverts", "Close the open files")
		}

		return driveMounted(st.Drive)
	case agent.Ready:
		return txtReady.String()
	case agent.Offline:
		return lang.Say("Hors ligne", "Offline")
	case agent.Locked:
		return lang.Say("Passphrase requise", "Passphrase required")
	case agent.Disconnected:
		return lang.Say("Déconnecté", "Logged out")
	case agent.Error:
		title, _ := problemText(st.Problem)

		return title
	}

	return ""
}

// driveMounted says where the drive is.
func driveMounted(drive string) string {
	return lang.Say("Lecteur monté sur "+drive, "Drive mounted as "+drive)
}

// MountedNotice is the notification of a drive mounted after the user
// logged in or unlocked.
func MountedNotice(drive string) string {
	return lang.Say("Lecteur Retyc monté sur "+drive, "Retyc drive mounted as "+drive)
}

// ReadyNotice is the notification of an agent Ready, without the drive,
// after the user logged in.
var ReadyNotice = lang.T("Retyc est prêt", "Retyc is ready")

// AttentionNotice is the notification of a state that needs the user, when
// the window opens without being asked (key changed, session ended).
func AttentionNotice(st agent.Status) string {
	title, _ := problemText(st.Problem)

	return title
}

// ShowLabel is the label of the menu item that opens the window.
func ShowLabel(st agent.Status) string {
	switch {
	case st.State == agent.Ready, st.State == agent.Mounted && st.Problem != agent.ProblemFilesOpen:
		return MenuShowStatus.String()
	case st.State == agent.Disconnected:
		return MenuShowLogin.String()
	case st.State == agent.Locked:
		return MenuShowLock.String()
	default:
		return MenuShowError.String()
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

// The texts of the settings screen (« Réglages »).

// Overlays of the settings and of the steps that follow a save.
const (
	// SettingsOverlay shows the settings screen.
	SettingsOverlay Overlay = iota + 100
	// BusyRemount says that files are open and offers to force a remount.
	BusyRemount
	// BusyQuit says that files are open and offers to force the exit.
	BusyQuit
)

// Action IDs of the settings and of the exit.
const (
	ActRemount      = "remount"
	ActRemountForce = "remount-force"
	ActQuitRetry    = "quit-retry"
	ActQuitForce    = "quit-force"
	ActCancel       = "cancel"
)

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
		Browse:         lang.Say("Parcourir…", "Browse…"),
		AddPattern:     lang.Say("Ajouter un motif", "Add a pattern"),
		Remove:         lang.Say("Retirer", "Remove"),
		OpenLogs:       lang.Say("Ouvrir le dossier des journaux", "Open the log folder"),
		Remount:        lang.Say("Remonter le lecteur maintenant", "Remount the drive now"),
		Later:          lang.Say("Plus tard", "Later"),
		ConfirmRelogin: txtConfirmRelogBt.String(),
		DriveAuto: lang.Say("Automatique (première libre à partir de R:)",
			"Automatic (first free letter starting at R:)"),
		Default: lang.Say("Par défaut : ", "Default: "),
	}
}

func settingsSections() []SectionSpec {
	return []SectionSpec{
		{ID: "general", Title: lang.Say("Général", "General")},
		{ID: "network", Title: lang.Say("Réseau et performances", "Network and performance")},
		{ID: "cache", Title: lang.Say("Cache", "Cache")},
		{ID: "files", Title: lang.Say("Fichiers", "Files")},
		{ID: "advanced", Title: lang.Say("Avancé", "Advanced"), Collapsed: true},
	}
}

func settingsFields(defaultSpool string) []FieldSpec {
	conc := lang.Say("Requêtes simultanées, de 1 à 32.", "Simultaneous requests, from 1 to 32.")

	return []FieldSpec{
		{
			Key: "desktop.autostart", Section: "general", Kind: KindBool,
			Label: txtAutostart.String(),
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
			mountOnly: true,
			Key:       "desktop.drive", Section: "general", Kind: KindDrive,
			Label: lang.Say("Lettre du lecteur", "Drive letter"),
			Hint: lang.Say("En automatique, Retyc reprend la lettre utilisée la dernière fois quand elle est libre.",
				"When automatic, Retyc reuses the last letter if it is free."),
		},
		{
			mountOnly: true,
			Key:       "mount.read_only", Section: "general", Kind: KindBool,
			Label: lang.Say("Lecteur en lecture seule", "Read-only drive"),
			Hint: lang.Say("Aucune modification n'est possible depuis le lecteur.",
				"Nothing can be changed from the drive."),
		},
		{
			// Lists datarooms, which only the drive does.
			mountOnly: true,
			Key:       "api.concurrency.list", Section: "network", Kind: KindNumber,
			Label: lang.Say("Listes de dossiers en parallèle", "Parallel folder listings"),
			Hint:  conc,
			Min:   1, Max: settings.MaxConcurrency,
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
			// A parameter of the dataroom uploads only: a transfer has none.
			mountOnly: true,
			Key:       "api.unsafe_write", Section: "network", Kind: KindBool,
			Label: lang.Say("Envoi rapide (confirmation avant stockage)",
				"Fast upload (confirmed before storage)"),
			Warning: lang.Say("Plus rapide sur les petits fichiers, mais un échec de stockage côté serveur n'est jamais "+
				"signalé : le fichier peut devenir illisible. À éviter pour des documents importants.",
				"Faster for small files, but a storage failure on the server is never reported: the file may "+
					"become unreadable. Avoid it for important documents."),
		},
		{
			mountOnly: true,
			Key:       "cache.ttl", Section: "cache", Kind: KindDuration,
			Label: lang.Say("Durée de validité d'un dossier listé", "How long a folder listing stays valid"),
			Hint: lang.Say("Au moins 1s. Plus long : moins de requêtes, changements vus plus tard.",
				"At least 1s. Longer: fewer requests, changes seen later."),
		},
		{
			mountOnly: true,
			Key:       "cache.max_stale", Section: "cache", Kind: KindDuration,
			Label: lang.Say("Liste expirée encore affichée pendant sa mise à jour",
				"Expired listing still shown while it is refreshed"),
			Hint: lang.Say("0 pour désactiver (un dossier ouvert montre toujours l'état du service).",
				"0 to turn it off (an open folder always shows the state of the service)."),
		},
		{
			mountOnly: true,
			Key:       "cache.negative_ttl", Section: "cache", Kind: KindDuration,
			Label: lang.Say("Mémoire des noms introuvables", "How long missing names are remembered"),
			Hint:  lang.Say("0 pour désactiver.", "0 to turn it off."),
		},
		{
			mountOnly: true,
			Key:       "mount.spool_dir", Section: "files", Kind: KindPath,
			Label: lang.Say("Dossier des fichiers en cours d'écriture", "Folder for files being written"),
			Hint: lang.Say("Les fichiers y sont déchiffrés le temps de leur envoi.",
				"Files are decrypted there while they are being sent."),
			Placeholder: defaultSpool,
		},
		{
			mountOnly: true,
			Key:       "mount.drain_timeout", Section: "files", Kind: KindDuration,
			Label: lang.Say("Attente des envois au démontage", "Wait for uploads when unmounting"),
			Hint: lang.Say("0 : ne pas attendre. Un fichier non envoyé est gardé sur ce poste.",
				"0: do not wait. A file that was not sent is kept on this computer."),
		},
		{
			mountOnly: true,
			Key:       "mount.local_files", Section: "files", Kind: KindList,
			Label: lang.Say("Fichiers gardés sur ce poste", "Files kept on this computer"),
			Hint: lang.Say("Motifs de noms jamais envoyés (fichiers d'échange des éditeurs), par exemple *.swp. "+
				"Ils sont perdus au démontage. « none » seul : aucun motif.",
				"Patterns of names never sent (swap files of editors), for example *.swp. These files are lost "+
					"when the drive is unmounted. \"none\" alone: no pattern."),
		},
		{
			Key: "api.base_url", Section: "advanced", Kind: KindURL,
			Label: lang.Say("Adresse du service Retyc", "Retyc service address"),
			Hint: lang.Say(
				"Changer de service vous déconnecte : il faudra vous reconnecter et saisir de nouveau votre passphrase.",
				"Changing the service logs you out: you will have to log in again and re-enter your passphrase."),
		},
	}
}

// hintAPINoMount is the hint of api.base_url without the drive.
var hintAPINoMount = lang.T("Changer de service vous déconnecte : il faudra vous reconnecter.",
	"Changing the service logs you out: you will have to log in again.")

// fieldErrorText words a setting that is not valid.
func fieldErrorText(e settings.FieldError) string {
	switch e.Kind {
	case settings.ErrRange:
		return lang.Say("Un nombre entre "+e.Min+" et "+e.Max+".", "A number between "+e.Min+" and "+e.Max+".")
	case settings.ErrNotNumber:
		return lang.Say("Un nombre entier.", "A whole number.")
	case settings.ErrDurationMin:
		return lang.Say("Une durée d'au moins "+e.Min+" (par exemple 30s, 5m).",
			"A duration of at least "+e.Min+" (for example 30s, 5m).")
	case settings.ErrDurationZero:
		return lang.Say("0 pour désactiver, ou une durée d'au moins "+e.Min+".",
			"0 to turn it off, or a duration of at least "+e.Min+".")
	case settings.ErrDurationSpan:
		return lang.Say("Une durée entre "+e.Min+" et "+e.Max+".", "A duration between "+e.Min+" and "+e.Max+".")
	case settings.ErrNotDuration:
		return lang.Say("Une durée avec son unité : 30s, 5m, 1h.", "A duration with its unit: 30s, 5m, 1h.")
	case settings.ErrURL:
		return lang.Say("Une adresse https:// (http:// seulement pour localhost).",
			"An https:// address (http:// only for localhost).")
	case settings.ErrPatternBroad:
		return quote(e.Value) + lang.Say(" correspond à des documents ordinaires : leur contenu ne serait jamais envoyé.",
			" matches ordinary documents: their content would never be sent.")
	case settings.ErrPattern:
		return quote(e.Value) + lang.Say(" n'est pas un motif de nom de fichier (sans / ni \\).",
			" is not a file name pattern (no / or \\).")
	case settings.ErrDrive:
		return lang.Say("Automatique, ou une lettre de D: à Z:.", "Automatic, or a letter from D: to Z:.")
	case settings.ErrPath:
		return lang.Say("Un chemin complet, par exemple D:\\Retyc\\envois.",
			"A full path, for example D:\\Retyc\\uploads.")
	}

	return lang.Say("Valeur invalide.", "Invalid value.")
}

// The texts of a change of API (texts_save.go has the ones of a save).
var (
	txtConfirmRelogin = lang.T("Changer l'adresse du service vous déconnecte de Retyc : le lecteur sera retiré, "+
		"puis il faudra vous reconnecter et saisir de nouveau votre passphrase. Continuer ?",
		"Changing the service address logs you out of Retyc: the drive will be removed, then you "+
			"will have to log in again and re-enter your passphrase. Continue?")
	txtConfirmReloginNoMount = lang.T("Changer l'adresse du service vous déconnecte de Retyc : "+
		"il faudra vous reconnecter. Continuer ?",
		"Changing the service address logs you out of Retyc: you will have to log in again. Continue?")
	txtConfirmRelogBt = lang.T("Changer de service", "Change service")
)

// ConfirmReloginText asks to confirm a change of API, which logs out.
func ConfirmReloginText(st agent.Status, tr transfer.Snapshot) string {
	text := strings.TrimSpace(logoutLoss(tr) + " " + txtConfirmRelogin.String())
	if st.NoMount {
		text = strings.TrimSpace(logoutLoss(tr) + " " + txtConfirmReloginNoMount.String())
	}

	return text
}

// describeSettingsOverlay returns the screens of the settings and of the
// exit.
func describeSettingsOverlay(overlay Overlay) (View, bool) {
	switch overlay {
	case SettingsOverlay:
		return View{Screen: "settings", Title: txtSettings.String()}, true
	case BusyRemount:
		return View{
			Screen: "message", Tone: "warning", Title: lang.Say("Des fichiers sont ouverts", "Files are open"),
			Message: lang.Say("Des fichiers du lecteur Retyc sont encore ouverts en écriture. Enregistrez et fermez-les, "+
				"puis réessayez. Si vous forcez, leur contenu actuel est envoyé avant le démontage.",
				"Files on the Retyc drive are still open for writing. Save and close them, then try again. If you "+
					"force it, their current content is sent before the drive is unmounted."),
			Buttons: []Button{
				{ActRemount, txtRetry.String(), true},
				{ActRemountForce, lang.Say("Forcer le remontage", "Force remount"), false},
				{ActCancel, txtCancel.String(), false},
			},
		}, true
	case BusyQuit:
		return View{
			Screen: "message", Tone: "warning", Title: lang.Say("Des fichiers sont ouverts", "Files are open"),
			Message: lang.Say("Des fichiers du lecteur Retyc sont encore ouverts en écriture. Enregistrez et fermez-les, "+
				"puis réessayez. Si vous quittez quand même, leur contenu actuel est envoyé avant le démontage.",
				"Files on the Retyc drive are still open for writing. Save and close them, then try again. If you "+
					"quit anyway, their current content is sent before the drive is unmounted."),
			Buttons: []Button{
				{ActQuitRetry, txtRetry.String(), true},
				{ActQuitForce, lang.Say("Quitter quand même", "Quit anyway"), false},
				{ActCancel, txtCancel.String(), false},
			},
		}, true
	}

	return View{}, false
}

// ActOpenLogs opens the folder of the logs (settings screen).
const ActOpenLogs = "open-logs"

// BrowseTitle is the title of the folder picker of the spool directory.
var BrowseTitle = lang.T("Dossier des fichiers en cours d'écriture", "Folder for files being written")

// ShutdownReason is what Windows shows while the agent holds the end of
// the session to send the files still open.
var ShutdownReason = lang.T("Retyc envoie les fichiers encore ouverts sur le lecteur…",
	"Retyc is sending the files still open on the drive…")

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
// to st: a window on screen stays (it shows the status once the drive is
// mounted); a drive mounted after the user typed the passphrase and closed
// the window is told by a notification, and so is a login that ends Ready,
// without the drive, with the window closed; a state that needs the user opens
// the window (with a notification when it was not on screen).
func ReactTo(before, st agent.Status, w WindowState) Reaction {
	switch {
	case st.State == agent.Mounted && st.Activity == agent.Idle && before.State != agent.Mounted &&
		st.Problem == agent.NoProblem:
		if !w.Shown && before.State == agent.Locked {
			return Reaction{Notice: MountedNotice(st.Drive)}
		}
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
	MenuIDOpenDrive = "open-drive"
	MenuIDOpenRetyc = "open-retyc"
	MenuIDShow      = "show"
	MenuIDSettings  = "settings"
	MenuIDLogout    = "logout"
	MenuIDQuit      = "quit"
)

// MenuEntries returns the menu of the icon for st and the transfer.
func MenuEntries(st agent.Status, tr transfer.Snapshot) []MenuEntry {
	show := ShowLabel(st)

	return []MenuEntry{
		{ID: MenuIDStatus, Label: StatusLine(st)},
		{Separator: true},
		{ID: MenuIDTransfer, Label: TransferLabel(tr), Enabled: true},
		{ID: MenuIDReceived, Label: MenuReceived.String(), Enabled: true},
		{ID: MenuIDSent, Label: MenuSent.String(), Enabled: true},
		{ID: MenuIDOpenDrive, Label: MenuOpenDrive.String(), Enabled: st.Drive != "", Hidden: st.NoMount},
		{ID: MenuIDOpenRetyc, Label: MenuOpenRetyc.String(), Enabled: true},
		{ID: MenuIDShow, Label: show, Enabled: true, Hidden: show == ""},
		{ID: MenuIDSettings, Label: MenuSettings.String(), Enabled: true},
		{
			ID: MenuIDLogout, Label: MenuLogout.String(),
			Enabled: st.State != agent.Disconnected || st.Activity == agent.WaitingLogin,
		},
		{Separator: true},
		{ID: MenuIDQuit, Label: MenuQuit.String(), Enabled: true},
	}
}

// DriveTaken says that a fixed drive letter is used on this machine.
func DriveTaken(drive string) string {
	return lang.Say("La lettre "+drive+" est déjà utilisée sur ce poste.",
		"The letter "+drive+" is already in use on this computer.")
}
