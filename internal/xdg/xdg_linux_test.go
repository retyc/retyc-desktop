package xdg_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/retyc/retyc-desktop/internal/xdg"
	"github.com/retyc/retyc-desktop/internal/xdg/bustest"
)

func TestUserDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "relative")
	if got := xdg.UserDir(xdg.Downloads); got != filepath.Join(home, "Downloads") {
		t.Errorf("without a file: %q", got)
	}
	if err := os.Mkdir(filepath.Join(home, ".config"), 0o700); err != nil {
		t.Fatal(err)
	}
	for line, want := range map[string]string{
		`XDG_DOWNLOAD_DIR="$HOME/Téléchargements"`:                   home + "/Téléchargements",
		`  XDG_DOWNLOAD_DIR="/mnt/a \"b\" \$c"`:                      `/mnt/a "b" $c`,
		`XDG_DOWNLOAD_DIR="$HOME/"`:                                  home,
		"XDG_DOWNLOAD_DIR=\"$HOME/a\"\nXDG_DOWNLOAD_DIR=\"$HOME/b\"": home + "/b",
		`XDG_DOWNLOAD_DIR="$HOMEX/a"`:                                "",
		`XDG_DOWNLOAD_DIR="a"`:                                       "",
		`#XDG_DOWNLOAD_DIR="/a"`:                                     "",
		`XDG_DOWNLOAD_DIR="`:                                         "",
		`XDG_DOCUMENTS_DIR="/a"`:                                     "",
	} {
		if err := os.WriteFile(filepath.Join(home, ".config/user-dirs.dirs"), []byte(line+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := xdg.UserDir(xdg.Downloads); got != want {
			t.Errorf("%s = %q, want %q", line, got, want)
		}
	}
}

// notifications is a desktop that shows notifications.
type notifications struct {
	conn  *dbus.Conn
	shown chan []any
	next  uint32
}

func newNotifications(t *testing.T) *notifications {
	t.Helper()
	bustest.Start(t)
	n := &notifications{conn: bustest.Connect(t), shown: make(chan []any, 8)}
	const name = "org.freedesktop.Notifications"
	err := n.conn.ExportMethodTable(map[string]any{
		"GetCapabilities": func() ([]string, *dbus.Error) { return []string{"body", "body-markup"}, nil },
		"Notify": func(app string, _ uint32, _, title, body string, actions []string,
			hints map[string]dbus.Variant, _ int32,
		) (uint32, *dbus.Error) {
			n.next++
			n.shown <- []any{app, title, body, len(actions), hints["urgency"].Value()}

			return n.next, nil
		},
	}, "/org/freedesktop/Notifications", name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := n.conn.RequestName(name, 0); err != nil {
		t.Fatal(err)
	}

	return n
}

func (n *notifications) emit(t *testing.T, signal string, args ...any) {
	t.Helper()
	if err := n.conn.Emit("/org/freedesktop/Notifications", "org.freedesktop.Notifications."+signal, args...); err != nil {
		t.Fatal(err)
	}
}

func TestNotifier(t *testing.T) {
	desktop := newNotifications(t)
	clicks := make(chan struct{}, 8)
	n, err := xdg.NewNotifier(func() { clicks <- struct{}{} })
	if err != nil {
		t.Fatal(err)
	}
	if err := n.Notify("Retyc", "a <b> & c"); err != nil {
		t.Fatal(err)
	}
	if got := <-desktop.shown; !slices.Equal(got, []any{"Retyc", "Retyc", "a &lt;b&gt; &amp; c", 2, byte(1)}) {
		t.Errorf("shown %v", got)
	}
	desktop.emit(t, "ActionInvoked", uint32(9), "default") // of another application
	desktop.emit(t, "ActionInvoked", uint32(1), "default")
	desktop.emit(t, "NotificationClosed", uint32(1), uint32(2))
	desktop.emit(t, "ActionInvoked", uint32(1), "default")
	select {
	case <-clicks:
	case <-time.After(5 * time.Second):
		t.Fatal("the click is lost")
	}
	select {
	case <-clicks:
		t.Error("a click of nothing shown counts")
	case <-time.After(100 * time.Millisecond):
	}
	if err := xdg.Alert("Retyc", "msg"); err != nil {
		t.Fatal(err)
	}
	if got := <-desktop.shown; !slices.Equal(got, []any{"Retyc", "Retyc", "msg", 0, byte(2)}) {
		t.Errorf("alert %v", got)
	}
	if err := n.Close(); err != nil {
		t.Error(err)
	}
}

func TestOpenFolder(t *testing.T) {
	bustest.Start(t)
	conn := bustest.Connect(t)
	const name = "org.freedesktop.FileManager1"
	shown := make(chan []string, 1)
	err := conn.ExportMethodTable(map[string]any{
		"ShowFolders": func(uris []string, _ string) *dbus.Error {
			shown <- uris

			return nil
		},
	}, "/org/freedesktop/FileManager1", name)
	if err != nil {
		t.Fatal(err)
	}
	opened := xdg.FakeOpener(t)
	if err := xdg.OpenFolder("-x"); err == nil {
		t.Error("a relative path is opened")
	}
	// Nobody on the bus: xdg-open.
	if err := xdg.OpenFolder("/a b/--x.desktop"); err != nil || opened() != "/a b/--x.desktop" {
		t.Errorf("xdg-open: %v, %q", err, opened())
	}
	if _, err := conn.RequestName(name, 0); err != nil {
		t.Fatal(err)
	}
	if err := xdg.OpenFolder("/a b/é#?%"); err != nil {
		t.Fatal(err)
	}
	if got := <-shown; !slices.Equal(got, []string{"file:///a%20b/%C3%A9%23%3F%25"}) {
		t.Errorf("ShowFolders %q", got)
	}
}

func TestOpenURL(t *testing.T) {
	opened := xdg.FakeOpener(t)
	if err := xdg.OpenURL("https://example.com/a?b=c"); err != nil || opened() != "https://example.com/a?b=c" {
		t.Errorf("%v, %q", err, opened())
	}
	for _, bad := range []string{"", "--help", "file:///etc/passwd", "javascript:x", "https://%zz"} {
		if err := xdg.OpenURL(bad); err == nil {
			t.Errorf("%q is opened", bad)
		}
	}
}

func TestWatchTray(t *testing.T) {
	bustest.Start(t)
	const name = "org.kde.StatusNotifierWatcher"
	states := make(chan bool, 8)
	if err := xdg.WatchTray(func(shown bool) { states <- shown }); err != nil {
		t.Fatal(err)
	}
	next := func(want bool, what string) {
		t.Helper()
		select {
		case got := <-states:
			if got != want {
				t.Errorf("%s: shown = %t", what, got)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: no news", what)
		}
	}
	next(false, "no watcher")
	conn := bustest.Connect(t)
	host := make(chan bool, 1)
	host <- false
	err := conn.ExportMethodTable(map[string]any{
		"Get": func(_, _ string) (dbus.Variant, *dbus.Error) {
			now := <-host
			host <- now

			return dbus.MakeVariant(now), nil
		},
	}, "/StatusNotifierWatcher", "org.freedesktop.DBus.Properties")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.RequestName(name, 0); err != nil {
		t.Fatal(err)
	}
	<-host
	host <- true
	if err := conn.Emit("/StatusNotifierWatcher", name+".StatusNotifierHostRegistered"); err != nil {
		t.Fatal(err)
	}
	next(true, "a panel")
	if _, err := conn.ReleaseName(name); err != nil {
		t.Fatal(err)
	}
	next(false, "the panel is gone")
}

func TestWatchSession(t *testing.T) {
	bustest.Start(t)
	if err := xdg.WatchSession(func() {}); err == nil {
		t.Error("a session manager is found")
	}
	conn := bustest.Connect(t)
	const name, client = "org.gnome.SessionManager", dbus.ObjectPath("/org/gnome/SessionManager/Client1")
	answers := make(chan bool, 1)
	for _, err := range []error{
		conn.ExportMethodTable(map[string]any{
			"RegisterClient": func(app, _ string) (dbus.ObjectPath, *dbus.Error) {
				if app != xdg.AppID {
					t.Errorf("registered as %q", app)
				}

				return client, nil
			},
		}, "/org/gnome/SessionManager", name),
		conn.ExportMethodTable(map[string]any{
			"EndSessionResponse": func(ok bool, _ string) *dbus.Error {
				answers <- ok

				return nil
			},
		}, client, name+".ClientPrivate"),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := conn.RequestName(name, 0); err != nil {
		t.Fatal(err)
	}
	ending := make(chan struct{}, 1)
	if err := xdg.WatchSession(func() { ending <- struct{}{} }); err != nil {
		t.Fatal(err)
	}
	if err := conn.Emit(client, name+".ClientPrivate.QueryEndSession", uint32(0)); err != nil {
		t.Fatal(err)
	}
	select {
	case ok := <-answers:
		if !ok {
			t.Error("the end of the session is refused")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no answer")
	}
	if len(ending) != 0 {
		t.Error("the agent ends before the session does")
	}
	if err := conn.Emit(client, name+".ClientPrivate.EndSession", uint32(0)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ending:
	case <-time.After(5 * time.Second):
		t.Fatal("the end of the session is lost")
	}
}

func TestRuntimeDir(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	// The one of the system, when it is there, goes before the environment.
	t.Setenv("XDG_RUNTIME_DIR", dir+"/")
	if got, want := xdg.RuntimeDir(), xdg.FirstOwn(fmt.Sprintf("/run/user/%d", os.Getuid()), dir); got != want {
		t.Errorf("RuntimeDir = %q, want %q", got, want)
	}
	others := []string{"", "run", file, filepath.Join(dir, "missing")}
	if os.Getuid() != 0 {
		others = append(others, "/") // of somebody else
	}
	if got := xdg.FirstOwn(others...); got != "" {
		t.Errorf("%q is taken", got)
	}
	if got := xdg.FirstOwn(append(others, dir)...); got != dir {
		t.Errorf("the next one is not taken: %q", got)
	}
}
