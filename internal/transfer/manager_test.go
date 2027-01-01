package transfer

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"filippo.io/age"
	"golang.org/x/oauth2"

	"github.com/retyc/retyc-cli/core/api"
)

const (
	ownEmail = "own-Address@retyc.test"
	link     = "https://retyc.test/share/s3cret-link"
)

// server fakes the routes of a send.
type server struct {
	t    *testing.T
	key  *age.HybridIdentity
	http *httptest.Server
	// hold, when set, blocks the uploads until it is closed.
	hold chan struct{}
	// uploading receives a value for each chunk.
	uploading chan struct{}

	mu      sync.Mutex
	limits  map[string]any
	keyless bool   // a recipient has no key
	refusal string // the code POST /share answers
	status  int    // its status
	noKey   bool
	noLink  int // answers of /details without the link
	onFile  func()
	// onDetails and onDelete run before the answer.
	onDetails, onDelete func()
	completeCode        string // the code PUT /complete answers
	creates             []map[string]any
	files               int
	complete            bool
	deleted             bool
	org                 organization
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/file/") {
		s.upload(w, r)

		return
	}
	if r.URL.Path == "/organization/members" {
		s.organization(w, r)

		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	answer := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	switch r.Method + " " + r.URL.Path {
	case "GET /user/capabilities/upload":
		answer(s.limits)
	case "GET /user/me":
		answer(map[string]any{"user": map[string]any{"email": ownEmail}})
	case "GET /user/me/key/active":
		if s.noKey {
			answer(nil)

			return
		}
		answer(api.UserKey{ID: "k1", PublicKey: s.key.Recipient().String()})
	case "POST /share":
		s.create(w, r)
	case "POST /share/sh1/file":
		s.files++
		if s.onFile != nil {
			s.onFile()
		}
		answer(api.FileModel{ID: "f1", ChunkCount: 1})
	case "PUT /share/sh1/complete":
		if s.completeCode != "" {
			w.Header().Set(api.ErrorCodeHeader, s.completeCode)
			w.WriteHeader(http.StatusBadRequest)

			return
		}
		s.complete = true
	case "GET /share/sh1/details":
		if s.onDetails != nil {
			s.onDetails()
		}
		if s.noLink > 0 {
			s.noLink--
			w.WriteHeader(http.StatusBadRequest)

			return
		}
		answer(map[string]any{"id": "sh1", "web_url": link})
	case "DELETE /share/sh1/force":
		if s.onDelete != nil {
			s.onDelete()
		}
		s.deleted = true
		w.WriteHeader(http.StatusNoContent)
	default:
		s.t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		http.NotFound(w, r)
	}
}

func (s *server) create(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		s.t.Error(err)
	}
	s.creates = append(s.creates, body)
	refuse := func(code string, status int) {
		w.Header().Set(api.ErrorCodeHeader, code)
		w.WriteHeader(status)
	}
	if s.status != 0 {
		refuse(s.refusal, s.status)

		return
	}
	if use, _ := body["use_passphrase"].(bool); !use && s.keyless {
		refuse(api.CodePassphraseRequired, http.StatusConflict)

		return
	}
	_ = json.NewEncoder(w).Encode(api.ShareCreateResponse{ID: "sh1", PublicKeys: []string{s.key.Recipient().String()}})
}

func (s *server) upload(w http.ResponseWriter, r *http.Request) {
	_, _ = io.Copy(io.Discard, r.Body)
	s.mu.Lock()
	hold := s.hold
	s.mu.Unlock()
	select {
	case s.uploading <- struct{}{}:
	default:
	}
	if hold != nil {
		select {
		case <-hold:
		case <-r.Context().Done():
		}
	}
	w.WriteHeader(http.StatusCreated)
}

// account is the Session of the tests.
type account struct {
	url   string
	email string
}

func (a account) Account() string { return a.email }

func (a account) TransferClient() *api.Client {
	src := oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "s3cret-token"})

	return api.New(a.url, "test", src, false, api.WithRetry(time.Millisecond, 1))
}

