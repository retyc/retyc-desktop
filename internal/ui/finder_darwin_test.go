package ui

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

func TestPastedFiles(t *testing.T) {
	const appKit = "/System/Library/Frameworks/AppKit.framework/AppKit"
	if _, err := purego.Dlopen(appKit, purego.RTLD_NOW|purego.RTLD_GLOBAL); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	want := []string{filepath.Join(dir, "été & 100 %.txt"), filepath.Join(dir, "dossier")}
	if err := os.WriteFile(want[0], nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(want[1], 0o700); err != nil {
		t.Fatal(err)
	}
	board := objc.ID(objc.GetClass("NSPasteboard")).Send(objc.RegisterName("pasteboardWithUniqueName"))
	defer board.Send(objc.RegisterName("releaseGlobally"))
	if got := pastedFiles(board); len(got) != 0 {
		t.Errorf("an empty pasteboard holds %q", got)
	}
	urls := objc.ID(objc.GetClass("NSMutableArray")).Send(objc.RegisterName("array"))
	for _, p := range want {
		url := objc.ID(objc.GetClass("NSURL")).Send(objc.RegisterName("fileURLWithPath:"), nsString(p))
		urls.Send(objc.RegisterName("addObject:"), url)
	}
	web := objc.ID(objc.GetClass("NSURL")).Send(objc.RegisterName("URLWithString:"), nsString("https://example.com/x"))
	urls.Send(objc.RegisterName("addObject:"), web)
	board.Send(objc.RegisterName("clearContents"))
	if !objc.Send[bool](board, objc.RegisterName("writeObjects:"), urls) {
		t.Fatal("writeObjects: failed")
	}
	if got := pastedFiles(board); !slices.Equal(got, want) {
		t.Errorf("pastedFiles = %q, want %q", got, want)
	}
}
