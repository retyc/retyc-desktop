package ui

import (
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/retyc/retyc-desktop/internal/agent"
	"github.com/retyc/retyc-desktop/internal/lang"
	"github.com/retyc/retyc-desktop/internal/transfer"
)

// The overlays of the received transfers.
const (
	// ReceivedOverlay shows the list, or the transfer opened from it.
	ReceivedOverlay Overlay = iota + 230
	// ConfirmQuitDownload asks whether to quit although a download is running.
	ConfirmQuitDownload
)

// MenuIDReceived is the menu item of the list.
const MenuIDReceived = "received"

// MenuReceived is its label.
var MenuReceived = lang.T("Transferts reçus", "Received transfers")

// Action IDs of the received transfers. ActReceivedOpen comes with the ID of
// its transfer (Bridge.OpenReceived).
const (
	ActReceived        = "received"
	ActReceivedRetry   = "received-retry"
	ActReceivedMore    = "received-more"
	ActReceivedOpen    = "received-open"
	ActReceivedReopen  = "received-reopen"
	ActReceivedBack    = "received-back"
	ActDownload        = "download"
	ActDownloadTo      = "download-to"
	ActDownloadCancel  = "download-cancel"
	ActDownloadFolder  = "download-folder"
	ActDownloadDismiss = "download-dismiss"
	ActQuitDownloading = "quit-downloading"
)

var txtBack = lang.T("Retour", "Back")

// DownloadToTitle is the title of the picker of the destination.
var DownloadToTitle = lang.T("Dossier où créer celui du transfert",
	"Choose where to create the transfer's folder")

// Notifications of the end of a download. They name neither the transfer nor
// its sender: Windows keeps them.
var (
	DownloadedNotice = lang.T("Votre téléchargement est terminé. Ouvrez Retyc pour accéder aux fichiers.",
		"Your download is complete. Open Retyc to access the files.")
	DownloadFailedNotice = lang.T("Votre téléchargement n'a pas pu aboutir. Ouvrez Retyc pour en savoir plus.",
		"Your download could not be completed. Open Retyc to find out more.")
	DownloadLostNotice = lang.T(
		"Votre téléchargement a été interrompu, car votre session Retyc a pris fin. Reconnectez-vous "+
			"pour le relancer.",
		"Your download was interrupted because your Retyc session has ended. Log in again to restart it.")
)

// txtDownloadLost is what quitting or logging out does to a download.
var txtDownloadLost = lang.T(
	"Le téléchargement en cours sera interrompu : les fichiers déjà complets restent sur ce poste.",
	"The current download will be interrupted: the files already complete stay on this computer.")

// maxShownFiles bounds the files listed: a transfer may hold thousands.
const maxShownFiles = 500

// ReceivedView is the screen of the received transfers. It is JSON for the
// page, which shows every text of it as text, never as HTML.
type ReceivedView struct {
	// Rows is the list, empty when a transfer is opened.
	Rows  []ReceivedRow `json:"rows"`
	Error string        `json:"error,omitempty"`
	// Detail is the transfer opened.
	Detail   *ReceivedDetail `json:"detail,omitempty"`
	Download *DownloadView   `json:"download,omitempty"`
}

// ReceivedRow is a transfer of the list.
type ReceivedRow struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Sender string `json:"sender"`
	// SenderName is the name the sender gave, apart from their address.
	SenderName string `json:"senderName,omitempty"`
	Dates      string `json:"dates"`
	// Open is the label of the button that opens it, "" when it expired.
	Open string `json:"open,omitempty"`
}

// ReceivedDetail is the transfer opened.
type ReceivedDetail struct {
	Sender     string `json:"sender"`
	SenderName string `json:"senderName,omitempty"`
	Dates      string `json:"dates"`
	// Message is the one of the sender, MessageLabel its heading.
	Message      string `json:"message,omitempty"`
	MessageLabel string `json:"messageLabel"`
	Summary      string `json:"summary,omitempty"`
	// Warning tells of the files that act without being opened.
	Warning string        `json:"warning,omitempty"`
	Files   []ReceivedDoc `json:"files"`
	// More tells of the files not listed.
	More string `json:"more,omitempty"`
}

