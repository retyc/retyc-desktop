// Package ui is the interface of the agent: an icon in the notification area,
// or in the menu bar of macOS, with its menu, and one small window for the
// login, the passphrase, the problems, the status of the agent and the
// transfers (package transfer). It follows the agent (package agent) and calls
// it; it holds no state of its own but the confirmation of a logout.
//
// This file and transferview.go, the view model, are the same on every
// platform and hold the texts of the interface, but the ones that name the
// system (texts_*.go). They are in French only for now; spec § 5 wants French
// or English after the language of the system. The glue with Wails (app.go) is
// built on Windows and macOS only: Linux comes with lot 5.
package ui

import (
	"strings"

	"github.com/retyc/retyc-desktop/internal/agent"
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
	ActOpenRetyc     = "open-retyc"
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
}

// The texts of the interface.
const (
	appName = "Retyc"
	tagline = "Vos datarooms chiffrées de bout en bout, directement dans l'Explorateur."
	// taglineNoMount is the tagline of an agent without the drive.
	taglineNoMount = "Vos échanges de fichiers, chiffrés de bout en bout."

	// txtReady is the title of the status screen without the drive.
	txtReady = "Prêt"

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
	// MenuOpenRetyc opens the web application, which does what the agent
	// does not (sharing, transfers, administration).
	MenuOpenRetyc = "Accéder à Retyc"
	MenuShowLogin = "Se connecter…"
	MenuShowLock  = "Saisir la passphrase…"
	MenuShowError = "Afficher le problème…"
	// MenuShowStatus opens the status screen (drive mounted, or Ready).
	MenuShowStatus = "Afficher l'état…"
	MenuLogout     = "Se déconnecter"
	MenuQuit       = "Quitter"
)

// NotifyTitle is the title of the notifications.
const NotifyTitle = "Retyc"

// WindowFailedNotice tells that the window could not be opened.
const WindowFailedNotice = "La fenêtre n'a pas pu s'ouvrir. Retyc reste actif : réessayez dans un instant, " +
	"puis redémarrez l'ordinateur si le problème persiste."

// problemTexts explain the problems: a title and a message.
var problemTexts = map[agent.Problem][2]string{
	agent.ProblemSpool: {
		"Dossier d'écriture inaccessible",
		"Le dossier des fichiers en cours d'écriture ne peut pas être créé ou n'accepte pas l'écriture. " +
			"Vérifiez-le dans les Réglages, puis réessayez.",
	},
	agent.ProblemVault: {
		"Coffre inaccessible",
		"Retyc n'a pas pu lire ses informations de connexion protégées sur ce poste. " +
			"Rien n'a été effacé. Réessayez ; si le problème persiste, déconnectez-vous puis reconnectez-vous.",
	},
	agent.ProblemNoKey: {
		"Aucune clé de chiffrement",
		"Votre compte n'a pas encore de clé de chiffrement. Créez-la dans l'application web Retyc, " +
			"puis revenez ici et cliquez sur « Réessayer ».",
	},
	agent.ProblemSessionEnded: {
		"Session terminée",
		"Votre session Retyc a pris fin. Reconnectez-vous pour retrouver votre lecteur.",
	},
	agent.ProblemLoginExpired: {
		"Connexion expirée",
		"La connexion n'a pas été validée à temps dans le navigateur. Recommencez.",
	},
	agent.ProblemLoginDenied: {
		"Connexion refusée",
		"La connexion a été refusée dans le navigateur.",
	},
	agent.ProblemLoginFailed: {
		"Connexion impossible",
		"La connexion n'a pas abouti. Réessayez dans un instant.",
	},
	agent.ProblemUnreachable: {
		"Retyc injoignable",
		"Le service Retyc ne répond pas. Vérifiez votre connexion à Internet ; " +
			"Retyc réessaie automatiquement.",
	},
	agent.ProblemUpgrade: {
		"Mise à jour requise",
		"Cette version de Retyc Desktop n'est plus acceptée par le service. " +
			"Installez la dernière version.",
	},
	agent.ProblemDriver: {
		"WinFsp manquant",
		"Le composant WinFsp, nécessaire au lecteur Retyc, n'est pas installé sur ce poste. " +
			"Réinstallez Retyc Desktop ou demandez à votre administrateur.",
	},
	agent.ProblemMount: {
		"Lecteur non monté",
		"Le lecteur Retyc n'a pas pu être monté. Réessayez dans un instant.",
	},
	agent.ProblemKeyChanged: {
		"Passphrase à saisir de nouveau",
		"Votre passphrase ou votre clé a changé dans l'application web. Saisissez votre passphrase actuelle.",
	},
	agent.ProblemFilesOpen: {
		"Fichiers ouverts",
		"Retyc doit démonter le lecteur, mais des fichiers y sont encore ouverts " +
			"en écriture. Enregistrez et fermez-les ; Retyc réessaie automatiquement.",
	},
	agent.ProblemWrongPassphrase: {
		"Passphrase incorrecte",
		"Cette passphrase ne déverrouille pas votre clé.",
	},
	agent.ProblemUnmount: {
		"Lecteur non démonté",
		"Le lecteur Retyc n'a pas pu être démonté : il est peut-être encore présent. " +
			"Retyc réessaie automatiquement.",
	},
	agent.ProblemRevoke: {
		"Déconnecté de ce poste seulement",
		"Votre connexion a été effacée de ce poste, mais le serveur n'a pas pu en être averti : elle peut y " +
			"rester valide jusqu'à son expiration. Vous n'avez rien à faire.",
	},
	agent.ProblemForbidden: {
		"Accès refusé",
		"Le service Retyc refuse l'accès à votre compte. Contactez votre administrateur, " +
			"ou déconnectez-vous puis reconnectez-vous.",
	},
}

