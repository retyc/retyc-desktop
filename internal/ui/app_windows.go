//go:build windows

package ui

import (
	"context"
	"embed"
	"errors"
	"io/fs"
	"log/slog"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/windows"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"

	"github.com/retyc/retyc-desktop/internal/agent"
	"github.com/retyc/retyc-desktop/internal/autostart"
	"github.com/retyc/retyc-desktop/internal/settings"
	"github.com/retyc/retyc-desktop/internal/transfer"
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

// sendStopTimeout bounds the wait for a cancelled send, which deletes what it
// sent (10 seconds at most in the core).
const sendStopTimeout = 12 * time.Second

// downloadStopTimeout bounds the wait for a cancelled download, which removes
// the file in progress.
const downloadStopTimeout = 5 * time.Second

// raiseGap is the least time between two raises of the window for paths to
// send: Windows starts one process per item selected.
const raiseGap = 2 * time.Second

// The sizes of the window: the small screens, the transfer and the settings.
const (
	winWidth, winHeight           = 440, 600
	settingsWidth, settingsHeight = 620, 760
	transferWidth, transferHeight = 560, 660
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
	// Transfers holds the transfer being prepared or sent.
	Transfers *transfer.Manager
	// Sent is the list of the transfers sent.
	Sent *transfer.SentList
	// Received holds the transfers received and their download.
	Received *transfer.Receiver
	// Send is a launch that sends the files and folders SendPaths, which may
	// be empty.
	Send      bool
	SendPaths []string
	// Settings holds the settings the « Réglages » screen edits.
	Settings *settings.Store
	// SetAPIURL changes the API of the backend (logged out).
	SetAPIURL func(url string)
	// ApplyLive applies the settings that take effect at once.
	ApplyLive func(settings.Config)
	// ApplyAutostart registers the launch at session start, or removes it.
	ApplyAutostart func(enabled bool) error
	// Quitting tells the launches to come whether the agent is quitting: they
	// then wait for its end instead of giving it files that would be lost.
	Quitting func(quitting bool)
	// ApplyExplorerMenu adds « Envoyer avec Retyc » to the menu of Explorer,
	// or removes it.
	ApplyExplorerMenu func(enabled bool) error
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
	// beforeQuit is the overlay ConfirmQuit was asked over.
	beforeQuit Overlay
	started    bool
	// shown is whether the window is on screen (as far as the agent's
	// flow is concerned).
	shown bool
	// viewSeq numbers the views sent to the page (View.Seq).
	viewSeq uint64
	// badge is the status dot the tray icon shows.
	badge TrayBadge
	// size is the size of the window, after its screen.
	size windowSize
	// raised is when paths to send last raised the window.
	raised time.Time
	// copied is what was copied last from the outcome of the transfer.
	copied Copied
	// pickFolder is where the last files to send were picked.
	pickFolder string
	// downloadFolder is where the last transfer was downloaded, when chosen.
	downloadFolder string
	// quitting stops the updates of the interface, which Wails is taking
	// down, while the agent unmounts.
	quitting atomic.Bool
	// stopping is set while quitAgent waits for the agent, which may refuse.
	stopping atomic.Bool
	// forced is whether the user already accepted to lose the files open for
	// writing, when a send that is slow to stop asks something more.
	forced atomic.Bool
	// webReady is set once the WebView2 of the window exists: Focus
	// dereferences it, and the window may be shown before (at startup).
	webReady atomic.Bool
}

// windowSize is a width and a height.
type windowSize struct{ width, height int }

// sizeOf returns the size of the window for a screen (View.Screen).
func sizeOf(screen string) windowSize {
	switch screen {
	case "settings":
		return windowSize{settingsWidth, settingsHeight}
	case "transfer", "sent", "received":
		return windowSize{transferWidth, transferHeight}
	}

	return windowSize{winWidth, winHeight}
}

// Run runs the interface until the user quits. When another instance runs
// in the session, Wails asks it to show its window (unless this launch is
// the one at session start) and exits the process.
func Run(cfg Config) error {
	a := &App{
		cfg: cfg, notifier: &notifier{ns: notifications.New(), logf: cfg.Logf},
		// The window may be drawn before the agent's first status.
		last: agent.Status{NoMount: cfg.Agent.Status().NoMount},
		size: windowSize{winWidth, winHeight},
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
				// Wails holds its window messages back until this returns: it
				// must not wait for the main thread.
				options, paths, send := transfer.SplitArgs(d.Args, d.WorkingDir)
				switch {
				case send:
					a.send(paths)
				case !autostart.Requested(options):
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
		// Files dropped on the transfer screen (data-file-drop-target).
		EnableFileDrop: true,
	})
	// Focus needs the WebView2, which may come after the first Show. That Show
	// may even have come before the native window: Wails then takes the window
	// for shown and never shows it, so it is shown again here.
	a.win.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
		a.webReady.Store(true)
		a.mu.Lock()
		shown := a.shown
		a.mu.Unlock()
		if shown {
			application.InvokeAsync(func() {
				a.win.Show()
				a.win.Focus()
			})
		}
	})
	a.win.OnWindowEvent(events.Common.WindowFilesDropped, func(e *application.WindowEvent) {
		cfg.Transfers.Add(e.Context().DroppedFiles())
	})
	// Closing the window hides it: the agent keeps running in the
	// notification area.
	a.win.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		e.Cancel()
		a.hideWindow()
	})

	a.buildTray()
	cfg.Agent.Subscribe(a.onStatus)
	cfg.Transfers.Listen(a.onTransfer)
	cfg.Sent.Listen(a.onSent)
	cfg.Received.Listen(a.onReceived)
	a.app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		if cfg.Send {
			a.send(cfg.SendPaths)
		}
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
	for _, e := range MenuEntries(a.last, transfer.Snapshot{}) {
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
	case MenuIDTransfer:
		a.openTransfer()
	case MenuIDSent:
		a.loadScreen(SentOverlay)
		a.setOverlay(SentOverlay)
	case MenuIDReceived:
		a.loadScreen(ReceivedOverlay)
		a.setOverlay(ReceivedOverlay)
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
		go a.quit()
	}
}

