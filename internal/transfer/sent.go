package transfer

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/retyc/retyc-cli/core/api"
	"github.com/retyc/retyc-cli/core/service"
)

// Status is where a sent transfer stands (goapi/internal/share/share.go).
type Status string

// The statuses of a sent transfer.
const (
	// StatusPending: its files are still being sent, or the send stopped
	// halfway; the server deletes it after 4 hours.
	StatusPending Status = "pending"
	// StatusActive: its recipients can open it.
	StatusActive Status = "active"
	// StatusDisabled: closed by its owner, who may enable it again.
	StatusDisabled Status = "disabled"
	// StatusExpired: its files are about to be deleted.
	StatusExpired Status = "expired"
	// StatusError: the server could not store it.
	StatusError Status = "error"
	// StatusDeleted: its files are gone, the server lists it for 30 days more.
	StatusDeleted Status = "deleted"
)

// SentTransfer is a transfer of the list. Its title is for the screen only.
type SentTransfer struct {
	ID      string
	Title   string
	Created time.Time
	// Expires is nil for no expiration.
	Expires *time.Time
	Status  Status
	// Busy: an action on it is running.
	Busy bool
}

// Expired reports whether the expiration of the transfer is over at now.
func (s SentTransfer) Expired(now time.Time) bool { return s.Expires != nil && now.After(*s.Expires) }

// StatusAt returns the status at now: a transfer may expire while it is on
// screen.
func (s SentTransfer) StatusAt(now time.Time) Status {
	if s.Status == StatusActive && s.Expired(now) {
		return StatusExpired
	}

	return s.Status
}

// CanEnable reports whether the transfer can be enabled again. The server
// would accept it past the expiration, for nothing: it stays expired.
func (s SentTransfer) CanEnable(now time.Time) bool {
	return s.Status == StatusDisabled && !s.Expired(now)
}

// Done is an action on a transfer that succeeded.
type Done int

// The actions of the list.
const (
	NothingDone Done = iota
	LinkGiven
	Disabled
	Enabled
)

// SentNotice is the outcome of the last action.
type SentNotice struct {
	// ID is the transfer.
	ID   string
	Done Done
	// Problem is why it failed, "" when it succeeded.
	Problem Problem
}

// SentSnapshot is the state of a SentList, for the screen only.
type SentSnapshot struct {
	Items []SentTransfer
	// Loaded: the first page was read once. Items may be shown again while
	// Loading.
	Loaded, Loading bool
	// More: the server has other pages. LoadingMore: the next one is read.
	More, LoadingMore bool
	// Problem is why the last page could not be read, "" when it could.
	Problem Problem
	// Asking is the transfer the user is asked to confirm the disabling of, ""
	// when none.
	Asking string
	Notice SentNotice
}

// SentOptions configures a SentList; its fields are those of Options.
type SentOptions struct {
	Session   func() Session
	Logf      func(format string, args ...any)
	OnSuspect func()
}

// sentTimeout bounds one request of the list.
const sentTimeout = 30 * time.Second

// SentList is the list of the transfers the user sent, the most recent first.
// Its methods are safe for concurrent use and do not block.
type SentList struct {
	opts SentOptions

	mu       sync.Mutex
	listener func()
	state    SentSnapshot
	// page is the last page read.
	page int
	// failedMore: the page that could not be read is not the first.
	failedMore bool
	busy       map[string]bool
	// account numbers the logins and load the readings of the list: the answer
	// to a former one is dropped.
	account, load int
}

// NewSentList returns an empty list, to be read with Reload.
func NewSentList(opts SentOptions) *SentList {
	if opts.Logf == nil {
		opts.Logf = func(string, ...any) {}
	}
	if opts.OnSuspect == nil {
		opts.OnSuspect = func() {}
	}

	return &SentList{opts: opts, busy: map[string]bool{}}
}

// Listen sets the function called after each change. It must return quickly.
func (l *SentList) Listen(fn func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.listener = fn
}

func (l *SentList) notify() {
	l.mu.Lock()
	fn := l.listener
	l.mu.Unlock()
	if fn != nil {
		fn()
	}
}

// Snapshot returns the state.
func (l *SentList) Snapshot() SentSnapshot {
	l.mu.Lock()
	defer l.mu.Unlock()
	s := l.state
	s.Items = slices.Clone(s.Items)
	for i := range s.Items {
		s.Items[i].Busy = l.busy[s.Items[i].ID]
	}

	return s
}

