package handover

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/retyc/retyc-desktop/internal/xdg"
)

// callTimeout bounds one call to the agent.
const callTimeout = 20 * time.Second

// The bounds of what another launch may give, besides the ones of the bus. A
// command line holds 6 MB at most on Linux, whatever the limits of the user.
const (
	maxPaths = 1 << 19
	maxBytes = 6 << 20
	// maxPath is PATH_MAX: no system call takes a longer path.
	maxPath = 4096
	// maxToken is over what any compositor gives.
	maxToken = 512
)

// busName is the name the agent takes on the session bus. GtkApplication takes
// id itself.
func busName(id string) string { return id + ".Agent" }

// busPath is the object of the agent there.
func busPath(id string) dbus.ObjectPath {
	return dbus.ObjectPath("/" + strings.ReplaceAll(busName(id), ".", "/"))
}

// The methods of the agent, on an interface of the same name as busName.
const (
	methodShow = "Show"
	methodSend = "Send"
)

// methodState answers with the State of the agent, on an interface of its own: it
// is there as soon as the agent has the name, before Serve.
const methodState = "State"

func stateInterface(id string) string { return busName(id) + ".Gate" }

// held is the connection that has the name of the agent, for Serve.
var held atomic.Pointer[dbus.Conn]

// claimName takes the name of the agent on the session bus, and reports whether
// this launch may be the agent: not when another process has the name, whatever
// lock it holds. Without a bus the lock alone decides.
func (g *Gate) claimName() bool {
	conn, err := xdg.Bus()
	if err != nil {
		return true
	}
	err = conn.ExportMethodTable(map[string]any{
		methodState: func() (byte, *dbus.Error) { return byte(g.now.Load()), nil }, //nolint:gosec // G115: a State
	}, busPath(g.id), stateInterface(g.id))
	if err == nil {
		var reply dbus.RequestNameReply
		reply, err = conn.RequestName(busName(g.id), dbus.NameFlagDoNotQueue)
		if err == nil && reply == dbus.RequestNameReplyPrimaryOwner {
			g.name = conn
			held.Store(conn)

			return true
		}
	}
	defer func() { _ = conn.Close() }()

	// A bus that refuses the name to this launch does not make another agent.
	return err != nil && !hasOwner(conn, g.id)
}

func hasOwner(conn *dbus.Conn, id string) (owned bool) {
	return conn.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, busName(id)).Store(&owned) == nil && owned
}

// Running reports whether an agent id has its name on the session bus.
func Running(id string) bool {
	conn, err := xdg.Bus()
	if err != nil {
		return false
	}
	defer func() { _ = conn.Close() }()

	return hasOwner(conn, id)
}

// foreignState returns the state of the agent when the lock is free: the one of
// an agent that holds another lock, or Closing without any.
func (g *Gate) foreignState() State {
	conn, err := xdg.Bus()
	if err != nil {
		return Closing
	}
	defer func() { _ = conn.Close() }()
	if !hasOwner(conn, g.id) {
		return Closing
	}
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var s byte
	if err := conn.Object(busName(g.id), busPath(g.id)).
		CallWithContext(ctx, stateInterface(g.id)+"."+methodState, dbus.FlagNoAutoStart).Store(&s); err != nil {
		return Starting // or it has just ended: Claim tells
	}

	return known(State(s))
}

// opener is openAgent.
type opener func(id string, l Launch) error

// deliver gives what the launch asks for to the agent, on the session bus.
func (g *Gate) deliver() bool { return g.open(g.id, g.launch) == nil }

// openAgent calls the agent. It never starts one: the name has no service file.
func openAgent(id string, l Launch) error {
	conn, err := xdg.Bus()
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	method, args := methodShow, []any{l.Token}
	if l.Send {
		// Bytes: a path of Linux is not always UTF-8, which a string of the bus
		// has to be.
		paths := make([][]byte, len(l.Paths))
		for i, p := range l.Paths {
			paths[i] = []byte(p)
		}
		method, args = methodSend, []any{paths, l.Token}
	}
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()

	return conn.Object(busName(id), busPath(id)).
		CallWithContext(ctx, busName(id)+"."+method, dbus.FlagNoAutoStart, args...).Err
}

// Receiver takes what the other launches give. Its functions must not block. A
// token is the one of the launcher, "" for none: it lets the window come to the
// front.
type Receiver struct {
	Show func(token string)
	Send func(paths []string, token string)
	// Refused is told of a message out of bounds.
	Refused func()
}

// Serve takes the messages of the other launches for the agent id, until the
// process ends, on the connection of Claim. Any program of the session may send
// one: they are checked here.
func Serve(id string, r Receiver) error {
	if conn := held.Load(); conn != nil {
		return serve(conn, id, r)
	}
	conn, err := xdg.Bus()
	if err != nil {
		return err
	}
	if err := serve(conn, id, r); err != nil {
		_ = conn.Close()

		return err
	}

	return nil
}

func serve(conn *dbus.Conn, id string, r Receiver) error {
	err := conn.ExportMethodTable(map[string]any{
		methodShow: func(token string) *dbus.Error {
			r.Show(cleanToken(token))

			return nil
		},
		methodSend: func(raw [][]byte, token string) *dbus.Error {
			paths, ok := acceptedPaths(raw)
			if !ok {
				r.Refused()

				return dbus.NewError("org.freedesktop.DBus.Error.InvalidArgs", nil)
			}
			r.Send(paths, cleanToken(token))

			return nil
		},
	}, busPath(id), busName(id))
	if err != nil {
		return err
	}
	reply, err := conn.RequestName(busName(id), dbus.NameFlagDoNotQueue)
	if err != nil {
		return err
	}
	if reply != dbus.RequestNameReplyPrimaryOwner && reply != dbus.RequestNameReplyAlreadyOwner {
		return errors.New("handover: the name of the agent is taken on the session bus")
	}

	return nil
}

// acceptedPaths returns the paths of a message, and whether all of them can be:
// absolute, as SplitArgs makes them, and within the bounds.
func acceptedPaths(raw [][]byte) ([]string, bool) {
	if len(raw) > maxPaths {
		return nil, false
	}
	total := 0
	paths := make([]string, 0, len(raw))
	for _, b := range raw {
		total += len(b)
		if len(b) > maxPath || total > maxBytes || bytes.IndexByte(b, 0) >= 0 || !filepath.IsAbs(string(b)) {
			return nil, false
		}
		paths = append(paths, filepath.Clean(string(b)))
	}

	return paths, true
}

// cleanToken returns token, or "" when it does not look like one: it goes to
// GTK, and to the compositor.
func cleanToken(token string) string {
	if len(token) > maxToken {
		return ""
	}
	for _, c := range []byte(token) {
		if c <= ' ' || c > '~' {
			return ""
		}
	}

	return token
}
