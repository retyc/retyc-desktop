package ui

import (
	"context"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/retyc/retyc-desktop/internal/xdg"
)

// notifier shows the notifications through the desktop: the ones of Wails keep
// a file in the settings of the user. The agent runs without them when there is
// no service for them.
type notifier struct {
	clicked func()
	logf    func(format string, args ...any)
	n       atomic.Pointer[xdg.Notifier]
}

// newNotifier returns the notifications of the agent: a click opens the window.
func (a *App) newNotifier() *notifier { return &notifier{clicked: a.onTrayClick, logf: a.cfg.Logf} }

// ServiceStartup starts the notifications; a failure only disables them.
func (n *notifier) ServiceStartup(context.Context, application.ServiceOptions) error {
	service, err := xdg.NewNotifier(n.clicked)
	if err != nil {
		n.logf("ui: notifications unavailable")

		return nil //nolint:nilerr // the agent runs without notifications
	}
	n.n.Store(service)

	return nil
}

// ServiceShutdown stops the notifications.
func (n *notifier) ServiceShutdown() error {
	if service := n.n.Load(); service != nil {
		return service.Close()
	}

	return nil
}

func (n *notifier) notify(body string) {
	service := n.n.Load()
	if service == nil {
		return
	}
	if err := service.Notify(NotifyTitle, body); err != nil {
		n.logf("ui: notification failed")
	}
}
