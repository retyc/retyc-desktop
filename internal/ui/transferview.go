package ui

import (
	"strconv"
	"strings"

	"github.com/retyc/retyc-desktop/internal/agent"
	"github.com/retyc/retyc-desktop/internal/lang"
	"github.com/retyc/retyc-desktop/internal/transfer"
)

// The overlays of a transfer.
const (
	// TransferOverlay shows the transfer: the draft, the send, the outcome.
	TransferOverlay Overlay = iota + 200
	// ConfirmQuitTransfer asks whether to quit although a transfer is being
	// sent, or its passphrase is on screen.
	ConfirmQuitTransfer
	// QuitUncleaned and LogoutUncleaned say that a cancelled send is still
	// being deleted from the server, and offer to go on without waiting.
	QuitUncleaned
	LogoutUncleaned
	// ConfirmQuit asks whether to quit when nothing is running.
	ConfirmQuit
	// TransfersOverlay is « Mes transferts »: the received or the sent ones.
	TransfersOverlay
)

// Action IDs of a transfer.
const (
	// ActTransfer opens the transfer on screen, or a new one.
	ActTransfer = "transfer"
	// ActTransferSend is run by the page, with the form (Bridge.SendTransfer).
	ActTransferSend   = "transfer-send"
	ActTransferReset  = "transfer-reset"
	ActTransferCancel = "transfer-cancel"
	ActCopyLink       = "transfer-copy-link"
	ActCopyPassphrase = "transfer-copy-passphrase"
	ActQuitSending    = "quit-sending"
	// ActQuitSent quits although a passphrase is on screen.
	ActQuitSent        = "quit-sent"
	ActQuitUncleaned   = "quit-uncleaned"
	ActLogoutUncleaned = "logout-uncleaned"
	// ActQuitConfirm quits, after ConfirmQuit.
	ActQuitConfirm = "quit-confirm"
	// ActTransfers opens « Mes transferts ».
	ActTransfers = "transfers"
)

// MenuIDTransfer is the menu item of the transfer.
const MenuIDTransfer = "transfer"

// The labels of the action that opens the transfer.
var (
	MenuNewTransfer     = lang.T("Nouveau transfert…", "New transfer…")
	menuResumeTransfer  = lang.T("Reprendre le transfert…", "Resume the transfer…")
	menuSendingTransfer = lang.T("Transfert en cours…", "Transfer in progress…")
	menuSentTransfer    = lang.T("Voir le transfert envoyé…", "View the sent transfer…")
)

// Notifications of the end of a send. They name neither file nor recipient:
// Windows keeps them.
var (
	TransferSentNotice = lang.T("Votre transfert est envoyé. Ouvrez Retyc pour copier son lien.",
		"Your transfer has been sent. Open Retyc to copy its link.")
	TransferFailedNotice = lang.T("Votre transfert n'a pas pu être envoyé. Ouvrez Retyc pour en savoir plus.",
		"Your transfer could not be sent. Open Retyc to find out more.")
)

// MaxDropped bounds the files and folders dropped at once, the content of a
// folder not counted: far over what a person selects.
const MaxDropped = 50_000

// TooManyDroppedNotice says that a drop over MaxDropped was refused as a whole:
// a transfer without some of its files would mislead.
var TooManyDroppedNotice = lang.T(
	"Trop d'éléments déposés à la fois : aucun n'a été ajouté. Déposez plutôt leur dossier.",
	"Too many items dropped at once: none were added. Drop their folder instead.")

// ShutdownReasonSending is what Windows shows while the agent holds the end
// of the session to cancel a send cleanly.
var ShutdownReasonSending = lang.T("Un transfert Retyc est en cours d'envoi…",
	"A Retyc transfer is being sent…")

// The titles of the pickers.
var (
	PickFilesTitle   = lang.T("Fichiers à envoyer", "Files to send")
	PickFoldersTitle = lang.T("Dossiers à envoyer", "Folders to send")
	// PickAllFiles is the only filter of the picker of files.
	PickAllFiles = lang.T("Tous les fichiers (*.*)", "All files (*.*)")
)

// TransferSentMeanwhile is the answer to a change of API when the transfer was
// sent before it could be cancelled.
var TransferSentMeanwhile = lang.T("Le transfert vient d'être envoyé : copiez son lien, puis enregistrez à nouveau.",
	"The transfer has just been sent: copy its link, then save again.")