// ReceivedDoc is a file of the transfer opened.
type ReceivedDoc struct {
	Name string `json:"name"`
	// Tail is the end of Name, its extension included: always shown, when the
	// rest is cut.
	Tail string `json:"tail,omitempty"`
	// Folder is where it is in the transfer, "" at its root.
	Folder string `json:"folder,omitempty"`
	Size   string `json:"size"`
}

// DownloadView is the last download, on the list as on a transfer.
type DownloadView struct {
	Tone string `json:"tone"`
	Text string `json:"text"`
	// Bar shows the progress, Percent. Progress is the line under it, or a
	// warning once ended.
	Bar      bool     `json:"bar"`
	Percent  int      `json:"percent"`
	Progress string   `json:"progress,omitempty"`
	Buttons  []Button `json:"buttons"`
}

// DescribeReceived returns the screen of the received transfers: the list
// needs a login only, a transfer opened needs the key.
func DescribeReceived(st agent.Status, r transfer.ReceivedSnapshot, now time.Time) View {
	if !ShowsTransfer(st) {
		v := Describe(st, NoOverlay)
		if st.State == agent.Disconnected && st.Activity == agent.Idle {
			v.Hint = lang.Say("Connectez-vous pour voir vos transferts reçus.",
				"Log in to see your received transfers.")
		}

		return v
	}
	if r.Opened != nil && r.Opened.NeedKey {
		return describeReceivedKey(*r.Opened)
	}
	v := View{Screen: "received", Title: MenuReceived.String(), Received: &ReceivedView{Rows: []ReceivedRow{}}}
	if r.Download != nil {
		v.Received.Download = describeDownload(*r.Download)
	}
	if r.Opened != nil {
		describeOpened(&v, *r.Opened, r.Downloading(), now)
	} else {
		describeReceivedList(&v, r.List, now)
	}

	return v
}

// describeReceivedKey asks for the passphrase of the key, which opens a transfer.
func describeReceivedKey(o transfer.Opened) View {
	if o.Unlocking {
		return busy(lang.Say("Déverrouillage de votre clé…", "Unlocking your key…"))
	}
	v := describePassphrase(o.KeyProblem)
	v.Buttons = append(v.Buttons, Button{ActReceivedBack, txtBack.String(), false})

	return v
}

// describePassphrase is the screen that unlocks the key, p telling why it is asked
// or asked again.
func describePassphrase(p transfer.Problem) View {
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
	case transfer.ProblemPassphrase:
		v.Error = lang.Say("Passphrase incorrecte. Vérifiez la saisie et réessayez.",
			"Incorrect passphrase. Check what you typed and try again.")
	case transfer.ProblemUnreachable:
		v.Error = lang.Say("Retyc ne répond pas. Vérifiez votre connexion à Internet et réessayez.",
			"Retyc is not responding. Check your Internet connection and try again.")
	case transfer.ProblemKeyChanged:
		v.Message = lang.Say(
			"Votre passphrase ou votre clé a changé dans l'application web. Saisissez votre passphrase actuelle.",
			"Your passphrase or your key changed in the web app. Enter your current passphrase.")
	default:
	}

	return v
}

func describeReceivedList(v *View, l transfer.List, now time.Time) {
	s := v.Received
	s.Error = sentProblemText(l.Problem)
	for _, it := range l.Items {
		row := ReceivedRow{ID: it.ID, Title: titleOf(it), Dates: receivedDates(it, now)}
		row.Sender, row.SenderName = senderTexts(it.Sender)
		if it.StatusAt(now) == transfer.StatusActive {
			row.Open = lang.Say("Ouvrir", "Open")
		}
		s.Rows = append(s.Rows, row)
	}
	switch {
	case l.Problem != "":
		v.Buttons = append(v.Buttons, Button{ActReceivedRetry, txtRetry.String(), true})
	case !l.Loaded:
		v.Spinner, v.Message = true, lang.Say("Chargement de vos transferts…", "Loading your transfers…")
	case len(l.Items) == 0:
		v.Message = lang.Say("Vous n'avez aucun transfert reçu à télécharger. Ceux qui ont expiré, ou que leur expéditeur a "+
			"désactivés, n'apparaissent plus.",
			"You have no received transfers to download. Those that have expired, or that their sender "+
				"disabled, are no longer listed.")
	case l.LoadingMore:
		v.Spinner = true
	case l.More:
		v.Buttons = append(v.Buttons, Button{ActReceivedMore, lang.Say("Afficher les suivants", "Show more"), false})
	}
	v.Buttons = append(v.Buttons, Button{ActCancel, txtBack.String(), false})
}

