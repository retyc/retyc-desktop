package ui

import (
	"encoding/binary"
	"runtime"
	"slices"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	cfUnicodeText = 13
	gmemMoveable  = 0x0002
	// clipboardWait bounds the wait for another application to close the
	// clipboard.
	clipboardWait = time.Second
)

var (
	procOpenClipboard            = user32.NewProc("OpenClipboard")
	procEmptyClipboard           = user32.NewProc("EmptyClipboard")
	procCloseClipboard           = user32.NewProc("CloseClipboard")
	procSetClipboardData         = user32.NewProc("SetClipboardData")
	procRegisterClipboardFormatW = user32.NewProc("RegisterClipboardFormatW")

	kernel32         = windows.NewLazySystemDLL("kernel32.dll")
	procGlobalAlloc  = kernel32.NewProc("GlobalAlloc")
	procGlobalLock   = kernel32.NewProc("GlobalLock")
	procGlobalUnlock = kernel32.NewProc("GlobalUnlock")
	procGlobalFree   = kernel32.NewProc("GlobalFree")
)

// secretFormats keep what is in the clipboard out of its history (Win+V) and of
// the other devices of the user. Each holds a DWORD of 0; the first one counts
// by its presence, whatever it holds. See « Cloud Clipboard and Clipboard
// History Formats »:
// https://learn.microsoft.com/en-us/windows/win32/dataxchg/clipboard-formats
var secretFormats = []string{
	"ExcludeClipboardContentFromMonitorProcessing", "CanIncludeInClipboardHistory", "CanUploadToCloudClipboard",
}

// clipItem is a format with its data, in memory of Windows.
type clipItem struct{ format, handle uintptr }

// setSecretText puts text in the clipboard with secretFormats, and reports
// whether it did. Everything is prepared before the clipboard is emptied, so
// that a failure until then leaves what it holds. Once emptied, its former
// content is lost even if Windows then refuses an item; the text, which comes
// last, is never there without its marks.
func setSecretText(text string) bool {
	chars, err := windows.UTF16FromString(text)
	if err != nil {
		return false
	}
	data := make([]byte, 0, len(chars)*2)
	for _, c := range chars {
		data = binary.LittleEndian.AppendUint16(data, c)
	}
	items := make([]clipItem, 0, len(secretFormats)+1)
	defer func() {
		for _, it := range items {
			freeGlobal(it.handle)
		}
	}()
	for _, name := range secretFormats {
		format, err := windows.UTF16PtrFromString(name)
		if err != nil {
			return false
		}
		id, _, _ := procRegisterClipboardFormatW.Call(uintptr(unsafe.Pointer(format))) //nolint:gosec // G103: Win32 call
		if id == 0 {
			return false
		}
		items = append(items, clipItem{id, newGlobal(make([]byte, 4))})
	}
	items = append(items, clipItem{cfUnicodeText, newGlobal(data)})
	if slices.ContainsFunc(items, func(it clipItem) bool { return it.handle == 0 }) {
		return false
	}
	// The clipboard belongs to the thread that opened it.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if !openClipboard() {
		return false
	}
	defer func() { _, _, err := procCloseClipboard.Call(); _ = err }()
	if r, _, _ := procEmptyClipboard.Call(); r == 0 {
		return false
	}
	for i, it := range items {
		if r, _, _ := procSetClipboardData.Call(it.format, it.handle); r == 0 {
			return false
		}
		items[i].handle = 0 // the memory belongs to Windows now
	}

	return true
}

// openClipboard opens the clipboard, which another application may hold for a
// moment.
func openClipboard() bool {
	for end := time.Now().Add(clipboardWait); ; time.Sleep(5 * time.Millisecond) {
		if r, _, _ := procOpenClipboard.Call(0); r != 0 {
			return true
		}
		if !time.Now().Before(end) {
			return false
		}
	}
}

// newGlobal copies data, not empty, into movable memory, as the clipboard takes
// it; 0 when it could not.
func newGlobal(data []byte) uintptr {
	h, _, _ := procGlobalAlloc.Call(gmemMoveable, uintptr(len(data)))
	if h == 0 {
		return 0
	}
	p, _, _ := procGlobalLock.Call(h)
	if p == 0 {
		freeGlobal(h)

		return 0
	}
	// The address is one of Windows, not of Go: this is how vet lets it by.
	copy(unsafe.Slice(*(**byte)(unsafe.Pointer(&p)), len(data)), data) //nolint:gosec // G103: Win32 memory
	_, _, err := procGlobalUnlock.Call(h)
	_ = err

	return h
}

// freeGlobal frees h, unless 0.
func freeGlobal(h uintptr) {
	if h != 0 {
		_, _, err := procGlobalFree.Call(h)
		_ = err
	}
}