// TransferStillStopping is the answer to a change of API while a cancelled
// send is still being deleted from the server.
var TransferStillStopping = lang.T("L'annulation du transfert en cours n'est pas terminée. "+
	"Attendez un instant, puis enregistrez à nouveau.",
	"The current transfer is still being cancelled. Wait a moment, then save again.")

var txtTooLarge = lang.T("Les fichiers dépassent la taille maximale d'un transfert",
	"The files exceed the maximum size of a transfer")

// maxShownSkipped bounds the list of the items left out.
const maxShownSkipped = 8

// Copied is what the user copied last from the outcome of a transfer.
type Copied int

// What may be copied.
const (
	NothingCopied Copied = iota
	LinkCopied
	PassphraseCopied
)

// The steps of the transfer screen.
const (
	StepForm    = "form"
	StepSending = "sending"
	StepSent    = "sent"
)

// TransferView is the transfer screen. It is JSON for the page, which shows
// every text of it as text, never as HTML.
type TransferView struct {
	Step string `json:"step"`
	// Draft changes with each new transfer: the page then empties the form.
	Draft uint64         `json:"draft"`
	Items []TransferItem `json:"items"`
	// Summary is the number of files and their size.
	Summary string `json:"summary"`
	Adding  bool   `json:"adding"`
	// Skipped are the items left out, and why.
	Skipped []string `json:"skipped"`
	// Waiting tells of the items kept for the next transfer.
	Waiting string `json:"waiting,omitempty"`
	// Error is what is wrong, about the field ErrorField ("recipients",
	// "title", "expiration", or "" for the whole).
	Error      string `json:"error,omitempty"`
	ErrorField string `json:"errorField,omitempty"`
	// Expirations are the choices; Expiration is the one to take when the
	// choice made is not one of them.
	Expirations []Option `json:"expirations"`
	Expiration  int      `json:"expiration"`
	// Percent and Progress are the progress of the send.
	Percent  int    `json:"percent"`
	Progress string `json:"progress,omitempty"`
	// Link, Passphrase and Advice are the outcome.
	Link       string         `json:"link,omitempty"`
	Passphrase string         `json:"passphrase,omitempty"`
	Advice     string         `json:"advice,omitempty"`
	Labels     TransferLabels `json:"labels"`
}

// TransferItem is a file or folder of the draft.
type TransferItem struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Detail string `json:"detail"`
}

// Option is a choice of a list.
type Option struct {
	Value int    `json:"value"`
	Label string `json:"label"`
}

// TransferLabels are the fixed texts of the transfer screen.
type TransferLabels struct {
	Drop           string `json:"drop"`
	Adding         string `json:"adding"`
	AddFiles       string `json:"addFiles"`
	AddFolders     string `json:"addFolders"`
	Remove         string `json:"remove"`
	Skipped        string `json:"skipped"`
	Recipients     string `json:"recipients"`
	RecipientsHint string `json:"recipientsHint"`
	Title          string `json:"title"`
	TitleHint      string `json:"titleHint"`
	Message        string `json:"message"`
	Expiration     string `json:"expiration"`
	Link           string `json:"link"`
	Passphrase     string `json:"passphrase"`
	// Reveal names the button that shows the passphrase, hidden at first.
	Reveal string `json:"reveal"`
}

func transferLabels() TransferLabels {
	return TransferLabels{
		Drop:       lang.Say("Déposez ici des fichiers ou des dossiers", "Drop files or folders here"),
		Adding:     lang.Say("Lecture des fichiers…", "Reading the files…"),
		AddFiles:   lang.Say("Ajouter des fichiers…", "Add files…"),
		AddFolders: lang.Say("Ajouter des dossiers…", "Add folders…"),
		Remove:     lang.Say("Retirer", "Remove"),
		Skipped:    lang.Say("Éléments laissés de côté :", "Items left out:"),
		Recipients: lang.Say("Destinataires (facultatif)", "Recipients (optional)"),
		RecipientsHint: lang.Say("Jusqu'à ", "Up to ") + strconv.Itoa(transfer.MaxRecipients) +
			lang.Say(" adresses e-mail, séparées par des virgules. "+
				"Sans destinataire, vous partagez vous-même le lien.",
				" email addresses, separated by commas. Without recipients, you share the link yourself."),
		TitleHint: lang.Say("Le titre n'est pas chiffré, contrairement au message et aux fichiers.",
			"The title is not encrypted, unlike the message and the files."),
		Title:      lang.Say("Titre (facultatif)", "Title (optional)"),
		Message:    lang.Say("Message (facultatif)", "Message (optional)"),
		Expiration: lang.Say("Expiration", "Expiration"),
		Link:       lang.Say("Lien", "Link"),
		Passphrase: lang.Say("Passphrase du transfert", "Transfer passphrase"),
		Reveal:     lang.Say("Afficher la passphrase", "Show the passphrase"),
	}
}