// env is a Manager over a fake server.
type env struct {
	*Manager

	t   *testing.T
	srv *server
	dir string

	mu       sync.Mutex
	session  Session
	log      strings.Builder
	events   []Event
	suspects int
}

func newEnv(t *testing.T) *env {
	t.Helper()
	key, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	s := &server{
		t: t, key: key, uploading: make(chan struct{}, 1),
		limits: map[string]any{
			"max_share_size": 1000, "max_share_expiration_time": 604800, "feature_create_share": true,
		},
	}
	s.http = httptest.NewServer(s)
	t.Cleanup(s.http.Close)
	e := &env{t: t, srv: s, dir: t.TempDir(), session: account{s.http.URL, strings.ToLower(ownEmail)}}
	e.Manager = New(Options{
		Session: func() Session {
			e.mu.Lock()
			defer e.mu.Unlock()

			return e.session
		},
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
		Gather: 20 * time.Millisecond, ProgressEvery: time.Nanosecond,
	})
	e.Listen(func(ev Event) {
		e.mu.Lock()
		defer e.mu.Unlock()
		e.events = append(e.events, ev)
	})

	return e
}

// patience bounds the waits of the tests, which end as soon as they can: only a
// failure lasts that long. A send with a passphrase runs scrypt, which takes more
// than 10 s on a busy CI runner, with the race detector.
const patience = time.Minute

// until waits for a state.
func (e *env) until(what string, ok func(Snapshot) bool) Snapshot {
	e.t.Helper()
	for deadline := time.Now().Add(patience); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if s := e.Snapshot(); ok(s) {
			return s
		}
	}
	e.t.Fatalf("%s: never; state %+v", what, e.Snapshot())

	return Snapshot{}
}

// file creates a file of size bytes.
func (e *env) file(name string, size int) string {
	e.t.Helper()

	return write(e.t, filepath.Join(e.dir, filepath.FromSlash(name)), size)
}

// add adds paths and waits until they are read.
func (e *env) add(paths ...string) Snapshot {
	e.t.Helper()
	e.Add(paths)

	return e.until("files read", func(s Snapshot) bool { return !s.Adding })
}

// ended waits for the end of the send.
func (e *env) ended() Snapshot {
	e.t.Helper()

	return e.until("end of the send", func(s Snapshot) bool { return s.Phase != Sending })
}

func (e *env) saw(ev Event) bool {
	e.mu.Lock()
	defer e.mu.Unlock()

	return slices.Contains(e.events, ev)
}

func (e *env) logged() string {
	e.mu.Lock()
	defer e.mu.Unlock()

	return e.log.String()
}

// logIsClean checks that the log names nothing of a transfer.
func (e *env) logIsClean(t *testing.T) {
	t.Helper()
	e.mu.Lock()
	defer e.mu.Unlock()
	log := strings.ToLower(e.log.String())
	for _, secret := range []string{"s3cret", "retyc.test", strings.ToLower(e.dir)} {
		if strings.Contains(log, secret) {
			t.Errorf("the log carries %q:\n%s", secret, log)
		}
	}
}

