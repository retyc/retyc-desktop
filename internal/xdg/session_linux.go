package xdg

import (
	"context"

	"github.com/godbus/dbus/v5"
)

// The session manager of GNOME, which others follow.
const (
	sessionManager     = "org.gnome.SessionManager"
	sessionManagerPath = dbus.ObjectPath("/org/gnome/SessionManager")
	sessionClient      = sessionManager + ".ClientPrivate"
)

// WatchSession calls ending when the desktop session ends, before the display
// goes: the process would end with it otherwise. The desktop waits for the end
// of the process, a few seconds. It fails where the desktop has no such manager:
// the process then gets a SIGTERM.
func WatchSession(ending func()) error {
	conn, err := Bus()
	if err != nil {
		return err
	}
	signals := make(chan *dbus.Signal, 16)
	conn.Signal(signals)
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var client dbus.ObjectPath
	err = conn.Object(sessionManager, sessionManagerPath).
		CallWithContext(ctx, sessionManager+".RegisterClient", 0, AppID, "").Store(&client)
	if err == nil {
		err = conn.AddMatchSignal(dbus.WithMatchInterface(sessionClient), dbus.WithMatchObjectPath(client))
	}
	if err != nil {
		_ = conn.Close()

		return err
	}
	go func() {
		for s := range signals {
			switch s.Name {
			case sessionClient + ".QueryEndSession":
				// Nothing to ask: a logout is not held up.
				conn.Object(sessionManager, client).Go(sessionClient+".EndSessionResponse", 0, nil, true, "")
			case sessionClient + ".EndSession", sessionClient + ".Stop":
				// No answer: the end of the process is one.
				ending()
			}
		}
	}()

	return nil
}
