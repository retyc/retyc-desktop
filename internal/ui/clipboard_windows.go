package ui

import (
	"encoding/binary"
	"runtime"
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

// setSecretText puts text in the clipboard with secretFormats, and reports
// whether it did: all of it, or nothing.
func setSecretText(text string) bool {
	chars, err := windows.UTF16FromString(text)
	if err != nil {
		return false
	}
	data := make([]byte, 0, len(chars)*2)
	for _, c := range chars {
		data = binary.LittleEndian.AppendUint16(data, c)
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
	// The text comes last: without its marks, it is not copied.
	for _, name := range secretFormats {
		format, err := windows.UTF16PtrFromString(name)
		if err != nil {
			return false
		}
		id, _, _ := procRegisterClipboardFormatW.Call(uintptr(unsafe.Pointer(format))) //nolint:gosec // G103: Win32 call
		if id == 0 || !setClipboardData(id, make([]byte, 4)) {
			return false
		}
	}

	return setClipboardData(cfUnicodeText, data)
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

// setClipboardData puts data, not empty, in the open clipboard.
func setClipboardData(format uintptr, data []byte) bool {
	h, _, _ := procGlobalAlloc.Call(gmemMoveable, uintptr(len(data)))
	if h == 0 {
		return false
	}
	p, _, _ := procGlobalLock.Call(h)
	if p != 0 {
		// The address is one of Windows, not of Go: this is how vet lets it by.
		copy(unsafe.Slice(*(**byte)(unsafe.Pointer(&p)), len(data)), data) //nolint:gosec // G103: Win32 memory
		_, _, err := procGlobalUnlock.Call(h)
		_ = err
		if r, _, _ := procSetClipboardData.Call(format, h); r != 0 {
			return true // the memory belongs to Windows now
		}
	}
	_, _, err := procGlobalFree.Call(h)
	_ = err

	return false
}
