package ui

import (
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestSetSecretText(t *testing.T) {
	if !setSecretText("é secret") {
		t.Skip("this session has no clipboard")
	}
	available := user32.NewProc("IsClipboardFormatAvailable")
	for _, name := range secretFormats {
		format, err := windows.UTF16PtrFromString(name)
		if err != nil {
			t.Fatal(err)
		}
		id, _, _ := procRegisterClipboardFormatW.Call(uintptr(unsafe.Pointer(format))) //nolint:gosec // G103: Win32 call
		if r, _, _ := available.Call(id); r == 0 {
			t.Errorf("%s is not in the clipboard", name)
		}
	}
	if r, _, _ := available.Call(cfUnicodeText); r == 0 {
		t.Error("the text is not in the clipboard")
	}
}
