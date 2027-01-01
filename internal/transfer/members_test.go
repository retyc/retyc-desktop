package transfer

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/retyc/retyc-cli/core/api"
)

// memberJSON is a member as the API tells it.
func memberJSON(email, name, status string, revoked ...bool) map[string]any {
	keys := []map[string]any{}
	for _, r := range revoked {
		keys = append(keys, map[string]any{"id": "k", "revoked": r})
	}

	return map[string]any{"email": email, "full_name": name, "status": status, "keys": keys}
}

// organization fakes GET /organization/members.
type organization struct {
	members []map[string]any
	// total is the one answered, when over the number of members.
	total int
	// status and code are the answer, when set.
	status int
	code   string
	// onRequest runs before the answer, mu released.
	onRequest func()
	requests  []url.Values
}

func (s *server) organization(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	o := s.org
	s.org.requests = append(s.org.requests, r.URL.Query())
	s.mu.Unlock()
	if o.onRequest != nil {
		o.onRequest()
	}
	if o.status != 0 {
		w.Header().Set(api.ErrorCodeHeader, o.code)
		w.WriteHeader(o.status)

		return
	}
	found := []map[string]any{}
	for _, m := range o.members {
		if strings.Contains(fmt.Sprint(m["email"], m["full_name"]), r.URL.Query().Get("search")) {
			found = append(found, m)
		}
	}
	total := len(found)
	if r.URL.Query().Get("search") == "" {
		total = max(total, o.total)
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"items": found, "total": total, "page": 1, "size": 100, "pages": 1})
}

// setOrg changes the organization of the server.
func (e *env) setOrg(change func(*organization)) {
	e.srv.mu.Lock()
	defer e.srv.mu.Unlock()
	change(&e.srv.org)
}

func (e *env) requests() []url.Values {
	e.srv.mu.Lock()
	defer e.srv.mu.Unlock()

	return slices.Clone(e.srv.org.requests)
}

// addresses are the ones of found, the members without a key marked.
func addresses(found Found) string {
	var out []string
	for _, m := range found.Members {
		mark := ""
		if m.NoKey {
			mark = "*"
		}
		out = append(out, m.Address+mark)
	}

	return strings.Join(out, " ")
}

func acme() []map[string]any {
	return []map[string]any{
		memberJSON("H.Arnaud@retyc.test", "Hélène Arnaud", "active", true, false),
		memberJSON("gone@retyc.test", "Hélène Gone", "inactive", false),
		memberJSON("m.caron@retyc.test", "Jean  Pierre \u202eCaron", "active"),
		memberJSON("old@retyc.test", "Paul Œuvré", "active", true),
		memberJSON(strings.ToUpper(ownEmail), "Me", "active", false),
		memberJSON("nobody@localhost", "No Domain", "active", false),
	}
}

func TestSearchMembers(t *testing.T) {
	for _, email := range []string{ownEmail, ""} { // the account may be unknown
		e := newEnv(t)
		e.session = account{e.srv.http.URL, email}
		e.setOrg(func(o *organization) { o.members = acme() })
		if e.Snapshot().Members {
			t.Error("members offered before they are known")
		}
		e.LoadMembers()
		e.until("members", func(s Snapshot) bool { return s.Members })
		for search, want := range map[string]string{
			"":         "h.arnaud@retyc.test m.caron@retyc.test* old@retyc.test*",
			" HELENE ": "h.arnaud@retyc.test", "arnaud hél": "h.arnaud@retyc.test", "hélène  arn": "h.arnaud@retyc.test",
			"He\u0301le\u0300ne": "h.arnaud@retyc.test", "oeuvre": "old@retyc.test*", "M.CAR": "m.caron@retyc.test*",
			"gone": "", "localhost": "", "own-": "", "%": "",
		} {
			found := e.SearchMembers(search)
			if got := addresses(found); got != want || !found.Whole || found.More || found.Problem != "" {
				t.Errorf("search %q: %q, %+v; want %q", search, got, found, want)
			}
		}
		name := e.SearchMembers("caron").Members[0].Name
		if strings.Contains(name, "\u202e") || !strings.Contains(name, "_") {
			t.Errorf("name = %q", name)
		}
		if !e.SearchMembers("h.arnaud@retyc.test").Address || e.SearchMembers("arnaud").Address {
			t.Error("an address is not told from a name")
		}
		requests := e.requests()
		if len(requests) != 1 || requests[0].Encode() !=
			"exclude_machine_accounts=true&exclude_service_accounts=true&size=100" {
			t.Errorf("requests = %v", requests)
		}
		e.logIsClean(t)
	}
}

func TestSearchMembersOfALargeOrganization(t *testing.T) {
	e := newEnv(t)
	e.setOrg(func(o *organization) { o.members, o.total = acme(), 250 })
	// Not loaded yet: the search does it.
	if found := e.SearchMembers(""); found.Whole || !found.More || len(found.Members) != 3 {
		t.Fatalf("first page: %+v", found)
	}
	e.setOrg(func(o *organization) {
		o.members = append(o.members, memberJSON("s3cret-z@retyc.test", "Zoé", "active", false))
	})
	if found := e.SearchMembers(" s3cret-z "); found.Whole || found.More || addresses(found) != "s3cret-z@retyc.test" {
		t.Fatalf("search: %+v", found)
	}
	if r := e.requests(); len(r) != 2 || r[1].Get("search") != "s3cret-z" || r[1].Get("size") != "100" {
		t.Fatalf("requests = %v", r)
	}
	e.setOrg(func(o *organization) { o.status = http.StatusBadGateway })
	if found := e.SearchMembers("s3cret-z"); found.Problem != ProblemUnreachable {
		t.Fatalf("failure: %+v", found)
	}
	if !e.Snapshot().Members {
		t.Error("a failed search hides the members")
	}
	e.logIsClean(t)
}

