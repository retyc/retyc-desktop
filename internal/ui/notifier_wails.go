//go:build windows || darwin

package ui

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

// notifier wraps the notifications of Wails: their start may fail (on Windows,
// they register the agent in HKCU); the agent runs without them then.
type notifier struct {
	ns   *notifications.NotificationService
	logf func(format string, args ...any)
	ok   atomic.Bool
}

// newNotifier returns the notifications of the agent.
func (a *App) newNotifier() *notifier { return &notifier{ns: notifications.New(), logf: a.cfg.Logf} }

// ServiceStartup starts the notifications; a failure only disables them.
func (n *notifier) ServiceStartup(ctx context.Context, options application.ServiceOptions) error {
	if err := n.ns.ServiceStartup(ctx, options); err != nil {
		n.logf("ui: notifications unavailable")

		return nil //nolint:nilerr // the agent runs without notifications
	}
	n.ok.Store(true)

	return nil
}

// ServiceShutdown stops the notifications.
func (n *notifier) ServiceShutdown() error {
	if n.ok.Load() {
		return n.ns.ServiceShutdown()
	}

	return nil
}

func (n *notifier) notify(body string) {
	if !n.ok.Load() {
		return
	}
	err := n.ns.SendNotification(notifications.NotificationOptions{
		ID: "retyc-" + time.Now().Format("150405.000"), Title: NotifyTitle, Body: body,
	})
	if err != nil {
		n.logf("ui: notification failed")
	}
}
