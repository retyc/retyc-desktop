//go:build windows

package ui

import (
	"bytes"
	"errors"
	"io"
	"log"
	"os"

	"golang.org/x/sys/windows"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Wails ends the process when the WebView2 of a new window does not start (its
// runtime being updated, its data folder unusable): the drive would go with it,
// and the files still open. The window is made while the agent runs, so such a
// failure must only cost the window.
//
// Wails has no option for it. It reports the failure to ErrorHandler, or, for
// the WebView2 itself, to the standard logger only (globalErrorHandler of its
// package edge), and calls os.Exit right after. A panic there leaves before
// that call; InvokeSync, which runs the creation, recovers it and gives it to
// PanicHandler.

// webviewError is the panic that stops the creation of a window.
type webviewError struct{ reason string }

func (f *webviewError) Error() string { return "webview: " + f.reason }

// webviewLog is the output of the standard logger, which only Wails uses.
type webviewLog struct{ next io.Writer }

// Write panics on the message that comes before the exit.
func (l webviewLog) Write(p []byte) (int, error) {
	if _, reason, found := bytes.Cut(p, []byte(webviewErrorMark)); found {
		panic(&webviewError{string(bytes.TrimSpace(reason))})
	}

	return l.next.Write(p)
}

// guardWebview sets what keeps the agent running when a window cannot be made.
func (a *App) guardWebview(o *application.Options) {
	log.SetOutput(webviewLog{os.Stderr})
	o.ErrorHandler = func(err error) {
		if _, fatal := errors.AsType[*application.FatalError](err); fatal && a.making.Load() {
			panic(&webviewError{err.Error()})
		}
		a.cfg.Logger.Error(err.Error())
	}
	o.PanicHandler = func(d *application.PanicDetails) {
		if failure, ok := errors.AsType[*webviewError](d.Error); ok {
			a.cfg.Logf("ui: the window could not be made: %s", failure.reason)
			a.failed.Store(true)

			return
		}
		// As Wails does without a handler.
		a.cfg.Logger.Error("panic error: " + d.Error.Error() + "\n" + d.StackTrace)
		os.Exit(1)
	}
}

// discard removes what is left of a window that could not be made. Main thread.
func (a *App) discard(w *window) {
	if hwnd := w.NativeWindow(); hwnd != nil {
		_, _, err := procDestroyWindow.Call(uintptr(hwnd))
		_ = err
	}
	a.app.Window.Remove(w.ID())
}

var procDestroyWindow = windows.NewLazySystemDLL("user32.dll").NewProc("DestroyWindow")
