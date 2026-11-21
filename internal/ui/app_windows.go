//go:build windows

package ui

import (
	"context"
	"embed"
	"errors"
	"io/fs"
	"log/slog"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"

	"github.com/retyc/retyc-desktop/internal/agent"
)

//go:embed frontend
var frontend embed.FS

var (
	//go:embed icons/app.png
	appIcon []byte
	//go:embed icons/tray.ico
	trayIcon []byte
	//go:embed icons/tray-offline.ico
	trayOfflineIcon []byte
)

// UniqueID identifies the agent for its single instance: one per user
// session (a named mutex in the session namespace).
const UniqueID = "com.retyc.desktop"

// viewEvent carries the View to the page.
const viewEvent = "retyc:view"

// quitTimeout bounds the unmount at exit, which sends the files still open.
const quitTimeout = 2 * time.Minute

// Config configures Run.
type Config struct {
	// Agent is the state machine the interface follows; Run starts it.
	Agent *agent.Agent
	// WebViewDir is the user data directory of the WebView2.
	WebViewDir string
	// Logger receives the messages of Wails.
	Logger *slog.Logger
	// Logf receives the messages of the interface (no secret, no name).
	Logf func(format string, args ...any)
}

// App is the running interface.
type App struct {
	cfg      Config
	app      *application.App
	win      *application.WebviewWindow
	tray     *application.SystemTray
	menu     *application.Menu
	notifier *notifier

	itemStatus, itemOpenDrive, itemShow, itemLogout *application.MenuItem

	mu      sync.Mutex
	last    agent.Status
	overlay Overlay
	started bool
	// shown is whether the window is on screen (as far as the agent's
	// flow is concerned).
	shown bool
	// offline is whether the tray shows the greyed icon.
	offline bool
	// quitting stops the updates of the interface, which Wails is taking
	// down, while the agent unmounts.
	quitting bool
}

// Run runs the interface until the user quits. When another instance runs
// in the session, Wails asks it to show itself and exits the process.
func Run(cfg Config) error {
	a := &App{cfg: cfg, notifier: &notifier{ns: notifications.New(), logf: cfg.Logf}}
	a.app = application.New(application.Options{
		Name:        "Retyc",
		Description: "Retyc Desktop",
		Icon:        appIcon,
		Logger:      cfg.Logger,
		LogLevel:    slog.LevelWarn,
		Services: []application.Service{
			application.NewService(&Bridge{a: a}),
			application.NewService(a.notifier),
		},
		Assets: application.AssetOptions{Handler: application.AssetFileServerFS(sub(frontend, "frontend"))},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID:               UniqueID,
			OnSecondInstanceLaunch: func(application.SecondInstanceData) { a.onTrayClick() },
		},
		Windows: application.WindowsOptions{
			DisableQuitOnLastWindowClosed: true,
			WebviewUserDataPath:           cfg.WebViewDir,
		},
		OnShutdown: a.shutdown,
	})

	a.win = a.app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:                       "main",
		Title:                      "Retyc",
		Width:                      440,
		Height:                     600,
		DisableResize:              true,
		Hidden:                     true,
		URL:                        "/",
		InitialPosition:            application.WindowCentered,
		BackgroundColour:           application.NewRGB(245, 247, 251),
		MaximiseButtonState:        application.ButtonHidden,
		DefaultContextMenuDisabled: true,
	})
	// Closing the window hides it: the agent keeps running in the
	// notification area.
	a.win.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		e.Cancel()
		a.hideWindow()
	})

	a.buildTray()
	cfg.Agent.Subscribe(a.onStatus)
	a.app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		go a.start()
	})

	return a.app.Run()
}

func sub(fsys fs.FS, dir string) fs.FS {
	s, err := fs.Sub(fsys, dir)
	if err != nil {
		panic(err) // the embedded directory exists
	}

	return s
}

// start starts the agent and opens the window when it needs the user (no
// login, passphrase, problem). A stored session mounts without a window.
func (a *App) start() {
	a.cfg.Agent.Start()
	a.mu.Lock()
	a.started = true
	st := a.last
	a.mu.Unlock()
	if st.State == agent.Disconnected || st.State == agent.Locked || st.State == agent.Error {
		application.InvokeAsync(a.showWindow)
	}
}

