//go:build windows

package ui

import (
	"context"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Messages, notifications and flags the interceptor uses.
const (
	wmNull            = 0x0000
	wmQueryEndSession = 0x0011
	wmEndSession      = 0x0016
	wmContextMenu     = 0x007B
	// wmTraySystray is the callback message of the Wails tray icon
	// (WM_USER + 1, pkg/application/systemtray_windows.go).
	wmTraySystray = 0x0400 + 1
	// ninKeySelect is the notification of an icon chosen with Enter or
	// Space (NOTIFYICON_VERSION_4: NIN_SELECT | NINF_KEY).
	ninKeySelect = 0x0400 + 1

	mfString    = 0x0000
	mfGrayed    = 0x0001
	mfSeparator = 0x0800

	tpmReturnCmd   = 0x0100
	tpmNoNotify    = 0x0080
	tpmRightButton = 0x0002
	tpmBottomAlign = 0x0020
)

// endSessionTimeout bounds the unmount at the end of the Windows session,
// whatever the drain time of the settings: Windows waits on the reason
// shown, but not forever.
const endSessionTimeout = 30 * time.Second

// keySelectGap is the time within which a second NIN_KEYSELECT is the same
// key press (the shell sends it twice).
const keySelectGap = 500 * time.Millisecond

var (
	user32                       = windows.NewLazySystemDLL("user32.dll")
	procSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	procAllowSetForegroundWindow = user32.NewProc("AllowSetForegroundWindow")
	procAttachThreadInput        = user32.NewProc("AttachThreadInput")
	procShutdownBlockReasonCre   = user32.NewProc("ShutdownBlockReasonCreate")
	procShutdownBlockReasonDes   = user32.NewProc("ShutdownBlockReasonDestroy")
	procCreatePopupMenu          = user32.NewProc("CreatePopupMenu")
	procAppendMenuW              = user32.NewProc("AppendMenuW")
	procTrackPopupMenuEx         = user32.NewProc("TrackPopupMenuEx")
	procDestroyMenu              = user32.NewProc("DestroyMenu")
	procPostMessageW             = user32.NewProc("PostMessageW")
)

// platformState is what the interceptor remembers. The interceptor runs on
// the main thread; the mutex is for the rest.
type platformState struct {
	mu            sync.Mutex
	lastKeySelect time.Time
	loggedKeys    bool
	// blockHwnd is the window that holds the shutdown block reason, 0 when
	// none.
	blockHwnd uintptr
	// ended: the session ended, the agent was closed.
	ended bool
}

// intercept sees every message of the windows of Wails before it does
// (WindowsOptions.WndProcInterceptor), on the main thread.
//
//   - The tray icon used from the keyboard (Win+B, arrows): Enter or Space
//     (NIN_KEYSELECT, sent twice by the shell) does what a click does;
//     a right-click, Shift+F10 or the menu key (WM_CONTEXTMENU, at the
//     cursor or at the icon) opens the menu of trayMenu, not the one of
//     Wails, which does not show on Windows 11 (see trayMenu).
//   - The end of the Windows session: see querySession and endSession.
func (a *App) intercept(hwnd uintptr, msg uint32, wParam, lParam uintptr) (uintptr, bool) {
	switch msg {
	case wmTraySystray:
		switch event := uint32(lParam & 0xffff); event {
		case ninKeySelect:
			a.logKeyboard(event)
			if a.firstKeySelect() {
				go a.onTrayClick()
			}

			return 0, true
		case wmContextMenu:
			x, y := int32(int16(wParam&0xffff)), int32(int16((wParam>>16)&0xffff)) //nolint:gosec // G115: signed words
			a.trayMenu(hwnd, x, y)

			return 0, true
		}
	case wmQueryEndSession:
		a.querySession(hwnd)

		return 1, true
	case wmEndSession:
		ending := wParam != 0
		a.endSession(ending)
		if !ending {
			// Wails quits on any WM_ENDSESSION of its main window: a
			// cancelled end must leave the agent running.
			return 0, true
		}
	}

	return 0, false
}

// logKeyboard logs the first use of the icon from the keyboard, for the
// diagnosis of the tray on a new Windows.
func (a *App) logKeyboard(event uint32) {
	a.platform.mu.Lock()
	first := !a.platform.loggedKeys
	a.platform.loggedKeys = true
	a.platform.mu.Unlock()
	if first {
		a.cfg.Logf("ui: tray icon used from the keyboard (0x%x)", event)
	}
}

// firstKeySelect reports whether a NIN_KEYSELECT is a new key press, not the
// second copy the shell sends.
func (a *App) firstKeySelect() bool {
	a.platform.mu.Lock()
	defer a.platform.mu.Unlock()
	now := time.Now()
	if now.Sub(a.platform.lastKeySelect) < keySelectGap {
		return false
	}
	a.platform.lastKeySelect = now

	return true
}

// trayMenu shows the menu of the icon at (x, y), the anchor the shell gives
// with NOTIFYICON_VERSION_4 (the cursor for a right-click, the icon for the
// keyboard), and runs the item chosen.
//
// The menu of Wails is not used here: it places itself with
// Shell_NotifyIconGetRect, which no longer answers for an icon of the
// overflow flyout once that flyout closed (it closes as the icon's window
// takes the foreground). This menu is a plain popup, owned by the icon's
// window brought to the foreground first, with the WM_NULL that lets it
// close (TrackPopupMenu, Remarks), and returns the command chosen instead
// of posting it.
func (a *App) trayMenu(hwnd uintptr, x, y int32) {
	h, _, _ := procCreatePopupMenu.Call()
	if h == 0 {
		return
	}
	defer func() { _, _, err := procDestroyMenu.Call(h); _ = err }()
	ids := map[uintptr]string{}
	for i, e := range MenuEntries(a.cfg.Agent.Status(), a.cfg.Transfers.Snapshot()) {
		switch {
		case e.Hidden:
			continue
		case e.Separator:
			_, _, err := procAppendMenuW.Call(h, mfSeparator, 0, 0)
			_ = err

			continue
		}
		label, err := windows.UTF16PtrFromString(e.Label)
		if err != nil {
			continue
		}
		flags := uintptr(mfString)
		if !e.Enabled {
			flags |= mfGrayed
		}
		id := uintptr(i + 1)
		ids[id] = e.ID
		_, _, err = procAppendMenuW.Call(h, flags, id, uintptr(unsafe.Pointer(label))) //nolint:gosec // G103: Win32 call
		_ = err
	}
	forceForeground(hwnd)
	cmd, _, _ := procTrackPopupMenuEx.Call(h, tpmReturnCmd|tpmNoNotify|tpmRightButton|tpmBottomAlign,
		uintptr(x), uintptr(y), hwnd, 0) //nolint:gosec // G115: screen coordinates
	_, _, err := procPostMessageW.Call(hwnd, wmNull, 0, 0)
	_ = err
	if id, ok := ids[cmd]; ok && id != MenuIDStatus {
		go a.menuAction(id)
	}
}

// querySession answers that the session may end: the agent is not closed
// here (the end may still be cancelled), but while a drive is mounted or a
// transfer sent a reason is shown, so that Windows waits for WM_ENDSESSION's
// unmount, or for the send to be cancelled.
func (a *App) querySession(hwnd uintptr) {
	text := ShutdownReason.String()
	if a.cfg.Agent.Status().Drive == "" {
		if !a.sending() {
			return
		}
		text = ShutdownReasonSending.String()
	}
	a.platform.mu.Lock()
	defer a.platform.mu.Unlock()
	if a.platform.blockHwnd != 0 {
		return
	}
	reason, err := windows.UTF16PtrFromString(text)
	if err != nil {
		return
	}
	if r, _, _ := procShutdownBlockReasonCre.Call(hwnd, uintptr(unsafe.Pointer(reason))); r != 0 { //nolint:gosec // G103
		a.platform.blockHwnd = hwnd
	}
}

// endSession follows WM_ENDSESSION: when the session ends, the files still
// open are sent and the drive unmounted, within endSessionTimeout; when the
// end was cancelled, the reason is withdrawn and the agent runs on.
func (a *App) endSession(ending bool) {
	a.platform.mu.Lock()
	hwnd := a.platform.blockHwnd
	a.platform.blockHwnd = 0
	already := a.platform.ended
	if ending {
		a.platform.ended = true
	}
	a.platform.mu.Unlock()
	defer func() {
		if hwnd != 0 {
			_, _, err := procShutdownBlockReasonDes.Call(hwnd)
			_ = err
		}
	}()
	if !ending || already {
		return
	}
	a.quitting.Store(true)
	a.cfg.Logf("ui: session ending, unmounting")
	ctx, cancel := context.WithTimeout(context.Background(), endSessionTimeout)
	defer cancel()
	a.cfg.Received.Cancel() // both end meanwhile
	a.stopSending()
	a.stopDownload()
	if err := a.cfg.Agent.Close(ctx); err != nil {
		a.cfg.Logf("ui: unmount at the end of the session did not complete")
	}
}

// AllowForeground lets the agent that already runs take the foreground: only
// the process the user just started may give that right. Call it before Run,
// which hands over to that agent.
func AllowForeground() {
	const anyProcess = 0xFFFFFFFF // ASFW_ANY
	_, _, err := procAllowSetForegroundWindow.Call(anyProcess)
	_ = err
}

// forceForeground brings hwnd to the foreground, joining the input of the
// thread in the foreground (the taskbar) when Windows refuses it otherwise,
// so that the popup of trayMenu closes when the user clicks elsewhere.
func forceForeground(hwnd uintptr) {
	fg := windows.GetForegroundWindow()
	if uintptr(fg) == hwnd {
		return
	}
	cur := windows.GetCurrentThreadId()
	fgThread, _ := windows.GetWindowThreadProcessId(fg, nil)
	if fgThread != 0 && fgThread != cur {
		_, _, err := procAttachThreadInput.Call(uintptr(cur), uintptr(fgThread), 1)
		_ = err
		defer func() { _, _, err := procAttachThreadInput.Call(uintptr(cur), uintptr(fgThread), 0); _ = err }()
	}
	_, _, err := procSetForegroundWindow.Call(hwnd)
	_ = err
}
