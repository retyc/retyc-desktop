package ui

import (
	"strconv"
	"time"

	"github.com/retyc/retyc-desktop/internal/agent"
	"github.com/retyc/retyc-desktop/internal/lang"
	"github.com/retyc/retyc-desktop/internal/transfer"
)

// SentOverlay shows the list of the sent transfers.
const SentOverlay Overlay = 220

// MenuIDSent is the menu item of the list.
const MenuIDSent = "sent"

// MenuSent is its label.
var MenuSent = lang.T("Transferts envoyés", "Sent transfers")

// Action IDs of the list. Those on one transfer come with its ID
// (Bridge.SentAction).
const (
	ActSent        = "sent"
	ActSentRetry   = "sent-retry"
	ActSentMore    = "sent-more"
	ActSentCopy    = "sent-copy"
	ActSentDisable = "sent-disable"
	ActSentConfirm = "sent-disable-confirm"
	ActSentKeep    = "sent-disable-cancel"
	ActSentEnable  = "sent-enable"
)

// SentView is the list of the sent transfers, as JSON for the page.
type SentView struct {
	Rows []SentRow `json:"rows"`
	// Error is why the list, or its next page, could not be read.
	Error string `json:"error,omitempty"`
}

// SentRow is a transfer of the list.
type SentRow struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"`
	// Tone colours the status: "", "success", "warning", "error".
	Tone  string `json:"tone"`
	Dates string `json:"dates"`
	Busy  bool   `json:"busy"`
	// Question asks to confirm; Actions are then its answers.
	Question string   `json:"question,omitempty"`
	Actions  []Button `json:"actions"`
	// Result is the outcome of the last action, when it was on this transfer.
	Result string `json:"result,omitempty"`
	Failed bool   `json:"failed"`
}

// DescribeSent returns the screen of the sent transfers. It needs a login only.
func DescribeSent(st agent.Status, l transfer.SentSnapshot, now time.Time) View {
	if !ShowsTransfer(st) {
		v := Describe(st, NoOverlay)
		if st.State == agent.Disconnected && st.Activity == agent.Idle {
			v.Hint = lang.Say("Connectez-vous pour voir vos transferts envoyés.",
				"Log in to see your sent transfers.")
		}

		return v
	}
	s := &SentView{Rows: make([]SentRow, len(l.Items)), Error: sentProblemText(l.Problem)}
	for i, it := range l.Items {
		s.Rows[i] = describeSentRow(it, l, now)
	}
	v := View{Screen: "sent", Title: MenuSent.String(), Sent: s}
	switch {
	case l.Problem != "":
		v.Buttons = append(v.Buttons, Button{ActSentRetry, txtRetry.String(), true})
	case !l.Loaded:
		v.Spinner, v.Message = true, lang.Say("Chargement de vos transferts…", "Loading your transfers…")
	case len(l.Items) == 0:
		v.Message = lang.Say("Vous n'avez envoyé aucun transfert.", "You have not sent any transfers.")
	case l.LoadingMore:
		v.Spinner = true
	case l.More:
		v.Buttons = append(v.Buttons, Button{ActSentMore, lang.Say("Afficher les suivants", "Show more"), false})
	}
	v.Buttons = append(v.Buttons, Button{ActCancel, txtBack.String(), false})

	return v
}

func describeSentRow(it transfer.Listed, l transfer.SentSnapshot, now time.Time) SentRow {
	r := SentRow{ID: it.ID, Title: it.Title, Busy: it.Busy, Dates: sentDates(it, now), Actions: []Button{}}
	if r.Title == "" {
		r.Title = lang.Say("Sans objet", "No subject")
	}
	status := it.StatusAt(now)
	r.Status, r.Tone = sentStatus(status)
	switch {
	case status == transfer.StatusActive && l.Asking == it.ID:
		r.Question = disableQuestion(it)
		r.Actions = []Button{
			{ActSentKeep, txtCancel.String(), false},
			{ActSentConfirm, lang.Say("Désactiver", "Disable"), true},
		}
	case status == transfer.StatusActive:
		r.Actions = []Button{
			{ActSentCopy, lang.Say("Copier le lien", "Copy the link"), false},
			{ActSentDisable, lang.Say("Désactiver…", "Disable…"), false},
		}
	case it.CanEnable(now):
		r.Actions = []Button{{ActSentEnable, lang.Say("Réactiver", "Re-enable"), false}}
	}
	if l.Notice.ID == it.ID {
		r.Result, r.Failed = sentResult(l.Notice), l.Notice.Problem != ""
	}

	return r
}

// disableQuestion says what the recipients lose. The server keeps the files
// until the expiration, sends no e-mail, and lets the owner enable the transfer
// again until then.
func disableQuestion(it transfer.Listed) string {
	again := lang.Say("à tout moment.", "at any time.")
	if it.Expires != nil {
		again = lang.Say("jusqu'à son expiration.", "until it expires.")
	}

	return lang.Say("Désactiver ce transfert ? Son lien ne s'ouvrira plus : vos destinataires ne pourront plus voir "+
		"ni télécharger ses fichiers. Ceux qui les ont déjà téléchargés les gardent. Retyc ne les prévient pas. "+
		"Vous pourrez réactiver le transfert ",
		"Disable this transfer? Its link will no longer open: your recipients will no longer be able to "+
			"see or download its files. Those who already downloaded them keep them. Retyc does not notify "+
			"them. You can re-enable the transfer ") + again
}

