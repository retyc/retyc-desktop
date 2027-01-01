package ui

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/retyc/retyc-desktop/internal/handover"
	"github.com/retyc/retyc-desktop/internal/transfer"
	"github.com/retyc/retyc-desktop/internal/xdg"
)

// platformState is what the desktop tells the agent.
type platformState struct {
	// tray is whether the desktop shows the icon.
	tray atomic.Bool

	mu sync.Mutex
	// token is what the launcher gave the last launch, for the window to come
	// to the front: it serves once.
	token string

	// menuSeen is set once the file manager shows the entry of the packages, for
	// good; until then, stale is the one to start again, as of staleAt.
	menuSeen bool
	stale    string
	staleAt  time.Time
}

// staleFor is how long staleFileManager keeps what it found: the window is drawn
// at each step of a transfer, and this reads /proc.
const staleFor = 2 * time.Second

// staleFileManager returns the command of the file manager that must start again
// to show "Send with Retyc", or "".
func (a *App) staleFileManager() string {
	p := &a.platform
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.menuSeen || time.Since(p.staleAt) < staleFor {
		return p.stale
	}
	m, stale := xdg.StaleFileManager()
	p.menuSeen, p.stale, p.staleAt = !stale, m.Name, time.Now()

	return p.stale
}

// What restartFileManager waits for at most: the command, then the process.
const (
	fileManagerQuit = 10 * time.Second
	fileManagerEnd  = 10 * time.Second
)

// restartFileManager ends the file manager that does not show "Send with Retyc",
// if there is still one: the next one reads the extension.
func (a *App) restartFileManager() {
	m, stale := xdg.StaleFileManager()
	if stale {
		ctx, cancel := context.WithTimeout(context.Background(), fileManagerQuit)
		defer cancel()
		if err := m.Quit(ctx); err != nil {
			a.cfg.Logf("ui: %s -q: %v", m.Name, err)
		}
		for end := time.Now().Add(fileManagerEnd); stale && time.Now().Before(end); {
			time.Sleep(200 * time.Millisecond)
			_, stale = xdg.StaleFileManager()
		}
		a.cfg.Logf("ui: %s restarted: %t", m.Name, !stale)
	}
	a.platform.mu.Lock()
	a.platform.staleAt = time.Time{}
	a.platform.mu.Unlock()
	application.InvokeAsync(a.refresh)
}

// platformOptions sets the options of Wails that are for Linux: windows that
// the desktop recognizes, and an agent that outlives them.
func (a *App) platformOptions(o *application.Options) {
	o.Linux = application.LinuxOptions{ApplicationID: UniqueID, DisableQuitOnLastWindowClosed: true}
}

// AllowForeground has nothing to allow: the launch gives its token instead.
func AllowForeground() {}

// aroundWindow is the height that a window may not take: its title bar and the
// panels of the desktop, of which GTK 4 tells nothing.
const aroundWindow = 96

// bounded returns size within the screen: the page scrolls, and its buttons
// stay visible.
func (a *App) bounded(size windowSize) windowSize {
	if s := a.app.Screen.GetPrimary(); s != nil && s.WorkArea.Height > aroundWindow {
		size.height = min(size.height, s.WorkArea.Height-aroundWindow)
	}

	return size
}

// listenPlatform takes what the other launches give, and follows the desktop.
func (a *App) listenPlatform() {
	err := handover.Serve(UniqueID, handover.Receiver{
		Show: func(token string) {
			a.keepToken(token)
			a.onTrayClick()
		},
		Send: func(paths []string, token string) {
			a.keepToken(token)
			go a.send(paths)
		},
		Refused: func() { a.cfg.Logf("ui: a message of another launch is refused") },
	})
	if err != nil {
		a.cfg.Logf("ui: the other launches cannot be heard: %v", err)
	}
	err = xdg.WatchTray(func(shown bool) {
		a.cfg.Logf("ui: the desktop shows the icon: %t", shown)
		a.platform.tray.Store(shown)
		a.mu.Lock()
		started := a.started
		a.mu.Unlock()
		if started && !a.quitting.Load() {
			application.InvokeAsync(a.refresh)
		}
	})
	if err != nil {
		a.cfg.Logf("ui: the notification area is unknown: %v", err)
	}
}

// platformStarted runs once Wails has started. It does not block.
func (a *App) platformStarted() {
	go func() {
		if err := xdg.WatchSession(a.app.Quit); err != nil {
			a.cfg.Logf("ui: no session manager to follow")
		}
	}()
	go a.nameFirstTrayIcon()
	go a.watchProgram()
}

// setupTray opens the window with a click of the icon; the other button opens
// the menu. The label names the icon for the desktop, which does not show it.
func (a *App) setupTray() {
	a.tray.SetLabel("Retyc")
	a.tray.OnClick(a.onTrayClick)
}

// trayMissing reports whether the desktop shows no icon.
func (a *App) trayMissing() bool { return !a.platform.tray.Load() }

func (a *App) keepToken(token string) {
	a.platform.mu.Lock()
	defer a.platform.mu.Unlock()
	a.platform.token = token
}

// activate gives w, about to come to the front, the token of the launch that
// asked for it. Main thread.
func (a *App) activate(w *window) {
	native := w.NativeWindow()
	a.platform.mu.Lock()
	defer a.platform.mu.Unlock()
	if native == nil || a.platform.token == "" {
		return // kept until there is a window
	}
	setStartupID(uintptr(native), a.platform.token)
	a.platform.token = ""
}

// guardWebview has nothing to set: the failure it guards against on Windows is
// one of the WebView2.
func (a *App) guardWebview(*application.Options) {}

// discard forgets a window that could not be made. Main thread.
func (a *App) discard(w *window) { a.app.Window.Remove(w.ID()) }

// openDrive does nothing: there is no drive on Linux.
func (a *App) openDrive() {}

// explore opens the file manager on dir.
func (a *App) explore(dir string) {
	if err := xdg.OpenFolder(dir); err != nil {
		a.cfg.Logf("ui: opening the file manager failed")
	}
}

// browse opens url in the default browser.
func (a *App) browse(url string) error { return xdg.OpenURL(url) }

// openFolder shows dir, whose name comes from a sender, in the file manager:
// xdg.OpenFolder runs nothing of it. When it is gone its parent, which the user
// chose, is opened.
func (a *App) openFolder(dir string) { a.explore(transfer.FirstFolder(dir, filepath.Dir(dir))) }

// anyFile leaves the picker d without a filter, which takes every file: the
// pattern "*.*" leaves out the names without an extension.
func anyFile(d *application.OpenFileDialogStruct) *application.OpenFileDialogStruct { return d }

// documentsDir returns the documents of the user, "" when unknown.
func documentsDir() string { return xdg.UserDir(xdg.Documents) }

// downloadsDir returns the downloads of the user, made when missing as the
// browsers do, or their home directory when they have none; "" when unknown.
func downloadsDir() string {
	dir := xdg.UserDir(xdg.Downloads)
	if dir == "" {
		return homeDir()
	}
	_ = os.MkdirAll(dir, 0o755) //nolint:gosec // G301: as the desktop makes it; the download tells of a failure

	return dir
}

// homeDir returns the home directory of the user, "" when unknown.
func homeDir() string { return xdg.Home() }

// driveInUse reports whether a volume uses the letter of a drive: Linux has
// none.
func driveInUse(string) bool { return false }
