package ui

import (
	"runtime"

	"github.com/ebitengine/purego/objc"
)

// setSecretText puts text in the clipboard, and reports whether it did. The
// type of nspasteboard.org asks the clipboard managers not to keep it; the
// option keeps it on this Mac, out of the universal clipboard.
func setSecretText(text string) bool {
	// An autorelease pool belongs to its thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(objc.RegisterName("new"))
	defer pool.Send(objc.RegisterName("drain"))

	const currentHostOnly uint = 1 // NSPasteboardContentsCurrentHostOnly
	pasteboard := objc.ID(objc.GetClass("NSPasteboard")).Send(objc.RegisterName("generalPasteboard"))
	pasteboard.Send(objc.RegisterName("prepareForNewContentsWithOptions:"), currentHostOnly)
	set := objc.RegisterName("setString:forType:")
	// Marked first: without the mark, nothing is copied.
	return objc.Send[bool](pasteboard, set, nsString(""), nsString("org.nspasteboard.ConcealedType")) &&
		objc.Send[bool](pasteboard, set, nsString(text), nsString("public.utf8-plain-text"))
}
