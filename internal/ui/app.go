package ui

import (
	"context"
	"embed"
	"io/fs"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/retyc/retyc-desktop/internal/agent"
	"github.com/retyc/retyc-desktop/internal/lang"
	"github.com/retyc/retyc-desktop/internal/settings"
	"github.com/retyc/retyc-desktop/internal/transfer"
	"github.com/retyc/retyc-desktop/internal/update"
)

//go:embed frontend
var frontend embed.FS

//go:embed icons/app.png
var appIcon []byte

// UniqueID identifies the agent for its single instance, one per user session:
// a named mutex in the session namespace on Windows, the bundle identifier on
// macOS, the application ID on Linux.
const UniqueID = "com.retyc.desktop"

// viewEvent carries the View to the page.
const viewEvent = "retyc:view"

// sendStopTimeout bounds the wait for a cancelled send, which deletes what it
// sent (10 seconds at most in the core).
const sendStopTimeout = 12 * time.Second

// downloadStopTimeout bounds the wait for a cancelled download, which removes
// the file in progress.
const downloadStopTimeout = 5 * time.Second

// raiseGap is the least time between two raises of the window for paths to
// send: Windows starts one process per item selected.
const raiseGap = 2 * time.Second

// The sizes of the window: the small screens, the settings, the transfer and the
// lists of transfers.
const (
	winWidth, winHeight           = 440, 600
	settingsWidth, settingsHeight = 620, 760
	transferWidth, transferHeight = 560, 660
	listWidth, listHeight         = 560, 820
)

// Config configures Run.
type Config struct {
	// Agent is the state machine the interface follows; Run starts it.
	Agent *agent.Agent
	// StartHidden is the launch at session start: the window opens only
	// when the agent needs the user. Any other launch opens it at once.
	StartHidden bool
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
	// Updates looks for a newer release; Run runs it.
	Updates *update.Checker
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
	// Restarting tells whether the agent quits for the program that an upgrade
	// installed, which then starts (Linux).
	Restarting func(restarting bool)
	// Listening tells the launches to come that the agent takes what they give.
	Listening func()
	// Stopped runs last, where Run ends the process itself (macOS).
	Stopped func()
	// ApplyExplorerMenu adds « Envoyer avec Retyc » to the menu of Explorer,
	// or removes it.
	ApplyExplorerMenu func(enabled bool) error
	// LogsDir is the directory « Ouvrir le dossier des journaux » opens.
	LogsDir string
	// WebViewDir is the user data directory of the WebView2 (Windows).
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
	tray     *application.SystemTray
	menu     *application.Menu
	notifier *notifier
	platform platformState

	// items are the menu items by MenuEntry ID.
	items map[string]*application.MenuItem

	mu sync.Mutex
	// win is the window, nil while there is none; creating is set while
	// showWindow makes it, and idle releases it once hidden.
	win      *window
	creating bool
	idle     *time.Timer
	last     agent.Status
	overlay  Overlay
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
	// making is set while the window is being made, and failed when it could
	// not be (guardWebview).
	making, failed atomic.Bool
	// quitting stops the updates of the interface, which Wails is taking
	// down, while the agent stops.
	quitting atomic.Bool
	// stopping is set while quitAgent waits for the agent.
	stopping atomic.Bool
	// stopUpdates ends the checks for a newer release.
	stopUpdates context.CancelFunc
}

// windowSize is a width and a height.
type windowSize struct{ width, height int }

// sizeOf returns the size of the window for a screen (View.Screen).
func sizeOf(screen string) windowSize {
	switch screen {
	case "settings":
		return windowSize{settingsWidth, settingsHeight}
	case "transfer":
		return windowSize{transferWidth, transferHeight}
	case "sent", "received":
		return windowSize{listWidth, listHeight}
	}

	return windowSize{winWidth, winHeight}
}

