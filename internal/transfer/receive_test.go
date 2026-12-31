package transfer

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/retyc/retyc-cli/core/api"
	"github.com/retyc/retyc-cli/core/service"

	"github.com/retyc/retyc-desktop/internal/agent"
)

// receiving is a Receiving whose transfers have two files.
type receiving struct {
	account

	mu       sync.Mutex
	openErr  error
	info     *service.TransferInfoResult
	openHold chan struct{}
	// downErr ends a download after its first file; hold keeps it there until
	// it is cancelled. left is a file it leaves there incomplete.
	downErr error
	left    string
	hold    bool
	started chan struct{}
}

func (s *receiving) OpenTransfer(context.Context, string) (*service.TransferInfoResult, error) {
	s.mu.Lock()
	hold, info, err := s.openHold, s.info, s.openErr
	s.mu.Unlock()
	if hold != nil {
		<-hold
	}

	return info, err
}

func (s *receiving) DownloadTransfer(
	ctx context.Context, _, dir string, progress service.ProgressFn, onFile func(string),
) error {
	s.mu.Lock()
	hold, downErr, left := s.hold, s.downErr, s.left
	s.mu.Unlock()
	write := func(name string) error {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte("12345"), 0o600); err != nil {
			return err
		}
		progress(name, 5, 5)
		onFile(name)

		return nil
	}
	if err := write("s3cret.txt"); err != nil {
		return err
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o700); err != nil {
		return err
	}
	if left != "" {
		if err := os.WriteFile(filepath.Join(dir, "sub", left), []byte("12"), 0o600); err != nil {
			return err
		}
	}
	if hold {
		s.started <- struct{}{}
		<-ctx.Done()

		return fmt.Errorf("sub/s3cret.txt: %w", ctx.Err())
	}
	if downErr != nil {
		return fmt.Errorf("sub/s3cret.txt: %w", downErr)
	}

	return write("sub/s3cret.txt")
}

type receiveEnv struct {
	*Receiver

	t    *testing.T
	s    *receiving
	list *sentServer
	dir  string

	mu       sync.Mutex
	log      strings.Builder
	events   []Event
	suspects int
	pass     string // the passphrase to give, "" when the key is unlocked
	unlockAs error  // the answer to the passphrase given
	asked    int
	marked   []string // the names of the files marked
	markErr  error
}

func newReceiveEnv(t *testing.T) *receiveEnv {
	t.Helper()
	title, name, email, sealed := "s3cret: title", "Ali\u202ece", "s3cret@x.test", "sealed"
	list := &sentServer{codes: map[string]string{}, hold: map[string]chan struct{}{}, items: []api.Transfer{
		{ID: "t0", Title: &title, Status: "active", OwnerFullName: &name, OwnerEmail: &email}, {ID: "t1", Status: "active"},
	}}
	h := httptest.NewServer(list)
	t.Cleanup(h.Close)
	e := &receiveEnv{t: t, list: list, dir: t.TempDir(), s: &receiving{
		url: h.URL, started: make(chan struct{}, 1),
		info: &service.TransferInfoResult{
			Details: &api.TransferDetails{Status: "active", SessionPrivateKeyEnc: &sealed}, Message: "a\tb\r\n\u202ec\n",
			Files: []service.TransferFileInfo{
				{Name: "(encrypted)", Size: 5}, {Name: "placeholder", Size: 5, NameUnreadable: true},
			},
			MessageUnreadable: true,
		},
	}}
	e.Receiver = NewReceiver(ReceiverOptions{
		Session: func() Session { return e.s },
		Logf: func(format string, args ...any) {
			e.mu.Lock()
			defer e.mu.Unlock()
			fmt.Fprintf(&e.log, format+"\n", args...)
		},
		OnSuspect: func() {
			e.mu.Lock()
			defer e.mu.Unlock()
			e.suspects++
		},
		Unlock:        e.unlock,
		ProgressEvery: time.Nanosecond,
	})
	e.mark = func(path string) error {
		e.mu.Lock()
		defer e.mu.Unlock()
		e.marked = append(e.marked, filepath.Base(path))

		return e.markErr
	}
	e.Listen(func(ev Event) {
		e.mu.Lock()
		defer e.mu.Unlock()
		e.events = append(e.events, ev)
	})

	return e
}