// onTrayClick shows the window (the transfer, if any, unless the key waits for
// its passphrase; the status screen once the drive is mounted): a click of the
// icon, Enter on it, a second launch.
func (a *App) onTrayClick() {
	tr, download := a.cfg.Transfers.Snapshot(), a.cfg.Received.Snapshot().Download
	a.mu.Lock()
	if a.overlay == NoOverlay && a.last.State != agent.Locked {
		switch {
		case tr.Active() && (tr.Phase != transfer.Editing || download == nil):
			a.overlay = TransferOverlay
		case download != nil:
			a.overlay = ReceivedOverlay
		}
	}
	a.mu.Unlock()
	application.InvokeAsync(a.showWindow)
}

// openTransfer shows the transfer: the one being prepared, sent or just sent,
// or a new one. Logged out, the window asks to log in first.
func (a *App) openTransfer() {
	a.cfg.Transfers.LoadLimits()
	a.setOverlay(TransferOverlay)
}

// send adds paths to the transfer and shows it. It does not block.
func (a *App) send(paths []string) {
	a.cfg.Transfers.Add(paths)
	a.mu.Lock()
	raise := !a.shown || a.overlay != TransferOverlay || time.Since(a.raised) >= raiseGap
	if raise {
		a.raised = time.Now()
	}
	a.mu.Unlock()
	if raise {
		a.openTransfer()
	}
}

// onTransfer follows the transfers. It must return quickly.
func (a *App) onTransfer(e transfer.Event) {
	if a.quitting.Load() {
		return
	}
	tr := a.cfg.Transfers.Snapshot()
	a.mu.Lock()
	a.overlay = SettleOverlay(a.overlay, tr)
	onScreen := a.shown && a.overlay == TransferOverlay
	listed := a.shown && a.overlay == SentOverlay
	if e == transfer.Succeeded {
		a.copied = NothingCopied
	}
	a.mu.Unlock()
	if (e == transfer.Succeeded || e == transfer.Failed) && listed {
		a.cfg.Sent.Reload()
	}
	if notice := TransferNotice(e, onScreen); notice != "" {
		go a.notifier.notify(notice)
	}
	if e != transfer.Progressed {
		application.InvokeAsync(a.refresh)
	} else if onScreen {
		application.InvokeAsync(func() { a.app.Event.Emit(viewEvent, a.view()) })
	}
}

