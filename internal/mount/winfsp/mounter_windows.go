//go:build windows

package winfsp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/winfsp/cgofuse/fuse"
	"golang.org/x/sys/windows"

	"github.com/retyc/retyc-cli/core/vfs"

	"github.com/retyc/retyc-desktop/internal/mount"
	"github.com/retyc/retyc-desktop/internal/mount/fusefs"
)

// ErrWinFspMissing is the error of a Mount on a machine where the WinFsp DLL
// cannot be loaded: WinFsp is not installed.
var ErrWinFspMissing = errors.New("WinFsp is not installed")

// ErrNoFreeDrive is the error of a Mount that chose no drive letter: every
// letter from D: to Z: is taken.
var ErrNoFreeDrive = errors.New("no free drive letter")

// errMountFailed is the error of a Mount that WinFsp refused (the letter was
// taken meanwhile, an option it does not know).
var errMountFailed = errors.New("WinFsp could not mount the volume")

// Options configures a Mounter.
type Options struct {
	// FS is passed to the filesystem, with WindowsNames set. ReadOnly also
	// marks the volume read only.
	FS fusefs.Options
	// VolumeLabel is the name Explorer shows for the drive; empty means
	// "Retyc".
	VolumeLabel string
	// FirstDrive is the letter the search for a free drive starts from when
	// Mount is given no point; zero means 'R' (spec § 8.4).
	FirstDrive byte
	// FileInfoTimeout is how long WinFsp keeps the attributes of a file
	// without asking again; zero means a second. It caches metadata only:
	// file data is never cached by WinFsp with a non-negative value (-1
	// would cache data, which the mount never does).
	FileInfoTimeout time.Duration
	// NetworkMode presents the volume as a network drive (a UNC prefix,
	// \retyc\<label>) instead of a local disk. A local disk is the default:
	// see mountOptions for the trade-off, to be settled by the test on
	// Windows.
	NetworkMode bool
	// ReadyTimeout bounds the wait for WinFsp to serve the volume and for
	// the drive to be reachable; zero means 30 seconds.
	ReadyTimeout time.Duration
	// ThreadCount is the number of WinFsp dispatcher threads; zero leaves
	// WinFsp's default.
	//
	// To measure on the Windows VM (lot 2): a release sends its file from Close, on a
	// dispatcher thread, for as long as the upload takes; several large
	// files closed at once can hold every thread and stall the drive.
	// Measure, then raise this or move the uploads off the dispatcher.
	ThreadCount int
}

// Mounter mounts the datarooms of a tree on a drive letter. It implements
// mount.Mounter.
type Mounter struct {
	tree *vfs.FS
	opts Options

	mu    sync.Mutex
	state mount.State
	err   error
	host  *fuse.FileSystemHost
	fs    *fusefs.FS
	point string
	// done is closed when the goroutine serving the mount has returned.
	done chan struct{}
}

var _ mount.Mounter = (*Mounter)(nil)

// New returns a Mounter for tree, which must have been built with
// fusefs.TreeOptions. The Mounter does not own tree: close it after Unmount.
func New(tree *vfs.FS, opts Options) *Mounter {
	if opts.VolumeLabel == "" {
		opts.VolumeLabel = "Retyc"
	}
	if opts.FirstDrive == 0 {
		opts.FirstDrive = 'R'
	}
	if opts.FileInfoTimeout == 0 {
		opts.FileInfoTimeout = time.Second
	}
	if opts.ReadyTimeout == 0 {
		opts.ReadyTimeout = 30 * time.Second
	}

	return &Mounter{tree: tree, opts: opts}
}

// State implements mount.Mounter.
func (m *Mounter) State() (mount.State, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	return m.state, m.err
}