func (e *receiveEnv) unlock(p []byte) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	switch {
	case e.pass == "":
		return nil
	case p == nil:
		return agent.ErrNeedPassphrase
	case e.unlockAs != nil:
		return e.unlockAs
	case string(p) != e.pass:
		return agent.ErrWrongPassphrase
	}
	e.asked++
	e.pass = ""

	return nil
}

func (e *receiveEnv) with(fn func()) {
	e.mu.Lock()
	defer e.mu.Unlock()
	fn()
}

func (e *receiveEnv) until(what string, ok func(ReceivedSnapshot) bool) ReceivedSnapshot {
	e.t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if s := e.Snapshot(); ok(s) {
			return s
		}
	}
	s := e.Snapshot()
	e.t.Fatalf("%s: never; %+v, %+v, %+v", what, s.List, s.Opened, s.Download)

	return ReceivedSnapshot{}
}

// opened opens the transfer t0 and waits for the end of its reading.
func (e *receiveEnv) opened() Opened {
	e.t.Helper()
	e.OpenList()
	e.until("list", func(s ReceivedSnapshot) bool { return s.Loaded && !s.Loading })
	e.Open("t0")

	return *e.until("opened", func(s ReceivedSnapshot) bool { return s.Opened != nil && !s.Opened.Loading }).Opened
}

// ended waits for the end of the download.
func (e *receiveEnv) ended() Download {
	e.t.Helper()
	d := *e.until("ended", func(s ReceivedSnapshot) bool { return s.Download != nil && !s.Downloading() }).Download
	e.until("event", func(ReceivedSnapshot) bool { return !e.running() })

	return d
}

func (e *receiveEnv) running() bool {
	e.Receiver.mu.Lock()
	defer e.Receiver.mu.Unlock()

	return e.run != nil
}

func (e *receiveEnv) saw(ev Event) bool {
	e.mu.Lock()
	defer e.mu.Unlock()

	return slices.Contains(e.events, ev)
}

func (e *receiveEnv) logIsClean() {
	e.t.Helper()
	e.mu.Lock()
	defer e.mu.Unlock()
	if log := e.log.String(); strings.Contains(log, "s3cret") || strings.Contains(log, e.dir) {
		e.t.Errorf("the log names a transfer: %s", log)
	}
}

func TestReceivedListAndOpen(t *testing.T) {
	e := newReceiveEnv(t)
	o := e.opened()
	if o.Sender != (Sender{Name: "Ali_ce", Email: "s3cret@x.test"}) || o.Title != "s3cret: title" {
		t.Errorf("listed = %+v", o.Listed)
	}
	if o.Message != "a    b\n_c" || !o.Loaded || o.NeedKey || o.Size() != 10 ||
		o.Files[0].Name != "(encrypted)" || o.Files[0].Unreadable || !o.MessageUnreadable ||
		!o.Files[1].Unreadable || o.Files[1].Name != "" {
		t.Errorf("opened = %+v", o)
	}
	if s := e.Snapshot(); s.Items[1].Sender != (Sender{}) {
		t.Errorf("sender unknown = %+v", s.Items[1])
	}
	e.Back()
	if s := e.Snapshot(); s.Opened != nil || len(s.Items) != 2 {
		t.Errorf("back = %+v", s)
	}
	e.logIsClean()
}

