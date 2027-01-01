//go:build windows || darwin || linux

package ui

import (
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// windowIdle is how long the window stays loaded once hidden. Its web view
// (the WebView2 on Windows) takes several times the memory of the agent: it is
// only worth keeping for a user about to come back.
const windowIdle = 5 * time.Minute

// window is a native window with its web view. It is made when the window is
// first shown, and closed once hidden for windowIdle; the next Show makes
// another one.
type window struct {
	*application.WebviewWindow
	// webReady is set once the page runs: on Windows, Focus dereferences the
	// WebView2, and the window may be shown before it exists.
	webReady atomic.Bool
	// released lets the window close for good, instead of being hidden.
	released atomic.Bool
}

// newWindow creates the window, shown, at size. On Windows, it handles messages
// until the WebView2 exists. Main thread.
func (a *App) newWindow(size windowSize) *window {
	w := &window{}
	w.WebviewWindow = a.app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:                       "main",
		Title:                      "Retyc",
		Width:                      size.width,
		Height:                     size.height,
		DisableResize:              true,
		URL:                        "/",
		InitialPosition:            application.WindowCentered,
		BackgroundColour:           application.NewRGB(245, 247, 251),
		MaximiseButtonState:        application.ButtonHidden,
		DefaultContextMenuDisabled: true,
		// Files dropped on the transfer screen (data-file-drop-target).
		EnableFileDrop: true,
	})
	// Focus needs the web view, which may come after the first Show. That Show
	// may even have come before the native window: Wails then takes the window
	// for shown and never shows it, so it is shown again here.
	w.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
		w.webReady.Store(true)
		application.InvokeAsync(func() {
			if win, shown := a.window(); win == w && shown {
				a.activate(w)
				w.Show()
				w.Focus()
			}
		})
	})
	w.OnWindowEvent(events.Common.WindowFilesDropped, func(e *application.WindowEvent) {
		a.drop(e.Context().DroppedFiles())
	})
	// Closing the window hides it: the agent keeps running behind its tray
	// icon.
	w.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if w.released.Load() {
			return
		}
		e.Cancel()
		application.InvokeAsync(a.hideWindow)
	})

	return w
}

// drop adds the files dropped on the window to the transfer. Wails takes them
// from the page: what it says is only believed when the user can drop files.
func (a *App) drop(paths []string) {
	a.mu.Lock()
	st, overlay, shown := a.last, a.overlay, a.shown
	a.mu.Unlock()
	switch {
	case !shown || !TakesDrop(st, overlay, a.cfg.Transfers.Snapshot()):
		a.cfg.Logf("ui: files dropped outside of a transfer are ignored")
	case len(paths) > MaxDropped:
		a.cfg.Logf("ui: %d files dropped at once are refused", len(paths))
		go a.notifier.notify(TooManyDroppedNotice.String())
	default:
		a.cfg.Transfers.Add(paths)
	}
}

// window returns the window, nil when there is none, and whether it is on
// screen.
func (a *App) window() (*window, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	return a.win, a.shown
}

// attach makes the dialog d modal to the window, if there is one.
func (a *App) attach(d *application.OpenFileDialogStruct) *application.OpenFileDialogStruct {
	if w, _ := a.window(); w != nil {
		return d.AttachToWindow(w.WebviewWindow)
	}

	return d
}

// showWindow brings the window to the front, at the size of its screen, and
// makes it when there is none. Main thread.
func (a *App) showWindow() {
	if a.quitting.Load() {
		return // Wails is taking the windows down: none is made any more
	}
	a.mu.Lock()
	a.shown = true
	if a.idle != nil {
		a.idle.Stop()
	}
	w, creating := a.win, a.creating
	a.creating = w == nil
	a.mu.Unlock()
	if w == nil {
		if !creating {
			a.createWindow()
		}

		return // being created: it shows by itself, with the current view
	}
	v := a.view()
	a.app.Event.Emit(viewEvent, v)
	a.fit(v)
	a.activate(w)
	// Before the native window exists, Show only creates it: the second call
	// shows it. On an existing window the second call does nothing more.
	w.Show()
	w.Show()
	if w.webReady.Load() {
		w.Focus()
	}
}

// createWindow makes the window that showWindow wants. The page asks for the
// view when it loads. Main thread; other work of the main thread may run
// before it returns, showWindow and hideWindow included. When the window cannot
// be made the agent runs on, and the next showWindow tries again.
func (a *App) createWindow() {
	size := a.bounded(sizeOf(a.view().Screen))
	a.failed.Store(false)
	a.making.Store(true)
	w := a.newWindow(size)
	a.making.Store(false)
	failed := a.failed.Load()
	// On Windows, a window closed before its WebView2 exists is gone, without
	// an event.
	if gone := w.NativeWindow() == nil; failed || gone {
		a.discard(w)
		w = nil
	}
	a.mu.Lock()
	a.win, a.size, a.creating = w, size, false
	shown := a.shown
	a.mu.Unlock()
	if w == nil || !shown {
		a.hideWindow() // closed meanwhile, or never made
		if failed {
			go a.notifier.notify(WindowFailedNotice.String())
		}

		return
	}
	a.fit(a.view()) // the screen may have changed meanwhile
}

// hideWindow hides the window, and ends an overlay. The window is released
// later, unless it is shown again. Main thread.
func (a *App) hideWindow() {
	a.mu.Lock()
	a.shown = false
	a.overlay = NoOverlay
	w := a.win
	if w != nil {
		a.releaseLater()
	}
	a.mu.Unlock()
	if w != nil {
		w.Hide()
	}
}

// releaseLater calls releaseWindow in windowIdle. a.mu is held.
func (a *App) releaseLater() {
	if a.idle != nil {
		a.idle.Stop()
	}
	a.idle = time.AfterFunc(windowIdle, func() {
		if !a.quitting.Load() {
			application.InvokeAsync(a.releaseWindow)
		}
	})
}

// releaseWindow closes the window for good when it is still hidden, which ends
// the processes of its web view. Main thread.
func (a *App) releaseWindow() {
	keep := KeepsPage(a.cfg.Transfers.Snapshot())
	a.mu.Lock()
	w := a.win
	switch {
	case w == nil || a.shown || a.quitting.Load():
		a.mu.Unlock()

		return
	case keep:
		a.releaseLater()
		a.mu.Unlock()

		return
	}
	a.win = nil
	a.mu.Unlock()
	w.released.Store(true)
	w.Close()
}
