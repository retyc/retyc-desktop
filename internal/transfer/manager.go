// Package transfer sends Retyc transfers from the files of the user: the
// draft being prepared, the send with its progress, the outcome. It knows
// nothing of the interface nor of the platform.
//
// Names of files, titles, messages, addresses, links and passphrases never go
// to Options.Logf (spec § 8.3): only problems, counts and sizes do.
package transfer

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/retyc/retyc-cli/core/api"
)

// Session is the logged-in user a transfer is sent for.
type Session interface {
	// TransferClient returns a client of the API built from the settings in
	// force now.
	TransferClient() *api.Client
	// Account returns the e-mail of the account, "" when unknown.
	Account() string
}

// Phase is where the transfer on screen stands.
type Phase int

// The phases of a transfer.
const (
	// Editing: the draft is being prepared.
	Editing Phase = iota
	// Sending: the files are being sent.
	Sending
	// Sent: the outcome waits for the user to be done with it.
	Sent
)

// Event is a change of the Manager.
type Event int

// The events.
const (
	// Changed: anything but the progress of the send.
	Changed Event = iota
	// Progressed: more was sent.
	Progressed
	// Succeeded and Failed: the send ended. A cancelled send is Changed.
	Succeeded
	Failed
	// Interrupted: the session ended by itself during a download. Nothing of it
	// is left to show.
	Interrupted
)

// Options configures a Manager.
type Options struct {
	// Session returns the session, nil when logged out.
	Session func() Session
	// Logf receives the messages of the manager. nil discards them.
	Logf func(format string, args ...any)
	// OnSuspect is called when the API refuses the login or the account.
	OnSuspect func()
	// Gather is how long paths are waited for before they are read together:
	// Windows starts one process per item selected. 250 ms by default.
	Gather time.Duration
	// ProgressEvery is the least time between two Progressed events; 200 ms
	// by default.
	ProgressEvery time.Duration
}

// limitsTimeout bounds the request for the limits while editing.
const limitsTimeout = 30 * time.Second

// Item is a file or folder of the draft.
type Item struct {
	ID    int
	Name  string
	Dir   bool
	Files int
	Size  int64
}

// Snapshot is the state of a Manager. It holds names and secrets: for the
// screen only.
type Snapshot struct {
	Phase Phase
	// Draft numbers the drafts: the form is emptied when it changes.
	Draft uint64
	Items []Item
	// Adding: files are being read.
	Adding  bool
	Skipped []Skipped
	// Waiting is how many paths wait for the next draft.
	Waiting int
	// Limits is nil while unknown.
	Limits *Limits
	// Members: there are members of the organization to choose from, or they
	// could not be read. False while unknown.
	Members bool
	// Failure is what stopped the last attempt, or what in the limits refuses
	// the draft; nil when nothing does.
	Failure *Failure
	// SentBytes and TotalBytes are the progress of the send; TotalBytes is 0
	// until the files are checked.
	SentBytes, TotalBytes int64
	// Cancelling: the send is being cancelled.
	Cancelling bool
	// Result is set in the phase Sent.
	Result *Result
}

// Size returns the size of the items.
func (s Snapshot) Size() int64 {
	var n int64
	for _, it := range s.Items {
		n += it.Size
	}

	return n
}

// Active reports whether there is something to come back to: a draft with
// items, a send, an outcome.
func (s Snapshot) Active() bool {
	return s.Phase != Editing || s.Adding || len(s.Items) > 0 || len(s.Skipped) > 0
}

// draft is a transfer being prepared.
type draft struct {
	id      uint64
	items   []draftItem
	skipped []Skipped
	nextID  int
	// inbox are the paths gathered until timer fires.
	inbox []string
	timer *time.Timer
	// reading is how many batches are being read.
	reading int
	failure *Failure
	ctx     context.Context
	cancel  context.CancelFunc
}

type draftItem struct {
	found

	id int
}

// sending is the send in progress.
type sending struct {
	account     int
	cancel      context.CancelFunc
	cancelling  bool
	done        chan struct{}
	sent, total int64
	notified    time.Time
}