func TestSendFilesAndFolders(t *testing.T) {
	e := newEnv(t)
	a := e.file("s3cret-a.txt", 10)
	e.file("s3cret-D/b.txt", 20)
	e.file("s3cret-D/sub/c.txt", 0)
	other := e.file("other/s3cret-a.txt", 5)
	s := e.add(a, filepath.Join(e.dir, "s3cret-D"), other, a)
	if len(s.Items) != 3 || s.Size() != 35 || s.Items[1].Name != "s3cret-a (2).txt" {
		t.Fatalf("draft = %+v", s.Items)
	}
	var names []string
	for _, src := range e.draft.sources() {
		names = append(names, src.name)
	}
	if want := []string{
		"s3cret-a.txt", "s3cret-a (2).txt", "s3cret-D/b.txt", "s3cret-D/sub/c.txt",
	}; !slices.Equal(names, want) {
		t.Fatalf("names = %q", names)
	}

	e.Send(Form{
		Recipients: "s3cret-bob@retyc.test " + ownEmail, Title: "s3cret title", Message: "s3cret message", Expiration: 86400,
	})
	s = e.ended()
	if s.Phase != Sent || s.Result.Link != link || s.Result.Passphrase != "" || s.Result.Recipients != 1 {
		t.Fatalf("outcome = %+v, %+v", s.Failure, s.Result)
	}
	if e.srv.files != 4 || !e.srv.complete || e.srv.deleted || len(e.srv.creates) != 1 {
		t.Fatalf("server: %d files, complete %t, deleted %t", e.srv.files, e.srv.complete, e.srv.deleted)
	}
	if !e.saw(Progressed) || !e.saw(Succeeded) || e.saw(Failed) {
		t.Fatalf("events = %v", e.events)
	}
	e.logIsClean(t)
	e.Reset()
	if s := e.Snapshot(); s.Active() || s.Result != nil || s.Draft != 2 {
		t.Fatalf("after Reset: %+v", s)
	}
}

func TestSendPassphrase(t *testing.T) {
	for _, tt := range []struct {
		name       string
		recipients string
		keyless    bool
		unknown    bool // Account() does not know the address
		creates    int
		passphrase bool
	}{
		{name: "no recipient", creates: 1, passphrase: true},
		{name: "only oneself", recipients: ownEmail, creates: 1, passphrase: true},
		{name: "only oneself, address asked", recipients: ownEmail, unknown: true, creates: 1, passphrase: true},
		{name: "recipient with a key", recipients: "bob@retyc.test", creates: 1},
		{name: "recipient without a key", recipients: "bob@retyc.test", keyless: true, creates: 2, passphrase: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t)
			e.srv.keyless = tt.keyless
			if tt.unknown {
				e.session = account{url: e.srv.http.URL}
			}
			e.add(e.file("a", 1))
			e.Send(Form{Recipients: tt.recipients})
			// The transfer without expiration is refused under this plan.
			if s := e.ended(); s.Failure == nil || s.Failure.Problem != ProblemExpiration {
				t.Fatalf("without expiration: %+v", s.Failure)
			}
			e.Send(Form{Recipients: tt.recipients, Expiration: 3600})
			s := e.ended()
			if s.Phase != Sent {
				t.Fatalf("failure = %+v", s.Failure)
			}
			if (s.Result.Passphrase != "") != tt.passphrase || len(e.srv.creates) != tt.creates {
				t.Fatalf("passphrase %t, %d creations", s.Result.Passphrase != "", len(e.srv.creates))
			}
			if s.Result.Passphrase != "" && strings.Contains(e.log.String(), s.Result.Passphrase) {
				t.Fatal("the log carries the passphrase")
			}
			e.logIsClean(t)
		})
	}
}

