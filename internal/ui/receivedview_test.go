package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/retyc/retyc-desktop/internal/agent"
	"github.com/retyc/retyc-desktop/internal/transfer"
)

func openedView(o transfer.Opened, d *transfer.Download) View {
	return DescribeReceived(readyStatus, transfer.ReceivedSnapshot{Opened: &o, Download: d}, time.Now())
}

func TestReceivedList(t *testing.T) {
	now := time.Now()
	past := now.Add(-time.Hour)
	items := []transfer.Listed{
		{ID: "1", Status: transfer.StatusActive, Sender: transfer.Sender{Name: "Al", Email: "a@x"}},
		{ID: "2", Title: "<b>", Status: transfer.StatusActive, Expires: &past, Sender: transfer.Sender{Name: "Al"}},
		{ID: "3", Status: transfer.StatusActive, Sender: transfer.Sender{Email: "a@x"}},
		{ID: "4"},
	}
	for _, tt := range []struct {
		name, buttons, message string
		list                   transfer.List
	}{
		{"loading", "cancel", "Chargement", transfer.List{Loading: true}},
		{"empty", "cancel", "aucun transfert", transfer.List{Loaded: true}},
		{"unreachable", "received-retry,cancel", "", transfer.List{Problem: transfer.ProblemUnreachable}},
		{"more", "received-more,cancel", "", transfer.List{Loaded: true, More: true, Items: items}},
	} {
		v := DescribeReceived(readyStatus, transfer.ReceivedSnapshot{List: tt.list}, now)
		if v.Screen != "received" || ids(v) != tt.buttons || !strings.Contains(v.Message, tt.message) ||
			(tt.list.Problem != "") != (v.Received.Error != "") {
			t.Errorf("%s: %+v, %+v", tt.name, v, v.Received)
		}
		if tt.name != "more" {
			continue
		}
		rows := v.Received.Rows
		if rows[0].Title != "Sans objet" || rows[0].Sender != "De a@x" ||
			rows[0].SenderName != "Nom affiché : Al" || rows[0].Open == "" ||
			rows[1].Title != "<b>" || rows[1].Open != "" || !strings.Contains(rows[1].Sender, "inconnue") ||
			rows[1].SenderName != "Nom affiché : Al" || rows[2].Sender != "De a@x" || rows[2].SenderName != "" ||
			rows[3].SenderName != "" {
			t.Errorf("rows = %+v", rows)
		}
	}
	v := DescribeReceived(agent.Status{State: agent.Disconnected}, transfer.ReceivedSnapshot{}, now)
	if v.Received != nil || !strings.Contains(ids(v), ActLogin) || !strings.Contains(v.Hint, "reçus") {
		t.Errorf("logged out: %+v", v)
	}
}

func TestReceivedKeyScreen(t *testing.T) {
	want := map[transfer.Problem]string{
		"": "", transfer.ProblemPassphrase: "Passphrase incorrecte", transfer.ProblemUnreachable: "ne répond pas",
	}
	for p, text := range want {
		v := openedView(transfer.Opened{NeedKey: true, KeyProblem: p}, nil)
		if !v.Passphrase || ids(v) != "unlock,received-back" || !strings.Contains(v.Error, text) ||
			(text == "") != (v.Error == "") {
			t.Errorf("%q: %+v", p, v)
		}
	}
	if v := openedView(transfer.Opened{NeedKey: true, KeyProblem: transfer.ProblemKeyChanged}, nil); !v.Passphrase ||
		!strings.Contains(v.Message, "a changé") {
		t.Errorf("key changed: %+v", v)
	}
	if v := openedView(transfer.Opened{NeedKey: true, Unlocking: true}, nil); !v.Spinner || v.Passphrase {
		t.Errorf("unlocking: %+v", v)
	}
}