// buildTray creates the icon of the notification area and its menu.
func (a *App) buildTray() {
	a.menu = a.app.NewMenu()
	a.itemStatus = a.menu.Add("Retyc").SetEnabled(false)
	a.menu.AddSeparator()
	a.itemOpenDrive = a.menu.Add(MenuOpenDrive).SetEnabled(false).
		OnClick(func(*application.Context) { a.openDrive() })
	a.itemShow = a.menu.Add(MenuShowLogin).OnClick(func(*application.Context) { application.InvokeAsync(a.showWindow) })
	a.itemLogout = a.menu.Add(MenuLogout).OnClick(func(*application.Context) { a.askLogout() })
	a.menu.AddSeparator()
	a.menu.Add(MenuQuit).OnClick(func(*application.Context) { a.app.Quit() })

	a.tray = a.app.SystemTray.New()
	a.tray.SetIcon(trayIcon)
	a.tray.SetTooltip("Retyc")
	a.tray.SetMenu(a.menu)
	a.tray.OnClick(a.onTrayClick)
}

// onTrayClick opens the drive when it is there, the window otherwise.
func (a *App) onTrayClick() {
	if st := a.cfg.Agent.Status(); st.Drive != "" && st.Problem != agent.ProblemFilesOpen {
		a.openDrive()

		return
	}
	application.InvokeAsync(a.showWindow)
}

// onStatus follows the agent. It is called in the order of the changes and
// must return quickly: the work goes to the main thread.
func (a *App) onStatus(st agent.Status) {
	a.mu.Lock()
	if a.quitting {
		a.mu.Unlock()

		return
	}
	before := a.last
	a.last = st
	started, shown := a.started, a.shown
	if st.State == agent.Disconnected && st.Activity == agent.Idle {
		a.overlay = NoOverlay
	}
	a.mu.Unlock()

	show, hide := false, false
	notice := ""
	switch {
	case st.State == agent.Mounted && st.Activity == agent.Idle && before.State != agent.Mounted &&
		st.Problem == agent.NoProblem:
		// Mounted after the user logged in or typed the passphrase: the
		// window goes, a notification says where the drive is.
		if shown {
			hide, notice = true, MountedNotice(st.Drive)
		}
	case started && NeedsWindow(before, st):
		show = true
		if !shown {
			notice = AttentionNotice(st)
		}
	}
	application.InvokeAsync(func() {
		a.refresh()
		switch {
		case show:
			a.showWindow()
		case hide:
			a.hideWindow()
		}
	})
	if notice != "" {
		go a.notifier.notify(notice)
	}
}

// view returns what the window shows now.
func (a *App) view() View {
	a.mu.Lock()
	defer a.mu.Unlock()

	return Describe(a.last, a.overlay)
}

// refresh updates the window, the icon and the menu. Main thread.
func (a *App) refresh() {
	a.app.Event.Emit(viewEvent, a.view())

	st := a.cfg.Agent.Status()
	a.tray.SetTooltip(Tooltip(st))
	offline := st.State == agent.Offline || st.State == agent.Error
	a.mu.Lock()
	changed := offline != a.offline
	a.offline = offline
	a.mu.Unlock()
	if changed {
		if offline {
			a.tray.SetIcon(trayOfflineIcon)
		} else {
			a.tray.SetIcon(trayIcon)
		}
	}

	a.itemStatus.SetLabel(StatusLine(st))
	a.itemOpenDrive.SetEnabled(st.Drive != "")
	label := ShowLabel(st)
	a.itemShow.SetHidden(label == "")
	if label != "" {
		a.itemShow.SetLabel(label)
	}
	a.itemLogout.SetEnabled(st.State != agent.Disconnected || st.Activity == agent.WaitingLogin)
	a.tray.SetMenu(a.menu)
}

// showWindow brings the window to the front. Main thread.
func (a *App) showWindow() {
	a.mu.Lock()
	a.shown = true
	a.mu.Unlock()
	a.app.Event.Emit(viewEvent, a.view())
	a.win.Show()
	a.win.Focus()
}

// hideWindow hides the window, and ends a logout confirmation.
func (a *App) hideWindow() {
	a.mu.Lock()
	a.shown = false
	a.overlay = NoOverlay
	a.mu.Unlock()
	a.win.Hide()
}

// setOverlay changes the overlay and shows it.
func (a *App) setOverlay(o Overlay) {
	a.mu.Lock()
	a.overlay = o
	a.mu.Unlock()
	application.InvokeAsync(a.showWindow)
}

// askLogout shows the logout confirmation.
func (a *App) askLogout() { a.setOverlay(ConfirmLogout) }

