package transfer

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/retyc/retyc-cli/core/api"
)

// sentServer fakes the routes of the list, two transfers a page.
type sentServer struct {
	mu    sync.Mutex
	items []api.Transfer // the most recent first
	calls []string
	fail  int               // status of every answer, when not 0
	codes map[string]string // refusals by "METHOD path"
	hold  map[string]chan struct{}
	noURL bool
}

func (s *sentServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	call := r.Method + " " + r.URL.Path
	if r.URL.Path == "/share" {
		call += "?" + r.URL.Query().Get("page")
	}
	s.mu.Lock()
	s.calls = append(s.calls, call)
	// What the answer says is read before it is held back.
	body, status, code := s.answer(r)
	hold := s.hold[call]
	s.mu.Unlock()
	if hold != nil {
		<-hold
	}
	if code != "" {
		w.Header().Set(api.ErrorCodeHeader, code)
	}
	w.WriteHeader(status)
	if body != nil {
		_ = json.NewEncoder(w).Encode(body)
	}
}

func (s *sentServer) answer(r *http.Request) (body any, status int, code string) {
	if s.fail != 0 {
		return nil, s.fail, ""
	}
	if code := s.codes[r.Method+" "+r.URL.Path]; code != "" {
		return nil, http.StatusBadRequest, code
	}
	if r.URL.Path == "/share" {
		var page int
		_, _ = fmt.Sscan(r.URL.Query().Get("page"), &page)
		from, to := min((page-1)*2, len(s.items)), min(page*2, len(s.items))

		return api.TransferPage{
			Items: s.items[from:to], Total: len(s.items), Page: page, Size: 2, Pages: (len(s.items) + 1) / 2,
		}, http.StatusOK, ""
	}
	id := strings.Split(r.URL.Path, "/")[2]
	for i := range s.items {
		if s.items[i].ID != id {
			continue
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/details"):
			url := link
			if s.noURL {
				url = ""
			}

			return map[string]any{"id": id, "status": s.items[i].Status, "web_url": url}, http.StatusOK, ""
		case r.Method == http.MethodDelete:
			s.items[i].Status = "disabled"
		case strings.HasSuffix(r.URL.Path, "/re-enable"):
			s.items[i].Status = "active"
		}

		return nil, http.StatusNoContent, ""
	}

	return nil, http.StatusNotFound, "SHARE_NOT_FOUND"
}

func (s *sentServer) with(fn func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn()
}

func (s *sentServer) count(call string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, c := range s.calls {
		if c == call {
			n++
		}
	}

	return n
}

type sentEnv struct {
	*SentList

	t        *testing.T
	srv      *sentServer
	mu       sync.Mutex
	log      strings.Builder
	suspects int
}

func newSentEnv(t *testing.T, statuses ...string) *sentEnv {
	t.Helper()
	srv := &sentServer{codes: map[string]string{}, hold: map[string]chan struct{}{}}
	for i, st := range statuses {
		title := fmt.Sprintf("s3cret title %d", i)
		srv.items = append(srv.items, api.Transfer{ID: fmt.Sprintf("t%d", i), Title: &title, Status: api.TransferStatus(st)})
	}
	h := httptest.NewServer(srv)
	t.Cleanup(h.Close)
	e := &sentEnv{t: t, srv: srv}
	e.SentList = NewSentList(SentOptions{
		Session: func() Session { return account{url: h.URL} },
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
	})

	return e
}

func (e *sentEnv) until(what string, ok func(SentSnapshot) bool) SentSnapshot {
	e.t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if s := e.Snapshot(); ok(s) {
			return s
		}
	}
	e.t.Fatalf("%s: never; %+v", what, e.Snapshot())

	return SentSnapshot{}
}

// opened opens the list and waits for it.
func (e *sentEnv) opened() SentSnapshot {
	e.t.Helper()
	e.Open()

	return e.until("list", func(s SentSnapshot) bool { return !s.Loading })
}

// acted waits for the outcome of an action, and of the reading it starts.
func (e *sentEnv) acted() SentSnapshot {
	e.t.Helper()

	return e.until("outcome", func(s SentSnapshot) bool { return s.Notice.ID != "" && !s.Loading })
}

func (e *sentEnv) logIsClean() {
	e.t.Helper()
	e.mu.Lock()
	defer e.mu.Unlock()
	if log := e.log.String(); strings.Contains(log, "s3cret") || strings.Contains(log, "http") {
		e.t.Errorf("the log names a transfer: %s", log)
	}
}

func idsOf(s SentSnapshot) string {
	var ids []string
	for _, it := range s.Items {
		ids = append(ids, it.ID)
	}

	return strings.Join(ids, ",")
}