func TestReceivedOpened(t *testing.T) {
	files := []transfer.ReceivedFile{{Name: "a/b/c.txt", Size: 1024}, {Unreadable: true, Size: 1}}
	o := transfer.Opened{Loaded: true, Files: files, Message: "<i>\nx"}
	v := openedView(o, nil)
	d := v.Received.Detail
	if ids(v) != "download,download-to,received-back" || d.Message != "<i>\nx" || d.Summary != "2 fichiers, 1 Ko" ||
		d.Files[0] != (ReceivedDoc{Name: "c.txt", Folder: "a/b", Size: "1 Ko"}) || d.Files[1].Name != "Nom illisible" {
		t.Errorf("opened: %+v, %+v", v, d)
	}
	if v = openedView(o, &transfer.Download{}); ids(v) != "received-back" || v.Received.Download == nil {
		t.Errorf("during a download: %+v", v)
	}
	o.Files = make([]transfer.ReceivedFile, maxShownFiles+2)
	if d = openedView(o, nil).Received.Detail; len(d.Files) != maxShownFiles || d.More != "et 2 autres fichiers" {
		t.Errorf("many files: %d, %q", len(d.Files), d.More)
	}
	for p, buttons := range map[transfer.Problem]string{
		transfer.ProblemNotActive: "received-back", transfer.ProblemUnreachable: "received-reopen,received-back",
		transfer.ProblemInternal:    "open-retyc,received-reopen,received-back",
		transfer.ProblemKeyMismatch: "open-retyc,received-reopen,received-back",
	} {
		if v := openedView(transfer.Opened{Problem: p}, nil); ids(v) != buttons || v.Received.Error == "" {
			t.Errorf("%s: %+v", p, v)
		}
	}
}

func TestReceivedUntrustedTexts(t *testing.T) {
	now := time.Now()
	past := now.Add(-time.Hour)
	o := transfer.Opened{
		Expires: &past,
		Sender:  transfer.Sender{Name: "Direction  (pdg@corp.fr)", Email: "x@y"},
		Loaded:  true, MessageUnreadable: true,
		Files: []transfer.ReceivedFile{
			{Name: "a  b/facture.pdf" + strings.Repeat(" \u2800", 200) + ".exe"},
			{Name: strings.Repeat("é", 100) + "e\u0301" + strings.Repeat("x", 10) + ".docx"},
			{Name: "court.txt"},
		},
	}
	d := DescribeReceived(readyStatus, transfer.ReceivedSnapshot{Opened: &o}, past.Add(-time.Hour)).Received.Detail
	if d.Sender != "De x@y" || d.SenderName != "Nom affiché : Direction (pdg@corp.fr)" ||
		!strings.Contains(d.Message, "déchiffré") || !strings.Contains(d.Dates, "expire le") {
		t.Errorf("detail = %+v", d)
	}
	if f := d.Files[0]; f.Name != "facture.pdf .exe" || f.Folder != "a b" {
		t.Errorf("spaces: %+v", f)
	}
	if f := d.Files[1]; f.Tail != "e\u0301"+strings.Repeat("x", 10)+".docx" || !strings.HasSuffix(f.Name, f.Tail) {
		t.Errorf("long name: %+v", f)
	}
	if d.Files[2].Tail != "" {
		t.Errorf("short name: %+v", d.Files[2])
	}
	if _, name := senderTexts(transfer.Sender{Name: strings.Repeat("a", 500)}); len(name) > 120 {
		t.Errorf("long sender = %q", name)
	}
}