func TestReceivedPassphrase(t *testing.T) {
	e := newReceiveEnv(t)
	e.pass = "right"
	if o := e.opened(); !o.NeedKey || o.Loaded || o.Problem != "" {
		t.Fatalf("locked = %+v", o)
	}
	wrong := []byte("wrong")
	e.Unlock(wrong)
	if o := e.Snapshot().Opened; !o.NeedKey || o.KeyProblem != ProblemPassphrase || o.Unlocking {
		t.Fatalf("wrong passphrase = %+v", o)
	}
	if slices.ContainsFunc(wrong, func(b byte) bool { return b != 0 }) {
		t.Error("the passphrase was not wiped")
	}
	e.with(func() { e.unlockAs = agent.ErrOffline })
	e.Unlock([]byte("right"))
	if o := e.Snapshot().Opened; !o.NeedKey || o.KeyProblem != ProblemUnreachable {
		t.Fatalf("offline = %+v", o)
	}
	e.with(func() { e.unlockAs = nil })
	e.Unlock([]byte("right"))
	e.until("loaded", func(s ReceivedSnapshot) bool { return s.Opened.Loaded && !s.Opened.NeedKey })
	// Not asked again, neither by the download nor by the next transfer.
	e.StartDownload("t0", e.dir)
	if d := e.ended(); d.Phase != Downloaded {
		t.Fatalf("download = %+v", d)
	}
	if o := e.opened(); o.NeedKey || e.asked != 1 {
		t.Errorf("asked %d times, %+v", e.asked, o)
	}
}

func TestReceivedOpenProblems(t *testing.T) {
	refused := func(status int, code string) error {
		return fmt.Errorf("s3cret: %w", &api.HTTPError{Status: status, Code: code})
	}
	for _, tt := range []struct {
		err     error
		want    Problem
		suspect bool
	}{
		{refused(http.StatusNotFound, "SHARE_NOT_AVAILABLE"), ProblemNotActive, false},
		{refused(http.StatusForbidden, "SHARE_NOT_ACTIVE"), ProblemNotActive, false},
		{refused(http.StatusNotFound, "SHARE_NOT_FOUND"), ProblemGone, false},
		{refused(http.StatusForbidden, "NOT_A_RECIPIENT"), ProblemGone, false},
		{refused(http.StatusBadGateway, ""), ProblemUnreachable, false},
		{refused(http.StatusUnauthorized, ""), ProblemSession, true},
		{agent.ErrNoActiveKey, ProblemNoKey, true},
		{fmt.Errorf("s3cret: %w", service.ErrTransferKeyMismatch), ProblemKeyMismatch, false},
		{fmt.Errorf("s3cret: %w", service.ErrTransferPassphraseRequired), ProblemKeyMismatch, false},
		{errors.New("s3cret"), ProblemInternal, false},
	} {
		e := newReceiveEnv(t)
		e.s.openErr = tt.err
		if o := e.opened(); o.Problem != tt.want || o.Loaded {
			t.Errorf("%v: %+v", tt.err, o)
		}
		e.until("suspicion", func(ReceivedSnapshot) bool {
			e.mu.Lock()
			defer e.mu.Unlock()

			return (e.suspects > 0) == tt.suspect
		})
		e.logIsClean()
		e.s.mu.Lock()
		e.s.openErr = nil
		e.s.mu.Unlock()
		e.RetryOpen()
		e.until("retried", func(s ReceivedSnapshot) bool { return s.Opened.Loaded })
	}
}

// A transfer that only its passphrase opens comes without content.
func TestReceivedForAnotherKey(t *testing.T) {
	e := newReceiveEnv(t)
	e.s.info = &service.TransferInfoResult{Details: &api.TransferDetails{Status: "active"}}
	if o := e.opened(); o.Problem != ProblemKeyMismatch || o.Loaded {
		t.Errorf("opened = %+v", o)
	}
}

func TestDownload(t *testing.T) {
	e := newReceiveEnv(t)
	e.StartDownload("t0", e.dir) // nothing opened
	e.opened()
	e.StartDownload("t1", e.dir) // not the one on screen
	if e.Snapshot().Download != nil {
		t.Fatal("a download started")
	}
	for i, want := range []string{"s3cret_ title", "s3cret_ title (2)"} {
		e.StartDownload("t0", e.dir)
		e.StartDownload("t0", e.dir) // a double click
		d := e.ended()
		if d.Phase != Downloaded || d.Folder != filepath.Join(e.dir, want) || d.OnDisk != 2 || d.DoneBytes != 10 {
			t.Fatalf("download %d = %+v", i, d)
		}
	}
	b, err := os.ReadFile(filepath.Join(e.dir, "s3cret_ title", "sub", "s3cret.txt"))
	if err != nil || string(b) != "12345" {
		t.Errorf("file = %q, %v", b, err)
	}
	entries, _ := os.ReadDir(e.dir)
	if len(entries) != 2 || !e.saw(Progressed) || !e.saw(Succeeded) {
		t.Errorf("folders = %v, events %v", entries, e.events)
	}
	e.Dismiss()
	if e.Snapshot().Download != nil {
		t.Error("the outcome stays")
	}
	e.logIsClean()
}