// ShowsTransfer reports whether a transfer can be prepared for st: the user is
// logged in. Its key may be locked, the send does not need it.
func ShowsTransfer(st agent.Status) bool {
	switch st.State {
	case agent.Ready, agent.Mounted, agent.Locked, agent.Offline:
		return true
	case agent.Disconnected, agent.Error:
	}

	return false
}

// TakesDrop reports whether the transfer screen is the one of st and overlay,
// and can take files.
func TakesDrop(st agent.Status, overlay Overlay, tr transfer.Snapshot) bool {
	return overlay == TransferOverlay && ShowsTransfer(st) && tr.Phase == transfer.Editing
}

// AsksToQuit reports whether quitting now would lose something of the
// transfer: a send, or a passphrase that is shown nowhere else.
func AsksToQuit(tr transfer.Snapshot) bool {
	return tr.Phase == transfer.Sending || hasPassphrase(tr)
}

// LosesTransfer is AsksToQuit, or whether a transfer is being prepared: only the
// question before quitting tells that it is not kept.
func LosesTransfer(tr transfer.Snapshot) bool {
	return AsksToQuit(tr) || tr.Phase == transfer.Editing && (tr.Active() || tr.Waiting > 0)
}

func hasPassphrase(tr transfer.Snapshot) bool {
	return tr.Phase == transfer.Sent && tr.Result != nil && tr.Result.Passphrase != ""
}

// SettleOverlay returns the overlay to show for the transfer: once a cancelled
// send ended there is nothing left to wait for, the transfer is shown.
func SettleOverlay(overlay Overlay, tr transfer.Snapshot) Overlay {
	if (overlay == QuitUncleaned || overlay == LogoutUncleaned) && tr.Phase != transfer.Sending {
		return TransferOverlay
	}

	return overlay
}

// describeQuit asks whether to quit. The transfer goes on while the question
// is on screen: the question follows it, and so does its action, so that a
// click never answers another question than the one shown.
func describeQuit(tr transfer.Snapshot) View {
	v := View{Screen: "message", Tone: "warning"}
	switch {
	case hasPassphrase(tr):
		v.Title = lang.Say("Votre transfert est envoyé", "Your transfer has been sent")
		v.Message = lang.Say("Sa passphrase ne sera plus affichée une fois Retyc fermé. Copiez-la avant de quitter.",
			"Its passphrase will no longer be shown once Retyc is closed. Copy it before you quit.")
		v.Buttons = []Button{
			{ActCancel, lang.Say("Voir le transfert", "View the transfer"), true},
			{ActQuitSent, lang.Say("Quitter quand même", "Quit anyway"), false},
		}
	case tr.Phase == transfer.Sending:
		v.Title = lang.Say("Un transfert est en cours", "A transfer is in progress")
		v.Message = lang.Say("Si vous quittez Retyc maintenant, l'envoi est annulé et rien n'est transmis.",
			"If you quit Retyc now, the transfer is cancelled and nothing is delivered.")
		v.Buttons = []Button{
			{ActCancel, lang.Say("Continuer l'envoi", "Keep sending"), true},
			{ActQuitSending, lang.Say("Quitter quand même", "Quit anyway"), false},
		}
	default:
		v.Title = lang.Say("Quitter Retyc ?", "Quit Retyc?")
		v.Message = lang.Say("L'envoi du transfert est terminé.", "The transfer has finished sending.")
		if tr.Phase == transfer.Editing {
			v.Message = lang.Say("Le transfert n'a pas été envoyé.", "The transfer was not sent.")
		}
		v.Buttons = []Button{
			{ActCancel, lang.Say("Voir le transfert", "View the transfer"), true},
			{ActQuitSent, lang.Say("Quitter", "Quit"), false},
		}
	}

	return v
}