func describeOpened(v *View, o transfer.Opened, downloading bool, now time.Time) {
	d := &ReceivedDetail{
		Dates: receivedDates(o.Listed, now), Files: []ReceivedDoc{},
		Message: o.Message, MessageLabel: lang.Say("Message de l'expéditeur", "Message from the sender"),
	}
	d.Sender, d.SenderName = senderTexts(o.Sender)
	if o.MessageUnreadable {
		d.Message = lang.Say("Ce message n'a pas pu être déchiffré.", "This message could not be decrypted.")
	}
	v.Title, v.Received.Detail = titleOf(o.Listed), d
	switch {
	case o.Problem != "":
		v.Received.Error = openProblemText(o.Problem)
		switch o.Problem {
		case transfer.ProblemGone, transfer.ProblemNotActive, transfer.ProblemUpgrade:
		case transfer.ProblemInternal, transfer.ProblemRefused, transfer.ProblemNoKey, transfer.ProblemKeyMismatch:
			v.Buttons = append(v.Buttons, Button{ActOpenRetyc, MenuOpenRetyc.String(), true},
				Button{ActReceivedReopen, txtRetry.String(), false})
		default:
			v.Buttons = append(v.Buttons, Button{ActReceivedReopen, txtRetry.String(), true})
		}
	case !o.Loaded:
		v.Spinner, v.Message = true, lang.Say("Ouverture du transfert…", "Opening the transfer…")
	case len(o.Files) == 0:
		v.Message = lang.Say("Ce transfert ne contient aucun fichier.", "This transfer contains no files.")
	default:
		d.Summary = nounFile.Count(len(o.Files)) + ", " + formatSize(o.Size())
		listFiles(d, o.Files)
		if shellReadsFiles {
			d.Warning = selfActingText(o.Files)
		}
		if !downloading {
			v.Buttons = append(v.Buttons,
				Button{ActDownload, lang.Say("Tout télécharger", "Download all"), true},
				Button{ActDownloadTo, lang.Say("Télécharger dans…", "Download to…"), false})
			v.Hint = lang.Say("« Tout télécharger » crée un nouveau dossier dans Téléchargements.",
				"\"Download all\" creates a new folder in Downloads.")
		}
	}
	v.Buttons = append(v.Buttons, Button{ActReceivedBack, txtBack.String(), false})
}

func listFiles(d *ReceivedDetail, files []transfer.ReceivedFile) {
	for i, f := range files {
		if i == maxShownFiles {
			d.More = lang.Say("et ", "and ") + lang.N("autre fichier", "autres fichiers", "more file", "more files").
				Count(len(files)-i)

			return
		}
		doc := ReceivedDoc{Name: lang.Say("Nom illisible", "Unreadable name"), Size: formatSize(f.Size)}
		if !f.Unreadable {
			dir, base := path.Split(f.Name)
			base = oneSpace(base)
			doc.Name, doc.Folder = pick(base == "", lang.Say("Sans nom", "No name"), base), oneSpace(strings.Trim(dir, "/"))
			doc.Tail = nameTail(base)
		}
		d.Files = append(d.Files, doc)
	}
}

// selfActing are the extensions of the files that Windows Explorer reads as soon
// as it shows their folder, for an icon or a preview they may place on a server:
// Windows then gives it the name of the user and an answer made of the password.
var selfActing = map[string]bool{
	".lnk": true, ".pif": true, ".url": true, ".website": true, ".scf": true,
	".library-ms": true, ".searchconnector-ms": true, ".search-ms": true, ".theme": true,
}

