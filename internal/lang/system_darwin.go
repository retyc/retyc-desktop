package lang

import (
	"runtime"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// preferred returns the first of the preferred languages of the user, or the one
// chosen for Retyc alone in the System Settings.
func preferred() []string {
	const foundation = "/System/Library/Frameworks/Foundation.framework/Foundation"
	// It runs before Wails loads the frameworks.
	if _, err := purego.Dlopen(foundation, purego.RTLD_NOW|purego.RTLD_GLOBAL); err != nil {
		return nil
	}
	// An autorelease pool belongs to its thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(objc.RegisterName("new"))
	defer pool.Send(objc.RegisterName("drain"))

	// A message to nil answers nil.
	tag := objc.ID(objc.GetClass("NSLocale")).Send(objc.RegisterName("preferredLanguages")).
		Send(objc.RegisterName("firstObject"))
	if tag == 0 {
		return nil
	}

	return []string{objc.Send[string](tag, objc.RegisterName("UTF8String"))}
}