// loadScreen reads what the screen o needs from the server, once logged in.
func (a *App) loadScreen(o Overlay) {
	switch o {
	case TransferOverlay:
		a.cfg.Transfers.LoadLimits()
	case SentOverlay:
		a.cfg.Sent.Open()
	case ReceivedOverlay:
		a.cfg.Received.OpenList()
	}
}

// onSent follows the list of the sent transfers. It must return quickly.
func (a *App) onSent() {
	a.mu.Lock()
	onScreen := a.shown && a.overlay == SentOverlay
	a.mu.Unlock()
	if onScreen && !a.quitting.Load() {
		application.InvokeAsync(func() { a.app.Event.Emit(viewEvent, a.view()) })
	}
}

// onReceived follows the received transfers. It must return quickly.
func (a *App) onReceived(e transfer.Event) {
	if a.quitting.Load() {
		return
	}
	downloading := a.cfg.Received.Snapshot().Downloading()
	a.mu.Lock()
	a.overlay = SettleDownload(a.overlay, downloading)
	shown := a.shown
	onScreen := shown && a.overlay == ReceivedOverlay
	a.mu.Unlock()
	if notice := DownloadNotice(e, onScreen); notice != "" {
		go a.notifier.notify(notice)
	}
	switch {
	case !shown, e == transfer.Progressed && !onScreen:
	case e == transfer.Progressed:
		application.InvokeAsync(func() { a.app.Event.Emit(viewEvent, a.view()) })
	default:
		application.InvokeAsync(a.refresh) // the unlock screen has another size
	}
}

// unlocksReceived reports whether the passphrase on screen is asked for a
// received transfer, rather than by the agent.
func (a *App) unlocksReceived() bool {
	a.mu.Lock()
	onScreen := a.overlay == ReceivedOverlay
	st := a.last
	a.mu.Unlock()
	o := a.cfg.Received.Snapshot().Opened

	return onScreen && ShowsTransfer(st) && o != nil && o.NeedKey
}

// receivedAction runs an action of the screen of the received transfers, and
// reports whether id is one.
func (a *App) receivedAction(id string) bool {
	r := a.cfg.Received
	switch id {
	case ActReceivedRetry:
		r.Retry()
	case ActReceivedMore:
		r.ReadMore()
	case ActReceivedReopen:
		r.RetryOpen()
	case ActReceivedBack:
		r.Back()
	case ActDownload:
		if o := r.Snapshot().Opened; o != nil {
			r.StartDownload(o.ID, knownFolder(windows.FOLDERID_Downloads))
		}
	case ActDownloadTo:
		a.downloadTo()
	case ActDownloadCancel:
		r.Cancel()
	case ActDownloadDismiss:
		r.Dismiss()
	case ActDownloadFolder:
		if d := r.Snapshot().Download; d != nil && d.Folder != "" {
			a.openFolder(d.Folder)
		}
	default:
		return false
	}

	return true
}

// stopDownload cancels the download, if any, and waits for its end.
func (a *App) stopDownload() {
	ctx, cancel := context.WithTimeout(context.Background(), downloadStopTimeout)
	defer cancel()
	a.cfg.Received.Stop(ctx)
}

// sentAction runs an action of the list on the transfer id.
func (a *App) sentAction(action, id string) {
	l := a.cfg.Sent
	switch action {
	case ActSentCopy:
		l.GiveLink(id, func(link string) bool {
			if !a.app.Clipboard.SetText(link) {
				a.cfg.Logf("ui: the clipboard is unavailable")

				return false
			}

			return true
		})
	case ActSentDisable:
		l.AskDisable(id)
	case ActSentConfirm:
		l.Disable(id)
	case ActSentKeep:
		l.CancelDisable()
	case ActSentEnable:
		l.Enable(id)
	}
}

