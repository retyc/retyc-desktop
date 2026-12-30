package transfer

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/retyc/retyc-cli/core/api"
	"github.com/retyc/retyc-cli/core/service"
	coreui "github.com/retyc/retyc-cli/core/ui"
)

// received is the filter of the received transfers.
const received = "received"

// Listed is a transfer of a list. Its title and its sender are for the screen only.
type Listed struct {
	ID    string
	Title string
	// Sender is who sent it, in the list of the received ones.
	Sender  Sender
	Created time.Time
	// Expires is nil for no expiration.
	Expires *time.Time
	Status  Status
	// Busy: an action on it is running.
	Busy bool
}

// Expired reports whether the expiration of the transfer is over at now.
func (s Listed) Expired(now time.Time) bool { return s.Expires != nil && now.After(*s.Expires) }

// StatusAt returns the status at now: a transfer may expire while it is on
// screen.
func (s Listed) StatusAt(now time.Time) Status {
	if s.Status == StatusActive && s.Expired(now) {
		return StatusExpired
	}

	return s.Status
}

// CanEnable reports whether the transfer can be enabled again. The server
// would accept it past the expiration, for nothing: it stays expired.
func (s Listed) CanEnable(now time.Time) bool {
	return s.Status == StatusDisabled && !s.Expired(now)
}

// Sender is who sent a transfer, "" for what the API does not tell. The name is
// chosen by its owner: it is never shown without the address.
type Sender struct{ Name, Email string }

// senderOf reads the sender of a received transfer.
func senderOf(t api.Transfer) Sender {
	var s Sender
	if t.OwnerFullName != nil {
		s.Name = coreui.FileName(*t.OwnerFullName)
	}
	if t.OwnerEmail != nil {
		s.Email = coreui.FileName(*t.OwnerEmail)
	}

	return s
}

// List is the state of a list of transfers, for the screen only.
type List struct {
	Items []Listed
	// Loaded: the first page was read once. Items may be shown again while
	// Loading.
	Loaded, Loading bool
	// More: the server has other pages. LoadingMore: the next one is read.
	More, LoadingMore bool
	// Problem is why the last page could not be read, "" when it could.
	Problem Problem
}

// ListOptions configures a list; its fields are those of Options.
type ListOptions struct {
	Session   func() Session
	Logf      func(format string, args ...any)
	OnSuspect func()
}

// listTimeout bounds one request of a list.
const listTimeout = 30 * time.Second

// listing reads a list of the account page by page, the most recent first. It
// is what the lists of the sent and of the received transfers share.
type listing struct {
	opts ListOptions
	// filter is the list, as the API names it.
	filter string

	mu       sync.Mutex
	listener func()
	state    List
	// page is the last page read.
	page int
	// failedMore: the page that could not be read is not the first.
	failedMore bool
	// account numbers the logins and load the readings of the list: the answer
	// to a former one is dropped.
	account, load int
}

func newListing(opts ListOptions, filter string) listing {
	if opts.Logf == nil {
		opts.Logf = func(string, ...any) {}
	}
	if opts.OnSuspect == nil {
		opts.OnSuspect = func() {}
	}

	return listing{opts: opts, filter: filter}
}

// list returns a copy of the state. mu is held.
func (l *listing) list() List {
	s := l.state
	s.Items = slices.Clone(s.Items)

	return s
}

// forget empties the list. mu is held.
func (l *listing) forget() {
	l.state, l.page = List{}, 0
	l.account++
	l.load++
}

// Listen sets the function called after each change. It must return quickly.
func (l *listing) Listen(fn func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.listener = fn
}

func (l *listing) notify() {
	l.mu.Lock()
	fn := l.listener
	l.mu.Unlock()
	if fn != nil {
		fn()
	}
}

// session returns the session and the number of its login (Manager.session).
func (l *listing) session() (Session, int) {
	l.mu.Lock()
	account := l.account
	l.mu.Unlock()

	return l.opts.Session(), account
}

// Reload reads the pages on screen again. What they show stays there
// meanwhile.
func (l *listing) Reload() { l.read(true) }

// ReadMore reads the next page.
func (l *listing) ReadMore() { l.read(false) }

// Retry reads again what could not be read.
func (l *listing) Retry() {
	l.mu.Lock()
	first := !l.failedMore
	l.mu.Unlock()
	l.read(first)
}

func (l *listing) read(first bool) {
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
			l.opts.Logf("%s transfers: page %d: %s", l.filter, page, problem)
			l.suspect(problem)
		}
		l.notify()
	}()
}

// fetch reads the pages from first to last, or to the end of the list. It
// stops once the reading load is outdated.
func (l *listing) fetch(s Session, load, first, last int) ([]*service.ListTransfersResult, error) {
	var pages []*service.ListTransfersResult
	for page := first; page <= last; page++ {
		ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
		res, err := service.ListTransfers(ctx, s.TransferClient(), l.filter, page)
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
func (l *listing) take(res *service.ListTransfersResult, page int) {
	if page == 1 {
		l.state.Items = nil
	}
	known := map[string]bool{}
	for _, it := range l.state.Items {
		known[it.ID] = true
	}
	for _, t := range res.Items {
		// A transfer created since the last page moves the others down: the end
		// of that page comes again.
		if known[t.ID] {
			continue
		}
		it := Listed{ID: t.ID, Created: t.CreatedAt, Expires: t.ExpiresAt, Status: Status(t.Status)}
		if t.Title != nil {
			it.Title = coreui.FileName(*t.Title)
		}
		if l.filter == received {
			it.Sender = senderOf(t)
		}
		l.state.Items = append(l.state.Items, it)
	}
	l.page = page
	l.state.Loaded, l.state.More = true, page < res.Pages
}

func (l *listing) suspect(p Problem) {
	if p == ProblemSession || p == ProblemForbidden {
		l.opts.OnSuspect()
	}
}

// find returns the transfer id, nil when the list does not have it. mu is held.
func (l *listing) find(id string) *Listed {
	i := slices.IndexFunc(l.state.Items, func(s Listed) bool { return s.ID == id })
	if i < 0 {
		return nil
	}

	return &l.state.Items[i]
}
