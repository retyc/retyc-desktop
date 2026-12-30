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
	"github.com/retyc/retyc-desktop/internal/autostart"
	"github.com/retyc/retyc-desktop/internal/settings"
)

//go:embed frontend
var frontend embed.FS

var (
	//go:embed icons/app.png
	appIcon []byte
	//go:embed icons/tray-ok.ico
	trayOKIcon []byte
	//go:embed icons/tray-warn.ico
	trayWarnIcon []byte
	//go:embed icons/tray-off.ico
	trayOffIcon []byte
	//go:embed icons/tray-offline.ico
	trayOfflineIcon []byte
	//go:embed icons/tray-error.ico
	trayErrorIcon []byte
)

// trayIcons are the tray icons by status dot.
var trayIcons = map[TrayBadge][]byte{
	BadgeOK:      trayOKIcon,
	BadgeWarn:    trayWarnIcon,
	BadgeOff:     trayOffIcon,
	BadgeOffline: trayOfflineIcon,
	BadgeError:   trayErrorIcon,
}

// UniqueID identifies the agent for its single instance: one per user
// session (a named mutex in the session namespace).
const UniqueID = "com.retyc.desktop"

// viewEvent carries the View to the page.
const viewEvent = "retyc:view"

// quitTimeout bounds the unmount at exit when Wails shuts down (the files
// still open are sent within the drain time of the settings).
const quitTimeout = 10 * time.Minute

// The sizes of the window: the small screens, and the settings.
const (
	winWidth, winHeight           = 440, 600
	settingsWidth, settingsHeight = 620, 760
)

// Config configures Run.
type Config struct {
	// Agent is the state machine the interface follows; Run starts it.
	Agent *agent.Agent
	// StartHidden is the launch at session start: the window opens only
	// when the agent needs the user. Any other launch opens it at once.
	StartHidden bool
	// BeforeStart runs once this process is known to be the only agent of
	// the session (a second launch exits before), before the agent starts.
	BeforeStart func()
	// Settings holds the settings the « Réglages » screen edits.
	Settings *settings.Store
	// SetAPIURL changes the API of the backend (logged out).
	SetAPIURL func(url string)
	// ApplyLive applies the settings that take effect at once.
	ApplyLive func(settings.Config)
	// ApplyAutostart registers the launch at session start, or removes it.
	ApplyAutostart func(enabled bool) error
	// LogsDir is the directory « Ouvrir le dossier des journaux » opens.
	LogsDir string
	// DefaultSpoolDir is the spool directory when the settings leave it
	// empty.
	DefaultSpoolDir string
	// WebViewDir is the user data directory of the WebView2.
	WebViewDir string
	// Logger receives the messages of Wails (NewWailsLogger).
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
	win32    win32State

	// items are the menu items by MenuEntry ID.
	items map[string]*application.MenuItem

	mu      sync.Mutex
	last    agent.Status
	overlay Overlay
	started bool
	// shown is whether the window is on screen (as far as the agent's
	// flow is concerned).
	shown bool
	// viewSeq numbers the views sent to the page (View.Seq).
	viewSeq uint64
	// badge is the status dot the tray icon shows.
	badge TrayBadge
	// large is whether the window has the size of the settings.
	large bool
	// quitting stops the updates of the interface, which Wails is taking
	// down, while the agent unmounts.
	quitting atomic.Bool
	// webReady is set once the WebView2 of the window exists: Focus
	// dereferences it, and the window may be shown before (at startup).
	webReady atomic.Bool
}