// describeConfirmQuit asks whether to quit when nothing is running. A draft is
// not kept: the question says so.
func describeConfirmQuit(st agent.Status, tr transfer.Snapshot) View {
	v := View{
		Screen: "message", Tone: "warning", Title: lang.Say("Quitter Retyc ?", "Quit Retyc?"),
		Message: lang.Say("Le lecteur Retyc sera retiré de ce poste jusqu'au prochain lancement de Retyc.",
			"The Retyc drive will be removed from this computer until Retyc is next started."),
		Buttons: []Button{{ActQuitConfirm, MenuQuit.String(), true}, {ActCancel, txtCancel.String(), false}},
	}
	if st.NoMount {
		v.Message = lang.Say("Pour envoyer ou recevoir des transferts depuis ce poste, il faudra relancer Retyc.",
			"To send or receive transfers from this computer, you will have to start Retyc again.")
	}
	if tr.Phase == transfer.Editing && tr.Active() {
		v.Message += lang.Say(" Le transfert en préparation ne sera pas gardé.",
			" The transfer you are preparing will not be kept.")
	}

	return v
}

// txtTransfers is the label of « Mes transferts », and its title.
var txtTransfers = lang.T("Mes transferts", "My transfers")

// describeTransfers is the choice between the received and the sent transfers.
func describeTransfers() View {
	return View{
		Screen: "menu", Title: txtTransfers.String(),
		Buttons: []Button{
			{ActReceived, MenuReceived.String(), false},
			{ActSent, MenuSent.String(), false},
			{ActCancel, txtBack.String(), false},
		},
	}
}

// OverlayAfter returns the overlay to go back to when the user leaves
// overlay; before is the one ConfirmQuit was asked over.
func OverlayAfter(overlay, before Overlay) Overlay {
	switch overlay {
	case ConfirmQuitTransfer, QuitUncleaned, LogoutUncleaned:
		return TransferOverlay
	case ConfirmQuitDownload:
		return ReceivedOverlay
	case SentOverlay, ReceivedOverlay:
		return TransfersOverlay
	case ConfirmQuit:
		switch before {
		case SettingsOverlay, TransferOverlay, TransfersOverlay, SentOverlay, ReceivedOverlay:
			return before
		}
	}

	return NoOverlay
}

// describeUncleaned says that the deletion of a cancelled send goes on.
func describeUncleaned(action, label string) View {
	return View{
		Screen: "message", Tone: "warning", Title: lang.Say("L'annulation n'est pas terminée",
			"Cancellation not finished"),
		Message: lang.Say("Le service Retyc n'a pas encore confirmé la suppression des fichiers déjà envoyés. "+
			"Si vous n'attendez pas, ils peuvent y rester quelques heures avant d'être supprimés.",
			"The Retyc service has not yet confirmed the deletion of the files already sent. If you do not "+
				"wait, they may stay there for a few hours before they are deleted."),
		Buttons: []Button{{ActCancel, lang.Say("Attendre", "Wait"), true}, {action, label, false}},
	}
}

// DescribeWindow returns what the window shows for st, the overlay and the
// transfer: Describe, and the screens a transfer changes.
func DescribeWindow(st agent.Status, overlay Overlay, tr transfer.Snapshot, copied Copied) View {
	overlay = SettleOverlay(overlay, tr)
	switch overlay {
	case TransferOverlay:
		if tr.Phase != transfer.Editing || ShowsTransfer(st) {
			return describeTransfer(tr, copied)
		}
		v := Describe(st, NoOverlay)
		if tr.Active() && st.State == agent.Disconnected && st.Activity == agent.Idle {
			v.Hint = lang.Say("Vos fichiers sont gardés : le transfert reprend une fois la connexion faite.",
				"Your files are kept: the transfer resumes once you are logged in.")
		}

		return v
	case ConfirmQuitTransfer:
		return describeQuit(tr)
	case QuitUncleaned:
		return describeUncleaned(ActQuitUncleaned, lang.Say("Quitter sans attendre", "Quit without waiting"))
	case LogoutUncleaned:
		return describeUncleaned(ActLogoutUncleaned, lang.Say("Se déconnecter sans attendre",
			"Log out without waiting"))
	}

	return describeAround(st, overlay, tr)
}

// describeAround is DescribeWindow for the screens that are not about one
// transfer.
func describeAround(st agent.Status, overlay Overlay, tr transfer.Snapshot) View {
	switch {
	// Once the user agreed to quit, the window shows the drive being unmounted.
	case overlay == ConfirmQuit && st.Activity != agent.Unmounting:
		return describeConfirmQuit(st, tr)
	case overlay == TransfersOverlay && ShowsTransfer(st):
		return describeTransfers()
	}
	v := Describe(st, overlay)
	if overlay == ConfirmLogout {
		v.Message += logoutLoss(tr)
	}
	for i := range v.Buttons {
		if v.Buttons[i].ID == ActTransfer {
			v.Buttons[i].Label = TransferLabel(tr)
		}
	}

	return v
}

