package ui

import (
	"strings"
	"testing"

	"github.com/retyc/retyc-desktop/internal/agent"
	"github.com/retyc/retyc-desktop/internal/transfer"
)

var readyStatus = agent.Status{State: agent.Ready, NoMount: true}

func ids(v View) string {
	var out []string
	for _, b := range v.Buttons {
		out = append(out, b.ID)
	}

	return strings.Join(out, ",")
}

func TestTransferDraft(t *testing.T) {
	limit := 43200
	tr := transfer.Snapshot{
		Waiting: 1, Limits: &transfer.Limits{MaxExpiration: &limit},
		Items: []transfer.Item{
			{ID: 1, Name: "<b>a</b>.txt", Files: 1, Size: 1536}, {ID: 2, Name: "D", Dir: true, Files: 2, Size: 512},
		},
		Failure: &transfer.Failure{Problem: transfer.ProblemRecipient, Name: "bob"},
	}
	for range maxShownSkipped + 2 {
		tr.Skipped = append(tr.Skipped, transfer.Skipped{Name: "x", Reason: transfer.SkipLink})
	}
	v := DescribeWindow(readyStatus, TransferOverlay, tr, NothingCopied)
	w := v.Transfer
	if v.Screen != "transfer" || w == nil || w.Step != StepForm ||
		ids(v) != "transfer-reset,transfer-send" {
		t.Fatalf("view = %+v", v)
	}
	if w.Summary != "3 fichiers, 2 Ko" || w.Items[0].Name != "<b>a</b>.txt" || w.Items[0].Detail != "1,5 Ko" ||
		w.Items[1].Detail != "Dossier, 2 fichiers, 512 octets" {
		t.Errorf("items = %+v, summary %q", w.Items, w.Summary)
	}
	if w.Others != "et 1 autre élément" || w.Members || w.MaxRecipients != transfer.MaxRecipients {
		t.Errorf("others %q, members %t, %d recipients at most", w.Others, w.Members, w.MaxRecipients)
	}
	if w.ErrorField != fieldRecipients || !strings.Contains(w.Error, "bob") {
		t.Errorf("error = %q about %q", w.Error, w.ErrorField)
	}
	if len(w.Expirations) != 2 || w.Expiration != limit || w.Expirations[1].Label != "12 heures" {
		t.Errorf("expirations = %+v, %d", w.Expirations, w.Expiration)
	}
	if len(w.Skipped) != maxShownSkipped+1 || w.Skipped[maxShownSkipped] != "et 2 autres" {
		t.Errorf("skipped = %q", w.Skipped)
	}
	if !strings.HasPrefix(w.Waiting, "1 élément attend ") {
		t.Errorf("waiting = %q", w.Waiting)
	}
}

// TestTransferWithoutFiles: there is nothing to send yet.
func TestTransferWithoutFiles(t *testing.T) {
	if v := DescribeWindow(readyStatus, TransferOverlay, transfer.Snapshot{}, NothingCopied); ids(v) != ActTransferReset {
		t.Errorf("empty: %+v", v.Buttons)
	}
	v := DescribeWindow(readyStatus, TransferOverlay, transfer.Snapshot{Adding: true, Members: true}, NothingCopied)
	if ids(v) != "transfer-reset,transfer-send" || !v.Transfer.Members {
		t.Errorf("being read: %+v, %+v", v.Buttons, v.Transfer)
	}
}

func TestDescribeRecipients(t *testing.T) {
	if v := describeRecipients(nil, true); v.Recipients == nil || v.Error != "" {
		t.Errorf("nothing: %+v", v)
	}
	if v := describeRecipients(nil, false); v.Recipients == nil || v.Error == "" {
		t.Errorf("too long: %+v", v)
	}
}