// sending reports whether a transfer is being sent.
func (a *App) sending() bool { return a.cfg.Transfers.Snapshot().Phase == transfer.Sending }

// stopSending cancels the send, if any, and waits for its end: the deletion
// of what was sent needs the login. When the transfer was sent all the same,
// the window shows its link and its passphrase, which must not be lost.
func (a *App) stopSending() transfer.StopResult {
	ctx, cancel := context.WithTimeout(context.Background(), sendStopTimeout)
	defer cancel()
	res := a.cfg.Transfers.Stop(ctx)
	if res == transfer.AlreadySent {
		a.setOverlay(TransferOverlay)
	}

	return res
}

// copyText puts text, a link or a passphrase, in the clipboard.
func (a *App) copyText(text string, what Copied) {
	if text == "" {
		return
	}
	if !a.app.Clipboard.SetText(text) {
		a.cfg.Logf("ui: the clipboard is unavailable")

		return
	}
	a.mu.Lock()
	a.copied = what
	a.mu.Unlock()
	application.InvokeAsync(a.refresh)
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
	if st.State == agent.Disconnected && st.Activity == agent.Idle && !staysLoggedOut(a.overlay) {
		a.overlay = NoOverlay
	}
	r := ReactTo(before, st, WindowState{Started: started, Shown: shown})
	if (a.overlay == NoOverlay || a.overlay == TransferOverlay) &&
		ReactToTransfer(before, st, a.cfg.Transfers.Snapshot()) {
		// The files waited for the login.
		a.overlay = TransferOverlay
		r = Reaction{Show: true}
	}
	overlay := a.overlay
	a.mu.Unlock()
	if !ShowsTransfer(before) && ShowsTransfer(st) {
		a.loadScreen(overlay)
	}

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

// staysLoggedOut reports whether the overlay o stays once logged out: the
// settings, the question before quitting, and the screens that ask to log in
// themselves.
func staysLoggedOut(o Overlay) bool {
	switch o {
	case SettingsOverlay, TransferOverlay, SentOverlay, ReceivedOverlay, ConfirmQuit:
		return true
	}

	return false
}

// view returns what the window shows now.
func (a *App) view() View {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.viewSeq++
	received := a.cfg.Received.Snapshot()
	var v View
	switch overlay := SettleDownload(a.overlay, received.Downloading()); overlay {
	case SentOverlay:
		v = DescribeSent(a.last, a.cfg.Sent.Snapshot(), time.Now())
	case ReceivedOverlay:
		v = DescribeReceived(a.last, received, time.Now())
	case ConfirmQuitDownload:
		v = DescribeQuitDownload()
	default:
		v = DescribeWindow(a.last, overlay, a.cfg.Transfers.Snapshot(), a.copied)
		v = WithDownload(v, overlay, received.Downloading())
	}
	v.Seq = a.viewSeq

	return v
}

// refresh updates the window, the icon and the menu. Main thread.
func (a *App) refresh() {
	v := a.view()
	a.app.Event.Emit(viewEvent, v)
	a.fit(v)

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

	for _, e := range MenuEntries(st, a.cfg.Transfers.Snapshot()) {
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

// fit gives the window the size of the screen of v. Main thread.
func (a *App) fit(v View) {
	size := sizeOf(v.Screen)
	a.mu.Lock()
	resize := size != a.size
	a.size = size
	a.mu.Unlock()
	if resize {
		a.win.SetSize(size.width, size.height)
		a.win.Center()
	}
}

// showWindow brings the window to the front, at the size of its screen.
// Main thread.
func (a *App) showWindow() {
	a.mu.Lock()
	a.shown = true
	a.mu.Unlock()
	v := a.view()
	a.app.Event.Emit(viewEvent, v)
	a.fit(v)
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

// closeOverlay ends an overlay: the window goes back to the screen it was
// opened from (OverlayAfter), or to the one of the agent's state.
func (a *App) closeOverlay() {
	a.mu.Lock()
	next := OverlayAfter(a.overlay, a.beforeQuit)
	a.mu.Unlock()
	a.setOverlay(next)
}

// logout logs out; files open for writing are asked about, before the transfer
// being sent is cancelled (the user agreed to it, ConfirmLogout says it).
func (a *App) logout(force bool) {
	if a.logoutRefused(a.cfg.Agent.CheckUnmount(force)) {
		return
	}
	if a.sending() {
		a.setOverlay(TransferOverlay)
		switch a.stopSending() {
		case transfer.AlreadySent:
			return
		case transfer.StillStopping:
			a.forced.Store(force)
			a.setOverlay(LogoutUncleaned)

			return
		case transfer.Stopped:
		}
	}
	a.logoutAgent(force)
}

// logoutRefused asks about the files that refuse a logout, and reports
// whether err is such a refusal.
func (a *App) logoutRefused(err error) bool {
	switch {
	case errors.Is(err, agent.ErrLocalFiles):
		a.setOverlay(BusyLogout | OverlayLocal)
	case errors.Is(err, agent.ErrBusy):
		a.setOverlay(BusyLogout)
	default:
		return false
	}

	return true
}

// logoutAgent is logout once no transfer is to be waited for.
func (a *App) logoutAgent(force bool) {
	a.setOverlay(NoOverlay)
	a.stopDownload()
	err := a.cfg.Agent.Logout(force)
	if a.logoutRefused(err) {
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

// quit asks whether to quit, with what a transfer would lose.
func (a *App) quit() {
	if a.stopping.Load() || a.asksAboutTransfers() {
		return
	}
	a.mu.Lock()
	if a.overlay != ConfirmQuit {
		a.beforeQuit = a.overlay
	}
	a.mu.Unlock()
	a.setOverlay(ConfirmQuit)
}

// asksAboutTransfers asks whether to quit when a send or a download would lose
// something, and reports whether it did.
func (a *App) asksAboutTransfers() bool {
	switch {
	case AsksToQuit(a.cfg.Transfers.Snapshot()):
		a.setOverlay(ConfirmQuitTransfer)
	case a.cfg.Received.Snapshot().Downloading():
		a.setOverlay(ConfirmQuitDownload)
	default:
		return false
	}

	return true
}

// quitConfirmed unmounts and quits, once the user agreed to it and to what the
// transfer loses. Files open for writing are asked about before the send is
// cancelled. The status of the agent (Démontage du lecteur…) tells the user
// meanwhile.
func (a *App) quitConfirmed(force bool) {
	if a.quitRefused(a.cfg.Agent.CheckUnmount(force)) {
		return
	}
	if a.sending() {
		a.setOverlay(TransferOverlay)
		switch a.stopSending() {
		case transfer.AlreadySent:
			return
		case transfer.StillStopping:
			a.forced.Store(force)
			a.setOverlay(QuitUncleaned)

			return
		case transfer.Stopped:
		}
	}
	a.quitAgent(force)
}

// quitRefused asks about the files that refuse to quit, and reports whether
// err is such a refusal.
func (a *App) quitRefused(err error) bool {
	switch {
	case errors.Is(err, agent.ErrLocalFiles):
		a.setOverlay(BusyQuit | OverlayLocal)
	case errors.Is(err, agent.ErrBusy):
		a.setOverlay(BusyQuit)
	default:
		return false
	}

	return true
}

// quitAgent is quit once no transfer is to be waited for.
func (a *App) quitAgent(force bool) {
	if !a.stopping.CompareAndSwap(false, true) {
		return // a second « Quitter »: the first one is on its way
	}
	defer a.stopping.Store(false)
	if force {
		// Sending the files may take a while: show it.
		a.setOverlay(NoOverlay)
	}
	a.cfg.Quitting(true)
	a.stopDownload()
	if a.quitRefused(a.cfg.Agent.Stop(force)) {
		a.cfg.Quitting(false)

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

// withCOM runs fn on a thread where COM is initialized, as ShellExecute wants:
// it may hand its work to an extension of the shell. The thread is given back
// as it was, for Go uses it again.
func withCOM(fn func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE)
	// S_FALSE: it was already, and is counted all the same. Any other error (a
	// thread of another kind) leaves COM usable, and nothing to undo.
	if err == nil || errors.Is(err, windows.Errno(windows.S_FALSE)) {
		defer windows.CoUninitialize()
	}
	fn()
}

// openFolder opens Explorer on dir, whose name comes from a sender: not through
// the command line of explorer.exe, which splits it at commas, nor with a verb
// that could run something. Its parent opens when it is gone.
func (a *App) openFolder(dir string) {
	dir = transfer.FirstFolder(dir, filepath.Dir(dir))
	verb, err1 := windows.UTF16PtrFromString("explore")
	path, err2 := windows.UTF16PtrFromString(dir)
	if dir == "" || err1 != nil || err2 != nil {
		return
	}
	withCOM(func() {
		if err := windows.ShellExecute(0, verb, path, nil, nil, windows.SW_SHOWNORMAL); err != nil {
			a.cfg.Logf("ui: opening the downloaded folder failed")
		}
	})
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
	case ActTransfers:
		a.setOverlay(TransfersOverlay)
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
		if !a.transferAction(id) {
			a.overlayAction(id)
		}
	}
}

// transferAction runs an action of the transfer screens, and reports whether
// id is one.
func (a *App) transferAction(id string) bool {
	tr := a.cfg.Transfers
	switch id {
	case ActTransferReset:
		tr.Reset()
		if !tr.Snapshot().Active() {
			a.closeOverlay()
		}
	case ActTransferCancel:
		tr.Cancel()
	case ActSentRetry:
		a.cfg.Sent.Retry()
	case ActSentMore:
		a.cfg.Sent.ReadMore()
	case ActCopyLink:
		if r := tr.Snapshot().Result; r != nil {
			a.copyText(r.Link, LinkCopied)
		}
	case ActCopyPassphrase:
		if r := tr.Snapshot().Result; r != nil {
			a.copyText(r.Passphrase, PassphraseCopied)
		}
	default:
		return a.receivedAction(id) || a.leaveAction(id)
	}

	return true
}

// leaveAction runs an action of the questions a transfer asks before the agent
// quits or logs out, and reports whether id is one.
func (a *App) leaveAction(id string) bool {
	// Sent since the question, with a passphrase: it is another one now.
	sent := hasPassphrase(a.cfg.Transfers.Snapshot())
	switch id {
	case ActQuitSending, ActQuitUncleaned:
		switch {
		case sent:
			a.setOverlay(ConfirmQuitTransfer)
		case id == ActQuitUncleaned:
			a.quitAgent(a.forced.Load())
		default:
			a.quitConfirmed(false)
		}
	case ActQuitSent:
		a.quitConfirmed(false)
	case ActQuitConfirm:
		if !a.asksAboutTransfers() { // one may have started meanwhile
			a.quitConfirmed(false)
		}
	case ActQuitDownloading:
		if AsksToQuit(a.cfg.Transfers.Snapshot()) {
			a.setOverlay(ConfirmQuitTransfer) // files came to be sent meanwhile
		} else {
			a.quitConfirmed(false)
		}
	case ActLogoutUncleaned:
		if sent {
			a.setOverlay(TransferOverlay)
		} else {
			a.logoutAgent(a.forced.Load())
		}
	default:
		return false
	}

	return true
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
		a.quitConfirmed(false)
	case ActQuitForce:
		a.quitConfirmed(true)
	case ActLogoutCancel, ActCancel:
		a.closeOverlay()
	case ActOpenLogs:
		a.explore(a.cfg.LogsDir)
	}
}

// shutdown runs when the application quits: the drive is unmounted, if the
// exit did not do it already.
func (a *App) shutdown() {
	asked := a.quitting.Swap(true)
	a.cfg.Quitting(true)
	ctx, cancel := context.WithTimeout(context.Background(), quitTimeout)
	defer cancel()
	if !asked {
		// Not through quitAgent, which comes after the send stopped or after
		// the user chose not to wait for it.
		a.cfg.Received.Cancel() // both end meanwhile
		a.stopSending()
		a.stopDownload()
	}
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
