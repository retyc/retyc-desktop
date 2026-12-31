package transfer

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/retyc/retyc-cli/core/api"
	"github.com/retyc/retyc-cli/core/service"
	coreui "github.com/retyc/retyc-cli/core/ui"

	"github.com/retyc/retyc-desktop/internal/agent"
)

// Receiving is a Session that opens the transfers received. Both methods need
// the key unlocked: agent.ErrNeedPassphrase otherwise.
type Receiving interface {
	Session

	// OpenTransfer reads the message and the files of a transfer.
	OpenTransfer(ctx context.Context, id string) (*service.TransferInfoResult, error)
	// DownloadTransfer writes the files of a transfer, with their folders, in
	// dir. onFile is given the name in dir, with "/" separators, of each file
	// once it is complete, before the next one starts. The files complete stay
	// there when it fails.
	DownloadTransfer(ctx context.Context, id, dir string, progress service.ProgressFn, onFile func(name string)) error
}

// ReceivedFile is a file of an opened transfer.
type ReceivedFile struct {
	// Name is its path in the transfer, with "/" separators. The sender chose
	// it: for the screen only.
	Name string
	Size int64
	// Unreadable: the name could not be decrypted, Name is "".
	Unreadable bool
}

// Opened is the received transfer on screen.
type Opened struct {
	Listed

	// Loading: its content is being read. Loaded: it was.
	Loading, Loaded bool
	// NeedKey: the key is locked, its passphrase is needed. Unlocking: it is
	// being checked. KeyProblem is why it is asked (ProblemKeyChanged) or asked
	// again.
	NeedKey, Unlocking bool
	KeyProblem         Problem
	// Problem is why the content could not be read.
	Problem Problem
	Message string
	// MessageUnreadable: there is a message, which could not be decrypted.
	MessageUnreadable bool
	Files             []ReceivedFile
}

// Size returns the size of the files.
func (o Opened) Size() int64 {
	var n int64
	for _, f := range o.Files {
		n += f.Size
	}

	return n
}

// DownloadPhase is where a download stands.
type DownloadPhase int

// The phases of a download.
const (
	Downloading DownloadPhase = iota
	Downloaded
	DownloadFailed
	DownloadCancelled
)

// Download is the last download, running or ended.
type Download struct {
	// ID and Title are its transfer.
	ID, Title  string
	Phase      DownloadPhase
	Cancelling bool
	// Files is how many files the transfer has.
	Files                 int
	DoneBytes, TotalBytes int64
	// Folder is the folder created for it, "" while there is none, and when it
	// ended without a file: nothing is left then. OnDisk is how many files it
	// holds once ended.
	Folder string
	OnDisk int
	// Unmarked is how many of them Windows does not know to come from someone
	// else: the disk cannot keep it.
	Unmarked int
	// Problem is why it failed.
	Problem Problem
}

// ReceivedSnapshot is the state of a Receiver, for the screen only.
type ReceivedSnapshot struct {
	List

	// Opened is nil when the list is on screen.
	Opened *Opened
	// Download is nil when there is none to tell about.
	Download *Download
}

// Downloading reports whether a download is running.
func (s ReceivedSnapshot) Downloading() bool {
	return s.Download != nil && s.Download.Phase == Downloading
}

// ReceiverOptions configures a Receiver.
type ReceiverOptions struct {
	ListOptions

	// Unlock unlocks the key of the user: agent.UnlockKey.
	Unlock func(passphrase []byte) error
	// ProgressEvery is the least time between two Progressed events; 200 ms
	// by default.
	ProgressEvery time.Duration
}

// errNoSpace: the files are larger than what the disk has left.
var errNoSpace = errors.New("not enough space")

// openTimeout bounds the reading of a transfer, whose files come by pages.
const openTimeout = 2 * time.Minute