func TestDownloadFailures(t *testing.T) {
	_, tooLong := os.Create(filepath.Join(t.TempDir(), strings.Repeat("s3cret", 50)))
	for _, tt := range []struct {
		err  error
		want Problem
	}{
		{tooLong, ProblemName},
		{fmt.Errorf("%w: s3cret", service.ErrFileExists), ProblemName},
		{&api.HTTPError{Status: http.StatusForbidden, Code: "SHARE_NOT_ACTIVE"}, ProblemNotActive},
		{&api.HTTPError{Status: http.StatusBadGateway}, ProblemUnreachable},
		{&fs.PathError{Op: "write", Path: "s3cret", Err: fs.ErrPermission}, ProblemWrite},
		{&os.LinkError{Op: "rename", Old: "s3cret", New: "s3cret", Err: fs.ErrPermission}, ProblemWrite},
		{errNoSpace, ProblemDiskFull},
		{errors.New("s3cret"), ProblemInternal},
	} {
		e := newReceiveEnv(t)
		e.opened()
		e.s.downErr = tt.err
		e.StartDownload("t0", e.dir)
		d := e.ended()
		if d.Phase != DownloadFailed || d.Problem != tt.want || d.OnDisk != 1 || d.Folder == "" {
			t.Errorf("%v: %+v", tt.err, d)
		}
		e.until("Failed", func(ReceivedSnapshot) bool { return e.saw(Failed) })
		// The complete file stays, the empty folder goes.
		entries, err := os.ReadDir(d.Folder)
		if err != nil || len(entries) != 1 || entries[0].Name() != "s3cret.txt" {
			t.Errorf("%v: on disk %v, %v", tt.err, entries, err)
		}
		e.logIsClean()
	}
}

func TestDownloadMarksTheFiles(t *testing.T) {
	e := newReceiveEnv(t)
	e.opened()
	e.s.hold = true
	e.StartDownload("t0", e.dir)
	<-e.s.started
	e.with(func() {
		if len(e.marked) != 1 {
			t.Errorf("marked while the next file comes: %v", e.marked)
		}
	})
	e.Cancel()
	if d := e.ended(); d.OnDisk != 1 || d.Unmarked != 0 || len(e.marked) != 1 {
		t.Errorf("ended = %+v, marked %v", d, e.marked)
	}
	// The disk refuses: tried again at the end, then told.
	e.s.hold = false
	e.with(func() { e.markErr, e.marked = fs.ErrInvalid, nil })
	e.StartDownload("t0", e.dir)
	e.until("second", func(s ReceivedSnapshot) bool { return s.Download.Phase == Downloaded })
	if d := e.ended(); d.OnDisk != 2 || d.Unmarked != 2 || len(e.marked) != 4 {
		t.Errorf("ended = %+v, marked %v", d, e.marked)
	}
	e.logIsClean()
}

func TestDownloadRemovesAPartLeft(t *testing.T) {
	e := newReceiveEnv(t)
	e.opened()
	e.s.left, e.s.downErr = ".retyc-abcdefghijkl.part", errors.New("s3cret")
	e.StartDownload("t0", e.dir)
	d := e.ended()
	entries, err := os.ReadDir(d.Folder)
	if d.OnDisk != 1 || err != nil || len(entries) != 1 || len(e.marked) != 1 {
		t.Errorf("ended = %+v, on disk %v, %v, marked %v", d, entries, err, e.marked)
	}
}