// mountOptions returns the options given to the FUSE layer of WinFsp.
//
//   - uid=-1,gid=-1: every file belongs to the user who mounted, as rclone
//     mounts with cgofuse on Windows. The permission bits fusefs presents
//     (0700, files and folders) then give that user full access, and the others
//     none, through the security descriptor WinFsp derives from them.
//   - volname: the label Explorer shows. FileSystemName: WinFsp reports
//     "FUSE-Retyc" as the filesystem name (it prefixes "FUSE-").
//   - FileInfoTimeout: metadata cached by WinFsp for that long (the default
//     of WinFsp is one second too, set here to say so); DirInfoTimeout the
//     same for directory listings. Both are shorter than the TTL of the
//     tree, which is what keeps API requests down; a non-negative value
//     keeps WinFsp from caching file data (no data cache on the machine).
//   - No KeepFileCache: WinFsp's default flushes and purges the cache of a
//     file at cleanup, so the Close that carries our flush and release
//     (fuse_intf.c: Close calls flush then release) follows the program's
//     CloseHandle promptly.
//   - No FlushOnCleanup: with it the flush would run at cleanup, before the
//     unlink of a file deleted on close (a temporary file), and upload it for
//     nothing. Either way Windows reports no error of CloseHandle to the
//     program: a file whose upload fails is kept on this machine, and the user
//     told (fusefs.Options.Keep).
//   - Local disk by default; with NetworkMode a UNC prefix makes it a network
//     drive. A local disk gets a recycle bin, which Explorer tries to create
//     at the root of the drive ("$RECYCLE.BIN", refused: the root holds
//     datarooms only) before it offers to delete for good; a network drive
//     deletes for good at once, and is what users know of mapped shares. To
//     be settled on the Windows VM.
func (m *Mounter) mountOptions() []string {
	timeout := strconv.FormatInt(m.opts.FileInfoTimeout.Milliseconds(), 10)
	opts := []string{
		"-o", "uid=-1",
		"-o", "gid=-1",
		"-o", "FileInfoTimeout=" + timeout,
		"-o", "DirInfoTimeout=" + timeout,
		"--FileSystemName=Retyc",
	}
	if m.opts.FS.ReadOnly {
		// The volume itself is read only, as rclone mounts it: Explorer
		// then offers no change at all.
		opts = append(opts, "-o", "ro")
	}
	if m.opts.ThreadCount > 0 {
		opts = append(opts, "-o", "ThreadCount="+strconv.Itoa(m.opts.ThreadCount))
	}
	if m.opts.NetworkMode {
		return append(opts, "--VolumePrefix=\\retyc\\"+m.opts.VolumeLabel)
	}

	return append(opts, "-o", "volname="+m.opts.VolumeLabel)
}

// Mount implements mount.Mounter. point is a drive letter ("R:"); empty
// takes the first free letter from Options.FirstDrive. It returns once the
// drive is reachable. While the goroutine of a former mount still runs (a
// mount abandoned on a timeout, an unmount WinFsp did not complete), Mount
// is ErrAlreadyMounted.
func (m *Mounter) Mount(ctx context.Context, point string) (string, error) {
	m.mu.Lock()
	if m.state == mount.Mounting || m.state == mount.Mounted || m.state == mount.Unmounting || m.hostAliveLocked() {
		m.mu.Unlock()

		return "", mount.ErrAlreadyMounted
	}
	m.state, m.err = mount.Mounting, nil
	m.mu.Unlock()

	point, err := m.mount(ctx, point)
	m.mu.Lock()
	defer m.mu.Unlock()
	if err != nil {
		m.state, m.err = mount.Failed, err

		return "", err
	}
	m.state = mount.Mounted

	return point, nil
}

// hostAliveLocked reports whether the goroutine of a mount still runs.
func (m *Mounter) hostAliveLocked() bool {
	if m.done == nil {
		return false
	}
	select {
	case <-m.done:
		return false
	default:
		return true
	}
}

// stopGrace is what WinFsp has left to stop once the uploads that held it were
// given up.
const stopGrace = 10 * time.Second

// shutdownTimeout bounds the Shutdown of a filesystem whose mount failed or
// ended on its own.
const shutdownTimeout = 30 * time.Second