// Manager holds the transfer on screen and sends it, one at a time. Its
// methods are safe for concurrent use and do not block, but Stop and
// SearchMembers.
type Manager struct {
	opts Options

	mu       sync.Mutex
	listener func(Event)
	phase    Phase
	draft    *draft
	run      *sending
	result   *Result
	// waiting are the paths that came while the draft was not being edited,
	// for the next one.
	waiting     []string
	lastWaiting time.Time

	limits        *Limits
	limitsLoading bool
	// directory is nil while unknown; directoryLoad is the request running.
	directory       *directory
	directoryLoad   *directoryLoad
	directoryFailed bool
	// own is the address of the user, when it had to be asked for.
	own string
	// account numbers the logins: what was asked for a former one is dropped.
	account int
}

// New returns a Manager with an empty draft.
func New(opts Options) *Manager {
	if opts.Gather <= 0 {
		opts.Gather = 250 * time.Millisecond
	}
	if opts.ProgressEvery <= 0 {
		opts.ProgressEvery = 200 * time.Millisecond
	}
	if opts.Logf == nil {
		opts.Logf = func(string, ...any) {}
	}
	if opts.OnSuspect == nil {
		opts.OnSuspect = func() {}
	}
	m := &Manager{opts: opts}
	m.newDraft()

	return m
}

// Listen sets the function called after each change. It must return quickly;
// it may call Snapshot.
func (m *Manager) Listen(fn func(Event)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.listener = fn
}

// notify calls the listener. mu is not held.
func (m *Manager) notify(e Event) {
	m.mu.Lock()
	fn := m.listener
	m.mu.Unlock()
	if fn != nil {
		fn(e)
	}
}

// Snapshot returns the state.
func (m *Manager) Snapshot() Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.draft
	s := Snapshot{
		Phase: m.phase, Draft: d.id, Adding: d.adding(), Skipped: append([]Skipped(nil), d.skipped...),
		Waiting: len(m.waiting), Failure: d.failure, Limits: m.limits, Result: m.result,
		Members: m.offersMembers(),
		Items:   make([]Item, len(d.items)),
	}
	for i, it := range d.items {
		s.Items[i] = Item{ID: it.id, Name: it.name, Dir: it.dir, Files: len(it.files), Size: it.size()}
	}
	if m.phase == Editing && s.Failure == nil && s.Limits != nil {
		s.Failure = s.Limits.check(s.Size())
	}
	if m.run != nil {
		s.SentBytes, s.TotalBytes, s.Cancelling = min(m.run.sent, m.run.total), m.run.total, m.run.cancelling
	}

	return s
}

func (d *draft) adding() bool { return d.reading > 0 || len(d.inbox) > 0 }