// Only the files of the folder are marked, whatever the names say.
func TestIntake(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "in")
	// A sender may name a file as the core names an incomplete one.
	const part = ".retyc-abcdefghijkl.part"
	for _, err := range []error{
		os.Mkdir(dir, 0o700), os.WriteFile(filepath.Join(parent, "out.txt"), nil, 0o600),
		os.WriteFile(filepath.Join(dir, part), nil, 0o600),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	links := os.Symlink(parent, filepath.Join(dir, "up")) == nil // Windows may refuse them
	if links {
		if err := os.Symlink(filepath.Join(parent, "out.txt"), filepath.Join(dir, "link.txt")); err != nil {
			t.Fatal(err)
		}
	}
	var marked []string
	in := newIntake(dir, func(path string) error {
		marked = append(marked, path)

		return nil
	})
	for _, name := range []string{
		"../out.txt", filepath.ToSlash(filepath.Join(parent, "out.txt")), "up/out.txt", "link.txt", "missing", ".", "", part,
	} {
		in.add(name)
	}
	files, unmarked := in.settle()
	if files != 1 || unmarked != 0 || !slices.Equal(marked, []string{filepath.Join(dir, part)}) {
		t.Errorf("%d files, %d not marked, marked %v", files, unmarked, marked)
	}
	if _, err := os.Stat(filepath.Join(parent, "out.txt")); err != nil {
		t.Error(err)
	}
}

func TestDownloadRefusedFolder(t *testing.T) {
	e := newReceiveEnv(t)
	e.opened()
	for _, parent := range []string{"", filepath.Join(e.dir, "missing")} {
		e.StartDownload("t0", parent)
		if d := e.ended(); d.Problem != ProblemWrite || d.Folder != "" || d.OnDisk != 0 {
			t.Errorf("%q: %+v", parent, d)
		}
	}
	e.logIsClean()
}

func TestDownloadCancel(t *testing.T) {
	e := newReceiveEnv(t)
	e.opened()
	e.s.hold = true
	e.StartDownload("t0", e.dir)
	<-e.s.started
	if s := e.Snapshot(); !s.Downloading() || s.Download.DoneBytes != 5 {
		t.Fatalf("running = %+v", s.Download)
	}
	e.Dismiss() // refused while it runs
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	e.Stop(ctx)
	if d := e.Snapshot().Download; d == nil || d.Phase != DownloadCancelled || d.OnDisk != 1 || e.saw(Failed) {
		t.Errorf("cancelled = %+v", d)
	}
	e.logIsClean()
}

func TestDownloadAfterAKeyChange(t *testing.T) {
	e := newReceiveEnv(t)
	e.opened()
	e.with(func() { e.pass = "new" })
	e.StartDownload("t0", e.dir)
	s := e.until("asked", func(s ReceivedSnapshot) bool { return s.Opened.NeedKey })
	if s.Download != nil || s.Opened.KeyProblem != ProblemKeyChanged || e.saw(Failed) {
		t.Errorf("%+v, %+v", s.Opened, s.Download)
	}
	if entries, _ := os.ReadDir(e.dir); len(entries) != 0 {
		t.Errorf("written: %v", entries)
	}
}

// The user left the transfer meanwhile: only a notification can tell.
func TestDownloadAfterAKeyChangeElsewhere(t *testing.T) {
	e := newReceiveEnv(t)
	e.opened()
	e.with(func() { e.pass = "new" })
	hold := make(chan struct{})
	e.receive.Unlock = func(p []byte) error {
		<-hold

		return e.unlock(p)
	}
	e.StartDownload("t0", e.dir)
	e.Back()
	close(hold)
	if d := e.ended(); d.Phase != DownloadFailed || d.Problem != ProblemKeyChanged {
		t.Errorf("ended = %+v", d)
	}
	e.until("Failed", func(ReceivedSnapshot) bool { return e.saw(Failed) })
}

// A logout stops the download first: the user knows.
func TestLogoutDuringADownload(t *testing.T) {
	e := newReceiveEnv(t)
	e.opened()
	e.s.hold = true
	e.StartDownload("t0", e.dir)
	<-e.s.started
	e.Cancel()
	e.Forget()
	e.until("end", func(ReceivedSnapshot) bool { return !e.running() })
	time.Sleep(50 * time.Millisecond)
	if e.saw(Interrupted) || e.saw(Failed) {
		t.Errorf("events = %v", e.events)
	}
}

