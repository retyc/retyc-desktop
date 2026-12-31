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
	"github.com/retyc/retyc-desktop/internal/transfer"
)

// The overlays of the received transfers.
const (
	// ReceivedOverlay shows the list, or the transfer opened from it.
	ReceivedOverlay Overlay = iota + 230
	// ConfirmQuitDownload asks whether to quit although a download is running.
	ConfirmQuitDownload
)

// The menu item of the list.
const (
	MenuIDReceived = "received"
	MenuReceived   = "Transferts reçus"
)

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

const txtBack = "Retour"

// DownloadToTitle is the title of the picker of the destination.
const DownloadToTitle = "Dossier où créer celui du transfert"

// Notifications of the end of a download. They name neither the transfer nor
// its sender: Windows keeps them.
const (
	DownloadedNotice     = "Votre téléchargement est terminé. Ouvrez Retyc pour accéder aux fichiers."
	DownloadFailedNotice = "Votre téléchargement n'a pas pu aboutir. Ouvrez Retyc pour en savoir plus."
	DownloadLostNotice   = "Votre téléchargement a été interrompu, car votre session Retyc a pris fin. Reconnectez-vous " +
		"pour le relancer."
)

// txtDownloadLost is what quitting or logging out does to a download.
const txtDownloadLost = "Le téléchargement en cours sera interrompu : les fichiers déjà complets restent sur ce poste."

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
			v.Hint = "Connectez-vous pour voir vos transferts reçus."
		}

		return v
	}
	if r.Opened != nil && r.Opened.NeedKey {
		return describeReceivedKey(*r.Opened)
	}
	v := View{Screen: "received", Title: MenuReceived, Received: &ReceivedView{Rows: []ReceivedRow{}}}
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

// describeReceivedKey is the unlock screen of the agent, for a transfer.
func describeReceivedKey(o transfer.Opened) View {
	if o.Unlocking {
		return busy("Déverrouillage de votre clé…")
	}
	p := agent.NoProblem
	switch o.KeyProblem {
	case transfer.ProblemPassphrase:
		p = agent.ProblemWrongPassphrase
	case transfer.ProblemUnreachable:
		p = agent.ProblemUnreachable
	case transfer.ProblemKeyChanged:
		p = agent.ProblemKeyChanged
	default:
	}
	v := describeLocked(p)
	v.Buttons = append(v.Buttons, Button{ActReceivedBack, txtBack, false})

	return v
}

func describeReceivedList(v *View, l transfer.List, now time.Time) {
	s := v.Received
	s.Error = sentProblemText(l.Problem)
	for _, it := range l.Items {
		row := ReceivedRow{ID: it.ID, Title: titleOf(it), Dates: receivedDates(it, now)}
		row.Sender, row.SenderName = senderTexts(it.Sender)
		if it.StatusAt(now) == transfer.StatusActive {
			row.Open = "Ouvrir"
		}
		s.Rows = append(s.Rows, row)
	}
	switch {
	case l.Problem != "":
		v.Buttons = append(v.Buttons, Button{ActReceivedRetry, txtRetry, true})
	case !l.Loaded:
		v.Spinner, v.Message = true, "Chargement de vos transferts…"
	case len(l.Items) == 0:
		v.Message = "Vous n'avez aucun transfert reçu à télécharger. Ceux qui ont expiré, ou que leur expéditeur a " +
			"désactivés, n'apparaissent plus."
	case l.LoadingMore:
		v.Spinner = true
	case l.More:
		v.Buttons = append(v.Buttons, Button{ActReceivedMore, "Afficher les suivants", false})
	}
	v.Buttons = append(v.Buttons, Button{ActCancel, txtBack, false})
}

