package xdg

import (
	"context"

	"github.com/godbus/dbus/v5"
)

// trayWatcher is the service that the icons of the notification area register
// with (StatusNotifierItem). GNOME has none without an extension.
const (
	trayWatcher     = "org.kde.StatusNotifierWatcher"
	trayWatcherPath = dbus.ObjectPath("/StatusNotifierWatcher")
)

// WatchTray calls changed with whether the desktop shows the icons of the
// notification area: once before it returns, then at each change, one call at a
// time, until the process ends.
func WatchTray(changed func(shown bool)) error {
	conn, err := Bus()
	if err != nil {
		return err
	}
	for _, match := range [][]dbus.MatchOption{
		{
			dbus.WithMatchSender("org.freedesktop.DBus"), dbus.WithMatchMember("NameOwnerChanged"),
			dbus.WithMatchArg(0, trayWatcher),
		},
		{dbus.WithMatchInterface(trayWatcher), dbus.WithMatchMember("StatusNotifierHostRegistered")},
		{dbus.WithMatchInterface(trayWatcher), dbus.WithMatchMember("StatusNotifierHostUnregistered")},
	} {
		if err := conn.AddMatchSignal(match...); err != nil {
			_ = conn.Close()

			return err
		}
	}
	signals := make(chan *dbus.Signal, 16)
	conn.Signal(signals)
	shown := trayShown(conn)
	changed(shown)
	go func() {
		for range signals {
			if now := trayShown(conn); now != shown {
				shown = now
				changed(now)
			}
		}
	}()

	return nil
}

// trayShown reports whether something shows the icons.
func trayShown(conn *dbus.Conn) bool {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var host dbus.Variant
	err := conn.Object(trayWatcher, trayWatcherPath).CallWithContext(ctx, "org.freedesktop.DBus.Properties.Get",
		dbus.FlagNoAutoStart, trayWatcher, "IsStatusNotifierHostRegistered").Store(&host)

	return err == nil && host.Value() == true
}
