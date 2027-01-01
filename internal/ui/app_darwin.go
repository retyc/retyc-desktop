package ui

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/retyc/retyc-desktop/internal/lang"
	"github.com/retyc/retyc-desktop/internal/transfer"
)

// platformState is what the platform remembers: nothing on macOS.
type platformState struct{}

// platformOptions sets the options of Wails that are for macOS: an agent
// without a Dock icon, which outlives its window.
//
// There is no ShouldQuit: Wails also asks it at the end of the session, which
// must not wait for a question. « Quitter » and ⌘Q ask theirs before (a.quit).
func (a *App) platformOptions(o *application.Options) {
	o.Mac = application.MacOptions{
		ActivationPolicy: application.ActivationPolicyAccessory,
		ApplicationShouldTerminateAfterLastWindowClosed: false,
	}
	// The process ends right after, in AppKit: Run never returns.
	o.PostShutdown = a.cfg.Stopped
}

// AllowForeground has nothing to allow on macOS.
func AllowForeground() {}

// titleBarHeight is the height of the title bar of a window, which its size
// leaves out.
const titleBarHeight = 28

// bounded returns size within what the menu bar and the Dock leave of the
// screen: the page scrolls, and its buttons stay visible.
func (a *App) bounded(size windowSize) windowSize {
	if s := a.app.Screen.GetPrimary(); s != nil && s.WorkArea.Height > titleBarHeight {
		size.height = min(size.height, s.WorkArea.Height-titleBarHeight)
	}

	return size
}

// listenPlatform takes what the other launches give, through LaunchServices:
// the application opened again, or with files, one event for each. It comes
// before Run: files that start the agent come before it has started.
func (a *App) listenPlatform() {
	on := a.app.Event
	on.RegisterApplicationEventHook(events.Mac.ApplicationShouldHandleReopen, func(e *application.ApplicationEvent) {
		e.Cancel() // Wails would show the window by itself
		a.onTrayClick()
	})
	on.OnApplicationEvent(events.Common.ApplicationOpenedWithFile, func(e *application.ApplicationEvent) {
		if path := e.Context().Filename(); filepath.IsAbs(path) {
			a.send([]string{filepath.Clean(path)})
		}
	})
	a.app.Menu.Set(a.shortcuts())
}

// shortcuts returns the menu of the application. An agent without a Dock icon
// does not show it, but its keyboard shortcuts only work with it: the ones of
// the text go to the page.
func (a *App) shortcuts() *application.Menu {
	menu := a.app.NewMenu()
	own := menu.AddSubmenu("Retyc")
	own.Add(MenuSettings.String()).SetAccelerator("CmdOrCtrl+,").OnClick(func(*application.Context) {
		a.menuAction(MenuIDSettings)
	})
	own.Add(lang.Say("Masquer Retyc", "Hide Retyc")).SetAccelerator("CmdOrCtrl+h").SetRole(application.Hide)
	own.AddSeparator()
	own.Add(lang.Say("Quitter Retyc", "Quit Retyc")).SetAccelerator("CmdOrCtrl+q").OnClick(func(*application.Context) {
		a.menuAction(MenuIDQuit)
	})
	menu.AddSubmenu(lang.Say("Fichier", "File")).
		Add(lang.Say("Fermer la fenêtre", "Close Window")).SetAccelerator("CmdOrCtrl+w").
		OnClick(func(*application.Context) { application.InvokeAsync(a.hideWindow) })
	edit := menu.AddSubmenu(lang.Say("Édition", "Edit"))
	for _, item := range []struct {
		label, keys string
		role        application.Role
	}{
		{lang.Say("Annuler", "Undo"), "CmdOrCtrl+z", application.Undo},
		{lang.Say("Rétablir", "Redo"), "CmdOrCtrl+Shift+z", application.Redo},
		{lang.Say("Couper", "Cut"), "CmdOrCtrl+x", application.Cut},
		{lang.Say("Copier", "Copy"), "CmdOrCtrl+c", application.Copy},
		{lang.Say("Coller", "Paste"), "CmdOrCtrl+v", application.Paste},
		{lang.Say("Tout sélectionner", "Select All"), "CmdOrCtrl+a", application.SelectAll},
	} {
		edit.Add(item.label).SetAccelerator(item.keys).SetRole(item.role)
	}

	return menu
}