func TestSentPages(t *testing.T) {
	e := newSentEnv(t, "active", "expired", "disabled")
	s := e.opened()
	if idsOf(s) != "t0,t1" || !s.More || !s.Loaded || s.Items[0].Title != "s3cret title 0" {
		t.Fatalf("first page = %+v", s)
	}
	// One is sent meanwhile: the pages move by one.
	e.srv.with(func() { e.srv.items = append([]api.Transfer{{ID: "new", Status: "active"}}, e.srv.items...) })
	e.ReadMore()
	e.ReadMore() // a double click
	s = e.until("second page", func(s SentSnapshot) bool { return !s.LoadingMore })
	if idsOf(s) != "t0,t1,t2" || s.More || e.srv.count("GET /share?2") != 1 {
		t.Fatalf("second page = %+v", s)
	}
	if s = e.opened(); idsOf(s) != "new,t0" {
		t.Fatalf("a transfer just sent is not listed: %+v", s)
	}
}

// A refused action reads the list again: its row, on the second page, stays.
func TestSentReloadKeepsThePages(t *testing.T) {
	e := newSentEnv(t, "active", "active", "active", "disabled", "active")
	e.opened()
	e.ReadMore()
	e.until("second page", func(s SentSnapshot) bool { return len(s.Items) == 4 && !s.LoadingMore })
	e.srv.with(func() {
		e.srv.items[3].Status = "expired"
		e.srv.codes["PUT /share/t3/re-enable"] = "SHARE_NOT_DISABLED"
	})
	e.Enable("t3")
	s := e.until("read again", func(s SentSnapshot) bool {
		return s.Notice.ID == "t3" && !s.Loading && len(s.Items) == 4 && s.Items[3].Status == StatusExpired
	})
	if idsOf(s) != "t0,t1,t2,t3" || !s.More {
		t.Fatalf("after the refusal = %+v", s)
	}
	if s = e.opened(); idsOf(s) != "t0,t1" {
		t.Fatalf("the list does not open on its first page: %+v", s)
	}
}

func TestSentEmpty(t *testing.T) {
	if s := newSentEnv(t).opened(); !s.Loaded || s.More || len(s.Items) != 0 || s.Problem != "" {
		t.Fatalf("empty list = %+v", s)
	}
}

func TestSentFailuresAndRetry(t *testing.T) {
	e := newSentEnv(t, "active", "active", "active")
	e.srv.with(func() { e.srv.fail = http.StatusInternalServerError })
	if s := e.opened(); s.Problem != ProblemUnreachable || s.Loaded {
		t.Fatalf("unreachable = %+v", s)
	}
	e.srv.with(func() { e.srv.fail = 0 })
	e.Retry()
	e.until("retried", func(s SentSnapshot) bool { return s.Loaded && len(s.Items) == 2 })

	// The next page fails: the first one stays, and only that page is retried.
	e.srv.with(func() { e.srv.fail = http.StatusUnauthorized })
	e.ReadMore()
	s := e.until("failure", func(s SentSnapshot) bool { return s.Problem != "" })
	if s.Problem != ProblemSession || len(s.Items) != 2 {
		t.Fatalf("session ended = %+v", s)
	}
	e.until("suspicion", func(SentSnapshot) bool {
		e.mu.Lock()
		defer e.mu.Unlock()

		return e.suspects == 1
	})
	e.srv.with(func() { e.srv.fail = 0 })
	e.Retry()
	e.until("next page", func(s SentSnapshot) bool { return len(s.Items) == 3 && s.Problem == "" })
	e.logIsClean()
}

func TestSentDisableAndEnable(t *testing.T) {
	e := newSentEnv(t, "active", "pending")
	e.opened()
	e.Disable("t0") // not asked
	e.AskDisable("t1")
	if s := e.Snapshot(); s.Asking != "" || e.srv.count("DELETE /share/t0") != 0 {
		t.Fatalf("disabled without a question: %+v", s)
	}
	e.AskDisable("t0")
	e.CancelDisable()
	e.Disable("t0")
	e.AskDisable("t0")
	if s := e.Snapshot(); s.Asking != "t0" {
		t.Fatalf("no question: %+v", s)
	}
	e.Disable("t0")
	e.Disable("t0") // a double click
	s := e.acted()
	if s.Items[0].Status != StatusDisabled || s.Notice != (SentNotice{ID: "t0", Done: Disabled}) || s.Asking != "" ||
		e.srv.count("DELETE /share/t0") != 1 {
		t.Fatalf("disabled = %+v", s)
	}
	e.Enable("t0")
	s = e.until("enabled", func(s SentSnapshot) bool { return s.Notice.Done == Enabled })
	if s.Items[0].Status != StatusActive || s.Notice.Problem != "" {
		t.Fatalf("enabled = %+v", s)
	}
}

