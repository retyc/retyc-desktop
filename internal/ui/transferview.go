package ui

import (
	"strconv"
	"strings"

	"github.com/retyc/retyc-desktop/internal/agent"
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
const (
	MenuNewTransfer     = "Nouveau transfert…"
	menuResumeTransfer  = "Reprendre le transfert…"
	menuSendingTransfer = "Transfert en cours…"
	menuSentTransfer    = "Voir le transfert envoyé…"
)

// Notifications of the end of a send. They name neither file nor recipient:
// Windows keeps them.
const (
	TransferSentNotice   = "Votre transfert est envoyé. Ouvrez Retyc pour copier son lien."
	TransferFailedNotice = "Votre transfert n'a pas pu être envoyé. Ouvrez Retyc pour en savoir plus."
)

// MaxDropped bounds the files and folders dropped at once, the content of a
// folder not counted: far over what a person selects.
const MaxDropped = 50_000

// TooManyDroppedNotice says that a drop over MaxDropped was refused as a whole:
// a transfer without some of its files would mislead.
const TooManyDroppedNotice = "Trop d'éléments déposés à la fois : aucun n'a été ajouté. Déposez plutôt leur dossier."

// ShutdownReasonSending is what Windows shows while the agent holds the end
// of the session to cancel a send cleanly.
const ShutdownReasonSending = "Un transfert Retyc est en cours d'envoi…"

// The titles of the pickers.
const (
	PickFilesTitle   = "Fichiers à envoyer"
	PickFoldersTitle = "Dossiers à envoyer"
	// PickAllFiles is the only filter of the picker of files.
	PickAllFiles = "Tous les fichiers (*.*)"
)

// TransferSentMeanwhile is the answer to a change of API when the transfer was
// sent before it could be cancelled.
const TransferSentMeanwhile = "Le transfert vient d'être envoyé : copiez son lien, puis enregistrez à nouveau."

// TransferStillStopping is the answer to a change of API while a cancelled
// send is still being deleted from the server.
const TransferStillStopping = "L'annulation du transfert en cours n'est pas terminée. " +
	"Attendez un instant, puis enregistrez à nouveau."

const txtTooLarge = "Les fichiers dépassent la taille maximale d'un transfert"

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
}

func transferLabels() TransferLabels {
	return TransferLabels{ //nolint:gosec // G101: texts, not credentials
		Drop:   "Déposez ici des fichiers ou des dossiers",
		Adding: "Lecture des fichiers…", AddFiles: "Ajouter des fichiers…", AddFolders: "Ajouter des dossiers…",
		Remove: "Retirer", Skipped: "Éléments laissés de côté :",
		Recipients: "Destinataires (facultatif)",
		RecipientsHint: "Jusqu'à " + strconv.Itoa(transfer.MaxRecipients) + " adresses e-mail, séparées par des virgules. " +
			"Sans destinataire, vous partagez vous-même le lien.",
		TitleHint: "Le titre n'est pas chiffré, contrairement au message et aux fichiers.",
		Title:     "Titre (facultatif)", Message: "Message (facultatif)", Expiration: "Expiration",
		Link: "Lien", Passphrase: "Passphrase du transfert",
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
		v.Title = "Votre transfert est envoyé"
		v.Message = "Sa passphrase ne sera plus affichée une fois Retyc fermé. Copiez-la avant de quitter."
		v.Buttons = []Button{{ActCancel, "Voir le transfert", true}, {ActQuitSent, "Quitter quand même", false}}
	case tr.Phase == transfer.Sending:
		v.Title = "Un transfert est en cours"
		v.Message = "Si vous quittez Retyc maintenant, l'envoi est annulé et rien n'est transmis."
		v.Buttons = []Button{{ActCancel, "Continuer l'envoi", true}, {ActQuitSending, "Quitter quand même", false}}
	default:
		v.Title = "Quitter Retyc ?"
		v.Message = "L'envoi du transfert est terminé."
		if tr.Phase == transfer.Editing {
			v.Message = "Le transfert n'a pas été envoyé."
		}
		v.Buttons = []Button{{ActCancel, "Voir le transfert", true}, {ActQuitSent, "Quitter", false}}
	}

	return v
}