func TestDescribeMembers(t *testing.T) {
	v := describeMembers(transfer.Found{Whole: true})
	if v.Members == nil || !v.Whole || v.More || v.Error != "" {
		t.Errorf("nobody: %+v", v)
	}
	v = describeMembers(transfer.Found{Members: []transfer.Member{{Address: "a@x.fr"}}, More: true, Address: true})
	if len(v.Members) != 1 || !v.More || !v.Address {
		t.Errorf("found: %+v", v)
	}
	unknown := describeMembers(transfer.Found{Problem: transfer.ProblemInternal}).Error
	if v = describeMembers(transfer.Found{Problem: transfer.ProblemUnreachable}); unknown == "" || v.Error == "" ||
		v.Error == unknown {
		t.Errorf("errors: %q, %q", v.Error, unknown)
	}
}

func TestTransferSending(t *testing.T) {
	tr := transfer.Snapshot{Phase: transfer.Sending}
	// A send is shown even when the session ended meanwhile.
	v := DescribeWindow(agent.Status{State: agent.Disconnected}, TransferOverlay, tr, NothingCopied)
	if v.Transfer == nil || v.Transfer.Progress != "Préparation…" || ids(v) != ActTransferCancel {
		t.Fatalf("view = %+v", v)
	}
	tr.SentBytes, tr.TotalBytes = 1024, 4096
	v = DescribeWindow(readyStatus, TransferOverlay, tr, NothingCopied)
	if v.Transfer.Percent != 25 || v.Transfer.Progress != "1 Ko sur 4 Ko" {
		t.Errorf("progress = %+v", v.Transfer)
	}
	tr.Cancelling = true
	if v = DescribeWindow(readyStatus, TransferOverlay, tr, NothingCopied); ids(v) != "" || !v.Spinner {
		t.Errorf("cancelling = %+v", v)
	}
}

func TestTransferSent(t *testing.T) {
	//nolint:gosec // G101: a fake passphrase
	const pass, link = "un-deux-trois", "https://x.test/1"
	for _, tt := range []struct {
		name    string
		result  transfer.Result
		buttons string
		message string
		advice  string
	}{
		{
			"recipients",
			transfer.Result{Link: link, Recipients: 1},
			"transfer-copy-link,transfer-reset", "votre destinataire", "",
		},
		{
			"recipients and passphrase",
			transfer.Result{Link: link, Passphrase: pass, Recipients: 2},
			"transfer-copy-link,transfer-copy-passphrase,transfer-reset", "vos destinataires",
			"L'e-mail de Retyc ne la contient pas",
		},
		{
			"no recipient",
			transfer.Result{Link: link, Passphrase: pass},
			"transfer-copy-link,transfer-copy-passphrase,transfer-reset", "Partagez le lien", "par un autre canal",
		},
		{
			"no link",
			transfer.Result{Passphrase: pass},
			"open-retyc,transfer-copy-passphrase,transfer-reset",
			"application web", "par un autre canal",
		},
	} {
		tr := transfer.Snapshot{Phase: transfer.Sent, Result: &tt.result}
		v := DescribeWindow(readyStatus, TransferOverlay, tr, NothingCopied)
		if warned := strings.Contains(v.Transfer.Advice, "historique du presse-papiers"); warned !=
			(tt.result.Passphrase != "" && !marksSecrets) {
			t.Errorf("%s: advice about the history: %q", tt.name, v.Transfer.Advice)
		}
		if ids(v) != tt.buttons || !strings.Contains(v.Message, tt.message) ||
			!strings.Contains(v.Transfer.Advice, tt.advice) ||
			(tt.advice == "") != (v.Transfer.Advice == "") {
			t.Errorf("%s: %+v, %+v", tt.name, v, v.Transfer)
		}
	}
	tr := transfer.Snapshot{Phase: transfer.Sent, Result: &transfer.Result{Link: link, Passphrase: pass}}
	if v := DescribeWindow(readyStatus, TransferOverlay, tr, LinkCopied); v.Buttons[0].Label != "Lien copié" ||
		v.Buttons[1].Label != "Copier la passphrase" {
		t.Errorf("after a copy: %+v", v.Buttons)
	}
}