// logoutLoss says what a logout loses of the transfer.
func logoutLoss(tr transfer.Snapshot) string {
	switch tr.Phase {
	case transfer.Sending:
		return lang.Say(" Le transfert en cours d'envoi sera annulé.",
			" The transfer being sent will be cancelled.")
	case transfer.Sent:
		if hasPassphrase(tr) {
			return lang.Say(" La passphrase du dernier transfert ne sera plus affichée : copiez-la d'abord si besoin.",
				" The passphrase of the last transfer will no longer be shown: copy it first if you need it.")
		}
	case transfer.Editing:
	}

	return ""
}

// TransferLabel is the label of the action that opens the transfer.
func TransferLabel(tr transfer.Snapshot) string {
	switch {
	case tr.Phase == transfer.Sending:
		return menuSendingTransfer.String()
	case tr.Phase == transfer.Sent:
		return menuSentTransfer.String()
	case tr.Active():
		return menuResumeTransfer.String()
	}

	return MenuNewTransfer.String()
}

// ReactToTransfer reports whether the window opens on the draft when the
// agent moves from before to st: the user logged in, and files wait.
func ReactToTransfer(before, st agent.Status, tr transfer.Snapshot) bool {
	return tr.Active() && !ShowsTransfer(before) && ShowsTransfer(st) && st.Activity == agent.Idle
}

// TransferNotice is the notification of the end of a send, "" for none:
// onScreen says that the window shows it.
func TransferNotice(e transfer.Event, onScreen bool) string {
	switch {
	case onScreen:
	case e == transfer.Succeeded:
		return TransferSentNotice.String()
	case e == transfer.Failed:
		return TransferFailedNotice.String()
	}

	return ""
}

func describeTransfer(tr transfer.Snapshot, copied Copied) View {
	t := &TransferView{
		Draft: tr.Draft, Labels: transferLabels(),
		Skipped: []string{}, Expirations: []Option{},
	}
	if tr.Waiting > 0 {
		t.Waiting = lang.N("élément attend", "éléments attendent", "item is waiting", "items are waiting").Count(tr.Waiting) +
			lang.Say(" le transfert suivant.", " for the next transfer.")
	}
	v := View{Screen: "transfer", Transfer: t}
	switch tr.Phase {
	case transfer.Sending:
		describeSending(&v, tr)
	case transfer.Sent:
		describeSent(&v, tr, copied)
	case transfer.Editing:
		describeDraft(&v, tr)
	}

	return v
}

func describeDraft(v *View, tr transfer.Snapshot) {
	t := v.Transfer
	v.Title = lang.Say("Nouveau transfert", "New transfer")
	t.Step, t.Adding = StepForm, tr.Adding
	files := 0
	t.Items = make([]TransferItem, len(tr.Items))
	for i, it := range tr.Items {
		files += it.Files
		detail := formatSize(it.Size)
		if it.Dir {
			detail = lang.Say("Dossier, ", "Folder, ") + nounFile.Count(it.Files) + ", " + detail
		}
		t.Items[i] = TransferItem{ID: it.ID, Name: it.Name, Detail: detail}
	}
	if files > 0 {
		t.Summary = nounFile.Count(files) + ", " + formatSize(tr.Size())
	}
	for i, s := range tr.Skipped {
		if i == maxShownSkipped {
			t.Skipped = append(t.Skipped, lang.Say("et ", "and ")+
				lang.N("autre", "autres", "more", "more").Count(len(tr.Skipped)-i))

			break
		}
		t.Skipped = append(t.Skipped, s.Name+" ("+skippedText(s.Reason)+")")
	}
	choices := transfer.Expirations(tr.Limits)
	for _, secs := range choices {
		t.Expirations = append(t.Expirations, Option{secs, expirationText(secs)})
	}
	t.Expiration = transfer.PickExpiration(transfer.DefaultExpiration, choices)
	if tr.Failure != nil {
		t.ErrorField, t.Error = failureText(*tr.Failure)
	}
	v.Buttons = []Button{
		{ActTransferSend, lang.Say("Envoyer", "Send"), true},
		{ActTransferReset, txtCancel.String(), false},
	}
}

