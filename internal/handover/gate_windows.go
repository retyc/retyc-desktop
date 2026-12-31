//go:build windows

package handover

import (
	"encoding/json"
	"errors"
	"runtime"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// What Wails names after the unique ID of its single instance, and the message
// it takes (pkg/application/single_instance_windows.go, pkg/w32/window.go,
// v3.2.0). Check them when Wails changes: when they no longer match, a second
// launch times out and says so.
const (
	wailsPrefix      = "wails-app-"
	wailsClass       = "-sic"
	wailsWindow      = "-siw"
	wailsMutex       = "-sim"
	wailsMessageData = 1542

	wmCopyData  = 0x004A
	hwndMessage = ^uintptr(2) // HWND_MESSAGE, (HWND)-3
	// sendTimeout is in milliseconds: the agent answers late while it starts.
	sendTimeout = 5000
)

var (
	user32                  = windows.NewLazySystemDLL("user32.dll")
	procFindWindowExW       = user32.NewProc("FindWindowExW")
	procSendMessageTimeoutW = user32.NewProc("SendMessageTimeoutW")
)

// Gate is the Peer of Windows. The agent owns a named mutex of the user
// session as long as it lives; named events tell the others that it is quitting
// or cannot start. Windows drops them all with the process, even a killed one.
type Gate struct {
	id      string
	message []uint16
	mutex   windows.Handle
	owned   bool

	mu      sync.Mutex // protects closing
	closing windows.Handle
}

// NewGate returns the gate of the agent whose Wails unique ID is id, for a
// launch with the arguments args (program included) from the directory dir.
func NewGate(id string, args []string, dir string) (*Gate, error) {
	// application.SecondInstanceData.
	data, err := json.Marshal(struct {
		Args       []string `json:"args"`
		WorkingDir string   `json:"workingDir"`
	}{args, dir})
	if err != nil {
		return nil, err
	}
	message, err := windows.UTF16FromString(string(data))
	if err != nil {
		return nil, err
	}
	g := &Gate{id: id, message: message}
	// With an error the handle may be good (the mutex exists) or not (the
	// agent runs elevated): Claim then never succeeds.
	g.mutex, _ = windows.CreateMutex(nil, false, g.name("agent"))

	return g, nil
}

func (g *Gate) name(what string) *uint16 { return utf16Ptr(`Local\` + g.id + "." + what) }

// utf16Ptr converts a name of this file, which holds no NUL.
func utf16Ptr(s string) *uint16 {
	p, err := windows.UTF16PtrFromString(s)
	if err != nil {
		return nil
	}

	return p
}

// Claim implements Peer. The mutex belongs to the thread: the goroutine stays
// on it.
func (g *Gate) Claim() bool {
	if !g.owned && g.mutex != 0 {
		runtime.LockOSThread()
		switch ev, err := windows.WaitForSingleObject(g.mutex, 0); {
		case err == nil && (ev == windows.WAIT_OBJECT_0 || ev == windows.WAIT_ABANDONED):
			g.owned = true
		default:
			runtime.UnlockOSThread()
		}
	}
	if !g.owned {
		return false
	}
	// An agent older than this gate, or one that has not quite ended.
	h, err := windows.OpenMutex(windows.SYNCHRONIZE, false, utf16Ptr(wailsPrefix+g.id+wailsMutex))
	if err != nil {
		return errors.Is(err, windows.ERROR_FILE_NOT_FOUND)
	}
	_ = windows.CloseHandle(h)

	return false
}

// State implements Peer.
func (g *Gate) State() State {
	switch {
	case g.isSet("failed"):
		return Failed
	case g.isSet("closing"):
		return Closing
	case g.window() != 0:
		return Listening
	}

	return Starting
}

// isSet reports whether the event what exists.
func (g *Gate) isSet(what string) bool {
	h, err := windows.OpenEvent(windows.SYNCHRONIZE, false, g.name(what))
	if err != nil {
		return false
	}
	_ = windows.CloseHandle(h)

	return true
}

// window returns the window on which Wails takes the launches, 0 when none.
func (g *Gate) window() uintptr {
	class, title := utf16Ptr(wailsPrefix+g.id+wailsClass), utf16Ptr(wailsPrefix+g.id+wailsWindow)
	h, _, _ := procFindWindowExW.Call(hwndMessage, 0,
		uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title))) //nolint:gosec // G103: Win32 call

	return h
}

// Deliver implements Peer, with the message of Wails.
func (g *Gate) Deliver() bool {
	hwnd := g.window()
	if hwnd == 0 {
		return false
	}
	data := struct {
		id   uintptr
		size uint32
		data *uint16
	}{wailsMessageData, uint32(len(g.message) * 2), &g.message[0]} //nolint:gosec // G115: a command line
	var result uintptr
	r, _, _ := procSendMessageTimeoutW.Call(hwnd, wmCopyData, 0,
		uintptr(unsafe.Pointer(&data)), 0, sendTimeout, uintptr(unsafe.Pointer(&result))) //nolint:gosec // G103: Win32 call
	runtime.KeepAlive(g)

	return r != 0
}

// SetListening has nothing to tell: the window of Wails does.
func (g *Gate) SetListening() {}

// SetClosing tells the other launches whether the agent is quitting: they then
// wait for its end, and take over.
func (g *Gate) SetClosing(closing bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	switch {
	case closing && g.closing == 0:
		g.closing, _ = windows.CreateEvent(nil, 1, 0, g.name("closing"))
	case !closing && g.closing != 0:
		_ = windows.CloseHandle(g.closing)
		g.closing = 0
	}
}

// SetFailed tells the other launches that the agent cannot start: they exit,
// the user is told once. It holds until the process ends.
func (g *Gate) SetFailed() {
	_, err := windows.CreateEvent(nil, 1, 0, g.name("failed"))
	_ = err
}

// FirstToTell reports whether this launch is the one to tell the user of a
// time-out, among those that wait at the same time.
func (g *Gate) FirstToTell() bool {
	_, err := windows.CreateEvent(nil, 1, 0, g.name("told"))

	return err == nil
}