func describeOpened(v *View, o transfer.Opened, downloading bool, now time.Time) {
	d := &ReceivedDetail{
		Dates: receivedDates(o.Listed, now), Files: []ReceivedDoc{},
		Message: o.Message, MessageLabel: "Message de l'expéditeur",
	}
	d.Sender, d.SenderName = senderTexts(o.Sender)
	if o.MessageUnreadable {
		d.Message = "Ce message n'a pas pu être déchiffré."
	}
	v.Title, v.Received.Detail = titleOf(o.Listed), d
	switch {
	case o.Problem != "":
		v.Received.Error = openProblemText(o.Problem)
		switch o.Problem {
		case transfer.ProblemGone, transfer.ProblemNotActive, transfer.ProblemUpgrade:
		case transfer.ProblemInternal, transfer.ProblemRefused, transfer.ProblemNoKey, transfer.ProblemKeyMismatch:
			v.Buttons = append(v.Buttons, Button{ActOpenRetyc, MenuOpenRetyc, true}, Button{ActReceivedReopen, txtRetry, false})
		default:
			v.Buttons = append(v.Buttons, Button{ActReceivedReopen, txtRetry, true})
		}
	case !o.Loaded:
		v.Spinner, v.Message = true, "Ouverture du transfert…"
	case len(o.Files) == 0:
		v.Message = "Ce transfert ne contient aucun fichier."
	default:
		d.Summary = count(len(o.Files), "fichier", "fichiers") + ", " + formatSize(o.Size())
		listFiles(d, o.Files)
		if shellReadsFiles {
			d.Warning = selfActingText(o.Files)
		}
		if !downloading {
			v.Buttons = append(v.Buttons,
				Button{ActDownload, "Tout télécharger", true}, Button{ActDownloadTo, "Télécharger dans…", false})
			v.Hint = "« Tout télécharger » crée un nouveau dossier dans Téléchargements."
		}
	}
	v.Buttons = append(v.Buttons, Button{ActReceivedBack, txtBack, false})
}

