package handover

import (
	"errors"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/windows"
)

const gwlpWndProc = ^uintptr(3) // GWLP_WNDPROC, -4

var (
	procSetWindowLongPtrW = user32.NewProc("SetWindowLongPtrW")
	procCallWindowProcW   = user32.NewProc("CallWindowProcW")
)

// wailsProc is the procedure of the window of Wails, once guarded.
var wailsProc atomic.Uintptr

// copyData is COPYDATASTRUCT.
type copyData struct {
	id   uintptr
	size uint32
	data *uint16
}

// GuardMessages checks the messages of the other launches before Wails reads
// them: it looks for the end of the text without regard to its size, and would
// read past it. id is the unique ID of its single instance. To be called once,
// on the main thread, between application.New, which makes the window, and Run,
// which takes its first message.
func GuardMessages(id string) error {
	hwnd := (&Gate{id: id}).window()
	if hwnd == 0 {
		return errors.New("handover: the window of Wails is not found")
	}
	prev, _, err := procSetWindowLongPtrW.Call(hwnd, gwlpWndProc, windows.NewCallback(guard))
	if prev == 0 {
		return err
	}
	wailsProc.Store(prev)

	return nil
}

// guard is the procedure of the window in place of the one of Wails.
func guard(hwnd, msg, wParam, lParam uintptr) uintptr {
	// The low half: a message is 32 bits.
	if uint32(msg) == wmCopyData && !readable(lParam) { //nolint:gosec // G115
		return 0
	}
	r, _, _ := procCallWindowProcW.Call(wailsProc.Load(), hwnd, msg, wParam, lParam)

	return r
}

// readable reports whether lParam, of a WM_COPYDATA, is a message Wails can
// read. Windows copied it into this process.
func readable(lParam uintptr) bool {
	// The address is one of Windows, not of Go: this is how vet lets it by.
	m := *(**copyData)(unsafe.Pointer(&lParam)) //nolint:gosec // G103: Win32 structure
	if m == nil || m.id != wailsMessageData || m.data == nil {
		return false
	}

	return acceptable(m.size, func(i uint32) uint16 {
		return *(*uint16)(unsafe.Add(unsafe.Pointer(m.data), uintptr(i)*2)) //nolint:gosec // G103: within m.size
	})
}
