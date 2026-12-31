package transfer

import (
	"context"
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
	List

	// Asking is the transfer the user is asked to confirm the disabling of, ""
	// when none.
	Asking string
	Notice SentNotice
}

// SentList is the list of the transfers the user sent, the most recent first.
// Its methods are safe for concurrent use and do not block.
type SentList struct {
	listing

	asking string
	notice SentNotice
	busy   map[string]bool
}

// NewSentList returns an empty list, to be read with Reload.
func NewSentList(opts ListOptions) *SentList {
	return &SentList{listing: newListing(opts, "sent"), busy: map[string]bool{}}
}

// Snapshot returns the state.
func (l *SentList) Snapshot() SentSnapshot {
	l.mu.Lock()
	defer l.mu.Unlock()
	s := SentSnapshot{List: l.list(), Asking: l.asking, Notice: l.notice}
	for i := range s.Items {
		s.Items[i].Busy = l.busy[s.Items[i].ID]
	}

	return s
}

// Forget empties the list when the session of its account ends.
func (l *SentList) Forget() {
	l.mu.Lock()
	l.forget()
	l.asking, l.notice, l.busy = "", SentNotice{}, map[string]bool{}
	l.mu.Unlock()
	l.notify()
}

// Open reads the list again from its start, for a screen that opens: what the
// last visit left (a question, an outcome) is gone.
func (l *SentList) Open() {
	l.mu.Lock()
	l.asking, l.notice = "", SentNotice{}
	l.page = 0
	l.mu.Unlock()
	l.Reload()
}

// AskDisable asks the user to confirm the disabling of an active transfer.
func (l *SentList) AskDisable(id string) {
	l.mu.Lock()
	if it := l.find(id); it != nil && it.StatusAt(time.Now()) == StatusActive && !l.busy[id] {
		l.asking, l.notice = id, SentNotice{}
	}
	l.mu.Unlock()
	l.notify()
}

// CancelDisable gives up the question of AskDisable.
func (l *SentList) CancelDisable() {
	l.mu.Lock()
	l.asking = ""
	l.mu.Unlock()
	l.notify()
}

// Disable disables the transfer id, once the user confirmed it: without the
// question on screen, a second click for instance, it does nothing.
func (l *SentList) Disable(id string) {
	l.mu.Lock()
	asked := l.asking == id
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
	l.asking, l.notice = "", SentNotice{}
	l.mu.Unlock()
	l.notify()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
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
		l.notice = SentNotice{ID: id, Done: done, Problem: problem}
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