// platformStarted runs once Wails has started. It does not block.
func (a *App) platformStarted() {
	go a.serveFinder()
	go a.notifier.authorize()
}

// setupTray adds nothing to buildTray: without a click handler, a click opens
// the menu, as the other icons of the menu bar do. The window is one of its
// items. On macOS 14, a menu opened by a right-click leaves the agent unable to
// take the keyboard, and the next click is lost: a left click has to open it.
func (a *App) setupTray() {}

// guardWebview has nothing to set: the failure it guards against on Windows is
// one of the WebView2.
func (a *App) guardWebview(*application.Options) {}

// discard forgets a window that could not be made. Main thread.
func (a *App) discard(w *window) { a.app.Window.Remove(w.ID()) }

// openDrive does nothing: there is no drive on macOS.
func (a *App) openDrive() {}

// explore opens the Finder on dir, a folder of the agent or of the user, never
// one a sender named.
func (a *App) explore(dir string) {
	if !filepath.IsAbs(dir) {
		return
	}
	//nolint:gosec // G204: a folder of the agent or of the user
	if err := exec.CommandContext(context.Background(), "/usr/bin/open", dir).Run(); err != nil {
		a.cfg.Logf("ui: opening the Finder failed")
	}
}

// browse opens url in the default browser.
func (a *App) browse(url string) error { return a.app.Browser.OpenURL(url) }

// openFolder shows dir, whose name comes from a sender, in the Finder: -R
// selects it in its parent, where opening it would launch a folder named as an
// application (x.app). An absolute path cannot be read as an option. When it is
// gone its parent, which the user chose, is opened.
func (a *App) openFolder(dir string) {
	if found := transfer.FirstFolder(dir, filepath.Dir(dir)); found != dir {
		a.explore(found)

		return
	}
	if !filepath.IsAbs(dir) {
		return
	}
	//nolint:gosec // G204: an absolute path, only shown
	if err := exec.CommandContext(context.Background(), "/usr/bin/open", "-R", dir).Run(); err != nil {
		a.cfg.Logf("ui: opening the downloaded folder failed")

		return
	}
	// -R leaves the Finder behind the window of the agent.
	if err := exec.CommandContext(context.Background(), "/usr/bin/open", "-b", "com.apple.finder").Run(); err != nil {
		a.cfg.Logf("ui: showing the Finder failed")
	}
}

// anyFile leaves the picker d without a filter, which takes every file: Wails
// reads "*.*" as the extension "*" on macOS, which no file has.
func anyFile(d *application.OpenFileDialogStruct) *application.OpenFileDialogStruct { return d }

// documentsDir returns the documents of the user, "" when unknown.
func documentsDir() string { return inHome("Documents") }

// downloadsDir returns the downloads of the user, "" when unknown.
func downloadsDir() string { return inHome("Downloads") }

// homeDir returns the home directory of the user, "" when unknown.
func homeDir() string { return inHome("") }

// inHome returns the folder name of the home directory, "" when unknown.
func inHome(name string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}

	return filepath.Join(home, name)
}

// driveInUse reports whether a volume uses the letter of a drive: macOS has
// none.
func driveInUse(string) bool { return false }

// authorize asks the user for the notifications, once (macOS). It waits for the
// answer.
func (n *notifier) authorize() {
	if !n.ok.Load() {
		return
	}
	if allowed, err := n.ns.RequestNotificationAuthorization(); err != nil || !allowed {
		n.logf("ui: notifications not allowed")
	}
}

// trayMissing reports whether the desktop shows no icon: it always does here.
func (a *App) trayMissing() bool { return false }

// nameTrayIcon has nothing to do: the system takes the image.
func (a *App) nameTrayIcon(TrayBadge) bool { return true }

// programReplaced reports false: the installer closes the agent, and macOS starts
// the new one.
func (a *App) programReplaced() bool { return false }

// restartFileManager has nothing to do, see staleFileManager.
func (a *App) restartFileManager() {}

// staleFileManager returns "": the menu of the files needs no restart here.
func (a *App) staleFileManager() string { return "" }

// activate has nothing to give a window that comes to the front.
func (a *App) activate(*window) {}