// Receiver holds the list of the transfers received, the one that is opened
// and the download, one at a time. Its methods are safe for concurrent use and
// do not block, but Unlock and Stop.
type Receiver struct {
	listing

	receive  ReceiverOptions
	events   func(Event)
	opened   *Opened
	opening  int // numbers the readings of opened: a former one is dropped
	download *Download
	run      *downloading
	mark     func(path string) error
}

// downloading is the download in progress.
type downloading struct {
	account  int
	cancel   context.CancelFunc
	done     chan struct{}
	notified time.Time
	// interrupted: the session ended by itself meanwhile, the user did not
	// cancel.
	interrupted bool
}

// NewReceiver returns a Receiver with an empty list.
func NewReceiver(opts ReceiverOptions) *Receiver {
	if opts.ProgressEvery <= 0 {
		opts.ProgressEvery = 200 * time.Millisecond
	}

	return &Receiver{listing: newListing(opts.ListOptions, received), receive: opts, mark: markDownloaded}
}

// Listen sets the function called after each change: Changed, and Progressed,
// Succeeded, Failed and Interrupted for the download. It must return quickly.
func (r *Receiver) Listen(fn func(Event)) {
	r.listing.Listen(func() { fn(Changed) })
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = fn
}

func (r *Receiver) tell(e Event) {
	r.mu.Lock()
	fn := r.events
	r.mu.Unlock()
	if fn != nil {
		fn(e)
	}
}

// Snapshot returns the state.
func (r *Receiver) Snapshot() ReceivedSnapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := ReceivedSnapshot{List: r.list()}
	if r.opened != nil {
		o := *r.opened
		o.Files = slices.Clone(o.Files)
		s.Opened = &o
	}
	if r.download != nil {
		d := *r.download
		s.Download = &d
	}

	return s
}

// Forget drops what belongs to the account when its session ends. A download
// still running is cancelled; its files complete stay on the disk. It is
// Interrupted, unless the user cancelled it before (a logout stops it first).
func (r *Receiver) Forget() {
	r.mu.Lock()
	r.forget()
	r.close()
	if r.run != nil {
		r.run.interrupted = r.download != nil && !r.download.Cancelling
		r.run.cancel()
	}
	r.download = nil
	r.mu.Unlock()
	r.notify()
}

// close closes the opened transfer. mu is held.
func (r *Receiver) close() {
	r.opened = nil
	r.opening++
}

// OpenList shows the list, read again from its start.
func (r *Receiver) OpenList() {
	r.mu.Lock()
	r.close()
	r.page = 0
	r.mu.Unlock()
	r.Reload()
}

// Back closes the opened transfer: the list is on screen again.
func (r *Receiver) Back() {
	r.mu.Lock()
	r.close()
	r.mu.Unlock()
	r.notify()
}

// Open opens a transfer of the list. It asks for the passphrase of the key
// (Opened.NeedKey) only when the vault does not hold it.
func (r *Receiver) Open(id string) {
	r.mu.Lock()
	it := r.find(id)
	if it == nil {
		r.mu.Unlock()
		r.notify() // the page gives the button back

		return
	}
	r.close()
	r.opened = &Opened{Listed: *it}
	r.startReading()
	r.mu.Unlock()
	r.notify()
}

// RetryOpen reads again a transfer that could not be read.
func (r *Receiver) RetryOpen() {
	r.mu.Lock()
	if o := r.opened; o != nil && o.Problem != "" && !o.Loading {
		r.startReading()
	}
	r.mu.Unlock()
	r.notify()
}

// startReading reads the content of the opened transfer. mu is held.
func (r *Receiver) startReading() {
	r.opening++
	o := r.opened
	o.Loading, o.NeedKey, o.KeyProblem, o.Problem = true, false, "", ""
	go r.readOpened(r.opening, o.ID)
}

func (r *Receiver) receiving() Receiving {
	s, _ := r.opts.Session().(Receiving)

	return s
}