// desktopINI sets how Explorer shows its folder, with the same effect.
const desktopINI = "desktop.ini"

// selfActingText warns of the files of the kinds above, "" when there are none.
// It names the kinds only: the names are the sender's.
func selfActingText(files []transfer.ReceivedFile) string {
	n, kinds := 0, map[string]bool{}
	for _, f := range files {
		// Windows drops the final dots and spaces of a name.
		name := strings.TrimRight(strings.ToLower(path.Base(f.Name)), ". ")
		kind := path.Ext(name)
		if name == desktopINI {
			kind = desktopINI
		} else if !selfActing[kind] {
			continue
		}
		n++
		kinds[kind] = true
	}
	if n == 0 {
		return ""
	}

	return lang.Say("Ce transfert contient ", "This transfer contains ") +
		lang.N("raccourci ou fichier de configuration", "raccourcis ou fichiers de configuration",
			"shortcut or configuration file", "shortcuts or configuration files").Count(n) +
		" (" + strings.Join(slices.Sorted(maps.Keys(kinds)), ", ") + lang.Say("). "+
		"Ouvrir leur dossier suffit pour que Windows se connecte à un serveur choisi par l'expéditeur : "+
		"ne les téléchargez que si vous lui faites confiance.",
		"). Opening their folder is enough for Windows to connect to a server chosen by the sender: only "+
			"download them if you trust the sender.")
}

func titleOf(it transfer.Listed) string {
	return pick(strings.TrimSpace(it.Title) == "", lang.Say("Sans objet", "No subject"), it.Title)
}

// senderTexts returns the address of the sender and, for a line of its own, the
// name, which its owner chose: it may look like another address.
func senderTexts(s transfer.Sender) (address, name string) {
	address = lang.Say("Adresse de l'expéditeur inconnue", "Unknown sender address")
	if email := oneSpace(s.Email); email != "" {
		address = lang.Say("De ", "From ") + email
	}
	if n := []rune(oneSpace(s.Name)); len(n) > maxSenderName {
		name = string(n[:maxSenderName]) + "…"
	} else {
		name = string(n)
	}
	if name != "" {
		name = lang.Say("Nom affiché : ", "Display name: ") + name
	}

	return address, name
}

// maxSenderName bounds the name of a sender on screen, in characters.
const maxSenderName = 80

// oneSpace makes one space of each run of blanks, which could push the end of a
// name out of sight. Some letters are blank too.
func oneSpace(s string) string {
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune("\u115f\u1160\u2800\u3164\uffa0", r)
	}), " ")
}

// tailLength is how much of the end of a file name always shows, in characters.
const tailLength = 16

// nameTail returns the end of name to keep in sight, "" when it is short.
func nameTail(name string) string {
	runes := []rune(name)
	i := len(runes) - tailLength
	if i <= 0 {
		return ""
	}
	for i > 0 && unicode.Is(unicode.M, runes[i]) {
		i-- // an accent stays with its letter
	}

	return string(runes[i:])
}

func receivedDates(it transfer.Listed, now time.Time) string {
	text := createdText(it)
	switch {
	case it.Expires == nil:
		return text + lang.Say(", sans expiration", ", no expiration")
	case it.Expired(now):
		return text + lang.Say(", expiré le ", ", expired on ") + dateText(*it.Expires)
	}

	return text + lang.Say(", expire le ", ", expires on ") + dateText(*it.Expires)
}