func (m *Mounter) mount(ctx context.Context, point string) (string, error) {
	if point == "" {
		var err error
		if point, err = freeDrive(m.opts.FirstDrive); err != nil {
			return "", err
		}
	}
	fsOpts := m.opts.FS
	fsOpts.WindowsNames = true
	fs := fusefs.New(m.tree, fsOpts)
	g := &glue{fs: fs, ready: make(chan struct{})}
	host := fuse.NewFileSystemHost(g)
	// Windows programs expect names without regard to case: fusefs matches
	// a name as given, then without regard to case, and reports the stored
	// case through Getpath.
	host.SetCapCaseInsensitive(true)
	// Readdir gives each entry its attributes: no Getattr per entry.
	host.SetCapReaddirPlus(true)

	done := make(chan struct{})
	result := make(chan error, 1)
	m.mu.Lock()
	m.done = done
	m.mu.Unlock()
	go func() {
		defer close(done)
		result <- m.serve(host, point)
	}()

	deadline, cancel := context.WithTimeout(ctx, m.opts.ReadyTimeout)
	defer cancel()
	select {
	case <-g.ready:
	case err := <-result:
		shutdown(fs)
		if err == nil {
			err = errMountFailed
		}

		return "", fmt.Errorf("mount %s: %w", point, err)
	case <-deadline.Done():
		// Unmount does nothing before Init: the mount is abandoned to a
		// goroutine that removes it if it ever comes up.
		go abandon(host, g.ready, done, fs)

		return "", fmt.Errorf("mount %s: WinFsp did not serve the volume: %w", point, deadline.Err())
	}
	if err := waitReachable(deadline, point); err != nil {
		host.Unmount()
		go func() { <-done; shutdown(fs) }()

		return "", fmt.Errorf("mount %s: %w", point, err)
	}

	m.mu.Lock()
	m.host, m.fs, m.point = host, fs, point
	m.mu.Unlock()
	// The mount outlives ctx, which bounds the mounting only.
	go m.watch(result, fs)

	return point, nil
}

