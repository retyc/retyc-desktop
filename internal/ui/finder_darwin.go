package ui

import (
	"path/filepath"
	"runtime"

	"github.com/ebitengine/purego/objc"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// finderMessage is the NSMessage of « Envoyer avec Retyc », the service that
// packaging/macos/Info.plist declares: the Finder calls the method of that name
// with the selection, and starts the application first when it does not run.
const finderMessage = "sendFiles:userData:error:"

// serveFinder answers the service of the Finder. The system gives it the whole
// selection at once.
func (a *App) serveFinder() {
	class, err := objc.RegisterClass("RetycFinderService", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{{
		Cmd: objc.RegisterName(finderMessage),
		Fn: func(_ objc.ID, _ objc.SEL, pasteboard, _, _ objc.ID) {
			if paths := pastedFiles(pasteboard); len(paths) > 0 {
				a.send(paths)
			}
		},
	}})
	if err != nil {
		a.cfg.Logf("ui: the service of the Finder is not available")

		return
	}
	application.InvokeSync(func() {
		// Never released: the application only borrows its provider.
		provider := objc.ID(class).Send(objc.RegisterName("new"))
		app := objc.ID(objc.GetClass("NSApplication")).Send(objc.RegisterName("sharedApplication"))
		app.Send(objc.RegisterName("setServicesProvider:"), provider)
	})
}

// pastedFiles returns the paths of the files of an NSPasteboard.
func pastedFiles(pasteboard objc.ID) []string {
	// An autorelease pool belongs to its thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(objc.RegisterName("new"))
	defer pool.Send(objc.RegisterName("drain"))

	fileURL := nsString("public.file-url")
	items := pasteboard.Send(objc.RegisterName("pasteboardItems"))
	var paths []string
	for i := range objc.Send[uint](items, objc.RegisterName("count")) {
		text := items.Send(objc.RegisterName("objectAtIndex:"), i).Send(objc.RegisterName("stringForType:"), fileURL)
		if text == 0 {
			continue
		}
		url := objc.ID(objc.GetClass("NSURL")).Send(objc.RegisterName("URLWithString:"), text)
		// It may name the file by its number: path resolves it.
		path := url.Send(objc.RegisterName("path"))
		if path == 0 {
			continue
		}
		// It is decomposed ("e" then its accent), whatever the file is named: the
		// name goes to people on other systems, where it may show badly. The
		// disk takes both.
		path = path.Send(objc.RegisterName("precomposedStringWithCanonicalMapping"))
		if p := objc.Send[string](path, objc.RegisterName("UTF8String")); filepath.IsAbs(p) {
			paths = append(paths, filepath.Clean(p))
		}
	}

	return paths
}

// nsString returns s as an autoreleased NSString.
func nsString(s string) objc.ID {
	return objc.ID(objc.GetClass("NSString")).Send(objc.RegisterName("stringWithUTF8String:"), s)
}