func TestSendFailures(t *testing.T) {
	for _, tt := range []struct {
		name     string
		setup    func(*env)
		size     int
		want     Failure
		suspects int
	}{
		{name: "too large", size: 1001, want: Failure{Problem: ProblemTooLarge, Max: 1000}},
		{
			name: "not in the plan", setup: func(e *env) { e.srv.limits["feature_create_share"] = false },
			want: Failure{Problem: ProblemNotInPlan},
		},
		{
			name: "expiration", setup: func(e *env) { e.srv.limits["max_share_expiration_time"] = 1800 },
			want: Failure{Problem: ProblemExpiration},
		},
		{name: "no key", setup: func(e *env) { e.srv.noKey = true }, want: Failure{Problem: ProblemNoKey}, suspects: 1},
		{name: "quota", setup: refuse("SHARES_LIMIT", 400), want: Failure{Problem: ProblemQuota}},
		{name: "storage", setup: refuse("STORAGE_EXCEEDED", 403), want: Failure{Problem: ProblemStorage}},
		{
			name: "externals", setup: refuse("TOO_MANY_EXTERNAL_RECIPIENTS", 400),
			want: Failure{Problem: ProblemTooManyExternals},
		},
		{name: "too slow", setup: refuse("SHARE_NOT_PENDING", 400), want: Failure{Problem: ProblemTooSlow}},
		{name: "unknown refusal", setup: refuse("s3cret", 400), want: Failure{Problem: ProblemRefused}},
		{name: "logged out", setup: refuse("", 401), want: Failure{Problem: ProblemSession}, suspects: 1},
		{name: "old version", setup: refuse("", 426), want: Failure{Problem: ProblemUpgrade}},
		{name: "down", setup: refuse("", 500), want: Failure{Problem: ProblemUnreachable}},
		{name: "no network", setup: func(e *env) { e.srv.http.Close() }, want: Failure{Problem: ProblemUnreachable}},
		{
			name: "file gone", setup: func(e *env) { _ = os.Remove(filepath.Join(e.dir, "s3cret.txt")) },
			want: Failure{Problem: ProblemFile, Name: "s3cret.txt"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t)
			e.add(e.file("s3cret.txt", max(tt.size, 1)))
			if tt.setup != nil {
				tt.setup(e)
			}
			e.Send(Form{Expiration: 3600})
			s := e.ended()
			if s.Phase != Editing || s.Failure == nil || *s.Failure != tt.want {
				t.Fatalf("phase %v, failure %+v, want %+v", s.Phase, s.Failure, tt.want)
			}
			// The listener is told after the state changed.
			e.until("the failure told", func(Snapshot) bool { return e.saw(Failed) })
			if len(s.Items) != 1 || e.suspects != tt.suspects {
				t.Fatalf("items %d, events %v, suspects %d", len(s.Items), e.events, e.suspects)
			}
			e.logIsClean(t)
		})
	}
}

func refuse(code string, status int) func(*env) {
	return func(e *env) { e.srv.refusal, e.srv.status = code, status }
}

func TestSendRefusedAtOnce(t *testing.T) {
	e := newEnv(t)
	problem := func(f Form) Problem {
		e.Send(f)
		s := e.Snapshot()
		if s.Phase != Editing || s.Failure == nil {
			t.Fatalf("sent: %+v", s)
		}

		return s.Failure.Problem
	}
	if p := problem(Form{}); p != ProblemEmpty {
		t.Errorf("without files: %s", p)
	}
	e.Add([]string{e.file("a", 1)})
	if p := problem(Form{}); p != ProblemAdding {
		t.Errorf("while reading: %s", p)
	}
	e.until("files read", func(s Snapshot) bool { return !s.Adding })
	if p := problem(Form{Recipients: "bob"}); p != ProblemRecipient {
		t.Errorf("bad address: %s", p)
	}
	e.mu.Lock()
	e.session = nil
	e.mu.Unlock()
	if p := problem(Form{}); p != ProblemSession {
		t.Errorf("logged out: %s", p)
	}
	if len(e.srv.creates) != 0 {
		t.Error("a transfer was created")
	}
}

func TestFileChangedDuringTheSend(t *testing.T) {
	e := newEnv(t)
	file := e.file("s3cret-1", 10)
	e.add(file)
	// Its size was declared, its content is not read yet.
	e.srv.onFile = func() { _ = os.WriteFile(file, make([]byte, 4), 0o600) }
	e.Send(Form{Expiration: 3600})
	s := e.ended()
	if s.Failure == nil || s.Failure.Problem != ProblemFileChanged || s.Failure.Name != "s3cret-1" {
		t.Fatalf("failure = %+v", s.Failure)
	}
	if !e.srv.deleted {
		t.Error("the pending transfer is left on the server")
	}
	e.logIsClean(t)
}

func TestLinkAskedAgain(t *testing.T) {
	for noLink, want := range map[int]string{1: link, 5: ""} {
		e := newEnv(t)
		e.srv.noLink = noLink
		e.add(e.file("a", 1))
		e.Send(Form{Expiration: 3600})
		if s := e.ended(); s.Phase != Sent || s.Result.Link != want || s.Result.Passphrase == "" {
			t.Fatalf("noLink %d: %+v, %+v", noLink, s.Failure, s.Result)
		}
	}
}