func TestNoMembers(t *testing.T) {
	for name, org := range map[string]organization{
		"no organization": {status: http.StatusBadRequest, code: codeNoOrganization},
		"alone":           {members: acme()[4:5]},
		"others inactive": {members: acme()[1:2]},
	} {
		e := newEnv(t)
		e.setOrg(func(o *organization) { *o = org })
		found := e.SearchMembers("")
		if s := e.Snapshot(); s.Members || found.Problem != "" || len(found.Members) != 0 || !found.Whole {
			t.Errorf("%s: offered %t, %+v", name, s.Members, found)
		}
	}
}

func TestMembersUnavailable(t *testing.T) {
	e := newEnv(t)
	e.setOrg(func(o *organization) { o.members, o.status = acme(), http.StatusBadGateway })
	if found := e.SearchMembers(""); found.Problem != ProblemUnreachable {
		t.Fatalf("failure: %+v", found)
	}
	if !e.Snapshot().Members {
		t.Error("no way to try again")
	}
	if r, _ := e.CheckRecipients("a@x.fr"); len(r) != 1 || !r[0].Valid {
		t.Errorf("an address typed: %+v", r)
	}
	e.setOrg(func(o *organization) { o.status = 0 })
	if found := e.SearchMembers(""); len(found.Members) != 3 {
		t.Fatalf("again: %+v", found)
	}
	// What is known outlives a failure.
	e.setOrg(func(o *organization) { o.status = http.StatusBadGateway })
	e.LoadMembers()
	const failed = "the members are unavailable: unreachable\n"
	e.until("second failure", func(Snapshot) bool { return strings.Count(e.logged(), failed) == 2 })
	if found := e.SearchMembers("arnaud"); len(found.Members) != 1 {
		t.Fatalf("after a failure: %+v", found)
	}
	e.logIsClean(t)

	if found := New(Options{Session: func() Session { return nil }}).SearchMembers(""); found.Problem == "" {
		t.Errorf("without a session: %+v", found)
	}
}

// TestMembersOfAFormerAccount: the answers that come once the session ended are
// neither shown nor kept.
func TestMembersOfAFormerAccount(t *testing.T) {
	e := newEnv(t)
	e.setOrg(func(o *organization) { o.members, o.onRequest = acme(), e.Forget })
	if found := e.SearchMembers(""); len(found.Members) != 0 || found.Problem != "" {
		t.Errorf("while loading: %+v", found)
	}
	if e.Snapshot().Members || e.directory != nil || e.directoryLoad != nil {
		t.Error("the members of a former account are kept")
	}
	e.setOrg(func(o *organization) { o.total, o.onRequest = 250, nil })
	e.SearchMembers("")
	e.setOrg(func(o *organization) { o.onRequest = e.Forget })
	if found := e.SearchMembers("arnaud"); len(found.Members) != 0 || found.Problem != "" {
		t.Errorf("while searching: %+v", found)
	}
	if e.Snapshot().Members {
		t.Error("the members outlive a logout")
	}
}

func TestCheckRecipients(t *testing.T) {
	e := newEnv(t)
	e.setOrg(func(o *organization) { o.members = acme() })
	e.SearchMembers("")
	got, ok := e.CheckRecipients("Boss <H.arnaud@retyc.test> bob old@retyc.test a@x.fr " + ownEmail)
	want := []Recipient{
		{Address: "h.arnaud@retyc.test", Valid: true, Member: true, Name: "Hélène Arnaud"},
		{Address: "bob"},
		{Address: "old@retyc.test", Valid: true, Member: true, Name: "Paul Œuvré", NoKey: true},
		{Address: "a@x.fr", Valid: true},
		{Address: strings.ToLower(ownEmail), Valid: true, Self: true},
	}
	if !slices.Equal(got, want) || !ok {
		t.Errorf("recipients = %+v, %t", got, ok)
	}
	if got, ok = e.CheckRecipients(strings.Repeat("a", maxRecipientsText+1)); ok || got != nil {
		t.Errorf("too long: %d, %t", len(got), ok)
	}
}

// TestOwnAddressIsKept: the session may not know the address of the account.
func TestOwnAddressIsKept(t *testing.T) {
	e := newEnv(t)
	e.session = account{e.srv.http.URL, ""}
	self := func() bool {
		found, _ := e.CheckRecipients(ownEmail)

		return found[0].Self
	}
	if self() {
		t.Error("known before it was asked for")
	}
	e.SearchMembers("")
	if !self() {
		t.Error("not kept from the members")
	}
	e.Forget()
	if self() {
		t.Error("kept after the end of the session")
	}
	e.add(e.file("a", 1))
	e.srv.keyless = true
	e.Send(Form{Recipients: "a@x.fr", Expiration: 3600})
	e.ended()
	if !self() {
		t.Error("not kept from a send")
	}
	// Asked for a session that ends meanwhile.
	e.Forget()
	_, number := e.Manager.session()
	e.Forget()
	own, err := e.ownAddress(t.Context(), e.session, e.session.TransferClient(), number)
	if own != ownEmail || err != nil {
		t.Errorf("own address = %q, %v", own, err)
	}
	if self() {
		t.Error("kept from a former account")
	}
}