func describeSending(v *View, tr transfer.Snapshot) {
	t := v.Transfer
	t.Step = StepSending
	v.Title = lang.Say("Envoi en cours…", "Sending…")
	v.Message = lang.Say("Les fichiers sont chiffrés sur ce poste avant leur envoi.",
		"The files are encrypted on this computer before they are sent.")
	switch {
	case tr.Cancelling:
		v.Title, v.Message, v.Spinner = lang.Say("Annulation de l'envoi…", "Cancelling…"), "", true

		return
	case tr.TotalBytes == 0:
		t.Progress = lang.Say("Préparation…", "Preparing…")
	default:
		t.Percent = int(float64(tr.SentBytes) / float64(tr.TotalBytes) * 100)
		t.Progress = formatSize(tr.SentBytes) + lang.Say(" sur ", " of ") + formatSize(tr.TotalBytes)
	}
	v.Buttons = []Button{{ActTransferCancel, lang.Say("Annuler l'envoi", "Cancel sending"), false}}
	v.Hint = lang.Say("Vous pouvez fermer cette fenêtre : l'envoi continue, une notification vous préviendra à la fin.",
		"You can close this window: sending continues, and a notification will tell you when it is done.")
}

func describeSent(v *View, tr transfer.Snapshot, copied Copied) {
	t := v.Transfer
	t.Step = StepSent
	v.Tone, v.Title = "success", lang.Say("Transfert envoyé", "Transfer sent")
	r := transfer.Result{}
	if tr.Result != nil {
		r = *tr.Result
	}
	t.Link, t.Passphrase = r.Link, r.Passphrase
	switch {
	case r.Recipients > 0:
		v.Message = lang.Say("Retyc prévient ", "Retyc is notifying ") +
			pick(r.Recipients == 1, lang.Say("votre destinataire", "your recipient"),
				lang.Say("vos destinataires", "your recipients")) +
			lang.Say(" par e-mail.", " by email.")
	default:
		v.Message = lang.Say("Partagez le lien avec les personnes de votre choix.",
			"Share the link with anyone you choose.")
	}
	switch {
	case r.Passphrase != "" && r.Recipients > 0:
		t.Advice = lang.Say("Une passphrase est nécessaire pour ouvrir ce transfert. L'e-mail de Retyc ne la contient pas : "+
			"donnez-la à vos destinataires par un autre canal (téléphone, messagerie). "+
			"Vous ne pourrez plus la voir après avoir quitté cet écran.",
			"A passphrase is needed to open this transfer. The email from Retyc does not contain it: give it "+
				"to your recipients through another channel (phone, messaging). You cannot see it again once "+
				"you leave this screen.")
	case r.Passphrase != "":
		t.Advice = lang.Say("Donnez la passphrase par un autre canal que le lien (téléphone, messagerie). "+
			"Vous ne pourrez plus la voir après avoir quitté cet écran.",
			"Give the passphrase through a different channel than the link (phone, messaging). You cannot see "+
				"it again once you leave this screen.")
	}
	if r.Link != "" {
		v.Buttons = append(v.Buttons, Button{
			ActCopyLink,
			pick(copied == LinkCopied, lang.Say("Lien copié", "Link copied"), lang.Say("Copier le lien", "Copy the link")),
			true,
		})
	} else {
		v.Message += lang.Say(
			" Le lien n'a pas pu être récupéré : il est dans l'application web, avec vos transferts envoyés.",
			" The link could not be retrieved: it is in the web app, with your sent transfers.")
		v.Buttons = append(v.Buttons, Button{ActOpenRetyc, MenuOpenRetyc.String(), true})
	}
	if r.Passphrase != "" {
		if !marksSecrets {
			t.Advice += lang.Say(" Une fois copiée, elle peut rester dans l'historique du presse-papiers.",
				" Once copied, it may stay in the history of the clipboard.")
		}
		v.Buttons = append(v.Buttons, Button{
			ActCopyPassphrase,
			pick(copied == PassphraseCopied, lang.Say("Passphrase copiée", "Passphrase copied"),
				lang.Say("Copier la passphrase", "Copy the passphrase")),
			true,
		})
	}
	v.Buttons = append(v.Buttons, Button{
		ActTransferReset,
		pick(tr.Waiting > 0, lang.Say("Transfert suivant", "Next transfer"), lang.Say("Terminer", "Done")),
		false,
	})
}

func pick(cond bool, yes, no string) string {
	if cond {
		return yes
	}

	return no
}