// holdSend starts a send whose upload does not end.
func holdSend(t *testing.T) *env {
	t.Helper()
	e := newEnv(t)
	e.srv.hold = make(chan struct{})
	e.add(e.file("s3cret-a", 10))
	e.Send(Form{Expiration: 3600})
	select {
	case <-e.srv.uploading:
	case <-time.After(patience):
		t.Fatal("no upload")
	}

	return e
}

func TestCancel(t *testing.T) {
	e := holdSend(t)
	if s := e.Snapshot(); s.Phase != Sending || s.TotalBytes != 10 {
		t.Fatalf("sending: %+v", s)
	}
	e.Send(Form{Expiration: 3600}) // one send at a time
	e.Reset()                      // nothing is lost meanwhile
	e.Cancel()
	s := e.ended()
	if s.Phase != Editing || s.Failure != nil || len(s.Items) != 1 {
		t.Fatalf("after Cancel: %+v", s)
	}
	if !e.srv.deleted || e.srv.complete || len(e.srv.creates) != 1 {
		t.Fatalf("server: deleted %t, complete %t, creates %d", e.srv.deleted, e.srv.complete, len(e.srv.creates))
	}
	if e.saw(Failed) || e.saw(Succeeded) {
		t.Fatalf("events = %v", e.events)
	}
	e.logIsClean(t)
}

func TestStopWaitsForTheDeletion(t *testing.T) {
	e := holdSend(t)
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	defer cancel()
	if res := e.Stop(ctx); res != Stopped {
		t.Fatalf("Stop = %d", res)
	}
	if e.Snapshot().Phase != Editing || !e.srv.deleted {
		t.Fatal("Stop returned before the end of the send")
	}
	if res := e.Stop(ctx); res != Stopped {
		t.Fatalf("Stop with nothing to stop = %d", res)
	}
}

func TestStopTellsWhatItCouldNotStop(t *testing.T) {
	// The deletion takes longer than the caller waits.
	e := holdSend(t)
	release := make(chan struct{})
	e.srv.mu.Lock()
	e.srv.onDelete = func() { <-release }
	e.srv.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if res := e.Stop(ctx); res != StillStopping || e.Snapshot().Phase != Sending {
		t.Fatalf("Stop = %d", res)
	}
	close(release)
	e.ended()

	// The transfer completes as it is cancelled.
	e = newEnv(t)
	e.add(e.file("a", 1))
	e.srv.onDetails = e.Cancel
	e.Send(Form{Expiration: 3600})
	if s := e.ended(); s.Phase != Sent || s.Result.Passphrase == "" {
		t.Fatalf("a complete transfer lost its passphrase: %+v", s)
	}
}

func TestWaitingPathsJoinTheDraftAfterACancel(t *testing.T) {
	e := holdSend(t)
	e.Add([]string{e.file("next", 1)})
	e.Cancel()
	s := e.until("merged", func(s Snapshot) bool { return s.Phase == Editing && !s.Adding })
	if len(s.Items) != 2 || s.Waiting != 0 || s.Draft != 1 {
		t.Fatalf("after Cancel: %+v", s)
	}
}

func TestWaitingPathsJoinTheDraftAfterAFailure(t *testing.T) {
	e := holdSend(t)
	e.srv.mu.Lock()
	e.srv.completeCode = "SHARE_NOT_PENDING"
	e.srv.mu.Unlock()
	e.Add([]string{e.file("next", 1)})
	close(e.srv.hold)
	s := e.until("merged", func(s Snapshot) bool { return s.Phase == Editing && !s.Adding })
	if len(s.Items) != 2 || s.Waiting != 0 || s.Failure == nil || s.Failure.Problem != ProblemTooSlow {
		t.Fatalf("after the failure: %+v, %+v", s, s.Failure)
	}
}