func describeDownload(d transfer.Download) *DownloadView {
	title := pick(strings.TrimSpace(d.Title) == "", lang.Say("Sans objet", "No subject"), d.Title)
	v := &DownloadView{Buttons: []Button{}}
	switch d.Phase {
	case transfer.Downloading:
		v.Text, v.Bar = lang.Say("Téléchargement de ", "Downloading ")+quote(title)+"…", true
		if d.TotalBytes > 0 {
			v.Percent = int(float64(d.DoneBytes) / float64(d.TotalBytes) * 100)
		}
		v.Progress = formatSize(d.DoneBytes) + lang.Say(" sur ", " of ") + formatSize(d.TotalBytes) +
			lang.Say(". Vous pouvez fermer cette fenêtre, une notification vous préviendra à la fin.",
				". You can close this window, a notification will tell you when it is done.")
		if d.Cancelling {
			v.Text, v.Progress = lang.Say("Annulation du téléchargement…", "Cancelling the download…"), ""

			return v
		}
		v.Buttons = append(v.Buttons, Button{
			ActDownloadCancel, lang.Say("Annuler le téléchargement", "Cancel the download"), false,
		})

		return v
	case transfer.Downloaded:
		v.Tone = "success"
		v.Text = quote(title) + lang.Say(" est téléchargé : ", " has been downloaded: ") + nounFile.Count(d.OnDisk) +
			lang.Say(" dans ", " in ") + d.Folder
	case transfer.DownloadCancelled:
		v.Tone, v.Text = "warning", lang.Say("Le téléchargement de ", "The download of ")+quote(title)+
			lang.Say(" est annulé. ", " was cancelled. ")+keptText(d)
	case transfer.DownloadFailed:
		v.Tone = "error"
		v.Text = quote(title) + lang.Say(" n'a pas pu être téléchargé. ", " could not be downloaded. ") +
			downloadProblemText(d.Problem) + " " + keptText(d)
	}
	if d.Unmarked > 0 {
		v.Tone = pick(v.Tone == "success", "warning", v.Tone)
		v.Progress = lang.Say("Ce disque ne permet pas à "+osName+" de signaler que "+
			pick(d.Unmarked == d.OnDisk, "ces fichiers", "certains de ces fichiers")+
			" viennent d'Internet : vérifiez-les avant de les ouvrir.",
			"This disk does not let "+osName+" mark "+
				pick(d.Unmarked == d.OnDisk, "these files", "some of these files")+
				" as coming from the Internet: check them before you open them.")
	}
	if d.Folder != "" {
		v.Buttons = append(v.Buttons, Button{
			ActDownloadFolder, lang.Say("Ouvrir le dossier", "Open the folder"), d.Phase == transfer.Downloaded,
		})
	}
	v.Buttons = append(v.Buttons, Button{ActDownloadDismiss, lang.Say("Masquer", "Hide"), false})

	return v
}

// keptText says what a download that did not end left on the disk.
func keptText(d transfer.Download) string {
	if d.OnDisk == 0 {
		return lang.Say("Aucun fichier n'est resté sur ce poste.", "No files were kept on this computer.")
	}

	return lang.N("fichier complet", "fichiers complets", "complete file", "complete files").Count(d.OnDisk) +
		lang.Say(" sur ", " out of ") + strconv.Itoa(d.Files) +
		pick(d.OnDisk == 1, lang.Say(" est resté", " was kept"), lang.Say(" sont restés", " were kept")) +
		lang.Say(" dans ", " in ") + d.Folder
}

// commonProblemText explains the problems the opening and the download share,
// "" for the others.
func commonProblemText(p transfer.Problem) string {
	switch p {
	case transfer.ProblemGone, transfer.ProblemNotActive:
		return lang.Say("Ce transfert n'est plus disponible : il a expiré, ou son expéditeur l'a désactivé ou supprimé.",
			"This transfer is no longer available: it has expired, or its sender disabled or deleted it.")
	case transfer.ProblemSession:
		return lang.Say("Votre session Retyc a pris fin. Reconnectez-vous, puis réessayez.",
			"Your Retyc session has ended. Log in again, then try again.")
	case transfer.ProblemNoKey:
		return lang.Say("Votre compte n'a pas de clé de chiffrement. Créez-la dans l'application web, puis réessayez.",
			"Your account has no encryption key. Create it in the web app, then try again.")
	case transfer.ProblemKeyChanged:
		return lang.Say("Votre clé a changé dans l'application web. Ouvrez de nouveau le transfert.",
			"Your key changed in the web app. Open the transfer again.")
	case transfer.ProblemKeyMismatch:
		return lang.Say(
			"Votre clé ne permet pas de lire ce transfert : il a été chiffré pour une autre, par exemple avant que "+
				"vous n'en changiez. Demandez à l'expéditeur de le renvoyer, ou ouvrez son lien si vous en avez la passphrase.",
			"Your key cannot read this transfer: it was encrypted for another one, for example before you "+
				"changed yours. Ask the sender to send it again, or open its link if you have its passphrase.")
	case transfer.ProblemUnreachable, transfer.ProblemForbidden, transfer.ProblemUpgrade:
		return sentProblemText(p)
	default:
		return ""
	}
}