// quote puts s, a name, between quotation marks.
func quote(s string) string { return lang.Say("« "+s+" »", "\""+s+"\"") }

var nounFile = lang.N("fichier", "fichiers", "file", "files")

// formatSize writes a size as Explorer does (1 KB is 1024 bytes).
func formatSize(n int64) string {
	units := []lang.Text{lang.T("Ko", "KB"), lang.T("Mo", "MB"), lang.T("Go", "GB"), lang.T("To", "TB")}
	if n < 1024 {
		return lang.N("octet", "octets", "byte", "bytes").Count(int(n))
	}
	v, unit := float64(n)/1024, 0
	for v >= 1024 && unit < len(units)-1 {
		v /= 1024
		unit++
	}
	s := strings.TrimSuffix(strconv.FormatFloat(v, 'f', 1, 64), ".0")
	if lang.Current() == lang.French {
		s = strings.Replace(s, ".", ",", 1)
	}

	return s + " " + units[unit].String()
}

func expirationText(secs int) string {
	const hour, day = 3600, 86400
	switch {
	case secs == 0:
		return lang.Say("Sans expiration", "No expiration")
	case secs%day == 0:
		return lang.N("jour", "jours", "day", "days").Count(secs / day)
	case secs%hour == 0:
		return lang.N("heure", "heures", "hour", "hours").Count(secs / hour)
	}

	return lang.N("minute", "minutes", "minute", "minutes").Count(secs / 60)
}

func skippedText(r transfer.Reason) string {
	switch r {
	case transfer.SkipUnreadable:
		return lang.Say("illisible, ou ouvert par une autre application",
			"unreadable, or open in another application")
	case transfer.SkipLink:
		return lang.Say("lien vers un autre emplacement", "link to another location")
	case transfer.SkipSpecial:
		return lang.Say("ni un fichier ni un dossier", "neither a file nor a folder")
	case transfer.SkipName:
		return lang.Say("nom non pris en charge", "unsupported name")
	case transfer.SkipEmpty:
		return lang.Say("dossier vide", "empty folder")
	case transfer.SkipRoot:
		return lang.Say("un disque entier ne peut pas être envoyé", "a whole disk cannot be sent")
	}

	return lang.Say("non pris en charge", "not supported")
}

// The fields a failure may be about.
const (
	fieldRecipients = "recipients"
	fieldTitle      = "title"
	fieldExpiration = "expiration"
)

// failureTexts are the texts of the problems of a transfer that need no
// detail: the field at fault, and the message.
var failureTexts = map[transfer.Problem]struct {
	field string
	text  lang.Text
}{
	transfer.ProblemEmpty: {"", lang.T("Ajoutez au moins un fichier.", "Add at least one file.")},
	transfer.ProblemAdding: {"", lang.T("Les fichiers sont encore en cours de lecture. Réessayez dans un instant.",
		"The files are still being read. Try again in a moment.")},
	transfer.ProblemTooManyExternals: {
		fieldRecipients, lang.T("Trop de destinataires sans compte Retyc : 3 au plus.",
			"Too many recipients without a Retyc account: 3 at most."),
	},
	transfer.ProblemRecipientKind: {
		fieldRecipients, lang.T("Un des destinataires est un compte technique, qui ne reçoit pas de transferts.",
			"One of the recipients is a technical account, which does not receive transfers."),
	},
	transfer.ProblemRecipientRefused: {
		fieldRecipients, lang.T("Les règles de votre organisation n'autorisent pas un des destinataires.",
			"The rules of your organization do not allow one of the recipients."),
	},
	transfer.ProblemAccountRequired: {
		fieldRecipients, lang.T("Votre organisation n'autorise que les destinataires qui ont un compte Retyc et une clé de "+
			"chiffrement. Indiquez au moins un destinataire, et vérifiez que tous en ont un.",
			"Your organization only allows recipients who have a Retyc account and an encryption key. Enter "+
				"at least one recipient, and check that all of them have both."),
	},
	transfer.ProblemExpiration: {fieldExpiration, lang.T(
		"Votre offre ou votre organisation n'autorise pas cette expiration.",
		"Your plan or your organization does not allow this expiration.")},
	transfer.ProblemTooSlow: {
		"", lang.T("L'envoi a duré trop longtemps : Retyc abandonne un transfert incomplet au bout de 4 heures. "+
			"Envoyez moins de fichiers à la fois.",
			"Sending took too long: Retyc drops an incomplete transfer after 4 hours. Send fewer files at a time."),
	},
	transfer.ProblemStorage: {"", lang.T("Votre espace de stockage Retyc est insuffisant pour ce transfert.",
		"You do not have enough Retyc storage space for this transfer.")},
	transfer.ProblemNotInPlan: {"", lang.T("Votre offre ne permet pas d'envoyer de transferts.",
		"Your plan does not include sending transfers.")},
	transfer.ProblemQuota: {"", lang.T("Vous avez atteint le nombre de transferts de votre offre.",
		"You have reached your plan's limit on the number of transfers.")},
	transfer.ProblemNoKey: {
		"", lang.T("Votre compte n'a pas de clé de chiffrement. Créez-la dans l'application web, puis réessayez.",
			"Your account has no encryption key. Create it in the web app, then try again."),
	},
	transfer.ProblemSession: {"", lang.T("Votre session Retyc a pris fin. Reconnectez-vous, puis renvoyez le transfert.",
		"Your Retyc session has ended. Log in again, then resend the transfer.")},
	transfer.ProblemForbidden: {"", lang.T(
		"Le service Retyc refuse l'accès à votre compte. Contactez votre administrateur.",
		"The Retyc service denies access to your account. Contact your administrator.")},
	transfer.ProblemUpgrade: {"", lang.T("Cette version de Retyc Desktop n'est plus acceptée. Installez la nouvelle.",
		"This version of Retyc Desktop is no longer accepted. Install the new one.")},
	transfer.ProblemUnreachable: {"", lang.T(
		"Le service Retyc ne répond pas. Vérifiez votre connexion à Internet et réessayez.",
		"The Retyc service is not responding. Check your Internet connection and try again.")},
	transfer.ProblemRefused: {"", lang.T("Le service Retyc a refusé ce transfert. Vérifiez les informations saisies.",
		"The Retyc service rejected this transfer. Check what you entered.")},
}