// newDraft replaces the draft with an empty one, or with the paths that
// waited for it. mu is held (or m is not shared yet).
func (m *Manager) newDraft() {
	var id uint64 = 1
	if old := m.draft; old != nil {
		id = old.id + 1
		old.cancel()
		if old.timer != nil {
			old.timer.Stop()
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.draft = &draft{id: id, ctx: ctx, cancel: cancel}
	m.phase, m.result = Editing, nil
	if paths := m.waiting; len(paths) > 0 {
		m.waiting = nil
		m.gather(paths)
	}
}

// Add adds files and folders to the draft. While a transfer is being sent, or
// its outcome is on screen, they wait for the next draft; so do the ones that
// follow them closely, which come from the same selection.
func (m *Manager) Add(paths []string) {
	if len(paths) == 0 {
		return
	}
	m.mu.Lock()
	now := time.Now()
	if m.phase != Editing || len(m.waiting) > 0 && now.Sub(m.lastWaiting) < 4*m.opts.Gather {
		m.waiting = append(m.waiting, paths...)
		m.lastWaiting = now
	} else {
		m.gather(paths)
	}
	m.mu.Unlock()
	m.notify(Changed)
}

// gather queues paths for the draft. mu is held.
func (m *Manager) gather(paths []string) {
	d := m.draft
	d.inbox = append(d.inbox, paths...)
	if d.timer != nil {
		d.timer.Stop()
	}
	d.timer = time.AfterFunc(m.opts.Gather, func() { m.read(d) })
}

// read reads the paths gathered for d and adds them to it.
func (m *Manager) read(d *draft) {
	m.mu.Lock()
	paths := d.inbox
	d.inbox = nil
	if len(paths) == 0 || m.draft != d {
		m.mu.Unlock()

		return
	}
	d.reading++
	m.mu.Unlock()

	items, skipped := expand(d.ctx, paths)
	// Windows starts one process per item, which come in any order.
	slices.SortStableFunc(items, func(a, b found) int {
		return strings.Compare(strings.ToLower(a.name), strings.ToLower(b.name))
	})

	m.mu.Lock()
	d.reading--
	current := m.draft == d
	if current {
		if f := d.failure; f != nil && (f.Problem == ProblemEmpty || f.Problem == ProblemAdding) {
			d.failure = nil // the others are still to be read by the user
		}
		d.merge(items, skipped)
	}
	m.mu.Unlock()
	if current {
		m.opts.Logf("transfer: %d items added, %d left out", len(items), len(skipped))
		m.notify(Changed)
	}
}

// merge adds items, but the ones already there, under names of their own.
func (d *draft) merge(items []found, skipped []Skipped) {
	taken := map[string]bool{}
	paths := map[string]bool{}
	for _, it := range d.items {
		taken[strings.ToLower(it.name)] = true
		paths[pathKey(it.path)] = true
	}
	for _, it := range items {
		if paths[pathKey(it.path)] {
			continue
		}
		paths[pathKey(it.path)] = true
		it.name = uniqueName(taken, it.name, it.dir)
		d.nextID++
		d.items = append(d.items, draftItem{found: it, id: d.nextID})
	}
	known := map[Skipped]bool{}
	for _, s := range d.skipped {
		known[s] = true
	}
	for _, s := range skipped {
		if !known[s] {
			known[s] = true
			d.skipped = append(d.skipped, s)
		}
	}
}

// pathKey is path as compared with another one.
func pathKey(path string) string {
	path = filepath.Clean(path)
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}

	return path
}

// Remove takes an item out of the draft.
func (m *Manager) Remove(id int) {
	m.mu.Lock()
	if m.phase == Editing {
		items := m.draft.items[:0:0]
		for _, it := range m.draft.items {
			if it.id != id {
				items = append(items, it)
			}
		}
		m.draft.items, m.draft.failure = items, nil
	}
	m.mu.Unlock()
	m.notify(Changed)
}

// Reset ends the draft, or the outcome on screen, and starts the next one
// with what waited for it. It does nothing during a send.
func (m *Manager) Reset() {
	m.mu.Lock()
	if m.phase != Sending {
		m.newDraft()
	}
	m.mu.Unlock()
	m.notify(Changed)
}

// Forget drops what belongs to the account when its session ends: the limits,
// the members and the outcome of the last transfer; a send still running is cancelled. The
// files of the draft stay, for a user who only has to log in again, but it gets
// a new number: the page then empties the form, which names recipients.
func (m *Manager) Forget() {
	m.mu.Lock()
	m.limits, m.limitsLoading = nil, false
	m.directory, m.directoryLoad, m.directoryFailed, m.own = nil, nil, false, ""
	m.account++
	if m.phase == Sent {
		m.newDraft()
	} else {
		m.draft.id++
	}
	if m.run != nil {
		m.run.cancelling = true
		m.run.cancel()
	}
	m.mu.Unlock()
	m.notify(Changed)
}

// session returns the session and the number of its login, to be compared with
// m.account once mu is held: the session may end in between.
func (m *Manager) session() (Session, int) {
	m.mu.Lock()
	account := m.account
	m.mu.Unlock()

	return m.opts.Session(), account
}

// LoadLimits asks for the limits of the account, for the screen: they are read
// again before each send. A failure keeps the ones known.
func (m *Manager) LoadLimits() {
	s, account := m.session()
	m.mu.Lock()
	defer m.mu.Unlock()
	if s == nil || m.limitsLoading || m.account != account {
		return
	}
	m.limitsLoading = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), limitsTimeout)
		defer cancel()
		l, err := fetchLimits(ctx, s.TransferClient())
		m.mu.Lock()
		if m.account != account {
			m.mu.Unlock()

			return
		}
		m.limitsLoading = false
		if err == nil {
			m.limits = &l
		}
		m.mu.Unlock()
		if err != nil {
			m.opts.Logf("transfer: the limits are unavailable: %s", classify(err))
		}
		m.notify(Changed)
	}()
}