// Run runs the interface until the user quits. On macOS it then ends the process
// itself, and only returns an error.
func Run(cfg Config) error {
	a := &App{
		cfg:  cfg,
		size: windowSize{winWidth, winHeight},
		// Named for the linter: macOS does not read it.
		platform: platformState{},
	}
	a.notifier = a.newNotifier()
	options := application.Options{
		Name:        "Retyc",
		Description: "Retyc Desktop",
		Icon:        appIcon,
		Logger:      cfg.Logger,
		LogLevel:    WailsLogLevel,
		Services: []application.Service{
			application.NewService(&Bridge{a: a}),
			application.NewService(a.notifier),
		},
		Assets:     application.AssetOptions{Handler: application.AssetFileServerFS(sub(frontend, "frontend"))},
		OnShutdown: a.shutdown,
	}
	a.platformOptions(&options)
	a.guardWebview(&options)
	a.app = application.New(options)

	a.buildTray()
	a.listenPlatform()
	cfg.Agent.Subscribe(a.onStatus)
	cfg.Transfers.Listen(a.onTransfer)
	cfg.Sent.Listen(a.onSent)
	cfg.Received.Listen(a.onReceived)
	cfg.Updates.Listen(a.onUpdate)
	var updates context.Context
	updates, a.stopUpdates = context.WithCancel(context.Background())
	defer a.stopUpdates()
	a.app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		cfg.Listening()
		if cfg.Send {
			a.send(cfg.SendPaths)
		}
		if !cfg.StartHidden {
			// Started by the user: the window shows the agent settling.
			application.InvokeAsync(a.showWindow)
		}
		a.platformStarted()
		go a.start()
		go cfg.Updates.Run(updates)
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
// login, problem). At session start, a stored session resumes without a
// window.
func (a *App) start() {
	a.cfg.Agent.Start()
	a.mu.Lock()
	a.started = true
	st := a.last
	a.mu.Unlock()
	if st.State == agent.Disconnected || st.State == agent.Error {
		application.InvokeAsync(a.showWindow)
	}
}

// buildTray creates the tray icon and its menu, from MenuEntries (the menu
// Windows shows is made from them too, see setupTray there).
func (a *App) buildTray() {
	a.menu = a.app.NewMenu()
	a.items = map[string]*application.MenuItem{}
	for _, e := range MenuEntries(a.last, transfer.Snapshot{}, "") {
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
	a.setupTray()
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
	case MenuIDOpenRetyc:
		go a.openRetyc()
	case MenuIDUpdate:
		go a.openURL(a.cfg.Updates.Page())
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

// onTrayClick shows the window (the transfer, if any): a click of the icon, Enter
// on it, a second launch.
func (a *App) onTrayClick() {
	tr, download := a.cfg.Transfers.Snapshot(), a.cfg.Received.Snapshot().Download
	a.mu.Lock()
	if a.overlay == NoOverlay {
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
	a.loadScreen(TransferOverlay)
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
		application.InvokeAsync(a.emitView)
	}
}

// emitView sends the view to the page, without resizing the window. Main thread.
func (a *App) emitView() { a.app.Event.Emit(viewEvent, a.view()) }

// loadScreen reads what the screen o needs from the server, once logged in.
func (a *App) loadScreen(o Overlay) {
	switch o {
	case TransferOverlay:
		a.cfg.Transfers.LoadLimits()
		a.cfg.Transfers.LoadMembers()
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
		application.InvokeAsync(a.emitView)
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
		application.InvokeAsync(a.emitView)
	default:
		application.InvokeAsync(a.refresh) // the unlock screen has another size
	}
}

// onUpdate follows the newer release available, version, "" for none; tell is set
// for one the user was not told of.
func (a *App) onUpdate(version string, tell bool) {
	if a.quitting.Load() {
		return
	}
	application.InvokeAsync(a.refresh)
	if tell {
		a.notifier.notify(UpdateNotice(version))
	}
}

// unlocksReceived reports whether the screen asks for the passphrase of the key.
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
			r.StartDownload(o.ID, downloadsDir())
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

// copyText puts text, a link or a passphrase, in the clipboard. A passphrase
// stays out of its history and of the other devices of the user, where the system
// has a mark for that (marksSecrets).
func (a *App) copyText(text string, what Copied) {
	if text == "" {
		return
	}
	set := a.app.Clipboard.SetText
	if what == PassphraseCopied && marksSecrets {
		set = setSecretText
	}
	if !set(text) {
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
	stale, replaced := a.staleFileManager(), a.programReplaced()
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
	if a.trayMissing() {
		v = WithoutTray(v, a.last)
	}
	// One at a time: the window has no room for more. The newer release comes
	// last, for the menu of the icon offers it too.
	switch {
	case replaced && !a.busy():
		v = WithRestart(v)
	case stale != "":
		v = WithStaleFileManager(v, stale)
	default:
		v = WithUpdate(v, a.cfg.Updates.Latest())
	}
	v.Draft = a.cfg.Transfers.Snapshot().Draft
	v.Seq, v.Lang = a.viewSeq, lang.Current().Tag()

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
		a.nameTrayIcon(badge)
		a.tray.SetIcon(trayIcons[badge])
	}

	for _, e := range MenuEntries(st, a.cfg.Transfers.Snapshot(), a.cfg.Updates.Latest()) {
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

// fit gives the window, if any, the size of the screen of v. Main thread.
func (a *App) fit(v View) {
	size := a.bounded(sizeOf(v.Screen))
	a.mu.Lock()
	w := a.win
	resize := w != nil && size != a.size
	if resize {
		a.size = size
	}
	a.mu.Unlock()
	if resize {
		w.SetSize(size.width, size.height)
		w.Center()
	}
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

// stopToLeave cancels the transfer being sent, if any, and reports whether the
// agent may log out or quit now. When the cancellation is not over, it shows
// uncleaned, which asks.
func (a *App) stopToLeave(uncleaned Overlay) bool {
	if !a.sending() {
		return true
	}
	a.setOverlay(TransferOverlay)
	result := a.stopSending()
	if result == transfer.StillStopping {
		a.setOverlay(uncleaned)
	}

	return result == transfer.Stopped
}

// logout logs out, once the transfer being sent is cancelled (the user agreed to
// it, ConfirmLogout says it).
func (a *App) logout() {
	if a.stopToLeave(LogoutUncleaned) {
		a.logoutAgent()
	}
}

// logoutAgent is logout once no transfer is to be waited for.
func (a *App) logoutAgent() {
	a.setOverlay(NoOverlay)
	a.stopDownload()
	if err := a.cfg.Agent.Logout(); err != nil {
		a.cfg.Logf("ui: logout did not complete")
	}
	application.InvokeAsync(a.refresh)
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

// quitConfirmed quits, once the user agreed to it and to what the transfer loses.
func (a *App) quitConfirmed() {
	if a.stopToLeave(QuitUncleaned) {
		a.quitAgent()
	}
}

// quitAgent is quit once no transfer is to be waited for.
func (a *App) quitAgent() {
	if !a.stopping.CompareAndSwap(false, true) {
		return // a second « Quitter »: the first one is on its way
	}
	a.cfg.Quitting(true)
	a.stopDownload()
	a.cfg.Agent.Close()
	a.quitting.Store(true)
	a.app.Quit()
}

// busy reports whether quitting now, without a question, would lose something of
// a transfer.
func (a *App) busy() bool {
	return LosesTransfer(a.cfg.Transfers.Snapshot()) || a.cfg.Received.Snapshot().Downloading()
}

// restart quits for the program that took the place of this one. Not while a
// transfer runs, which may have started since the button was drawn.
func (a *App) restart() {
	if a.busy() {
		application.InvokeAsync(a.refresh)

		return
	}
	a.cfg.Restarting(true)
	a.quitAgent()
	if !a.quitting.Load() {
		a.cfg.Restarting(false)
	}
}

// openURL opens a web page in the default browser.
func (a *App) openURL(url string) {
	if url == "" {
		return
	}
	if err := a.browse(url); err != nil {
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
			a.quitAgent()
		default:
			a.quitConfirmed()
		}
	case ActQuitSent:
		a.quitConfirmed()
	case ActQuitConfirm:
		if !a.asksAboutTransfers() { // one may have started meanwhile
			a.quitConfirmed()
		}
	case ActQuitDownloading:
		if AsksToQuit(a.cfg.Transfers.Snapshot()) {
			a.setOverlay(ConfirmQuitTransfer) // files came to be sent meanwhile
		} else {
			a.quitConfirmed()
		}
	case ActLogoutUncleaned:
		if sent {
			a.setOverlay(TransferOverlay)
		} else {
			a.logoutAgent()
		}
	default:
		return false
	}

	return true
}

// overlayAction runs an action of the logout and settings screens, or a restart.
func (a *App) overlayAction(id string) {
	switch id {
	case ActRestart:
		a.restart()
	case ActRestartFiles:
		a.restartFileManager()
	case ActLogoutConfirm:
		a.logout()
	case ActLogoutCancel, ActCancel:
		a.closeOverlay()
	case ActOpenLogs:
		a.explore(a.cfg.LogsDir)
	}
}

// shutdown runs when the application quits: the agent stops, if the exit did not
// do it already.
func (a *App) shutdown() {
	asked := a.quitting.Swap(true)
	a.stopUpdates()
	a.cfg.Quitting(true)
	if !asked {
		// Not through quitAgent, which comes after the send stopped or after
		// the user chose not to wait for it.
		a.cfg.Received.Cancel() // both end meanwhile
		a.stopSending()
		a.stopDownload()
	}
	a.cfg.Agent.Close()
}