func TestDownloadPanel(t *testing.T) {
	for _, tt := range []struct {
		d             transfer.Download
		text, buttons string
	}{
		{transfer.Download{DoneBytes: 1, TotalBytes: 4}, "Téléchargement de « T »", "download-cancel"},
		{transfer.Download{Cancelling: true}, "Annulation", ""},
		{
			transfer.Download{Phase: transfer.Downloaded, OnDisk: 2, Folder: "F"},
			"2 fichiers dans F", "download-folder,download-dismiss",
		},
		{
			transfer.Download{Phase: transfer.DownloadCancelled, OnDisk: 1, Files: 3, Folder: "F"},
			"1 fichier complet sur 3 est resté dans F", "download-folder,download-dismiss",
		},
		{
			transfer.Download{Phase: transfer.DownloadFailed, Problem: transfer.ProblemDiskFull, Files: 3},
			"assez de place sur le disque. Aucun fichier", "download-dismiss",
		},
		{
			transfer.Download{Phase: transfer.DownloadFailed, Problem: transfer.ProblemWrite, OnDisk: 2, Files: 3, Folder: "F"},
			"2 fichiers complets sur 3 sont restés dans F", "download-folder,download-dismiss",
		},
	} {
		tt.d.Title = "T"
		v := describeDownload(tt.d)
		if !strings.Contains(v.Text, tt.text) || ids(View{Buttons: v.Buttons}) != tt.buttons {
			t.Errorf("%+v: %+v", tt.d, v)
		}
	}
	v := describeDownload(transfer.Download{Phase: transfer.Downloaded, OnDisk: 2, Unmarked: 1, Folder: "F"})
	if v.Tone != "warning" || !strings.Contains(v.Progress, "certains de ces fichiers") {
		t.Errorf("not marked = %+v", v)
	}
	v = describeDownload(transfer.Download{Phase: transfer.DownloadFailed, Problem: transfer.ProblemName})
	if strings.Contains(v.Text, "Télécharger dans") || !strings.Contains(v.Text, "nom") {
		t.Errorf("name refused = %+v", v)
	}
	if v := describeDownload(transfer.Download{DoneBytes: 1, TotalBytes: 4}); v.Percent != 25 || !v.Bar {
		t.Errorf("progress = %+v", v)
	}
}

func TestLeavingDuringADownload(t *testing.T) {
	if v := DescribeQuitDownload(); ids(v) != "cancel,quit-downloading" {
		t.Errorf("quit = %+v", v)
	}
	if SettleDownload(ConfirmQuitDownload, true) != ConfirmQuitDownload ||
		SettleDownload(ConfirmQuitDownload, false) != ReceivedOverlay || SettleDownload(NoOverlay, false) != NoOverlay {
		t.Error("the question does not follow the download")
	}
	// A send and a download together: the question tells of both.
	tr := transfer.Snapshot{Phase: transfer.Sending}
	for _, overlay := range []Overlay{ConfirmQuitTransfer, ConfirmLogout} {
		v := WithDownload(DescribeWindow(readyStatus, overlay, tr, NothingCopied), overlay, true)
		if !strings.Contains(v.Message, "envoi") || !strings.Contains(v.Message, "téléchargement en cours") {
			t.Errorf("%d: %q", overlay, v.Message)
		}
	}
	for e, want := range map[transfer.Event]string{
		transfer.Succeeded: DownloadedNotice.String(), transfer.Failed: DownloadFailedNotice.String(), transfer.Changed: "",
	} {
		if DownloadNotice(e, false) != want || DownloadNotice(e, true) != "" {
			t.Errorf("notice of %d", e)
		}
	}
	if DownloadNotice(transfer.Interrupted, false) != DownloadLostNotice.String() ||
		DownloadNotice(transfer.Interrupted, true) != DownloadLostNotice.String() {
		t.Error("the end of the session is not told")
	}
}

func TestReceivedSelfActingFiles(t *testing.T) {
	for _, tt := range []struct {
		names, kinds string
		n            string
	}{
		{"a.txt,b/lnk,c.lnk.pdf,desktop.ini.txt", "", ""},
		{"a.txt,b/C.LNK", "(.lnk)", "1 raccourci "},
		{"x.url. .,sub/Desktop.ini,y.library-ms,z.url", "(.library-ms, .url, desktop.ini)", "4 raccourcis "},
	} {
		o := transfer.Opened{Loaded: true, Files: []transfer.ReceivedFile{{Unreadable: true}}}
		for name := range strings.SplitSeq(tt.names, ",") {
			o.Files = append(o.Files, transfer.ReceivedFile{Name: name})
		}
		if got := selfActingText(o.Files); (got == "") != (tt.kinds == "") ||
			!strings.Contains(got, tt.kinds) || !strings.Contains(got, tt.n) {
			t.Errorf("%s: %q", tt.names, got)
		}
		v := openedView(o, nil)
		if shown := v.Received.Detail.Warning != ""; shown != (shellReadsFiles && tt.kinds != "") {
			t.Errorf("%s: warning %q", tt.names, v.Received.Detail.Warning)
		}
		if !strings.HasPrefix(ids(v), "download,") {
			t.Errorf("%s: the warning blocks the download", tt.names)
		}
	}
}