func TestTransferWaitsForTheLogin(t *testing.T) {
	out := agent.Status{State: agent.Disconnected, NoMount: true}
	draft := transfer.Snapshot{Items: []transfer.Item{{ID: 1, Name: "a", Files: 1}}}
	v := DescribeWindow(out, TransferOverlay, draft, NothingCopied)
	if v.Transfer != nil || !strings.Contains(v.Hint, "gardés") || !strings.Contains(ids(v), ActLogin) {
		t.Fatalf("logged out: %+v", v)
	}
	for _, st := range []agent.State{agent.Ready, agent.Locked, agent.Mounted} {
		if !ReactToTransfer(out, agent.Status{State: st}, draft) {
			t.Errorf("%s: the draft is not shown after the login", st)
		}
	}
	if ReactToTransfer(out, readyStatus, transfer.Snapshot{}) || ReactToTransfer(readyStatus, readyStatus, draft) {
		t.Error("the transfer is shown without a reason")
	}
}

func TestTransferChangesTheOtherScreens(t *testing.T) {
	sending := transfer.Snapshot{Phase: transfer.Sending}
	sent := transfer.Snapshot{Phase: transfer.Sent, Result: &transfer.Result{Passphrase: "p"}}
	draft := transfer.Snapshot{Items: []transfer.Item{{ID: 1}}}
	for _, tt := range []struct {
		tr    transfer.Snapshot
		label string
	}{
		{transfer.Snapshot{}, MenuNewTransfer.String()},
		{draft, menuResumeTransfer.String()},
		{sending, menuSendingTransfer.String()},
		{sent, menuSentTransfer.String()},
	} {
		v := DescribeWindow(readyStatus, NoOverlay, tt.tr, NothingCopied)
		if b := v.Buttons[0]; b.ID != ActTransfer || !b.Primary || b.Label != tt.label {
			t.Errorf("first action = %+v, want %q", b, tt.label)
		}
		found := false
		for _, e := range MenuEntries(readyStatus, tt.tr) {
			found = found || e.ID == MenuIDTransfer && e.Label == tt.label && e.Enabled && !e.Hidden
		}
		if !found {
			t.Errorf("no menu item %q", tt.label)
		}
	}
	plain := DescribeWindow(readyStatus, ConfirmLogout, draft, NothingCopied).Message
	for _, tr := range []transfer.Snapshot{sending, sent} {
		if DescribeWindow(readyStatus, ConfirmLogout, tr, NothingCopied).Message == plain {
			t.Errorf("phase %d: the logout does not say what it loses", tr.Phase)
		}
		if ConfirmReloginText(readyStatus, tr) == ConfirmReloginText(readyStatus, draft) {
			t.Errorf("phase %d: a change of API does not say what it loses", tr.Phase)
		}
	}
}

func TestQuitAsksAboutTheTransfer(t *testing.T) {
	secret := &transfer.Result{Link: "l", Passphrase: "p"}
	for _, tt := range []struct {
		name string
		tr   transfer.Snapshot
		asks bool
		ids  string // of the question, once on screen
	}{
		{"nothing", transfer.Snapshot{}, false, "cancel,quit-sent"},
		{"sending", transfer.Snapshot{Phase: transfer.Sending}, true, "cancel,quit-sending"},
		{"passphrase on screen", transfer.Snapshot{Phase: transfer.Sent, Result: secret}, true, "cancel,quit-sent"},
		{"no passphrase", transfer.Snapshot{Phase: transfer.Sent, Result: &transfer.Result{}}, false, "cancel,quit-sent"},
	} {
		if got := AsksToQuit(tt.tr); got != tt.asks {
			t.Errorf("%s: AsksToQuit = %t", tt.name, got)
		}
		v := DescribeWindow(readyStatus, ConfirmQuitTransfer, tt.tr, NothingCopied)
		if ids(v) != tt.ids {
			t.Errorf("%s: question = %+v", tt.name, v)
		}
		if strings.Contains(v.Message, "passphrase") != (tt.tr.Result == secret) {
			t.Errorf("%s: message = %q", tt.name, v.Message)
		}
	}
}