// logout logs out; files open for writing are asked about.
func (a *App) logout(force bool) {
	a.setOverlay(NoOverlay)
	err := a.cfg.Agent.Logout(force)
	switch {
	case errors.Is(err, agent.ErrBusy):
		a.setOverlay(BusyLogout)
	case err != nil:
		a.cfg.Logf("ui: logout failed")
		application.InvokeAsync(a.refresh)
	default:
		application.InvokeAsync(a.refresh)
	}
}

// openDrive opens Explorer on the drive.
func (a *App) openDrive() {
	drive := a.cfg.Agent.Status().Drive
	if drive == "" {
		return
	}
	// explorer.exe exits with 1 even when it opened the folder.
	//nolint:gosec // G204: the drive letter the mount chose
	if err := exec.CommandContext(context.Background(), "explorer.exe", drive+`\`).Start(); err != nil {
		a.cfg.Logf("ui: opening Explorer failed")
	}
}

// openURL opens a web page in the default browser.
func (a *App) openURL(url string) {
	if url == "" {
		return
	}
	if err := a.app.Browser.OpenURL(url); err != nil {
		a.cfg.Logf("ui: opening the browser failed")
	}
}

// action runs an action of the window.
func (a *App) action(id string) {
	ag := a.cfg.Agent
	switch id {
	case ActLogin:
		prompt, err := ag.Login()
		if err == nil {
			a.openURL(prompt.URL)
		}
	case ActReopenBrowser:
		if st := ag.Status(); st.Login != nil {
			a.openURL(st.Login.URL)
		}
	case ActCancelLogin:
		ag.CancelLogin()
	case ActRetry:
		ag.Retry()
	case ActOpenWeb:
		a.openURL(ag.Status().WebURL)
	case ActOpenDrive:
		a.openDrive()
		application.InvokeAsync(a.hideWindow)
	case ActClose:
		application.InvokeAsync(a.hideWindow)
	default:
		a.logoutAction(id)
	}
}

// logoutAction runs an action of the logout screens.
func (a *App) logoutAction(id string) {
	switch id {
	case ActLogout:
		a.askLogout()
	case ActLogoutConfirm:
		a.logout(false)
	case ActLogoutForce:
		a.logout(true)
	case ActLogoutCancel:
		a.setOverlay(NoOverlay)
		if st := a.cfg.Agent.Status(); st.State == agent.Mounted && st.Problem == agent.NoProblem {
			application.InvokeAsync(a.hideWindow)
		}
	}
}

// shutdown runs when the application quits: the drive is unmounted.
func (a *App) shutdown() {
	a.mu.Lock()
	a.quitting = true
	a.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), quitTimeout)
	defer cancel()
	if err := a.cfg.Agent.Close(ctx); err != nil {
		a.cfg.Logf("ui: unmount at exit did not complete")
	}
}

// Bridge is the service the page calls. Every exported method is callable
// from the page: keep it to these.
type Bridge struct {
	a *App
}

// View returns what the window shows now.
func (b *Bridge) View() View { return b.a.view() }

// Action runs an action of the window (the Act… IDs).
func (b *Bridge) Action(id string) { b.a.action(id) }

// Unlock unlocks the key with passphrase. The outcome comes as a new View.
func (b *Bridge) Unlock(passphrase string) {
	p := []byte(passphrase)
	if err := b.a.cfg.Agent.Unlock(p); err != nil && !errors.Is(err, agent.ErrWrongPassphrase) {
		b.a.cfg.Logf("ui: unlock did not complete")
	}
}

// notifier wraps the notifications of Wails: they register the agent with
// Windows (HKCU) at start, which may fail; the agent runs without them then.
type notifier struct {
	ns   *notifications.NotificationService
	logf func(format string, args ...any)
	ok   atomic.Bool
}

// ServiceStartup starts the notifications; a failure only disables them.
func (n *notifier) ServiceStartup(ctx context.Context, options application.ServiceOptions) error {
	if err := n.ns.ServiceStartup(ctx, options); err != nil {
		n.logf("ui: notifications unavailable")

		return nil //nolint:nilerr // the agent runs without notifications
	}
	n.ok.Store(true)

	return nil
}

// ServiceShutdown stops the notifications.
func (n *notifier) ServiceShutdown() error {
	if n.ok.Load() {
		return n.ns.ServiceShutdown()
	}

	return nil
}

func (n *notifier) notify(body string) {
	if !n.ok.Load() {
		return
	}
	err := n.ns.SendNotification(notifications.NotificationOptions{
		ID: "retyc-" + time.Now().Format("150405.000"), Title: NotifyTitle, Body: body,
	})
	if err != nil {
		n.logf("ui: notification failed")
	}
}