// problemText explains a problem: a title and a message.
func problemText(p agent.Problem) (title, message string) {
	if t, ok := problemTexts[p]; ok {
		return t[0], t[1]
	}

	return "Un problème est survenu", "Retyc a rencontré une erreur inattendue. Réessayez dans un instant."
}

// txtSessionEndedNoMount is the message of ProblemSessionEnded without the
// drive, the only problem worded after it that can happen then.
const txtSessionEndedNoMount = "Votre session Retyc a pris fin. Reconnectez-vous pour continuer."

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
			return message("warning", st.Problem, ActOpenDrive, txtOpenDrive)
		}

		return describeMounted(st)
	case agent.Ready:
		return describeReady(st)
	case agent.Offline:
		v := message("warning", agent.ProblemUnreachable, ActRetry, txtRetry)
		v.Buttons = append(v.Buttons, Button{ActClose, txtClose, false})

		return v
	case agent.Error:
		return describeError(st)
	}

	return message("error", agent.ProblemInternal, ActRetry, txtRetry)
}

// describeMounted is the status screen: the drive, the account, and the
// actions of every day.
func describeMounted(st agent.Status) View {
	v := View{
		Screen: "status", Tone: "success", Title: "Lecteur monté sur " + st.Drive,
		Message: "Vos datarooms sont disponibles dans l'Explorateur, un dossier par dataroom.",
		Buttons: []Button{
			{ActOpenDrive, txtOpenDrive, true},
			{ActOpenRetyc, MenuOpenRetyc, false},
		},
	}
	statusCommon(&v, st)

	return v
}

// statusCommon adds what both status screens have: the account, the gear of
// the settings, and the ways out at the bottom.
func statusCommon(v *View, st agent.Status) {
	v.Hint = txtStaysInTray
	v.Gear = &Button{ActSettings, txtSettings, false}
	v.Footer = []Button{{ActLogout, txtLogout, false}, {ActQuit, MenuQuit, false}}
	if st.Account != "" {
		v.Account = "Connecté en tant que " + st.Account
	}
}

// describeReady is the status screen without the drive: the account, and
// the actions of every day.
func describeReady(st agent.Status) View {
	v := View{
		Screen: "status", Tone: "success", Title: txtReady,
		Message: "Vous êtes connecté à Retyc sur ce poste.",
		Buttons: []Button{
			{ActTransfer, MenuNewTransfer, true},
			{ActTransfers, txtTransfers, false},
			{ActOpenRetyc, MenuOpenRetyc, false},
		},
	}
	statusCommon(&v, st)

	return v
}

// describeLogoutNoMount asks whether to log out, without the drive.
func describeLogoutNoMount() View {
	return View{
		Screen: "message", Tone: "warning", Title: "Se déconnecter ?",
		Message: "Pour utiliser de nouveau Retyc sur ce poste, il faudra vous reconnecter.",
		Buttons: []Button{{ActLogoutConfirm, txtLogout, true}, {ActLogoutCancel, txtCancel, false}},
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
		Screen: "message", Tone: "warning", Title: "Fichiers gardés sur ce poste",
		Message: "Des fichiers gardés sur ce poste (réglage « Fichiers gardés sur ce poste ») n'ont jamais été " +
			"envoyés : ils seront perdus au démontage du lecteur.",
		Buttons: []Button{{ActCancel, txtCancel, true}, {force, forceLabel, false}},
	}
}