func TestSentActionFailures(t *testing.T) {
	for _, tt := range []struct {
		name   string
		setup  func(*sentServer)
		want   Problem
		status Status
	}{
		{"down", func(s *sentServer) { s.fail = http.StatusBadGateway }, ProblemUnreachable, StatusActive},
		{"purged", func(s *sentServer) { s.items = nil }, ProblemGone, StatusDeleted},
		{"deleted", func(s *sentServer) { s.codes["DELETE /share/t0"] = "SHARE_DELETED" }, ProblemGone, StatusDeleted},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := newSentEnv(t, "active")
			e.opened()
			e.srv.with(func() { tt.setup(e.srv) })
			e.AskDisable("t0")
			e.Disable("t0")
			s := e.acted()
			if s.Notice.Problem != tt.want || s.Items[0].Status != tt.status || s.Items[0].Busy {
				t.Fatalf("%+v", s)
			}
			e.logIsClean()
		})
	}
	// Changed elsewhere: the list is read again.
	e := newSentEnv(t, "disabled")
	e.opened()
	e.srv.with(func() {
		e.srv.items[0].Status = "expired"
		e.srv.codes["PUT /share/t0/re-enable"] = "SHARE_NOT_DISABLED"
	})
	e.Enable("t0")
	e.until("read again", func(s SentSnapshot) bool {
		return s.Notice.Problem == ProblemNotActive && s.Items[0].Status == StatusExpired
	})
}

func TestSentLink(t *testing.T) {
	e := newSentEnv(t, "active")
	e.opened()
	var got string
	give := func(l string) bool {
		got = l

		return true
	}
	e.GiveLink("t0", give)
	if s := e.acted(); s.Notice != (SentNotice{ID: "t0", Done: LinkGiven}) || got != link {
		t.Fatalf("link %q, %+v", got, s)
	}
	for name, tt := range map[string]struct {
		setup func()
		give  func(string) bool
		want  Problem
	}{
		"no link":      {func() { e.srv.noURL = true }, give, ProblemInternal},
		"no clipboard": {func() { e.srv.noURL = false }, func(string) bool { return false }, ProblemInternal},
	} {
		e.srv.with(tt.setup)
		e.opened()
		e.GiveLink("t0", tt.give)
		if s := e.acted(); s.Notice.Problem != tt.want {
			t.Errorf("%s: %+v", name, s.Notice)
		}
	}
	got = ""
	e.srv.with(func() { e.srv.noURL, e.srv.items[0].Status = false, "disabled" })
	// The list on screen still says active.
	e.GiveLink("t0", give)
	s := e.until("changed", func(s SentSnapshot) bool { return s.Notice.Problem == ProblemNotActive })
	if got != "" || s.Items[0].Status != StatusDisabled {
		t.Fatalf("link of a disabled transfer %q, %+v", got, s)
	}
	e.logIsClean()
}

func TestSentForgetsTheAccount(t *testing.T) {
	e := newSentEnv(t, "active")
	e.opened()
	list, details := make(chan struct{}), make(chan struct{})
	e.srv.with(func() {
		e.srv.hold["GET /share?1"], e.srv.hold["GET /share/t0/details"] = list, details
	})
	given := false
	e.GiveLink("t0", func(string) bool {
		given = true

		return true
	})
	e.Reload()
	e.until("requests", func(SentSnapshot) bool {
		return e.srv.count("GET /share?1") == 2 && e.srv.count("GET /share/t0/details") == 1
	})
	e.Forget()
	close(list)
	close(details)
	time.Sleep(50 * time.Millisecond)
	if s := e.Snapshot(); len(s.Items) != 0 || s.Loaded || s.Loading || s.Notice.ID != "" || given {
		t.Fatalf("after the session: %+v, link given %t", s, given)
	}
}

func TestSentReadingDoesNotUndoAnAction(t *testing.T) {
	e := newSentEnv(t, "active")
	e.opened()
	hold := make(chan struct{})
	e.srv.with(func() { e.srv.hold["GET /share?1"] = hold })
	e.Reload() // will answer "active"
	e.until("request", func(SentSnapshot) bool { return e.srv.count("GET /share?1") == 2 })
	e.srv.with(func() { delete(e.srv.hold, "GET /share?1") })
	e.AskDisable("t0")
	e.Disable("t0")
	e.until("disabled", func(s SentSnapshot) bool { return s.Notice.ID == "t0" && !s.Loading })
	close(hold)
	time.Sleep(50 * time.Millisecond)
	if s := e.Snapshot(); s.Items[0].Status != StatusDisabled {
		t.Fatalf("status = %s", s.Items[0].Status)
	}
}

func TestSentStatusFollowsTheClock(t *testing.T) {
	now := time.Now()
	past, next := now.Add(-time.Hour), now.Add(time.Hour)
	for _, tt := range []struct {
		status  Status
		expires *time.Time
		want    Status
		enable  bool
	}{
		{StatusActive, nil, StatusActive, false},
		{StatusActive, &next, StatusActive, false},
		{StatusActive, &past, StatusExpired, false},
		{StatusDisabled, nil, StatusDisabled, true},
		{StatusDisabled, &next, StatusDisabled, true},
		{StatusDisabled, &past, StatusDisabled, false},
		{StatusDeleted, &next, StatusDeleted, false},
	} {
		it := SentTransfer{Status: tt.status, Expires: tt.expires}
		if it.StatusAt(now) != tt.want || it.CanEnable(now) != tt.enable {
			t.Errorf("%+v: %s, can enable %t", tt, it.StatusAt(now), it.CanEnable(now))
		}
	}
}