func TestCancelledSendStillStopping(t *testing.T) {
	sending := transfer.Snapshot{Phase: transfer.Sending, Cancelling: true}
	for overlay, action := range map[Overlay]string{
		QuitUncleaned: ActQuitUncleaned, LogoutUncleaned: ActLogoutUncleaned,
	} {
		if v := DescribeWindow(readyStatus, overlay, sending, NothingCopied); ids(v) != ActCancel+","+action {
			t.Errorf("still stopping: %+v", v)
		}
		if SettleOverlay(overlay, sending) != overlay || SettleOverlay(overlay, transfer.Snapshot{}) != TransferOverlay {
			t.Errorf("overlay %d does not follow the send", overlay)
		}
		if v := DescribeWindow(readyStatus, overlay, transfer.Snapshot{}, NothingCopied); v.Transfer == nil {
			t.Errorf("once stopped: %+v", v)
		}
	}
	if SettleOverlay(NoOverlay, transfer.Snapshot{}) != NoOverlay {
		t.Error("another overlay changed")
	}
}

func TestTransferNotice(t *testing.T) {
	for e, want := range map[transfer.Event]string{
		transfer.Succeeded: TransferSentNotice.String(), transfer.Failed: TransferFailedNotice.String(),
		transfer.Changed: "", transfer.Progressed: "",
	} {
		if got := TransferNotice(e, false); got != want {
			t.Errorf("TransferNotice(%d) = %q", e, got)
		}
		if got := TransferNotice(e, true); got != "" {
			t.Errorf("TransferNotice(%d) on screen = %q", e, got)
		}
	}
}

// TestEveryTransferProblemIsExplained: only ProblemInternal has the text of an
// unknown failure.
func TestEveryTransferProblemIsExplained(t *testing.T) {
	_, unknown := failureText(transfer.Failure{Problem: transfer.ProblemInternal})
	for _, p := range []transfer.Problem{
		transfer.ProblemEmpty, transfer.ProblemAdding, transfer.ProblemRecipient, transfer.ProblemTooManyRecipients,
		transfer.ProblemTooManyExternals, transfer.ProblemRecipientKind, transfer.ProblemRecipientRefused,
		transfer.ProblemAccountRequired, transfer.ProblemTitle, transfer.ProblemExpiration, transfer.ProblemTooLarge,
		transfer.ProblemTooSlow, transfer.ProblemStorage, transfer.ProblemNotInPlan, transfer.ProblemQuota,
		transfer.ProblemFile,
		transfer.ProblemFileChanged, transfer.ProblemFileReplaced, transfer.ProblemNoKey,
		transfer.ProblemSession, transfer.ProblemForbidden,
		transfer.ProblemUpgrade, transfer.ProblemUnreachable, transfer.ProblemRefused,
	} {
		if _, text := failureText(transfer.Failure{Problem: p, Name: "n", Max: 5}); text == "" || text == unknown {
			t.Errorf("%s has no text", p)
		}
	}
	_, text := failureText(transfer.Failure{Problem: transfer.ProblemTooLarge, Max: 5 << 30})
	if !strings.Contains(text, "(5 Go)") {
		t.Errorf("too large: %q", text)
	}
	for _, r := range []transfer.Reason{
		transfer.SkipUnreadable, transfer.SkipLink, transfer.SkipSpecial, transfer.SkipName,
		transfer.SkipEmpty, transfer.SkipRoot,
	} {
		if skippedText(r) == skippedText("?") {
			t.Errorf("%s has no text", r)
		}
	}
}

func TestExpirationText(t *testing.T) {
	for secs, want := range map[int]string{
		0: "Sans expiration", 1800: "30 minutes", 3600: "1 heure", 43200: "12 heures", 86400: "1 jour", 31536000: "365 jours",
	} {
		if got := expirationText(secs); got != want {
			t.Errorf("expirationText(%d) = %q, want %q", secs, got, want)
		}
	}
}

