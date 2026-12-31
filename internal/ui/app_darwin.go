//go:build darwin

package ui

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/retyc/retyc-desktop/internal/transfer"
)

// trayIcons are the tray icons by status dot. Provisional: the dots only exist
// as .ico so far, every status shows the icon of the application until
// scripts/make-icons.sh makes them as PNG too.
var trayIcons = map[TrayBadge][]byte{
	BadgeOK:      appIcon,
	BadgeWarn:    appIcon,
	BadgeOff:     appIcon,
	BadgeOffline: appIcon,
	BadgeError:   appIcon,
}

// platformState is what the platform remembers: nothing on macOS.
type platformState struct{}

// platformOptions sets the options of Wails that are for macOS: an agent
// without a Dock icon, which outlives its window.
func (a *App) platformOptions(o *application.Options) {
	o.Mac = application.MacOptions{
		ActivationPolicy: application.ActivationPolicyAccessory,
		ApplicationShouldTerminateAfterLastWindowClosed: false,
	}
}

// platformStarted has nothing to do on macOS.
func (a *App) platformStarted() {}

// setupTray has nothing to add to buildTray: Wails opens the menu itself on a
// right-click.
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