func (r *Receiver) readOpened(n int, id string) {
	var info *service.TransferInfoResult
	s := r.receiving()
	err := agent.ErrOffline
	if s != nil {
		err = r.receive.Unlock(nil)
	}
	if err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), openTimeout)
		info, err = s.OpenTransfer(ctx, id)
		cancel()
	}
	r.mu.Lock()
	if r.opening != n {
		r.mu.Unlock()

		return
	}
	o := r.opened
	o.Loading = false
	switch {
	case needsPassphrase(err):
		o.NeedKey = true
	case err != nil:
		o.Problem = receiveProblem(err)
	case info.Details == nil || Status(info.Details.Status) != StatusActive:
		o.Problem = ProblemNotActive
	case info.Details.SessionPrivateKeyEnc == nil:
		o.Problem = ProblemKeyMismatch // nothing in it is for the key of the user
	case !listable(receivedFiles(info.Files)):
		o.Problem = ProblemContent
	default:
		o.Loaded, o.Message, o.Files = true, cleanText(info.Message), receivedFiles(info.Files)
		o.MessageUnreadable = info.MessageUnreadable
	}
	problem := o.Problem
	r.mu.Unlock()
	if problem != "" {
		r.opts.Logf("received transfers: opening: %s", problem)
		r.suspect(problem)
	}
	r.notify()
}

// needsPassphrase reports whether err calls for the passphrase of the key. The
// key can still be unlocked when the vault cannot be read.
func needsPassphrase(err error) bool {
	return errors.Is(err, agent.ErrNeedPassphrase) || errors.Is(err, agent.ErrVault)
}

// Unlock unlocks the key for the opened transfer with passphrase, which it
// wipes, then reads the transfer. It blocks (a scrypt).
func (r *Receiver) Unlock(passphrase []byte) {
	defer clear(passphrase)
	r.mu.Lock()
	o := r.opened
	if o == nil || !o.NeedKey || o.Unlocking {
		r.mu.Unlock()

		return
	}
	o.Unlocking, o.KeyProblem = true, ""
	n := r.opening
	r.mu.Unlock()
	r.notify()

	err := r.receive.Unlock(passphrase)

	r.mu.Lock()
	if r.opening != n {
		r.mu.Unlock()

		return
	}
	o.Unlocking = false
	problem := Problem("")
	switch {
	case err == nil:
		r.startReading()
	case errors.Is(err, agent.ErrWrongPassphrase):
		o.KeyProblem = ProblemPassphrase
	default:
		problem = receiveProblem(err)
		if problem == ProblemUnreachable {
			o.KeyProblem = problem
		} else {
			o.NeedKey, o.Problem = false, problem
		}
	}
	r.mu.Unlock()
	if problem != "" {
		r.opts.Logf("received transfers: unlock: %s", problem)
		r.suspect(problem)
	}
	r.notify()
}

// suspect asks for a check of the login, and of the key when it is gone.
func (r *Receiver) suspect(p Problem) {
	if p == ProblemNoKey || p == ProblemKeyChanged {
		r.opts.OnSuspect()

		return
	}
	r.listing.suspect(p)
}

func receivedFiles(files []service.TransferFileInfo) []ReceivedFile {
	out := make([]ReceivedFile, len(files))
	for i, f := range files {
		out[i] = ReceivedFile{Size: f.Size, Unreadable: f.NameUnreadable}
		if !f.NameUnreadable {
			out[i].Name = coreui.FileName(f.Name)
		}
	}

	return out
}

// cleanText makes a text of the sender safe to show, its lines kept: no
// character that hides or reorders the others.
func cleanText(s string) string {
	s = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\t", "    ").Replace(s)
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = coreui.FileName(lines[i])
	}

	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// receiveProblem is classify for the reading of a transfer and its download,