// describeOverlay returns the screen of a logout step.
func describeOverlay(overlay Overlay) (View, bool) {
	if overlay&OverlayLocal != 0 {
		switch overlay &^ OverlayLocal {
		case BusyLogout:
			return describeLocal(ActLogoutForce, "Se déconnecter quand même"), true
		case BusyRemount:
			return describeLocal(ActRemountForce, "Remonter quand même"), true
		case BusyQuit:
			return describeLocal(ActQuitForce, "Quitter quand même"), true
		}
	}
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
	case NoOverlay, SettingsOverlay, BusyRemount, BusyQuit:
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

func describeDisconnected(st agent.Status) View {
	v := View{
		Screen: "welcome", Title: "Bienvenue sur Retyc", Message: tagline,
		Buttons: []Button{{ActLogin, txtLogin, true}},
		Hint:    "La connexion se fait dans votre navigateur.",
	}
	if st.NoMount {
		v.Message = taglineNoMount
	}
	if st.Problem != agent.NoProblem {
		title, msg := problemText(st.Problem)
		if st.NoMount && st.Problem == agent.ProblemSessionEnded {
			msg = txtSessionEndedNoMount
		}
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
	case agent.ProblemForbidden:
		v := message("error", st.Problem, ActRetry, txtRetry)
		v.Buttons = append(v.Buttons, Button{ActLogout, txtLogout, false})

		return v
	default:
		return message("error", st.Problem, ActRetry, txtRetry)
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
		return "Connexion en cours"
	case agent.Starting:
		return "Démarrage"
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
	case agent.Ready:
		return txtReady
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

// ReadyNotice is the notification of an agent Ready, without the drive,
// after the user logged in.
const ReadyNotice = "Retyc est prêt"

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
		return MenuShowStatus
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
const MenuSettings = "Réglages…"

// txtSettings is the title of the settings screen, and the name of the gear.
const txtSettings = "Réglages"

func settingsLabels() FormLabels {
	return FormLabels{
		Title: txtSettings, Save: "Enregistrer", Cancel: "Annuler", Defaults: "Valeurs par défaut",
		Browse: "Parcourir…", AddPattern: "Ajouter un motif", Remove: "Retirer",
		OpenLogs: "Ouvrir le dossier des journaux", Remount: "Remonter le lecteur maintenant",
		Later: "Plus tard", ConfirmRelogin: txtConfirmRelogBt,
		DriveAuto: "Automatique (première libre à partir de R:)", Default: "Par défaut : ",
	}
}

func settingsSections() []SectionSpec {
	return []SectionSpec{
		{ID: "general", Title: "Général"},
		{ID: "network", Title: "Réseau et performances"},
		{ID: "cache", Title: "Cache"},
		{ID: "files", Title: "Fichiers"},
		{ID: "advanced", Title: "Avancé", Collapsed: true},
	}
}

func settingsFields(defaultSpool string) []FieldSpec {
	conc := "Requêtes simultanées, de 1 à 32."

	return []FieldSpec{
		{Key: "desktop.autostart", Section: "general", Kind: KindBool, Label: txtAutostart},
		{
			windowsOnly: true,
			Key:         "desktop.explorer_menu", Section: "general", Kind: KindBool,
			Label: "« Envoyer avec Retyc » dans le menu de l'Explorateur",
			Hint:  "Clic droit sur des fichiers ou des dossiers ; sous Windows 11, dans « Afficher d'autres options ».",
		},
		{
			mountOnly: true,
			Key:       "desktop.drive", Section: "general", Kind: KindDrive, Label: "Lettre du lecteur",
			Hint: "En automatique, Retyc reprend la lettre utilisée la dernière fois quand elle est libre.",
		},
		{
			mountOnly: true,
			Key:       "mount.read_only", Section: "general", Kind: KindBool, Label: "Lecteur en lecture seule",
			Hint: "Aucune modification n'est possible depuis le lecteur.",
		},
		{
			// Lists datarooms, which only the drive does.
			mountOnly: true,
			Key:       "api.concurrency.list", Section: "network", Kind: KindNumber, Label: "Listes de dossiers en parallèle",
			Hint: conc, Min: 1, Max: settings.MaxConcurrency,
		},
		{
			Key: "api.concurrency.upload", Section: "network", Kind: KindNumber, Label: "Envois en parallèle (par fichier)",
			Hint: conc, Min: 1, Max: settings.MaxConcurrency,
		},
		{
			Key: "api.concurrency.download", Section: "network", Kind: KindNumber,
			Label: "Téléchargements en parallèle (par fichier)",
			Hint:  conc + " Chaque téléchargement garde jusqu'au double en mémoire (blocs de 8 Mo).",
			Min:   1, Max: settings.MaxConcurrency,
		},
		{
			Key: "api.retry.max_wait", Section: "network", Kind: KindDuration,
			Label: "Attente maximale quand le service limite le débit", Hint: "De 1s à 10m.",
		},
		{
			Key: "api.retry.max_attempts", Section: "network", Kind: KindNumber,
			Label: "Tentatives quand le service limite le débit", Hint: "De 1 à 100.", Min: 1, Max: settings.MaxRetryAttempt,
		},
		{
			// A parameter of the dataroom uploads only: a transfer has none.
			mountOnly: true,
			Key:       "api.unsafe_write", Section: "network", Kind: KindBool,
			Label: "Envoi rapide (confirmation avant stockage)",
			Warning: "Plus rapide sur les petits fichiers, mais un échec de stockage côté serveur n'est jamais " +
				"signalé : le fichier peut devenir illisible. À éviter pour des documents importants.",
		},
		{
			mountOnly: true,
			Key:       "cache.ttl", Section: "cache", Kind: KindDuration, Label: "Durée de validité d'un dossier listé",
			Hint: "Au moins 1s. Plus long : moins de requêtes, changements vus plus tard.",
		},
		{
			mountOnly: true,
			Key:       "cache.max_stale", Section: "cache", Kind: KindDuration,
			Label: "Liste expirée encore affichée pendant sa mise à jour",
			Hint:  "0 pour désactiver (un dossier ouvert montre toujours l'état du service).",
		},
		{
			mountOnly: true,
			Key:       "cache.negative_ttl", Section: "cache", Kind: KindDuration,
			Label: "Mémoire des noms introuvables", Hint: "0 pour désactiver.",
		},
		{
			mountOnly: true,
			Key:       "mount.spool_dir", Section: "files", Kind: KindPath, Label: "Dossier des fichiers en cours d'écriture",
			Hint: "Les fichiers y sont déchiffrés le temps de leur envoi.", Placeholder: defaultSpool,
		},
		{
			mountOnly: true,
			Key:       "mount.drain_timeout", Section: "files", Kind: KindDuration,
			Label: "Attente des envois au démontage", Hint: "0 : ne pas attendre. Un fichier non envoyé est gardé sur ce poste.",
		},
		{
			mountOnly: true,
			Key:       "mount.local_files", Section: "files", Kind: KindList, Label: "Fichiers gardés sur ce poste",
			Hint: "Motifs de noms jamais envoyés (fichiers d'échange des éditeurs), par exemple *.swp. " +
				"Ils sont perdus au démontage. « none » seul : aucun motif.",
		},
		{
			Key: "api.base_url", Section: "advanced", Kind: KindURL, Label: "Adresse du service Retyc",
			Hint: "Changer de service vous déconnecte : il faudra vous reconnecter et saisir de nouveau votre passphrase.",
		},
	}
}

// hintAPINoMount is the hint of api.base_url without the drive.
const hintAPINoMount = "Changer de service vous déconnecte : il faudra vous reconnecter."

// fieldErrorText words a setting that is not valid.
func fieldErrorText(e settings.FieldError) string {
	switch e.Kind {
	case settings.ErrRange:
		return "Un nombre entre " + e.Min + " et " + e.Max + "."
	case settings.ErrNotNumber:
		return "Un nombre entier."
	case settings.ErrDurationMin:
		return "Une durée d'au moins " + e.Min + " (par exemple 30s, 5m)."
	case settings.ErrDurationZero:
		return "0 pour désactiver, ou une durée d'au moins " + e.Min + "."
	case settings.ErrDurationSpan:
		return "Une durée entre " + e.Min + " et " + e.Max + "."
	case settings.ErrNotDuration:
		return "Une durée avec son unité : 30s, 5m, 1h."
	case settings.ErrURL:
		return "Une adresse https:// (http:// seulement pour localhost)."
	case settings.ErrPatternBroad:
		return "« " + e.Value + " » correspond à des documents ordinaires : leur contenu ne serait jamais envoyé."
	case settings.ErrPattern:
		return "« " + e.Value + " » n'est pas un motif de nom de fichier (sans / ni \\)."
	case settings.ErrDrive:
		return "Automatique, ou une lettre de D: à Z:."
	case settings.ErrPath:
		return "Un chemin complet, par exemple D:\\Retyc\\envois."
	}

	return "Valeur invalide."
}

// Texts of the outcome of a save.
const (
	txtSaved          = "Réglages enregistrés."
	txtSavedRemount   = "Réglages enregistrés. Certains s'appliquent au prochain montage du lecteur."
	txtConfirmRelogin = "Changer l'adresse du service vous déconnecte de Retyc : le lecteur sera retiré, " +
		"puis il faudra vous reconnecter et saisir de nouveau votre passphrase. Continuer ?"
	txtConfirmReloginNoMount = "Changer l'adresse du service vous déconnecte de Retyc : " +
		"il faudra vous reconnecter. Continuer ?"
	txtSaveFailed    = "Les réglages n'ont pas pu être enregistrés."
	txtSpoolUnusable = "Ce dossier ne peut pas être créé, ou n'accepte pas l'écriture."
	txtSavedOffline  = "Réglages enregistrés. Ceux du montage s'appliqueront quand Retyc sera de nouveau en ligne " +
		"et le lecteur remonté."
	txtSaveFailedAfterLogout = "Vous avez été déconnecté, mais les réglages n'ont pas pu être enregistrés : " +
		"l'adresse du service n'a pas changé. Réessayez d'enregistrer."
	txtReloginLocal = "Des fichiers gardés sur ce poste seraient perdus. Déconnectez-vous d'abord depuis le menu " +
		"de l'icône, puis changez l'adresse du service."
	txtReloginBusy    = "Des fichiers du lecteur sont encore ouverts en écriture. Fermez-les, puis enregistrez de nouveau."
	txtConfirmRelogBt = "Changer de service"
)

// ConfirmReloginText asks to confirm a change of API, which logs out.
func ConfirmReloginText(st agent.Status, tr transfer.Snapshot) string {
	text := strings.TrimSpace(logoutLoss(tr) + " " + txtConfirmRelogin)
	if st.NoMount {
		text = strings.TrimSpace(logoutLoss(tr) + " " + txtConfirmReloginNoMount)
	}

	return text
}

// describeSettingsOverlay returns the screens of the settings and of the
// exit.
func describeSettingsOverlay(overlay Overlay) (View, bool) {
	switch overlay {
	case SettingsOverlay:
		return View{Screen: "settings", Title: txtSettings}, true
	case BusyRemount:
		return View{
			Screen: "message", Tone: "warning", Title: "Des fichiers sont ouverts",
			Message: "Des fichiers du lecteur Retyc sont encore ouverts en écriture. Enregistrez et fermez-les, " +
				"puis réessayez. Si vous forcez, leur contenu actuel est envoyé avant le démontage.",
			Buttons: []Button{
				{ActRemount, txtRetry, true}, {ActRemountForce, "Forcer le remontage", false}, {ActCancel, txtCancel, false},
			},
		}, true
	case BusyQuit:
		return View{
			Screen: "message", Tone: "warning", Title: "Des fichiers sont ouverts",
			Message: "Des fichiers du lecteur Retyc sont encore ouverts en écriture. Enregistrez et fermez-les, " +
				"puis réessayez. Si vous quittez quand même, leur contenu actuel est envoyé avant le démontage.",
			Buttons: []Button{
				{ActQuitRetry, txtRetry, true}, {ActQuitForce, "Quitter quand même", false}, {ActCancel, txtCancel, false},
			},
		}, true
	}

	return View{}, false
}

// ActOpenLogs opens the folder of the logs (settings screen).
const ActOpenLogs = "open-logs"

// BrowseTitle is the title of the folder picker of the spool directory.
const BrowseTitle = "Dossier des fichiers en cours d'écriture"

// ShutdownReason is what Windows shows while the agent holds the end of
// the session to send the files still open.
const ShutdownReason = "Retyc envoie les fichiers encore ouverts sur le lecteur…"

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
			return Reaction{Notice: ReadyNotice}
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
		{ID: MenuIDReceived, Label: MenuReceived, Enabled: true},
		{ID: MenuIDSent, Label: MenuSent, Enabled: true},
		{ID: MenuIDOpenDrive, Label: MenuOpenDrive, Enabled: st.Drive != "", Hidden: st.NoMount},
		{ID: MenuIDOpenRetyc, Label: MenuOpenRetyc, Enabled: true},
		{ID: MenuIDShow, Label: show, Enabled: true, Hidden: show == ""},
		{ID: MenuIDSettings, Label: MenuSettings, Enabled: true},
		{ID: MenuIDLogout, Label: MenuLogout, Enabled: st.State != agent.Disconnected || st.Activity == agent.WaitingLogin},
		{Separator: true},
		{ID: MenuIDQuit, Label: MenuQuit, Enabled: true},
	}
}

// DriveTaken says that a fixed drive letter is used on this machine.
func DriveTaken(drive string) string {
	return "La lettre " + drive + " est déjà utilisée sur ce poste."
}