// failureText explains a failure: the field at fault, "" for the whole, and
// the message.
func failureText(f transfer.Failure) (field, text string) {
	if t, ok := failureTexts[f.Problem]; ok {
		return t.field, t.text.String()
	}
	limit := strconv.FormatInt(f.Max, 10)
	switch f.Problem {
	case transfer.ProblemRecipient:
		return fieldRecipients, quote(f.Name) + lang.Say(" n'est pas une adresse e-mail.",
			" is not an email address.")
	case transfer.ProblemTooManyRecipients:
		return fieldRecipients, lang.Say("Pas plus de ", "No more than ") + limit +
			lang.Say(" destinataires.", " recipients.")
	case transfer.ProblemTitle:
		return fieldTitle, lang.Say("Pas plus de ", "No more than ") + limit + lang.Say(" caractères.", " characters.")
	case transfer.ProblemTooLarge:
		if f.Max > 0 {
			return "", txtTooLarge.String() + " (" + formatSize(f.Max) + ")."
		}

		return "", txtTooLarge.String() + "."
	case transfer.ProblemFile:
		if f.Name == "" {
			return "", lang.Say("Un fichier ne peut plus être lu. Vérifiez vos fichiers, puis réessayez.",
				"A file can no longer be read. Check your files, then try again.")
		}

		return "", quote(f.Name) + lang.Say(" ne peut plus être lu. Retirez-le ou vérifiez-le, puis réessayez.",
			" can no longer be read. Remove it or check it, then try again.")
	case transfer.ProblemFileReplaced:
		return "", quote(f.Name) + lang.Say(" a été remplacé depuis son ajout (réenregistré, par exemple). "+
			"Retirez-le, ajoutez-le de nouveau, puis réessayez.",
			" was replaced after you added it (saved again, for example). Remove it, add it again, then try "+
				"again.")
	case transfer.ProblemFileChanged:
		return "", quote(f.Name) + lang.Say(
			" a changé pendant l'envoi. Fermez-le dans les autres applications, puis réessayez.",
			" changed while it was being sent. Close it in other applications, then try again.")
	default:
		return "", lang.Say("L'envoi a échoué. Réessayez dans un instant.",
			"Sending failed. Try again in a moment.")
	}
}

// KeepsPage reports whether the page of the window must stay loaded while it is
// hidden: what the user typed for a transfer is only there until it is sent, and
// a send that fails or is cancelled comes back to it.
func KeepsPage(tr transfer.Snapshot) bool { return tr.Active() && tr.Phase != transfer.Sent }