// whose files are written, and for the errors of the agent.
func receiveProblem(err error) Problem {
	switch api.ErrorCode(err) {
	case "SHARE_NOT_AVAILABLE", "SHARE_NOT_ACTIVE":
		return ProblemNotActive
	case "SHARE_NOT_FOUND", "SHARE_DELETED", "FILE_NOT_FOUND", "NOT_A_RECIPIENT":
		return ProblemGone
	}
	for _, c := range []struct {
		err     error
		problem Problem
	}{
		{agent.ErrSessionEnded, ProblemSession},
		{agent.ErrNotLoggedIn, ProblemSession},
		{agent.ErrForbidden, ProblemForbidden},
		{agent.ErrUpgradeRequired, ProblemUpgrade},
		{agent.ErrNoActiveKey, ProblemNoKey},
		{agent.ErrKeyChanged, ProblemKeyChanged},
		{service.ErrTransferKeyMismatch, ProblemKeyMismatch},
		{service.ErrTransferPassphraseRequired, ProblemKeyMismatch},
		{agent.ErrOffline, ProblemUnreachable},
		{agent.ErrNotNow, ProblemUnreachable},
		{context.DeadlineExceeded, ProblemUnreachable},
	} {
		if errors.Is(err, c.err) {
			return c.problem
		}
	}
	if errors.Is(err, errContent) {
		return ProblemContent
	}
	if errors.Is(err, errFolder) {
		return ProblemWrite
	}
	if errors.Is(err, errNoSpace) || isDiskFull(err) {
		return ProblemDiskFull
	}
	if errors.Is(err, service.ErrFileExists) || isNameRefused(err) {
		return ProblemName
	}
	if _, ok := errors.AsType[*os.LinkError](err); ok {
		return ProblemWrite
	}
	p := classify(err)
	if _, ok := errors.AsType[*fs.PathError](err); ok && p == ProblemFile {
		return ProblemWrite
	}

	return p
}

