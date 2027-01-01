//go:build windows

package ui

import (
	"context"
	_ "embed"
	"errors"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"golang.org/x/sys/windows"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/retyc/retyc-desktop/internal/autostart"
	"github.com/retyc/retyc-desktop/internal/handover"
	"github.com/retyc/retyc-desktop/internal/transfer"
)

var (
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

// platformOptions sets the options of Wails that are for Windows.
func (a *App) platformOptions(o *application.Options) {
	o.Windows = application.WindowsOptions{
		DisableQuitOnLastWindowClosed: true,
		WebviewUserDataPath:           a.cfg.WebViewDir,
		WndProcInterceptor:            a.intercept,
	}
	o.SingleInstance = &application.SingleInstanceOptions{
		UniqueID: UniqueID,
		OnSecondInstanceLaunch: func(d application.SecondInstanceData) {
			// Wails holds its window messages back until this returns: it must
			// not wait for the main thread.
			if len(d.Args) > handover.MaxArgs {
				a.cfg.Logf("ui: a launch with too many arguments is ignored")

				return
			}
			// Paths of the network (\\server\share) are taken as the others:
			// Explorer gives them here when the user sends a file of a share,
			// and nothing tells them from the ones another process of the
			// session would forge. Such a process is outside the threat model
			// (spec § 8.3), and can reach that server by itself.
			options, paths, send := transfer.SplitArgs(d.Args, d.WorkingDir)
			switch {
			case send:
				a.send(paths)
			case !autostart.Requested(options):
				a.onTrayClick()
			}
		},
	}
}

// bounded returns size, which counts the title bar, within what the taskbar
// leaves of the screen: the page scrolls, and its buttons stay visible.
func (a *App) bounded(size windowSize) windowSize {
	if s := a.app.Screen.GetPrimary(); s != nil && s.WorkArea.Height > 0 {
		size.height = min(size.height, s.WorkArea.Height)
	}

	return size
}

// listenPlatform checks what the other launches give, which comes through the
// single instance of Wails.
func (a *App) listenPlatform() {
	if err := handover.GuardMessages(UniqueID); err != nil {
		a.cfg.Logf("ui: the messages of other launches are not checked: %v", err)
	}
}

// platformStarted runs once Wails has started. It does not block.
func (a *App) platformStarted() {
	go promoteTrayIcon(a.cfg.Logf)
	go a.reapplyTrayIcon()
}

// setupTray completes buildTray. A click shows the window. The menu is opened by trayMenu
// (winmsg_windows.go) on WM_CONTEXTMENU; the WM_RBUTTONUP the shell may also
// send must not open the one of Wails as well.
func (a *App) setupTray() {
	a.tray.OnClick(a.onTrayClick)
	a.tray.OnRightClick(func() {})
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

// openDrive opens Explorer on the drive.
func (a *App) openDrive() {
	a.explore(a.cfg.Agent.Status().Drive + `\`)
}

// explore opens Explorer on dir.
func (a *App) explore(dir string) {
	if dir == `\` || dir == "" {
		return
	}
	// By its path: a name is looked for in PATH, which others may change.
	windir, err := windows.GetSystemWindowsDirectory()
	if err == nil {
		// explorer.exe exits with 1 even when it opened the folder.
		//nolint:gosec // G204: the drive letter the mount chose, or the agent's own folder
		err = exec.CommandContext(context.Background(), filepath.Join(windir, "explorer.exe"), dir).Start()
	}
	if err != nil {
		a.cfg.Logf("ui: opening Explorer failed")
	}
}

// browse opens url in the default browser as Wails does, but with the path of
// rundll32.exe, which Wails looks for in PATH.
func (a *App) browse(url string) error {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}

	//nolint:gosec // G204: a page of the service, given as data
	cmd := exec.CommandContext(context.Background(), filepath.Join(system, "rundll32.exe"),
		"url.dll,FileProtocolHandler", url)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()

	return nil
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

// anyFile makes the picker d take every file.
func anyFile(d *application.OpenFileDialogStruct) *application.OpenFileDialogStruct {
	return d.AddFilter(PickAllFiles.String(), "*.*")
}

// documentsDir returns the documents of the user, "" when there are none.
func documentsDir() string { return knownFolder(windows.FOLDERID_Documents) }

// downloadsDir returns the downloads of the user, "" when there are none.
func downloadsDir() string { return knownFolder(windows.FOLDERID_Downloads) }

// homeDir returns the profile of the user, "" when there is none.
func homeDir() string { return knownFolder(windows.FOLDERID_Profile) }

// knownFolder returns a folder of the user, wherever it was moved (OneDrive),
// "" when there is none.
func knownFolder(id *windows.KNOWNFOLDERID) string {
	dir, err := windows.KnownFolderPath(id, windows.KF_FLAG_DEFAULT)
	if err != nil {
		return ""
	}

	return dir
}

// driveInUse reports whether a volume uses the letter of drive ("R:").
func driveInUse(drive string) bool {
	used, err := windows.GetLogicalDrives()
	if err != nil {
		return false
	}

	return used&(1<<(drive[0]-'A')) != 0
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