// describeConfirmQuit asks whether to quit when nothing is running. A draft is
// not kept: the question says so.
func describeConfirmQuit(st agent.Status, tr transfer.Snapshot) View {
	v := View{
		Screen: "message", Tone: "warning", Title: "Quitter Retyc ?",
		Message: "Le lecteur Retyc sera retiré de ce poste jusqu'au prochain lancement de Retyc.",
		Buttons: []Button{{ActQuitConfirm, MenuQuit, true}, {ActCancel, txtCancel, false}},
	}
	if st.NoMount {
		v.Message = "Pour envoyer ou recevoir des transferts depuis ce poste, il faudra relancer Retyc."
	}
	if tr.Phase == transfer.Editing && tr.Active() {
		v.Message += " Le transfert en préparation ne sera pas gardé."
	}

	return v
}

// txtTransfers is the label of « Mes transferts », and its title.
const txtTransfers = "Mes transferts"

// describeTransfers is the choice between the received and the sent transfers.
func describeTransfers() View {
	return View{
		Screen: "menu", Title: txtTransfers,
		Buttons: []Button{
			{ActReceived, MenuReceived, false}, {ActSent, MenuSent, false}, {ActCancel, txtBack, false},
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
		Screen: "message", Tone: "warning", Title: "L'annulation n'est pas terminée",
		Message: "Le service Retyc n'a pas encore confirmé la suppression des fichiers déjà envoyés. " +
			"Si vous n'attendez pas, ils peuvent y rester quelques heures avant d'être supprimés.",
		Buttons: []Button{{ActCancel, "Attendre", true}, {action, label, false}},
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
			v.Hint = "Vos fichiers sont gardés : le transfert reprend une fois la connexion faite."
		}

		return v
	case ConfirmQuitTransfer:
		return describeQuit(tr)
	case QuitUncleaned:
		return describeUncleaned(ActQuitUncleaned, "Quitter sans attendre")
	case LogoutUncleaned:
		return describeUncleaned(ActLogoutUncleaned, "Se déconnecter sans attendre")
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
		return " Le transfert en cours d'envoi sera annulé."
	case transfer.Sent:
		if hasPassphrase(tr) {
			return " La passphrase du dernier transfert ne sera plus affichée : copiez-la d'abord si besoin."
		}
	case transfer.Editing:
	}

	return ""
}

// TransferLabel is the label of the action that opens the transfer.
func TransferLabel(tr transfer.Snapshot) string {
	switch {
	case tr.Phase == transfer.Sending:
		return menuSendingTransfer
	case tr.Phase == transfer.Sent:
		return menuSentTransfer
	case tr.Active():
		return menuResumeTransfer
	}

	return MenuNewTransfer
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
		return TransferSentNotice
	case e == transfer.Failed:
		return TransferFailedNotice
	}

	return ""
}

