package ui

import (
	"strconv"
	"time"

	"github.com/retyc/retyc-desktop/internal/agent"
	"github.com/retyc/retyc-desktop/internal/transfer"
)

// SentOverlay shows the list of the sent transfers.
const SentOverlay Overlay = 220

// The menu item of the list.
const (
	MenuIDSent = "sent"
	MenuSent   = "Transferts envoyés"
)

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
			v.Hint = "Connectez-vous pour voir vos transferts envoyés."
		}

		return v
	}
	s := &SentView{Rows: make([]SentRow, len(l.Items)), Error: sentProblemText(l.Problem)}
	for i, it := range l.Items {
		s.Rows[i] = describeSentRow(it, l, now)
	}
	v := View{Screen: "sent", Title: MenuSent, Sent: s}
	switch {
	case l.Problem != "":
		v.Buttons = append(v.Buttons, Button{ActSentRetry, txtRetry, true})
	case !l.Loaded:
		v.Spinner, v.Message = true, "Chargement de vos transferts…"
	case len(l.Items) == 0:
		v.Message = "Vous n'avez envoyé aucun transfert."
	case l.LoadingMore:
		v.Spinner = true
	case l.More:
		v.Buttons = append(v.Buttons, Button{ActSentMore, "Afficher les suivants", false})
	}
	v.Buttons = append(v.Buttons, Button{ActCancel, "Retour", false})

	return v
}

func describeSentRow(it transfer.SentTransfer, l transfer.SentSnapshot, now time.Time) SentRow {
	r := SentRow{ID: it.ID, Title: it.Title, Busy: it.Busy, Dates: sentDates(it, now), Actions: []Button{}}
	if r.Title == "" {
		r.Title = "Sans titre"
	}
	status := it.StatusAt(now)
	r.Status, r.Tone = sentStatus(status)
	switch {
	case status == transfer.StatusActive && l.Asking == it.ID:
		r.Question = disableQuestion(it)
		r.Actions = []Button{{ActSentKeep, txtCancel, false}, {ActSentConfirm, "Désactiver", true}}
	case status == transfer.StatusActive:
		r.Actions = []Button{{ActSentCopy, "Copier le lien", false}, {ActSentDisable, "Désactiver…", false}}
	case it.CanEnable(now):
		r.Actions = []Button{{ActSentEnable, "Réactiver", false}}
	}
	if l.Notice.ID == it.ID {
		r.Result, r.Failed = sentResult(l.Notice), l.Notice.Problem != ""
	}

	return r
}

// disableQuestion says what the recipients lose. The server keeps the files
// until the expiration, sends no e-mail, and lets the owner enable the transfer
// again until then.
func disableQuestion(it transfer.SentTransfer) string {
	again := "à tout moment."
	if it.Expires != nil {
		again = "jusqu'à son expiration."
	}

	return "Désactiver ce transfert ? Son lien ne s'ouvrira plus : vos destinataires ne pourront plus voir " +
		"ni télécharger ses fichiers. Ceux qui les ont déjà téléchargés les gardent. Retyc ne les prévient pas. " +
		"Vous pourrez réactiver le transfert " + again
}

func sentStatus(s transfer.Status) (label, tone string) {
	switch s {
	case transfer.StatusActive:
		return "Actif", "success"
	case transfer.StatusPending:
		return "Envoi non terminé", "warning"
	case transfer.StatusDisabled:
		return "Désactivé", "warning"
	case transfer.StatusExpired:
		return "Expiré", ""
	case transfer.StatusError:
		return "En erreur", "error"
	case transfer.StatusDeleted:
		return "Supprimé", ""
	}

	return "État inconnu", ""
}

// sentDates says when the transfer was created, and when it expires or did.
func sentDates(it transfer.SentTransfer, now time.Time) string {
	text := "Créé le " + frenchDate(it.Created)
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
		return text + ", sans expiration"
	case it.Expired(now):
		return text + ", expiré le " + frenchDate(*it.Expires)
	}

	return text + ", expire le " + frenchDate(*it.Expires)
}

var frenchMonths = [...]string{
	"janvier", "février", "mars", "avril", "mai", "juin",
	"juillet", "août", "septembre", "octobre", "novembre", "décembre",
}

// frenchDate writes a date and a time in the zone of the machine.
func frenchDate(t time.Time) string {
	t = t.Local()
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
		return "Le service Retyc ne répond pas. Vérifiez votre connexion à Internet et réessayez."
	case transfer.ProblemSession:
		return "Votre session Retyc a pris fin. Reconnectez-vous pour voir vos transferts."
	case transfer.ProblemForbidden:
		return "Le service Retyc refuse l'accès à votre compte. Contactez votre administrateur."
	case transfer.ProblemUpgrade:
		return "Cette version de Retyc Desktop n'est plus acceptée. Installez la nouvelle."
	default:
		return "Vos transferts n'ont pas pu être chargés. Réessayez dans un instant."
	}
}

// sentResult tells the outcome of an action on a transfer.
func sentResult(n transfer.SentNotice) string {
	switch n.Problem {
	case "":
	case transfer.ProblemGone:
		return "Ce transfert n'existe plus sur le serveur."
	case transfer.ProblemNotActive:
		return "Ce transfert a changé entre-temps : voici son état actuel."
	case transfer.ProblemUnreachable, transfer.ProblemSession, transfer.ProblemForbidden, transfer.ProblemUpgrade:
		return sentActionFailed(n.Done) + " " + sentProblemText(n.Problem)
	default:
		return sentActionFailed(n.Done) + " Réessayez dans un instant."
	}
	switch n.Done {
	case transfer.LinkGiven:
		return "Lien copié."
	case transfer.Disabled:
		return "Transfert désactivé."
	case transfer.Enabled:
		return "Transfert réactivé : son lien fonctionne de nouveau."
	case transfer.NothingDone:
	}

	return ""
}

func sentActionFailed(d transfer.Done) string {
	switch d {
	case transfer.LinkGiven:
		return "Le lien n'a pas pu être copié."
	case transfer.Disabled:
		return "La désactivation n'est pas confirmée."
	case transfer.Enabled:
		return "La réactivation n'est pas confirmée."
	case transfer.NothingDone:
	}

	return ""
}