func TestTransfersMenu(t *testing.T) {
	none := transfer.Snapshot{}
	v := DescribeWindow(readyStatus, TransfersOverlay, none, NothingCopied)
	if v.Screen != "menu" || ids(v) != "received,sent,cancel" {
		t.Errorf("menu: %+v", v)
	}
	// Logged out meanwhile: the login screen.
	out := agent.Status{State: agent.Disconnected, NoMount: true}
	if v = DescribeWindow(out, TransfersOverlay, none, NothingCopied); v.Screen != "welcome" {
		t.Errorf("logged out: %+v", v)
	}
}

func TestQuitAlwaysAsks(t *testing.T) {
	v := DescribeWindow(readyStatus, ConfirmQuit, transfer.Snapshot{}, NothingCopied)
	if v.Title != "Quitter Retyc ?" || ids(v) != "quit-confirm,cancel" || strings.Contains(v.Message, "préparation") {
		t.Errorf("question: %+v", v)
	}
	draft := transfer.Snapshot{Items: []transfer.Item{{}}}
	if v = DescribeWindow(readyStatus, ConfirmQuit, draft, NothingCopied); !strings.Contains(v.Message, "préparation") {
		t.Errorf("the draft lost is not told: %q", v.Message)
	}
	unmounting := agent.Status{State: agent.Mounted, Drive: "R:", Activity: agent.Unmounting}
	if v = DescribeWindow(unmounting, ConfirmQuit, draft, NothingCopied); v.Screen != "busy" {
		t.Errorf("unmounting: %+v", v)
	}
}

func TestOverlayAfter(t *testing.T) {
	for _, tt := range []struct{ overlay, before, want Overlay }{
		{SentOverlay, NoOverlay, TransfersOverlay},
		{ReceivedOverlay, NoOverlay, TransfersOverlay},
		{TransfersOverlay, NoOverlay, NoOverlay},
		{SettingsOverlay, SentOverlay, NoOverlay},
		{ConfirmQuitTransfer, NoOverlay, TransferOverlay},
		{ConfirmQuitDownload, NoOverlay, ReceivedOverlay},
		{ConfirmQuit, TransferOverlay, TransferOverlay},
		{ConfirmQuit, SentOverlay, SentOverlay},
		{ConfirmQuit, ConfirmLogout, NoOverlay},
	} {
		if got := OverlayAfter(tt.overlay, tt.before); got != tt.want {
			t.Errorf("OverlayAfter(%d, %d) = %d, want %d", tt.overlay, tt.before, got, tt.want)
		}
	}
}

func TestKeepsPage(t *testing.T) {
	for name, c := range map[string]struct {
		tr   transfer.Snapshot
		want bool
	}{
		"nothing":  {transfer.Snapshot{}, false},
		"draft":    {transfer.Snapshot{Items: []transfer.Item{{ID: 1}}}, true},
		"gathered": {transfer.Snapshot{Adding: true}, true},
		"sending":  {transfer.Snapshot{Phase: transfer.Sending}, true},
		"sent":     {transfer.Snapshot{Phase: transfer.Sent}, false},
	} {
		if got := KeepsPage(c.tr); got != c.want {
			t.Errorf("%s: KeepsPage = %t, want %t", name, got, c.want)
		}
	}
}

func TestTakesDrop(t *testing.T) {
	logged, out := agent.Status{State: agent.Mounted}, agent.Status{State: agent.Disconnected}
	for _, tt := range []struct {
		name    string
		st      agent.Status
		overlay Overlay
		phase   transfer.Phase
		want    bool
	}{
		{"draft on screen", logged, TransferOverlay, transfer.Editing, true},
		{"other screen", logged, NoOverlay, transfer.Editing, false},
		{"sending", logged, TransferOverlay, transfer.Sending, false},
		{"sent", logged, TransferOverlay, transfer.Sent, false},
		{"logged out", out, TransferOverlay, transfer.Editing, false},
	} {
		if got := TakesDrop(tt.st, tt.overlay, transfer.Snapshot{Phase: tt.phase}); got != tt.want {
			t.Errorf("%s: %t", tt.name, got)
		}
	}
}