// Run runs the interface until the user quits. When another instance runs
// in the session, Wails asks it to show its window (unless this launch is
// the one at session start) and exits the process.
func Run(cfg Config) error {
	a := &App{
		cfg: cfg, notifier: &notifier{ns: notifications.New(), logf: cfg.Logf},
		// The window may be drawn before the agent's first status.
		last: agent.Status{NoMount: cfg.Agent.Status().NoMount},
	}
	a.app = application.New(application.Options{
		Name:        "Retyc",
		Description: "Retyc Desktop",
		Icon:        appIcon,
		Logger:      cfg.Logger,
		LogLevel:    WailsLogLevel,
		Services: []application.Service{
			application.NewService(&Bridge{a: a}),
			application.NewService(a.notifier),
		},
		Assets: application.AssetOptions{Handler: application.AssetFileServerFS(sub(frontend, "frontend"))},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: UniqueID,
			OnSecondInstanceLaunch: func(d application.SecondInstanceData) {
				if !autostart.Requested(d.Args) {
					a.onTrayClick()
				}
			},
		},
		Windows: application.WindowsOptions{
			DisableQuitOnLastWindowClosed: true,
			WebviewUserDataPath:           cfg.WebViewDir,
			WndProcInterceptor:            a.intercept,
		},
		OnShutdown: a.shutdown,
	})

	a.win = a.app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:          "main",
		Title:         "Retyc",
		Width:         winWidth,
		Height:        winHeight,
		DisableResize: true,
		// A launch by the user shows the window from its creation: a Show
		// racing the creation is not enough (see showWindow).
		Hidden:                     cfg.StartHidden,
		URL:                        "/",
		InitialPosition:            application.WindowCentered,
		BackgroundColour:           application.NewRGB(245, 247, 251),
		MaximiseButtonState:        application.ButtonHidden,
		DefaultContextMenuDisabled: true,
	})
	// Focus needs the WebView2, which may come after the first Show.
	a.win.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
		a.webReady.Store(true)
		a.mu.Lock()
		shown := a.shown
		a.mu.Unlock()
		if shown {
			application.InvokeAsync(a.win.Focus)
		}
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
		if !cfg.StartHidden {
			// Started by the user: the window shows the agent settling.
			application.InvokeAsync(a.showWindow)
		}
		go promoteTrayIcon(cfg.Logf)
		go a.reapplyTrayIcon()
		go func() {
			if cfg.BeforeStart != nil {
				cfg.BeforeStart()
			}
			a.start()
		}()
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
// login, passphrase, problem). At session start, a stored session mounts
// without a window.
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

// buildTray creates the icon of the notification area and its menu, from
// MenuEntries (the menu shown from the keyboard is made from them too).
func (a *App) buildTray() {
	a.menu = a.app.NewMenu()
	a.items = map[string]*application.MenuItem{}
	for _, e := range MenuEntries(a.last) {
		if e.Separator {
			a.menu.AddSeparator()

			continue
		}
		id := e.ID
		item := a.menu.Add(e.Label).SetHidden(e.Hidden)
		if id != MenuIDStatus {
			item.OnClick(func(*application.Context) { a.menuAction(id) })
		}
		a.items[id] = item
	}
	a.items[MenuIDStatus].SetEnabled(false)

	a.tray = a.app.SystemTray.New()
	// The agent is starting: orange until it settles.
	a.badge = BadgeWarn
	a.tray.SetIcon(trayIcons[a.badge])
	a.tray.SetTooltip("Retyc")
	a.tray.SetMenu(a.menu)
	a.tray.OnClick(a.onTrayClick)
	// The menu is opened by trayMenu (winmsg_windows.go) on WM_CONTEXTMENU;
	// the WM_RBUTTONUP the shell may also send must not open the one of
	// Wails as well.
	a.tray.OnRightClick(func() {})
}

// menuAction runs an item of the menu of the icon.
func (a *App) menuAction(id string) {
	switch id {
	case MenuIDOpenDrive:
		a.openDrive()
	case MenuIDOpenRetyc:
		go a.openRetyc()
	case MenuIDShow:
		a.setOverlay(NoOverlay)
	case MenuIDSettings:
		a.setOverlay(SettingsOverlay)
	case MenuIDLogout:
		a.setOverlay(ConfirmLogout)
	case MenuIDQuit:
		go a.quit(false)
	}
}

// onTrayClick shows the window (the status screen once the drive is
// mounted): a click of the icon, Enter on it, a second launch.
func (a *App) onTrayClick() {
	application.InvokeAsync(a.showWindow)
}