// Send checks the form and sends the draft. What is wrong is in
// Snapshot.Failure, and so is what makes the send fail later: the draft is
// then being edited again.
func (m *Manager) Send(f Form) {
	r, failure := f.check()
	s, account := m.session()
	m.mu.Lock()
	if m.phase != Editing {
		m.mu.Unlock()

		return
	}
	d := m.draft
	switch {
	case d.adding():
		failure = &Failure{Problem: ProblemAdding}
	case len(d.items) == 0:
		failure = &Failure{Problem: ProblemEmpty}
	case failure == nil && (s == nil || m.account != account):
		failure = &Failure{Problem: ProblemSession}
	}
	d.failure = failure
	if failure != nil {
		m.mu.Unlock()
		m.notify(Changed)

		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	run := &sending{account: account, cancel: cancel, done: make(chan struct{})}
	m.phase, m.run = Sending, run
	sources := d.sources()
	m.mu.Unlock()
	m.notify(Changed)
	go m.send(ctx, run, s, sources, r)
}

// sources returns the files of the draft under their names in the transfer.
func (d *draft) sources() []source {
	var out []source
	for _, it := range d.items {
		for _, f := range it.files {
			name := it.name
			if f.rel != "" {
				name += "/" + f.rel
			}
			out = append(out, source{file: f, name: name})
		}
	}

	return out
}

func (m *Manager) send(ctx context.Context, run *sending, s Session, sources []source, r request) {
	defer run.cancel()
	m.opts.Logf("transfer: sending %d files", len(sources))
	client := s.TransferClient()
	own := func() (string, error) { return m.ownAddress(ctx, s, client, run.account) }
	res, err := send(ctx, client, own, sources, r,
		func(total int64) {
			m.mu.Lock()
			run.total = total
			m.mu.Unlock()
			m.notify(Progressed)
		},
		func(n int) { m.progress(run, int64(n)) })

	event := Succeeded
	m.mu.Lock()
	m.run = nil
	f, isFailure := errors.AsType[*failed](err)
	switch {
	case err == nil && m.account != run.account:
		// Sent as the session ended: its link and passphrase are not for
		// whoever logs in next.
		event = Changed
		m.newDraft()
	case err == nil:
		m.phase, m.result = Sent, res
	case isFailure:
		event = Failed
		m.phase, m.draft.failure = Editing, &f.Failure
	default:
		event = Changed
		m.phase = Editing
	}
	if paths := m.waiting; m.phase == Editing && len(paths) > 0 {
		// The draft is edited again: they join it.
		m.waiting = nil
		m.gather(paths)
	}
	m.mu.Unlock()
	switch event {
	case Succeeded:
		m.opts.Logf("transfer: sent (passphrase: %t)", res.Passphrase != "")
	case Failed:
		m.opts.Logf("transfer: failed: %s", f.Problem)
		if f.Problem == ProblemSession || f.Problem == ProblemForbidden || f.Problem == ProblemNoKey {
			m.opts.OnSuspect()
		}
	default:
		m.opts.Logf("transfer: cancelled, or its session ended")
	}
	close(run.done)
	m.notify(event)
}

// progress counts n more bytes sent, and tells it at most every
// ProgressEvery, and at the end.
func (m *Manager) progress(run *sending, n int64) {
	m.mu.Lock()
	run.sent += n
	now := time.Now()
	tell := now.Sub(run.notified) >= m.opts.ProgressEvery || run.sent >= run.total
	if tell {
		run.notified = now
	}
	m.mu.Unlock()
	if tell {
		m.notify(Progressed)
	}
}

// Cancel cancels the send: what was sent is deleted on the server, and the
// draft is edited again. It does not wait for it.
func (m *Manager) Cancel() {
	m.mu.Lock()
	run := m.run
	if run != nil {
		run.cancelling = true
		run.cancel()
	}
	m.mu.Unlock()
	if run != nil {
		m.notify(Changed)
	}
}

// StopResult is what became of a send after Stop.
type StopResult int

// The results of Stop.
const (
	// Stopped: nothing is being sent any more, nor left on the server as far
	// as the core knows.
	Stopped StopResult = iota
	// AlreadySent: the transfer was complete before it could be cancelled.
	AlreadySent
	// StillStopping: what was sent is still being deleted.
	StillStopping
)

// Stop cancels the send and waits for its end, within ctx: the deletion of
// what was sent needs the login.
func (m *Manager) Stop(ctx context.Context) StopResult {
	m.mu.Lock()
	run := m.run
	m.mu.Unlock()
	if run == nil {
		return Stopped
	}
	m.Cancel()
	select {
	case <-run.done:
	case <-ctx.Done():
		m.opts.Logf("transfer: the cancelled send did not end in time")

		return StillStopping
	}
	if m.Snapshot().Phase == Sent {
		return AlreadySent
	}

	return Stopped
}
