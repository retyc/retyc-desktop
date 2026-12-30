package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/retyc/retyc-desktop/internal/agent"
	"github.com/retyc/retyc-desktop/internal/transfer"
)

func TestSentScreenStates(t *testing.T) {
	item := []transfer.SentTransfer{{ID: "1", Status: transfer.StatusActive}}
	for _, tt := range []struct {
		name    string
		list    transfer.SentSnapshot
		buttons string
		message string
		spinner bool
	}{
		{"not read yet", transfer.SentSnapshot{}, "cancel", "Chargement", true},
		{"loading", transfer.SentSnapshot{Loading: true}, "cancel", "Chargement", true},
		{"empty", transfer.SentSnapshot{Loaded: true}, "cancel", "aucun transfert", false},
		{"unreachable", transfer.SentSnapshot{Problem: transfer.ProblemUnreachable}, "sent-retry,cancel", "", false},
		{"last page", transfer.SentSnapshot{Loaded: true, Items: item}, "cancel", "", false},
		{"more", transfer.SentSnapshot{Loaded: true, Items: item, More: true}, "sent-more,cancel", "", false},
		{"loading more", transfer.SentSnapshot{Loaded: true, Items: item, More: true, LoadingMore: true}, "cancel", "", true},
	} {
		v := DescribeSent(readyStatus, tt.list, time.Now())
		if v.Screen != "sent" || ids(v) != tt.buttons || !strings.Contains(v.Message, tt.message) ||
			(tt.message == "") != (v.Message == "") || v.Spinner != tt.spinner ||
			(tt.list.Problem != "") != (v.Sent.Error != "") {
			t.Errorf("%s: %+v, %+v", tt.name, v, v.Sent)
		}
	}
	v := DescribeSent(agent.Status{State: agent.Disconnected, NoMount: true}, transfer.SentSnapshot{}, time.Now())
	if v.Sent != nil || !strings.Contains(ids(v), ActLogin) || !strings.Contains(v.Hint, "Connectez-vous") {
		t.Errorf("logged out: %+v", v)
	}
	// The key is not needed.
	v = DescribeSent(agent.Status{State: agent.Locked}, transfer.SentSnapshot{}, time.Now())
	if v.Sent == nil || v.Passphrase {
		t.Errorf("locked: %+v", v)
	}
}

func TestSentRows(t *testing.T) {
	now := time.Date(2027, 1, 10, 12, 0, 0, 0, time.Local)
	created := time.Date(2027, 1, 1, 9, 5, 0, 0, time.Local)
	past, next := created.AddDate(0, 0, 2), created.AddDate(0, 1, 0)
	for _, tt := range []struct {
		status  transfer.Status
		expires *time.Time
		label   string
		dates   string
		actions string
	}{
		{transfer.StatusActive, nil, "Actif", "Créé le 1er janvier 2027 à 09:05, sans expiration", "sent-copy,sent-disable"},
		{transfer.StatusActive, &next, "Actif", ", expire le 1er février 2027 à 09:05", "sent-copy,sent-disable"},
		{transfer.StatusActive, &past, "Expiré", ", expiré le 3 janvier 2027 à 09:05", ""},
		{transfer.StatusDisabled, &next, "Désactivé", ", expire le ", "sent-enable"},
		{transfer.StatusDisabled, &past, "Désactivé", ", expiré le ", ""},
		{transfer.StatusPending, &next, "Envoi non terminé", "à 09:05", ""},
		{transfer.StatusError, &next, "En erreur", "à 09:05", ""},
		{transfer.StatusExpired, &past, "Expiré", ", expiré le ", ""},
		{transfer.StatusDeleted, &next, "Supprimé", "à 09:05", ""},
		{transfer.StatusDeleted, &past, "Supprimé", ", expiré le ", ""},
		{"other", nil, "État inconnu", "", ""},
	} {
		it := transfer.SentTransfer{ID: "1", Created: created, Expires: tt.expires, Status: tt.status}
		list := transfer.SentSnapshot{Loaded: true, Items: []transfer.SentTransfer{it}}
		row := DescribeSent(readyStatus, list, now).Sent.Rows[0]
		if row.Status != tt.label || row.Title != "Sans titre" || ids(View{Buttons: row.Actions}) != tt.actions ||
			!strings.Contains(row.Dates, tt.dates) {
			t.Errorf("%s: %+v", tt.status, row)
		}
	}
}

func TestSentQuestionAndResults(t *testing.T) {
	next := time.Now().Add(time.Hour)
	list := transfer.SentSnapshot{Loaded: true, Asking: "1", Items: []transfer.SentTransfer{
		{ID: "1", Title: "<b>A</b>", Status: transfer.StatusActive, Expires: &next}, {ID: "2", Status: transfer.StatusActive},
	}}
	rows := DescribeSent(readyStatus, list, time.Now()).Sent.Rows
	if ids(View{Buttons: rows[0].Actions}) != "sent-disable-cancel,sent-disable-confirm" || rows[0].Title != "<b>A</b>" ||
		!strings.Contains(rows[0].Question, "jusqu'à son expiration") || rows[1].Question != "" {
		t.Fatalf("question = %+v", rows)
	}
	list.Asking = "2"
	if q := DescribeSent(readyStatus, list, time.Now()).Sent.Rows[1].Question; !strings.Contains(q, "à tout moment") {
		t.Errorf("without expiration: %q", q)
	}
	for _, done := range []transfer.Done{transfer.LinkGiven, transfer.Disabled, transfer.Enabled} {
		for _, p := range []transfer.Problem{
			"", transfer.ProblemGone, transfer.ProblemNotActive, transfer.ProblemUnreachable, transfer.ProblemInternal,
		} {
			list.Notice = transfer.SentNotice{ID: "2", Done: done, Problem: p}
			rows := DescribeSent(readyStatus, list, time.Now()).Sent.Rows
			if rows[1].Result == "" || rows[1].Failed != (p != "") || rows[0].Result != "" {
				t.Errorf("result %d %q: %+v", done, p, rows)
			}
			// A passphrase is shown once, after the send: nothing here suggests otherwise.
			if strings.Contains(strings.ToLower(rows[1].Result+rows[1].Question), "passphrase") {
				t.Errorf("result %d %q names the passphrase", done, p)
			}
		}
	}
}