// Forget empties the list when the session of its account ends.
func (l *SentList) Forget() {
	l.mu.Lock()
	l.state, l.page, l.busy = SentSnapshot{}, 0, map[string]bool{}
	l.account++
	l.load++
	l.mu.Unlock()
	l.notify()
}

// session returns the session and the number of its login (Manager.session).
func (l *SentList) session() (Session, int) {
	l.mu.Lock()
	account := l.account
	l.mu.Unlock()

	return l.opts.Session(), account
}

// Open reads the list again from its start, for a screen that opens: what the
// last visit left (a question, an outcome) is gone.
func (l *SentList) Open() {
	l.mu.Lock()
	l.state.Asking, l.state.Notice = "", SentNotice{}
	l.page = 0
	l.mu.Unlock()
	l.Reload()
}

// Reload reads the pages on screen again. What they show stays there
// meanwhile.
func (l *SentList) Reload() { l.read(true) }

// ReadMore reads the next page.
func (l *SentList) ReadMore() { l.read(false) }

// Retry reads again what could not be read.
func (l *SentList) Retry() {
	l.mu.Lock()
	first := !l.failedMore
	l.mu.Unlock()
	l.read(first)
}

func (l *SentList) read(first bool) {
	s, account := l.session()
	l.mu.Lock()
	if l.account != account || !first && (l.state.Loading || l.state.LoadingMore || !l.state.More) {
		l.mu.Unlock()

		return
	}
	l.state.Problem = ""
	if s == nil {
		// Logged out, the window shows the login; otherwise the agent could
		// not reach the service yet.
		l.state.Problem, l.failedMore = ProblemUnreachable, !first
		l.mu.Unlock()
		l.notify()

		return
	}
	page, last := 1, max(1, l.page)
	if !first {
		page = l.page + 1
		last = page
	}
	l.load++
	load := l.load
	l.state.Loading, l.state.LoadingMore = first, !first
	l.mu.Unlock()
	l.notify()

	go func() {
		pages, err := l.fetch(s, load, page, last)
		l.mu.Lock()
		if l.load != load {
			l.mu.Unlock()

			return
		}
		l.state.Loading, l.state.LoadingMore = false, false
		if err != nil {
			l.state.Problem, l.failedMore = classify(err), !first
		} else {
			for i, res := range pages {
				l.take(res, page+i)
			}
		}
		problem := l.state.Problem
		l.mu.Unlock()
		if err != nil {
			l.opts.Logf("sent transfers: page %d: %s", page, problem)
			l.suspect(problem)
		}
		l.notify()
	}()
}

// fetch reads the pages from first to last, or to the end of the list. It
// stops once the reading load is outdated.
func (l *SentList) fetch(s Session, load, first, last int) ([]*service.ListTransfersResult, error) {
	var pages []*service.ListTransfersResult
	for page := first; page <= last; page++ {
		ctx, cancel := context.WithTimeout(context.Background(), sentTimeout)
		res, err := service.ListTransfers(ctx, s.TransferClient(), "sent", page)
		cancel()
		if err != nil {
			return nil, err
		}
		pages = append(pages, res)
		l.mu.Lock()
		current := l.load == load
		l.mu.Unlock()
		if !current || page >= res.Pages {
			break
		}
	}

	return pages, nil
}

// take adds a page to the list. mu is held.
func (l *SentList) take(res *service.ListTransfersResult, page int) {
	if page == 1 {
		l.state.Items = nil
	}
	known := map[string]bool{}
	for _, it := range l.state.Items {
		known[it.ID] = true
	}
	for _, t := range res.Items {
		// A transfer sent since the last page moves the others down: the end
		// of that page comes again.
		if known[t.ID] {
			continue
		}
		it := SentTransfer{ID: t.ID, Created: t.CreatedAt, Expires: t.ExpiresAt, Status: Status(t.Status)}
		if t.Title != nil {
			it.Title = *t.Title
		}
		l.state.Items = append(l.state.Items, it)
	}
	l.page = page
	l.state.Loaded, l.state.More = true, page < res.Pages
}

func (l *SentList) suspect(p Problem) {
	if p == ProblemSession || p == ProblemForbidden {
		l.opts.OnSuspect()
	}
}

// find returns the transfer id, nil when the list does not have it. mu is held.
func (l *SentList) find(id string) *SentTransfer {
	i := slices.IndexFunc(l.state.Items, func(s SentTransfer) bool { return s.ID == id })
	if i < 0 {
		return nil
	}

	return &l.state.Items[i]
}