func describeTransfer(tr transfer.Snapshot, copied Copied) View {
	t := &TransferView{Draft: tr.Draft, Labels: transferLabels(), Skipped: []string{}, Expirations: []Option{}}
	if tr.Waiting > 0 {
		t.Waiting = count(tr.Waiting, "élément attend", "éléments attendent") + " le transfert suivant."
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
	v.Title = "Nouveau transfert"
	t.Step, t.Adding = StepForm, tr.Adding
	files := 0
	t.Items = make([]TransferItem, len(tr.Items))
	for i, it := range tr.Items {
		files += it.Files
		detail := formatSize(it.Size)
		if it.Dir {
			detail = "Dossier, " + count(it.Files, "fichier", "fichiers") + ", " + detail
		}
		t.Items[i] = TransferItem{ID: it.ID, Name: it.Name, Detail: detail}
	}
	if files > 0 {
		t.Summary = count(files, "fichier", "fichiers") + ", " + formatSize(tr.Size())
	}
	for i, s := range tr.Skipped {
		if i == maxShownSkipped {
			t.Skipped = append(t.Skipped, "et "+count(len(tr.Skipped)-i, "autre", "autres"))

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
	v.Buttons = []Button{{ActTransferSend, "Envoyer", true}, {ActTransferReset, txtCancel, false}}
}

func describeSending(v *View, tr transfer.Snapshot) {
	t := v.Transfer
	t.Step = StepSending
	v.Title = "Envoi en cours…"
	v.Message = "Les fichiers sont chiffrés sur ce poste avant leur envoi."
	switch {
	case tr.Cancelling:
		v.Title, v.Message, v.Spinner = "Annulation de l'envoi…", "", true

		return
	case tr.TotalBytes == 0:
		t.Progress = "Préparation…"
	default:
		t.Percent = int(float64(tr.SentBytes) / float64(tr.TotalBytes) * 100)
		t.Progress = formatSize(tr.SentBytes) + " sur " + formatSize(tr.TotalBytes)
	}
	v.Buttons = []Button{{ActTransferCancel, "Annuler l'envoi", false}}
	v.Hint = "Vous pouvez fermer cette fenêtre : l'envoi continue, une notification vous préviendra à la fin."
}

func describeSent(v *View, tr transfer.Snapshot, copied Copied) {
	t := v.Transfer
	t.Step = StepSent
	v.Tone, v.Title = "success", "Transfert envoyé"
	r := transfer.Result{}
	if tr.Result != nil {
		r = *tr.Result
	}
	t.Link, t.Passphrase = r.Link, r.Passphrase
	switch {
	case r.Recipients > 0:
		v.Message = "Retyc prévient " + pick(r.Recipients == 1, "votre destinataire", "vos destinataires") +
			" par e-mail."
	default:
		v.Message = "Partagez le lien avec les personnes de votre choix."
	}
	switch {
	case r.Passphrase != "" && r.Recipients > 0:
		t.Advice = "Une passphrase est nécessaire pour ouvrir ce transfert. L'e-mail de Retyc ne la contient pas : " +
			"donnez-la à vos destinataires par un autre canal (téléphone, messagerie). " +
			"Elle ne sera plus affichée ensuite."
	case r.Passphrase != "":
		t.Advice = "Donnez la passphrase par un autre canal que le lien (téléphone, messagerie). " +
			"Elle ne sera plus affichée ensuite."
	}
	if r.Link != "" {
		v.Buttons = append(v.Buttons, Button{ActCopyLink, pick(copied == LinkCopied, "Lien copié", "Copier le lien"), true})
	} else {
		v.Message += " Le lien n'a pas pu être récupéré : il est dans l'application web, avec vos transferts envoyés."
		v.Buttons = append(v.Buttons, Button{ActOpenRetyc, MenuOpenRetyc, true})
	}
	if r.Passphrase != "" {
		v.Buttons = append(v.Buttons, Button{
			ActCopyPassphrase, pick(copied == PassphraseCopied, "Passphrase copiée", "Copier la passphrase"), true,
		})
	}
	v.Buttons = append(v.Buttons, Button{ActTransferReset, pick(tr.Waiting > 0, "Transfert suivant", "Terminer"), false})
}

func pick(cond bool, yes, no string) string {
	if cond {
		return yes
	}

	return no
}

// count is n followed by one or many, as French counts (0 is singular).
func count(n int, one, many string) string {
	return strconv.Itoa(n) + " " + pick(n < 2, one, many)
}

// formatSize writes a size as Explorer does in French (1 Ko is 1024 bytes).
func formatSize(n int64) string {
	units := []string{"Ko", "Mo", "Go", "To"}
	if n < 1024 {
		return count(int(n), "octet", "octets")
	}
	v, unit := float64(n)/1024, 0
	for v >= 1024 && unit < len(units)-1 {
		v /= 1024
		unit++
	}
	s := strconv.FormatFloat(v, 'f', 1, 64)

	return strings.Replace(strings.TrimSuffix(s, ".0"), ".", ",", 1) + " " + units[unit]
}

func expirationText(secs int) string {
	const hour, day = 3600, 86400
	switch {
	case secs == 0:
		return "Sans expiration"
	case secs%day == 0:
		return count(secs/day, "jour", "jours")
	case secs%hour == 0:
		return count(secs/hour, "heure", "heures")
	}

	return count(secs/60, "minute", "minutes")
}

func skippedText(r transfer.Reason) string {
	switch r {
	case transfer.SkipUnreadable:
		return "illisible, ou ouvert par une autre application"
	case transfer.SkipLink:
		return "lien vers un autre emplacement"
	case transfer.SkipSpecial:
		return "ni un fichier ni un dossier"
	case transfer.SkipName:
		return "nom non pris en charge"
	case transfer.SkipEmpty:
		return "dossier vide"
	case transfer.SkipRoot:
		return "un disque entier ne peut pas être envoyé"
	}

	return "non pris en charge"
}

// The fields a failure may be about.
const (
	fieldRecipients = "recipients"
	fieldTitle      = "title"
	fieldExpiration = "expiration"
)

// failureTexts are the texts of the problems of a transfer that need no
// detail: the field at fault, and the message.
var failureTexts = map[transfer.Problem][2]string{
	transfer.ProblemEmpty:  {"", "Ajoutez au moins un fichier."},
	transfer.ProblemAdding: {"", "Les fichiers sont encore en cours de lecture. Réessayez dans un instant."},
	transfer.ProblemTooManyExternals: {
		fieldRecipients, "Trop de destinataires sans compte Retyc : 3 au plus.",
	},
	transfer.ProblemRecipientKind: {
		fieldRecipients, "Un des destinataires est un compte technique, qui ne reçoit pas de transferts.",
	},
	transfer.ProblemRecipientRefused: {
		fieldRecipients, "Les règles de votre organisation n'autorisent pas un des destinataires.",
	},
	transfer.ProblemAccountRequired: {
		fieldRecipients, "Votre organisation n'autorise que les destinataires qui ont un compte Retyc et une clé de " +
			"chiffrement. Indiquez au moins un destinataire, et vérifiez que tous en ont un.",
	},
	transfer.ProblemExpiration: {fieldExpiration, "Votre offre ou votre organisation n'autorise pas cette expiration."},
	transfer.ProblemTooSlow: {
		"", "L'envoi a duré trop longtemps : Retyc abandonne un transfert incomplet au bout de 4 heures. " +
			"Envoyez moins de fichiers à la fois.",
	},
	transfer.ProblemStorage:   {"", "Votre espace de stockage Retyc est insuffisant pour ce transfert."},
	transfer.ProblemNotInPlan: {"", "Votre offre ne permet pas d'envoyer de transferts."},
	transfer.ProblemQuota:     {"", "Vous avez atteint le nombre de transferts de votre offre."},
	transfer.ProblemNoKey: {
		"", "Votre compte n'a pas de clé de chiffrement. Créez-la dans l'application web, puis réessayez.",
	},
	transfer.ProblemSession:     {"", "Votre session Retyc a pris fin. Reconnectez-vous, puis renvoyez le transfert."},
	transfer.ProblemForbidden:   {"", "Le service Retyc refuse l'accès à votre compte. Contactez votre administrateur."},
	transfer.ProblemUpgrade:     {"", "Cette version de Retyc Desktop n'est plus acceptée. Installez la nouvelle."},
	transfer.ProblemUnreachable: {"", "Le service Retyc ne répond pas. Vérifiez votre connexion à Internet et réessayez."},
	transfer.ProblemRefused:     {"", "Le service Retyc a refusé ce transfert. Vérifiez les informations saisies."},
}

// failureText explains a failure: the field at fault, "" for the whole, and
// the message.
func failureText(f transfer.Failure) (field, text string) {
	if t, ok := failureTexts[f.Problem]; ok {
		return t[0], t[1]
	}
	limit := strconv.FormatInt(f.Max, 10)
	switch f.Problem {
	case transfer.ProblemRecipient:
		return fieldRecipients, "« " + f.Name + " » n'est pas une adresse e-mail."
	case transfer.ProblemTooManyRecipients:
		return fieldRecipients, "Pas plus de " + limit + " destinataires."
	case transfer.ProblemTitle:
		return fieldTitle, "Pas plus de " + limit + " caractères."
	case transfer.ProblemTooLarge:
		if f.Max > 0 {
			return "", txtTooLarge + " (" + formatSize(f.Max) + ")."
		}

		return "", txtTooLarge + "."
	case transfer.ProblemFile:
		if f.Name == "" {
			return "", "Un fichier ne peut plus être lu. Vérifiez vos fichiers, puis réessayez."
		}

		return "", "« " + f.Name + " » ne peut plus être lu. Retirez-le ou vérifiez-le, puis réessayez."
	case transfer.ProblemFileReplaced:
		return "", "« " + f.Name + " » a été remplacé depuis son ajout (réenregistré, par exemple). " +
			"Retirez-le, ajoutez-le de nouveau, puis réessayez."
	case transfer.ProblemFileChanged:
		return "", "« " + f.Name + " » a changé pendant l'envoi. Fermez-le dans les autres applications, puis réessayez."
	default:
		return "", "L'envoi a échoué. Réessayez dans un instant."
	}
}

// KeepsPage reports whether the page of the window must stay loaded while it is
// hidden: what the user typed for a transfer is only there until it is sent, and
// a send that fails or is cancelled comes back to it.
func KeepsPage(tr transfer.Snapshot) bool { return tr.Active() && tr.Phase != transfer.Sent }