// The download meets the end of the session before the agent does.
func TestDownloadRefusedLogin(t *testing.T) {
	e := newReceiveEnv(t)
	e.opened()
	e.s.downErr = &api.HTTPError{Status: http.StatusUnauthorized}
	e.StartDownload("t0", e.dir)
	if d := e.ended(); d.Problem != ProblemSession {
		t.Errorf("ended = %+v", d)
	}
	e.until("Interrupted", func(ReceivedSnapshot) bool { return e.saw(Interrupted) })
	if e.saw(Failed) {
		t.Error("told twice")
	}
}

func TestReceiverForgetsTheAccount(t *testing.T) {
	e := newReceiveEnv(t)
	e.opened()
	e.s.hold = true
	e.StartDownload("t0", e.dir)
	<-e.s.started
	hold := make(chan struct{})
	e.s.mu.Lock()
	e.s.openHold = hold
	e.s.mu.Unlock()
	e.Open("t0")
	e.Forget()
	close(hold)
	e.until("end", func(ReceivedSnapshot) bool { return !e.running() })
	e.until("Interrupted", func(ReceivedSnapshot) bool { return e.saw(Interrupted) })
	s := e.Snapshot()
	if s.Opened != nil || s.Download != nil || len(s.Items) != 0 || e.saw(Failed) || e.saw(Succeeded) {
		t.Errorf("after the session: %+v, %+v, %+v", s.List, s.Opened, s.Download)
	}
}

func TestFolderName(t *testing.T) {
	for title, want := range map[string]string{
		"":            defaultFolderName,
		" .. ":        defaultFolderName,
		"../../etc":   "_.._etc",
		`C:\Windows`:  "C__Windows",
		"Devis 2027.": "Devis 2027",
		"a\nb\u202e":  "a_b_",
		"nul.txt":     "_nul.txt",
		"COM1":        "_COM1",
		"Commande":    "Commande",
		"a   b":       "a b",
		"Devis.{21EC2020-3AEA-1069-A2DD-08002B30309D}":   "Devis_{21EC2020-3AEA-1069-A2DD-08002B30309D}",
		"Devis.{21EC2020-3AEA-1069-A2DD-08002B30309D}. ": "Devis_{21EC2020-3AEA-1069-A2DD-08002B30309D}",
		"Devis {2027}":           "Devis {2027}",
		strings.Repeat("é", 200): strings.Repeat("é", maxFolderName),
	} {
		if got := folderName(title); got != want {
			t.Errorf("folderName(%q) = %q, want %q", title, got, want)
		}
	}
}

// The folders of the download are marked with their first file, and only them.
func TestIntakeMarksTheFolders(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "in.app")
	macOS := filepath.Join(dir, "x.app", "Contents")
	other := filepath.Join(dir, "other")
	for _, d := range []string{macOS, other, filepath.Join(dir, "empty")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{filepath.Join(macOS, "a"), filepath.Join(macOS, "b"), filepath.Join(other, "c")} {
		if err := os.WriteFile(f, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var marked []string
	refuse := true
	in := newIntake(dir, func(string) error { return nil })
	in.markFolder = func(path string) error {
		if refuse {
			refuse = false

			return fs.ErrPermission
		}
		marked = append(marked, path)

		return nil
	}
	in.add("x.app/Contents/a") // its folder is refused, then tried again
	in.add("x.app/Contents/b")
	in.add("../in.app")
	want := []string{filepath.Dir(macOS), dir, macOS}
	if !slices.Equal(marked, want) {
		t.Errorf("marked with the files: %v, want %v", marked, want)
	}
	if files, unmarked := in.settle(); files != 3 || unmarked != 0 {
		t.Errorf("%d files, %d not marked", files, unmarked)
	}
	if want = append(want, other); !slices.Equal(marked, want) {
		t.Errorf("marked %v, want %v", marked, want)
	}
}