func sentStatus(s transfer.Status) (label, tone string) {
	switch s {
	case transfer.StatusActive:
		return lang.Say("Actif", "Active"), "success"
	case transfer.StatusPending:
		return lang.Say("Envoi non terminé", "Sending not finished"), "warning"
	case transfer.StatusDisabled:
		return lang.Say("Désactivé", "Disabled"), "warning"
	case transfer.StatusExpired:
		return lang.Say("Expiré", "Expired"), ""
	case transfer.StatusError:
		return lang.Say("En erreur", "Error"), "error"
	case transfer.StatusDeleted:
		return lang.Say("Supprimé", "Deleted"), ""
	}

	return lang.Say("État inconnu", "Unknown status"), ""
}

// sentDates says when the transfer was created, and when it expires or did.
func sentDates(it transfer.Listed, now time.Time) string {
	text := createdText(it)
	switch it.Status {
	case transfer.StatusPending, transfer.StatusError:
		return text // nobody can open it
	case transfer.StatusDeleted:
		if !it.Expired(now) {
			return text
		}
	default:
	}
	switch {
	case it.Expires == nil:
		return text + lang.Say(", sans expiration", ", no expiration")
	case it.Expired(now):
		return text + lang.Say(", expiré le ", ", expired on ") + dateText(*it.Expires)
	}

	return text + lang.Say(", expire le ", ", expires on ") + dateText(*it.Expires)
}

var frenchMonths = [...]string{
	"janvier", "février", "mars", "avril", "mai", "juin",
	"juillet", "août", "septembre", "octobre", "novembre", "décembre",
}

// createdText says when the transfer was created.
func createdText(it transfer.Listed) string {
	return lang.Say("Créé le ", "Created on ") + dateText(it.Created)
}

// dateText writes a date and a time in the zone of the machine. In English the
// day comes before the name of the month, on 24 hours: nobody misreads it.
func dateText(t time.Time) string {
	t = t.Local()
	if lang.Current() == lang.English {
		return t.Format("2 January 2006 at 15:04")
	}
	day := strconv.Itoa(t.Day())
	if t.Day() == 1 {
		day = "1er"
	}

	return day + " " + frenchMonths[t.Month()-1] + " " + strconv.Itoa(t.Year()) + " à " + t.Format("15:04")
}

// sentProblemText explains why the list could not be read.
func sentProblemText(p transfer.Problem) string {
	switch p {
	case "":
		return ""
	case transfer.ProblemUnreachable:
		return lang.Say("Le service Retyc ne répond pas. Vérifiez votre connexion à Internet et réessayez.",
			"The Retyc service is not responding. Check your Internet connection and try again.")
	case transfer.ProblemSession:
		return lang.Say("Votre session Retyc a pris fin. Reconnectez-vous pour voir vos transferts.",
			"Your Retyc session has ended. Log in again to see your transfers.")
	case transfer.ProblemForbidden:
		return lang.Say("Le service Retyc refuse l'accès à votre compte. Contactez votre administrateur.",
			"The Retyc service denies access to your account. Contact your administrator.")
	case transfer.ProblemUpgrade:
		return lang.Say("Cette version de Retyc Desktop n'est plus acceptée. Installez la nouvelle.",
			"This version of Retyc Desktop is no longer accepted. Install the new one.")
	default:
		return lang.Say("Vos transferts n'ont pas pu être chargés. Réessayez dans un instant.",
			"Your transfers could not be loaded. Try again in a moment.")
	}
}

// sentResult tells the outcome of an action on a transfer.
func sentResult(n transfer.SentNotice) string {
	switch n.Problem {
	case "":
	case transfer.ProblemGone:
		return lang.Say("Ce transfert n'existe plus sur le serveur.",
			"This transfer no longer exists on the server.")
	case transfer.ProblemNotActive:
		return lang.Say("Ce transfert a changé entre-temps : voici son état actuel.",
			"This transfer changed in the meantime: here is its current status.")
	case transfer.ProblemUnreachable, transfer.ProblemSession, transfer.ProblemForbidden, transfer.ProblemUpgrade:
		return sentActionFailed(n.Done) + " " + sentProblemText(n.Problem)
	default:
		return sentActionFailed(n.Done) + lang.Say(" Réessayez dans un instant.", " Try again in a moment.")
	}
	switch n.Done {
	case transfer.LinkGiven:
		return lang.Say("Lien copié.", "Link copied.")
	case transfer.Disabled:
		return lang.Say("Transfert désactivé.", "Transfer disabled.")
	case transfer.Enabled:
		return lang.Say("Transfert réactivé : son lien fonctionne de nouveau.",
			"Transfer re-enabled: its link works again.")
	case transfer.NothingDone:
	}

	return ""
}

func sentActionFailed(d transfer.Done) string {
	switch d {
	case transfer.LinkGiven:
		return lang.Say("Le lien n'a pas pu être copié.", "The link could not be copied.")
	case transfer.Disabled:
		return lang.Say("La désactivation n'est pas confirmée.",
			"Disabling the transfer could not be confirmed.")
	case transfer.Enabled:
		return lang.Say("La réactivation n'est pas confirmée.",
			"Re-enabling the transfer could not be confirmed.")
	case transfer.NothingDone:
	}

	return ""
}