// waitReachable waits for the root of the drive to answer: Init is called
// when WinFsp starts its dispatcher, which may be before the drive letter
// is visible to programs.
func waitReachable(ctx context.Context, point string) error {
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		if _, err := os.Stat(point + `\`); err == nil {
			return nil
		}
		select {
		case <-tick.C:
		case <-ctx.Done():
			return fmt.Errorf("the drive did not become reachable: %w", ctx.Err())
		}
	}
}

// abandon removes a mount whose Mount gave up before WinFsp served it, once
// it does, and ends its filesystem.
func abandon(host *fuse.FileSystemHost, ready <-chan struct{}, done <-chan struct{}, fs *fusefs.FS) {
	select {
	case <-ready:
		host.Unmount()
		<-done
	case <-done:
	}
	shutdown(fs)
}

// shutdown ends fs within shutdownTimeout.
func shutdown(fs *fusefs.FS) {
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	_ = fs.Shutdown(ctx)
}

// serve runs the mount until it is unmounted. cgofuse panics when it cannot
// load the WinFsp DLL ("cgofuse: cannot find winfsp"): that is
// ErrWinFspMissing; another panic is reported as it is.
func (m *Mounter) serve(host *fuse.FileSystemHost, point string) (err error) {
	defer func() {
		if r := recover(); r != nil {
			if s, ok := r.(string); ok && strings.Contains(s, "cannot find winfsp") {
				err = ErrWinFspMissing
			} else {
				err = fmt.Errorf("the WinFsp binding failed: %v", r)
			}
		}
	}()
	if !host.Mount(point, m.mountOptions()) {
		return errMountFailed
	}

	return nil
}

// watch waits for the end of a mount that was serving. An end Unmount did
// not ask for (the volume removed from outside) leaves the Mounter
// Unmounting while what the files still open hold is sent, then Failed: the
// tree must not be closed before. An end Unmount asked for is Unmount's to
// report.
func (m *Mounter) watch(result <-chan error, fs *fusefs.FS) {
	err := <-result
	m.mu.Lock()
	unexpected := m.state == mount.Mounted && m.fs == fs
	if unexpected {
		if err == nil {
			err = errors.New("the volume was unmounted from outside")
		}
		m.state, m.err = mount.Unmounting, err
	}
	m.mu.Unlock()
	if !unexpected {
		return
	}
	shutdown(fs)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fs == fs {
		m.state, m.host, m.fs = mount.Failed, nil, nil
	}
}

// LocalFiles returns the number of local files that hold something, which
// an unmount loses (fusefs.FS.LocalFiles); 0 when nothing is mounted.
func (m *Mounter) LocalFiles() int {
	m.mu.Lock()
	fs := m.fs
	m.mu.Unlock()
	if fs == nil {
		return 0
	}

	return fs.LocalFiles()
}

// Busy returns how many files are open for writing: they would refuse an
// Unmount without force.
func (m *Mounter) Busy() int {
	m.mu.Lock()
	fs := m.fs
	m.mu.Unlock()
	if fs == nil {
		return 0
	}

	return fs.Busy()
}

// Unmount implements mount.Mounter. Without force, files open for writing
// refuse it (mount.ErrBusy) and no new one can be opened once it goes on.
// The volume is removed (WinFsp closes the files still open, whose releases
// send them), then what is left is sent within ctx. The uploads that last past
// ctx are given up, their files kept on this machine. When WinFsp does not
// stop then either, the Mounter stays Unmounting, with the error, until WinFsp
// has stopped: the drive may still be there, and Mount refuses meanwhile.
func (m *Mounter) Unmount(ctx context.Context, force bool) error {
	m.mu.Lock()
	if m.state != mount.Mounted {
		m.mu.Unlock()

		return mount.ErrNotMounted
	}
	host, fs, done := m.host, m.fs, m.done
	if !force {
		if busy := fs.Seal(); busy > 0 {
			m.mu.Unlock()

			return fmt.Errorf("unmount: %w (%d)", mount.ErrBusy, busy)
		}
	}
	m.state = mount.Unmounting
	m.mu.Unlock()

	host.Unmount()
	var err error
	select {
	case <-done:
	case <-ctx.Done():
		// A release that sends its file holds WinFsp. Nothing would keep that
		// file if the agent ended now: Shutdown gives the uploads up.
		err = fs.Shutdown(ctx)
	}
	if !stopped(done) {
		err := fmt.Errorf("unmount: WinFsp did not stop: %w", context.DeadlineExceeded)
		m.mu.Lock()
		m.err = err
		m.mu.Unlock()
		go func() {
			<-done
			shutdown(fs)
			m.mu.Lock()
			defer m.mu.Unlock()
			if m.fs == fs {
				m.state, m.err, m.host, m.fs = mount.Unmounted, nil, nil, nil
			}
		}()

		return err
	}
	if serr := fs.Shutdown(ctx); err == nil {
		err = serr
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.state, m.err, m.host, m.fs = mount.Unmounted, nil, nil, nil
	if err != nil {
		return fmt.Errorf("unmount: %w", err)
	}

	return nil
}

// stopped waits stopGrace for done.
func stopped(done <-chan struct{}) bool {
	select {
	case <-done:
		return true
	case <-time.After(stopGrace):
		return false
	}
}

// freeDrive returns the first drive letter no volume uses, from first to Z:
// then from D: up to first. A: and B: (floppies) and C: are never taken.
func freeDrive(first byte) (string, error) {
	used, err := windows.GetLogicalDrives()
	if err != nil {
		return "", fmt.Errorf("listing the drives: %w", err)
	}
	if first < 'D' || first > 'Z' {
		first = 'R'
	}
	for i := range byte('Z' - 'D' + 1) {
		letter := 'D' + (first-'D'+i)%('Z'-'D'+1)
		if used&(1<<(letter-'A')) == 0 {
			return string(letter) + ":", nil
		}
	}

	return "", ErrNoFreeDrive
}