func listFiles(d *ReceivedDetail, files []transfer.ReceivedFile) {
	for i, f := range files {
		if i == maxShownFiles {
			d.More = "et " + count(len(files)-i, "autre fichier", "autres fichiers")

			return
		}
		doc := ReceivedDoc{Name: "Nom illisible", Size: formatSize(f.Size)}
		if !f.Unreadable {
			dir, base := path.Split(f.Name)
			base = oneSpace(base)
			doc.Name, doc.Folder = pick(base == "", "Sans nom", base), oneSpace(strings.Trim(dir, "/"))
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

	return "Ce transfert contient " + count(n, "raccourci ou fichier", "raccourcis ou fichiers") +
		" de configuration (" + strings.Join(slices.Sorted(maps.Keys(kinds)), ", ") + "). " +
		"Ouvrir leur dossier suffit pour que Windows se connecte à un serveur choisi par l'expéditeur : " +
		"ne les téléchargez que si vous lui faites confiance."
}

func titleOf(it transfer.Listed) string {
	return pick(strings.TrimSpace(it.Title) == "", "Sans titre", it.Title)
}

// senderTexts returns the address of the sender and, for a line of its own, the
// name, which its owner chose: it may look like another address.
func senderTexts(s transfer.Sender) (address, name string) {
	address = "Adresse de l'expéditeur inconnue"
	if email := oneSpace(s.Email); email != "" {
		address = "De " + email
	}
	if n := []rune(oneSpace(s.Name)); len(n) > maxSenderName {
		name = string(n[:maxSenderName]) + "…"
	} else {
		name = string(n)
	}
	if name != "" {
		name = "Nom affiché : " + name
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
	text := "Créé le " + frenchDate(it.Created)
	switch {
	case it.Expires == nil:
		return text + ", sans expiration"
	case it.Expired(now):
		return text + ", expiré le " + frenchDate(*it.Expires)
	}

	return text + ", expire le " + frenchDate(*it.Expires)
}

func describeDownload(d transfer.Download) *DownloadView {
	title := pick(strings.TrimSpace(d.Title) == "", "Sans titre", d.Title)
	v := &DownloadView{Buttons: []Button{}}
	switch d.Phase {
	case transfer.Downloading:
		v.Text, v.Bar = "Téléchargement de « "+title+" »…", true
		if d.TotalBytes > 0 {
			v.Percent = int(float64(d.DoneBytes) / float64(d.TotalBytes) * 100)
		}
		v.Progress = formatSize(d.DoneBytes) + " sur " + formatSize(d.TotalBytes) +
			". Vous pouvez fermer cette fenêtre, une notification vous préviendra à la fin."
		if d.Cancelling {
			v.Text, v.Progress = "Annulation du téléchargement…", ""

			return v
		}
		v.Buttons = append(v.Buttons, Button{ActDownloadCancel, "Annuler le téléchargement", false})

		return v
	case transfer.Downloaded:
		v.Tone = "success"
		v.Text = "« " + title + " » est téléchargé : " + count(d.OnDisk, "fichier", "fichiers") + " dans " + d.Folder
	case transfer.DownloadCancelled:
		v.Tone, v.Text = "warning", "Le téléchargement de « "+title+" » est annulé. "+keptText(d)
	case transfer.DownloadFailed:
		v.Tone = "error"
		v.Text = "« " + title + " » n'a pas pu être téléchargé. " + downloadProblemText(d.Problem) + " " + keptText(d)
	}
	if d.Unmarked > 0 {
		v.Tone = pick(v.Tone == "success", "warning", v.Tone)
		v.Progress = "Ce disque ne permet pas à " + osName + " de signaler que " +
			pick(d.Unmarked == d.OnDisk, "ces fichiers", "certains de ces fichiers") +
			" viennent d'Internet : vérifiez-les avant de les ouvrir."
	}
	if d.Folder != "" {
		v.Buttons = append(v.Buttons, Button{ActDownloadFolder, "Ouvrir le dossier", d.Phase == transfer.Downloaded})
	}
	v.Buttons = append(v.Buttons, Button{ActDownloadDismiss, "Masquer", false})

	return v
}

// keptText says what a download that did not end left on the disk.
func keptText(d transfer.Download) string {
	if d.OnDisk == 0 {
		return "Aucun fichier n'est resté sur ce poste."
	}

	return count(d.OnDisk, "fichier complet", "fichiers complets") + " sur " + strconv.Itoa(d.Files) +
		pick(d.OnDisk == 1, " est resté", " sont restés") + " dans " + d.Folder
}

// commonProblemText explains the problems the opening and the download share,
// "" for the others.
func commonProblemText(p transfer.Problem) string {
	switch p {
	case transfer.ProblemGone, transfer.ProblemNotActive:
		return "Ce transfert n'est plus disponible : il a expiré, ou son expéditeur l'a désactivé ou supprimé."
	case transfer.ProblemSession:
		return "Votre session Retyc a pris fin. Reconnectez-vous, puis réessayez."
	case transfer.ProblemNoKey:
		return "Votre compte n'a pas de clé de chiffrement. Créez-la dans l'application web, puis réessayez."
	case transfer.ProblemKeyChanged:
		return "Votre clé a changé dans l'application web. Ouvrez de nouveau le transfert."
	case transfer.ProblemKeyMismatch:
		return "Votre clé ne permet pas de lire ce transfert : il a été chiffré pour une autre, par exemple avant que " +
			"vous n'en changiez. Demandez à l'expéditeur de le renvoyer, ou ouvrez son lien si vous en avez la passphrase."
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

	return "Ce transfert n'a pas pu être ouvert. Réessayez, ou ouvrez-le dans l'application web."
}

func downloadProblemText(p transfer.Problem) string {
	switch p {
	case transfer.ProblemDiskFull:
		return "Il n'y a pas assez de place sur le disque."
	case transfer.ProblemWrite:
		return osName + " refuse l'écriture dans ce dossier : choisissez-en un autre avec « Télécharger dans… »."
	case transfer.ProblemContent:
		return "Les fichiers reçus ne correspondent pas à la liste affichée : le téléchargement a été arrêté. " +
			"Ouvrez de nouveau le transfert, ou contactez l'expéditeur."
	case transfer.ProblemName:
		return osName + " n'accepte pas le nom d'un des fichiers : il est trop long, ou déjà pris. " +
			"Téléchargez ce transfert dans l'application web, ou demandez à l'expéditeur de renommer le fichier."
	default:
	}
	if text := commonProblemText(p); text != "" {
		return text
	}

	return "Réessayez dans un instant."
}

// DownloadNotice is the notification of the end of a download, "" for none:
// onScreen says that the window shows it. The end of the session leaves nothing
// to show.
func DownloadNotice(e transfer.Event, onScreen bool) string {
	switch {
	case e == transfer.Interrupted:
		return DownloadLostNotice
	case onScreen:
	case e == transfer.Succeeded:
		return DownloadedNotice
	case e == transfer.Failed:
		return DownloadFailedNotice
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
		Screen: "message", Tone: "warning", Title: "Un téléchargement est en cours",
		Message: "Si vous quittez Retyc maintenant, il est interrompu. Les fichiers déjà complets restent sur ce poste.",
		Buttons: []Button{
			{ActCancel, "Continuer le téléchargement", true}, {ActQuitDownloading, "Quitter quand même", false},
		},
	}
}

// WithDownload adds to v, the screen of overlay, what it loses of a download.
func WithDownload(v View, overlay Overlay, downloading bool) View {
	if downloading && (overlay == ConfirmLogout || overlay == ConfirmQuitTransfer) {
		v.Message += " " + txtDownloadLost
	}

	return v
}
