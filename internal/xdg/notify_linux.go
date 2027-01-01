package xdg

import (
	"context"
	"html"
	"slices"
	"sync"

	"github.com/godbus/dbus/v5"
)

// AppID is the application ID of the agent: the name of its .desktop file and
// of its icon.
const AppID = "com.retyc.desktop"

const (
	notifications     = "org.freedesktop.Notifications"
	notificationsPath = dbus.ObjectPath("/org/freedesktop/Notifications")
)

// Notifier shows notifications, and tells when one is clicked.
type Notifier struct {
	conn    *dbus.Conn
	clicked func()

	mu  sync.Mutex
	ids map[uint32]bool // the ones shown
}

// NewNotifier connects to the session bus. clicked is called when the user
// clicks a notification; it must not block.
func NewNotifier(clicked func()) (*Notifier, error) {
	conn, err := Bus()
	if err != nil {
		return nil, err
	}
	n := &Notifier{conn: conn, clicked: clicked, ids: map[uint32]bool{}}
	if err := conn.AddMatchSignal(dbus.WithMatchInterface(notifications),
		dbus.WithMatchObjectPath(notificationsPath)); err != nil {
		_ = conn.Close()

		return nil, err
	}
	signals := make(chan *dbus.Signal, 16)
	conn.Signal(signals)
	go n.listen(signals)

	return n, nil
}

// listen follows the notifications until the connection closes.
func (n *Notifier) listen(signals <-chan *dbus.Signal) {
	for s := range signals {
		if len(s.Body) == 0 {
			continue
		}
		// The signals tell of the notifications of every application.
		id, _ := s.Body[0].(uint32)
		n.mu.Lock()
		own := n.ids[id]
		if s.Name == notifications+".NotificationClosed" {
			delete(n.ids, id)
		}
		n.mu.Unlock()
		if own && s.Name == notifications+".ActionInvoked" {
			n.clicked()
		}
	}
}

// Notify shows a notification.
func (n *Notifier) Notify(title, body string) error {
	n.mu.Lock() // held over the call: its click may come before its answer
	defer n.mu.Unlock()
	id, err := notify(n.conn, title, body, []string{"default", title}, 1)
	if err == nil {
		n.ids[id] = true
	}

	return err
}

// Close ends the connection. The notifications stay.
func (n *Notifier) Close() error { return n.conn.Close() }

// Alert shows a notification that stays until the user closes it, for an agent
// that cannot start.
func Alert(title, body string) error {
	conn, err := Bus()
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	_, err = notify(conn, title, body, []string{}, 2)

	return err
}

// notify returns the identifier of the notification. Its text is escaped where
// the desktop reads markup in it.
func notify(conn *dbus.Conn, title, body string, actions []string, urgency byte) (id uint32, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	service := conn.Object(notifications, notificationsPath)
	var able []string
	err = service.CallWithContext(ctx, notifications+".GetCapabilities", 0).Store(&able)
	if err == nil && slices.Contains(able, "body-markup") {
		body = html.EscapeString(body)
	}
	err = service.CallWithContext(ctx, notifications+".Notify", 0, title, uint32(0), AppID, title, body, actions,
		map[string]dbus.Variant{
			"desktop-entry": dbus.MakeVariant(AppID),
			"urgency":       dbus.MakeVariant(urgency),
		}, int32(-1)).Store(&id)

	return id, err
}