// StartDownload downloads the opened transfer, if it is still id, in a new
// folder of parent. One download runs at a time.
func (r *Receiver) StartDownload(id, parent string) {
	s := r.receiving()
	r.mu.Lock()
	o := r.opened
	if o == nil || o.ID != id || !o.Loaded || len(o.Files) == 0 || r.run != nil {
		r.mu.Unlock()
		r.notify()

		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	run := &downloading{account: r.account, cancel: cancel, done: make(chan struct{})}
	d := &Download{ID: o.ID, Title: o.Title, Files: len(o.Files), TotalBytes: o.Size()}
	r.run, r.download = run, d
	files := slices.Clone(o.Files)
	r.mu.Unlock()
	r.notify()
	go r.runDownload(ctx, run, d, files, s, parent)
}

func (r *Receiver) runDownload(
	ctx context.Context, run *downloading, d *Download, files []ReceivedFile, s Receiving, parent string,
) {
	defer run.cancel()
	r.opts.Logf("received transfers: downloading %d files", d.Files)
	err := r.fetchFiles(ctx, run, d, files, s, parent)

	event := Changed
	r.mu.Lock()
	r.run = nil
	switch {
	case err == nil:
		d.Phase, event = Downloaded, Succeeded
	case ctx.Err() != nil:
		d.Phase = DownloadCancelled
	case needsPassphrase(err):
		d.Phase, d.Problem = DownloadFailed, ProblemKeyChanged
		if o := r.opened; o != nil && o.ID == d.ID {
			// Nothing was written: the passphrase is asked on the screen.
			r.download = nil
			o.Loaded, o.NeedKey, o.KeyProblem = false, true, ProblemKeyChanged
		} else {
			event = Failed
		}
	default:
		d.Phase, d.Problem, event = DownloadFailed, receiveProblem(err), Failed
		if d.Problem == ProblemSession {
			event = Interrupted // the agent is about to end the session
		}
	}
	switch {
	case r.account == run.account:
	case !run.interrupted:
		event = Changed // Forget dropped it
	case event != Succeeded:
		event = Interrupted
	}
	phase, problem, kept := d.Phase, d.Problem, d.OnDisk
	r.mu.Unlock()
	switch phase {
	case Downloaded:
		r.opts.Logf("received transfers: downloaded")
	case DownloadCancelled:
		r.opts.Logf("received transfers: download cancelled, %d files kept", kept)
	case DownloadFailed, Downloading:
		r.opts.Logf("received transfers: download failed: %s, %d files kept", problem, kept)
		r.suspect(problem)
	}
	close(run.done)
	r.tell(event)
}

// fetchFiles creates the folder of the download d and writes the files there.
func (r *Receiver) fetchFiles(
	ctx context.Context, run *downloading, d *Download, listed []ReceivedFile, s Receiving, parent string,
) error {
	if s == nil {
		return agent.ErrOffline
	}
	if err := r.receive.Unlock(nil); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if parent == "" {
		return &fs.PathError{Op: "mkdir", Err: fs.ErrNotExist}
	}
	if free, ok := freeSpace(parent); ok && free < uint64(max(d.TotalBytes, 0)) {
		return errNoSpace
	}
	dir, err := newFolder(parent, d.Title)
	if err != nil {
		return err
	}
	in := newIntake(dir, r.mark)
	err = r.write(ctx, run, d, listed, s, dir, in)
	files, unmarked := in.settle()
	if unmarked > 0 {
		r.opts.Logf("received transfers: %d files could not be marked as downloaded", unmarked)
	}
	r.mu.Lock()
	d.OnDisk, d.Unmarked = files, unmarked
	if files > 0 {
		d.Folder = dir
	}
	r.mu.Unlock()

	return err
}

// write downloads the files of d in dir, held to those listed.
func (r *Receiver) write(
	ctx context.Context, run *downloading, d *Download, listed []ReceivedFile, s Receiving, dir string, in *intake,
) error {
	// Kept open while the core writes: on Windows the folder can then not be
	// renamed nor replaced by a link.
	pin, err := os.Open(dir) //nolint:gosec // G304: the folder just created
	if err != nil {
		return err
	}
	defer pin.Close() //nolint:errcheck // only read
	folder, err := pin.Stat()
	if err != nil {
		return err
	}
	guarded, cancel := context.WithCancel(ctx)
	defer cancel()
	g := newGuard(dir, folder, listed, cancel)
	g.anyFolder = !stableIDs(pin)
	g.checkFolder()
	if g.err != nil {
		return g.err
	}
	err = s.DownloadTransfer(guarded, d.ID, dir,
		func(name string, n int, size int64) {
			g.progress(name, n, size)
			r.progress(run, d, int64(n))
		},
		func(name string) {
			g.complete(name)
			in.add(name)
		})
	switch {
	case g.err != nil:
		return g.err
	case err == nil && g.missing():
		return errContent
	}

	return err
}

// progress counts n more bytes written.
func (r *Receiver) progress(run *downloading, d *Download, n int64) {
	r.mu.Lock()
	d.DoneBytes = min(d.DoneBytes+n, d.TotalBytes)
	now := time.Now()
	tell := now.Sub(run.notified) >= r.receive.ProgressEvery || d.DoneBytes >= d.TotalBytes
	if tell {
		run.notified = now
	}
	r.mu.Unlock()
	if tell {
		r.tell(Progressed)
	}
}

// Cancel cancels the download. It does not wait for its end.
func (r *Receiver) Cancel() {
	r.mu.Lock()
	if r.run != nil {
		r.run.cancel()
		if r.download != nil {
			r.download.Cancelling = true
		}
	}
	r.mu.Unlock()
	r.notify()
}

// Dismiss drops the outcome of the last download.
func (r *Receiver) Dismiss() {
	r.mu.Lock()
	if r.run == nil {
		r.download = nil
	}
	r.mu.Unlock()
	r.notify()
}

// Stop cancels the download and waits for its end, within ctx: the file in
// progress is then removed.
func (r *Receiver) Stop(ctx context.Context) {
	r.mu.Lock()
	run := r.run
	r.mu.Unlock()
	if run == nil {
		return
	}
	r.Cancel()
	select {
	case <-run.done:
	case <-ctx.Done():
		r.opts.Logf("received transfers: the cancelled download did not end in time")
	}
}