// onStatus follows the agent. It is called in the order of the changes and
// must return quickly: the work goes to the main thread.
func (a *App) onStatus(st agent.Status) {
	if a.quitting.Load() {
		return
	}
	a.mu.Lock()
	before := a.last
	a.last = st
	started, shown := a.started, a.shown
	if st.State == agent.Disconnected && st.Activity == agent.Idle && a.overlay != SettingsOverlay {
		a.overlay = NoOverlay
	}
	a.mu.Unlock()

	r := ReactTo(before, st, WindowState{Started: started, Shown: shown})
	show, notice := r.Show, r.Notice
	application.InvokeAsync(func() {
		a.refresh()
		if show {
			a.showWindow()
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
	a.viewSeq++
	v := Describe(a.last, a.overlay)
	v.Seq = a.viewSeq

	return v
}

// refresh updates the window, the icon and the menu. Main thread.
func (a *App) refresh() {
	a.app.Event.Emit(viewEvent, a.view())

	st := a.cfg.Agent.Status()
	a.tray.SetTooltip(Tooltip(st))
	badge := TrayIcon(st)
	a.mu.Lock()
	changed := badge != a.badge
	a.badge = badge
	a.mu.Unlock()
	if changed {
		a.tray.SetIcon(trayIcons[badge])
	}

	for _, e := range MenuEntries(st) {
		item := a.items[e.ID]
		if item == nil {
			continue
		}
		item.SetHidden(e.Hidden)
		if e.Label != "" {
			item.SetLabel(e.Label)
		}
		item.SetEnabled(e.Enabled)
	}
	a.tray.SetMenu(a.menu)
}

// trayIconRetries are the delays after startup at which the status dot is
// set again: Wails adds the icon to the shell asynchronously, and a change
// of icon made before is dropped (NIM_MODIFY on an icon not registered).
var trayIconRetries = []time.Duration{time.Second, 3 * time.Second}

// reapplyTrayIcon sets the current status dot again once the icon is
// registered with the shell.
func (a *App) reapplyTrayIcon() {
	for _, d := range trayIconRetries {
		time.Sleep(d)
		if a.quitting.Load() {
			return
		}
		application.InvokeAsync(func() {
			a.mu.Lock()
			badge := a.badge
			a.mu.Unlock()
			a.tray.SetIcon(trayIcons[badge])
		})
	}
}

// showWindow brings the window to the front, at the size of its screen.
// Main thread.
func (a *App) showWindow() {
	a.mu.Lock()
	a.shown = true
	large := a.overlay == SettingsOverlay
	resize := large != a.large
	a.large = large
	a.mu.Unlock()
	a.app.Event.Emit(viewEvent, a.view())
	if resize {
		if large {
			a.win.SetSize(settingsWidth, settingsHeight)
		} else {
			a.win.SetSize(winWidth, winHeight)
		}
		a.win.Center()
	}
	// Before the native window exists, Show only creates it, with the
	// options it was made with (Hidden): the second call shows it. On an
	// existing window the second call does nothing more.
	a.win.Show()
	a.win.Show()
	if a.webReady.Load() {
		a.win.Focus()
	}
}

// hideWindow hides the window, and ends an overlay.
func (a *App) hideWindow() {
	a.mu.Lock()
	a.shown = false
	a.overlay = NoOverlay
	a.mu.Unlock()
	a.win.Hide()
}

// setOverlay changes the overlay and shows the window.
func (a *App) setOverlay(o Overlay) {
	a.mu.Lock()
	a.overlay = o
	a.mu.Unlock()
	application.InvokeAsync(a.showWindow)
}

// closeOverlay ends an overlay: the window goes back to the screen of the
// agent's state (the status screen once the drive is mounted).
func (a *App) closeOverlay() {
	a.setOverlay(NoOverlay)
}

// logout logs out; files open for writing are asked about.
func (a *App) logout(force bool) {
	a.setOverlay(NoOverlay)
	err := a.cfg.Agent.Logout(force)
	switch {
	case errors.Is(err, agent.ErrLocalFiles):
		a.setOverlay(BusyLogout | OverlayLocal)

		return
	case errors.Is(err, agent.ErrBusy):
		a.setOverlay(BusyLogout)

		return
	}
	if err != nil {
		a.cfg.Logf("ui: logout did not complete")
	}
	application.InvokeAsync(a.refresh)
}

// remount mounts the drive again (settings of the next mount); files open
// for writing are asked about.
func (a *App) remount(force bool) {
	a.setOverlay(NoOverlay)
	err := a.cfg.Agent.Remount(force)
	switch {
	case errors.Is(err, agent.ErrLocalFiles):
		a.setOverlay(BusyRemount | OverlayLocal)
	case errors.Is(err, agent.ErrOffline):
		// Refused: the drive could not come back. The window says
		// Retyc is offline.
	case errors.Is(err, agent.ErrBusy):
		a.setOverlay(BusyRemount)
	case err == nil:
		// The window shows the status screen of the drive mounted again.
	default:
		a.cfg.Logf("ui: remount did not complete")
	}
}

// quit unmounts and exits: files open for writing are asked about (spec
// § 8.4, never forced in silence). It runs off the main thread; the agent's
// status (Démontage du lecteur…) tells the user meanwhile.
func (a *App) quit(force bool) {
	if force {
		// Sending the files may take a while: show it.
		a.setOverlay(NoOverlay)
	}
	switch err := a.cfg.Agent.Stop(force); {
	case errors.Is(err, agent.ErrLocalFiles):
		a.setOverlay(BusyQuit | OverlayLocal)

		return
	case errors.Is(err, agent.ErrBusy):
		a.setOverlay(BusyQuit)

		return
	}
	a.quitting.Store(true)
	a.app.Quit()
}

// openDrive opens Explorer on the drive.
func (a *App) openDrive() {
	a.explore(a.cfg.Agent.Status().Drive + `\`)
}

// explore opens Explorer on dir.
func (a *App) explore(dir string) {
	if dir == `\` || dir == "" {
		return
	}
	// explorer.exe exits with 1 even when it opened the folder.
	//nolint:gosec // G204: the drive letter the mount chose, or the agent's own folder
	if err := exec.CommandContext(context.Background(), "explorer.exe", dir).Start(); err != nil {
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

// webAppTimeout bounds the lookup of the web application's address.
const webAppTimeout = 10 * time.Second

// openRetyc opens the web application in the browser (its address comes
// from the API, cached by the backend).
func (a *App) openRetyc() {
	ctx, cancel := context.WithTimeout(context.Background(), webAppTimeout)
	defer cancel()
	u := a.cfg.Agent.WebApp(ctx)
	if u == "" {
		a.cfg.Logf("ui: the address of the web application is unknown")

		return
	}
	a.openURL(u)
}

// action runs an action of the window. The ones the menu of the icon has
// too run as the menu does.
func (a *App) action(id string) {
	if menu, ok := ActionMenuID(id); ok {
		a.menuAction(menu)

		return
	}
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
		a.overlayAction(id)
	}
}

// overlayAction runs an action of the logout, remount and exit screens.
func (a *App) overlayAction(id string) {
	switch id {
	case ActLogoutConfirm:
		a.logout(false)
	case ActLogoutForce:
		a.logout(true)
	case ActRemount:
		a.remount(false)
	case ActRemountForce:
		a.remount(true)
	case ActQuitRetry:
		a.quit(false)
	case ActQuitForce:
		a.quit(true)
	case ActLogoutCancel, ActCancel:
		a.closeOverlay()
	case ActOpenLogs:
		a.explore(a.cfg.LogsDir)
	}
}

// shutdown runs when the application quits: the drive is unmounted, if the
// exit did not do it already.
func (a *App) shutdown() {
	a.quitting.Store(true)
	ctx, cancel := context.WithTimeout(context.Background(), quitTimeout)
	defer cancel()
	if err := a.cfg.Agent.Close(ctx); err != nil {
		a.cfg.Logf("ui: unmount at exit did not complete")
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