// AskDisable asks the user to confirm the disabling of an active transfer.
func (l *SentList) AskDisable(id string) {
	l.mu.Lock()
	if it := l.find(id); it != nil && it.StatusAt(time.Now()) == StatusActive && !l.busy[id] {
		l.state.Asking, l.state.Notice = id, SentNotice{}
	}
	l.mu.Unlock()
	l.notify()
}

// CancelDisable gives up the question of AskDisable.
func (l *SentList) CancelDisable() {
	l.mu.Lock()
	l.state.Asking = ""
	l.mu.Unlock()
	l.notify()
}

// Disable disables the transfer id, once the user confirmed it: without the
// question on screen, a second click for instance, it does nothing.
func (l *SentList) Disable(id string) {
	l.mu.Lock()
	asked := l.state.Asking == id
	l.mu.Unlock()
	if !asked {
		l.notify() // the page gives the button back

		return
	}
	l.act(id, Disabled, func(ctx context.Context, c *api.Client, _ func() bool) (Status, Problem, error) {
		return StatusDisabled, "", service.DisableTransfer(ctx, c, id)
	})
}

// Enable enables a disabled transfer again.
func (l *SentList) Enable(id string) {
	l.act(id, Enabled, func(ctx context.Context, c *api.Client, _ func() bool) (Status, Problem, error) {
		return StatusActive, "", service.EnableTransfer(ctx, c, id)
	})
}

// GiveLink asks the server for the link of the transfer id and gives it to
// give, which reports whether it could use it. The link is not kept.
func (l *SentList) GiveLink(id string, give func(link string) bool) {
	l.act(id, LinkGiven, func(ctx context.Context, c *api.Client, current func() bool) (Status, Problem, error) {
		d, err := c.GetTransferDetails(ctx, id)
		switch {
		case err != nil:
			return "", "", err
		case Status(d.Status) != StatusActive:
			return Status(d.Status), ProblemNotActive, nil
		case !current():
			return "", "", nil // not for whoever logs in next
		case d.WebURL == "" || !give(d.WebURL):
			return StatusActive, ProblemInternal, nil
		}

		return StatusActive, "", nil
	})
}

// sentAction is a request on a transfer. It returns the status of the transfer
// after it, "" when unknown; current reports whether the session is still the
// one that asked for it.
type sentAction func(ctx context.Context, c *api.Client, current func() bool) (Status, Problem, error)

// act runs an action on the transfer id, one at a time for each.
func (l *SentList) act(id string, done Done, do sentAction) {
	s, account := l.session()
	l.mu.Lock()
	if s == nil || l.account != account || l.find(id) == nil || l.busy[id] {
		l.mu.Unlock()
		l.notify() // the page gives the button back

		return
	}
	l.busy[id] = true
	l.state.Asking, l.state.Notice = "", SentNotice{}
	l.mu.Unlock()
	l.notify()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), sentTimeout)
		defer cancel()
		status, problem, err := do(ctx, s.TransferClient(), func() bool {
			l.mu.Lock()
			defer l.mu.Unlock()

			return l.account == account
		})
		reload := false
		if err != nil {
			status, problem = actionProblem(err)
			// The list on screen was out of date, or the server may have done
			// what it did not confirm.
			reload = problem == ProblemNotActive || problem == ProblemUnreachable && done != LinkGiven
		}
		l.mu.Lock()
		if l.account != account {
			l.mu.Unlock()

			return
		}
		delete(l.busy, id)
		if it := l.find(id); it != nil && status != "" {
			it.Status = status
		}
		l.state.Notice = SentNotice{ID: id, Done: done, Problem: problem}
		// A reading under way may answer with the status before this action.
		reload = reload || l.state.Loading
		l.mu.Unlock()
		if problem != "" {
			l.opts.Logf("sent transfers: action %d: %s", done, problem)
			l.suspect(problem)
		}
		l.notify()
		if reload {
			l.Reload()
		}
	}()
}

// actionProblem reads the refusal of an action, and the status it tells, ""
// when it tells none.
func actionProblem(err error) (Status, Problem) {
	switch api.ErrorCode(err) {
	case "SHARE_NOT_FOUND", "SHARE_DELETED":
		return StatusDeleted, ProblemGone
	case "SHARE_NOT_COMPLETED", "SHARE_NOT_DISABLED":
		return "", ProblemNotActive
	}

	return "", classify(err)
}
