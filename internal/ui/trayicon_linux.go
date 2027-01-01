package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"time"

	"github.com/godbus/dbus/v5/prop"
	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/retyc/retyc-desktop/internal/xdg"
)

// iconTheme is where the packages put the icons, and trayIconFile one of them: a
// name that the theme does not have would hide the image that Wails gives.
const (
	iconTheme    = "/usr/share/icons/hicolor"
	trayIconFile = "22x22/status/%s.png"
)

// trayIconNames are the icons of the packages by status dot (scripts/make-icons.sh).
var trayIconNames = map[TrayBadge]string{
	BadgeOK:      xdg.AppID + "-ok",
	BadgeWarn:    xdg.AppID + "-warn",
	BadgeOff:     xdg.AppID + "-off",
	BadgeOffline: xdg.AppID + "-offline",
	BadgeError:   xdg.AppID + "-error",
}

// trayIconName returns the name of the icon of badge in theme, "" without it.
func trayIconName(theme string, badge TrayBadge) string {
	name := trayIconNames[badge]
	if _, err := os.Stat(filepath.Join(theme, fmt.Sprintf(trayIconFile, name))); err != nil {
		return ""
	}

	return name
}

// nameTrayIcon gives the desktop the name of the icon of badge, beside the image
// that Wails gives. The indicators of Ayatana (MATE, Xfce, Unity) only read the
// name, and show an empty space without one. SetIcon, called next, tells the
// desktop to read both again. It reports whether the icon is there. Main thread.
func (a *App) nameTrayIcon(badge TrayBadge) bool {
	props := trayProperties(a.tray)
	if props == nil {
		return false
	}
	setTrayIconName(props, trayIconName(iconTheme, badge))

	return true
}

// setTrayIconName sets a property that is read-only for the others: SetMust, which
// panics when the bus is gone, and this must not end the agent.
func setTrayIconName(props *prop.Properties, name string) {
	defer func() { _ = recover() }()
	props.SetMust("org.kde.StatusNotifierItem", "IconName", name)
}

// trayProperties returns what tray publishes on the bus, nil before it runs. Wails
// has no way to name an icon: this reads its private fields, and returns nil if
// they change (check-linux-package.sh tells).
func trayProperties(tray *application.SystemTray) *prop.Properties {
	impl := reflect.ValueOf(tray).Elem().FieldByName("impl")
	if !impl.IsValid() || impl.Kind() != reflect.Interface || impl.IsNil() {
		return nil
	}
	item := impl.Elem()
	if item.Kind() != reflect.Pointer || item.IsNil() || item.Elem().Kind() != reflect.Struct {
		return nil
	}
	props := item.Elem().FieldByName("props")
	if !props.IsValid() || props.Type() != reflect.TypeFor[*prop.Properties]() {
		return nil
	}

	return (*prop.Properties)(props.UnsafePointer())
}

// nameFirstTrayIcon names the icon once Wails has made it, which it does beside
// the start of the application.
func (a *App) nameFirstTrayIcon() {
	for range 100 {
		var done bool
		application.InvokeSync(func() {
			a.mu.Lock()
			badge := a.badge
			a.mu.Unlock()
			if done = a.nameTrayIcon(badge); done {
				a.tray.SetIcon(trayIcons[badge])
			}
		})
		if done || a.quitting.Load() {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	a.cfg.Logf("ui: the icon has no name: some desktops do not show it")
}
