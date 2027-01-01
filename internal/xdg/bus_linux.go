package xdg

import (
	"context"
	"time"

	"github.com/godbus/dbus/v5"
)

// callTimeout bounds one call to a service of the desktop, which the bus may
// have to start first.
const callTimeout = 10 * time.Second

// Bus returns a new connection to the session bus. Without one it fails, where
// dbus.SessionBus would start a bus of its own, on which nothing answers.
func Bus(opts ...dbus.ConnOption) (*dbus.Conn, error) {
	conn, err := dbus.SessionBusPrivateNoAutoStartup(opts...)
	if err != nil {
		return nil, err
	}
	if err := conn.Auth(nil); err != nil {
		_ = conn.Close()

		return nil, err
	}
	if err := conn.Hello(); err != nil {
		_ = conn.Close()

		return nil, err
	}

	return conn, nil
}

// call calls a method of a service of the desktop, on a connection of its own.
func call(dest string, path dbus.ObjectPath, method string, args ...any) error {
	conn, err := Bus()
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()

	return conn.Object(dest, path).CallWithContext(ctx, method, 0, args...).Err
}