func TestForgetDuringASend(t *testing.T) {
	// The session of the account ends: its send stops, the files stay.
	e := holdSend(t)
	e.Forget()
	if s := e.ended(); s.Phase != Editing || s.Result != nil || len(s.Items) != 1 || s.Draft != 2 {
		t.Fatalf("after Forget: %+v", s)
	}
	// Complete at that very moment: its passphrase is not for the next user.
	e = newEnv(t)
	e.add(e.file("a", 1))
	e.srv.onDetails = e.Forget
	e.Send(Form{Expiration: 3600})
	if s := e.ended(); s.Phase != Editing || s.Result != nil || len(s.Items) != 0 || e.saw(Succeeded) {
		t.Fatalf("the outcome outlives its session: %+v", s)
	}
}

func TestPathsWaitForTheNextDraft(t *testing.T) {
	e := holdSend(t)
	e.Add([]string{e.file("next-1", 1)})
	e.Add([]string{e.file("next-2", 1)})
	if s := e.Snapshot(); s.Waiting != 2 || len(s.Items) != 1 || s.Adding {
		t.Fatalf("while sending: %+v", s)
	}
	close(e.srv.hold)
	if s := e.ended(); s.Phase != Sent || s.Waiting != 2 {
		t.Fatalf("once sent: %+v", s)
	}
	e.Add([]string{e.file("next-3", 1)})
	e.Reset()
	s := e.until("next draft", func(s Snapshot) bool { return !s.Adding && len(s.Items) == 3 })
	if s.Phase != Editing || s.Waiting != 0 || s.Draft != 2 {
		t.Fatalf("next draft: %+v", s)
	}
}

func TestDraftMergesPaths(t *testing.T) {
	e := newEnv(t)
	a, b := e.file("a", 1), e.file("b", 2)
	// One process per item: they come one by one.
	for _, p := range []string{a, b, a} {
		e.Add([]string{p})
	}
	s := e.until("files read", func(s Snapshot) bool { return !s.Adding })
	if len(s.Items) != 2 {
		t.Fatalf("items = %+v", s.Items)
	}
	s = e.add(e.file("c", 4), b, filepath.Join(e.dir, "absent"), filepath.Join(e.dir, "absent"))
	if len(s.Items) != 3 || s.Size() != 7 || len(s.Skipped) != 1 {
		t.Fatalf("items = %+v, skipped %+v", s.Items, s.Skipped)
	}
	e.Remove(s.Items[0].ID)
	if s = e.Snapshot(); len(s.Items) != 2 || s.Items[0].Name != "b" {
		t.Fatalf("after Remove: %+v", s.Items)
	}
	// A draft given up while it reads takes nothing more.
	e.Add([]string{a})
	e.Reset()
	time.Sleep(60 * time.Millisecond)
	if s := e.Snapshot(); s.Active() {
		t.Fatalf("after Reset: %+v", s)
	}
}

func TestLimitsWhileEditing(t *testing.T) {
	e := newEnv(t)
	e.LoadLimits()
	e.until("limits", func(s Snapshot) bool { return s.Limits != nil })
	s := e.add(e.file("big", 1001))
	if s.Failure == nil || s.Failure.Problem != ProblemTooLarge || s.Failure.Max != 1000 {
		t.Fatalf("failure = %+v", s.Failure)
	}
	e.Remove(s.Items[0].ID)
	if s := e.Snapshot(); s.Failure != nil {
		t.Fatalf("after Remove: %+v", s.Failure)
	}
	e.add(e.file("a", 1))
	e.Forget()
	if s := e.Snapshot(); s.Limits != nil || len(s.Items) != 1 || s.Draft != 2 {
		t.Fatalf("after a logout: %+v", s)
	}
	e.Send(Form{Expiration: 3600})
	e.ended()
	e.Forget()
	if s := e.Snapshot(); s.Result != nil || s.Phase != Editing {
		t.Fatalf("the outcome survives a logout: %+v", s)
	}
}