func openProblemText(p transfer.Problem) string {
	if text := commonProblemText(p); text != "" {
		return text
	}

	return lang.Say("Ce transfert n'a pas pu être ouvert. Réessayez, ou ouvrez-le dans l'application web.",
		"This transfer could not be opened. Try again, or open it in the web app.")
}

func downloadProblemText(p transfer.Problem) string {
	switch p {
	case transfer.ProblemDiskFull:
		return lang.Say("Il n'y a pas assez de place sur le disque.", "There is not enough space on the disk.")
	case transfer.ProblemWrite:
		return osName + lang.Say(" refuse l'écriture dans ce dossier : choisissez-en un autre avec « Télécharger dans… ».",
			" does not allow writing to this folder: choose another one with \"Download to…\".")
	case transfer.ProblemContent:
		return lang.Say("Les fichiers reçus ne correspondent pas à la liste affichée : le téléchargement a été arrêté. "+
			"Ouvrez de nouveau le transfert, ou contactez l'expéditeur.",
			"The files received do not match the list shown: the download was stopped. Open the transfer "+
				"again, or contact the sender.")
	case transfer.ProblemName:
		return osName + lang.Say(" n'accepte pas le nom d'un des fichiers : il est trop long, ou déjà pris. "+
			"Téléchargez ce transfert dans l'application web, ou demandez à l'expéditeur de renommer le fichier.",
			" does not accept the name of one of the files: it is too long, or already taken. Download this "+
				"transfer in the web app, or ask the sender to rename the file.")
	default:
	}
	if text := commonProblemText(p); text != "" {
		return text
	}

	return lang.Say("Réessayez dans un instant.", "Try again in a moment.")
}

// DownloadNotice is the notification of the end of a download, "" for none:
// onScreen says that the window shows it. The end of the session leaves nothing
// to show.
func DownloadNotice(e transfer.Event, onScreen bool) string {
	switch {
	case e == transfer.Interrupted:
		return DownloadLostNotice.String()
	case onScreen:
	case e == transfer.Succeeded:
		return DownloadedNotice.String()
	case e == transfer.Failed:
		return DownloadFailedNotice.String()
	}

	return ""
}

// SettleDownload returns the overlay to show for the downloads: once the one
// asked about ended, its outcome is shown.
func SettleDownload(overlay Overlay, downloading bool) Overlay {
	if overlay == ConfirmQuitDownload && !downloading {
		return ReceivedOverlay
	}

	return overlay
}

// DescribeQuitDownload asks whether to quit during a download.
func DescribeQuitDownload() View {
	return View{
		Screen: "message", Tone: "warning", Title: lang.Say("Un téléchargement est en cours",
			"A download is in progress"),
		Message: lang.Say(
			"Si vous quittez Retyc maintenant, il est interrompu. Les fichiers déjà complets restent sur ce poste.",
			"If you quit Retyc now, it is interrupted. The files already complete stay on this computer."),
		Buttons: []Button{
			{ActCancel, lang.Say("Continuer le téléchargement", "Continue the download"), true},
			{ActQuitDownloading, lang.Say("Quitter quand même", "Quit anyway"), false},
		},
	}
}

// WithDownload adds to v, the screen of overlay, what it loses of a download.
func WithDownload(v View, overlay Overlay, downloading bool) View {
	if downloading && (overlay == ConfirmLogout || overlay == ConfirmQuitTransfer) {
		v.Message += " " + txtDownloadLost.String()
	}

	return v
}
