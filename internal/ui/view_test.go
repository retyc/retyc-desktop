package ui

import (
	"strings"
	"testing"

	"github.com/retyc/retyc-desktop/internal/agent"
	"github.com/retyc/retyc-desktop/internal/transfer"
)

func TestDescribeScreens(t *testing.T) {
	cases := []struct {
		name    string
		st      agent.Status
		overlay Overlay
		screen  string
		primary string
		check   func(View) bool
	}{
		{
			name: "welcome", st: agent.Status{State: agent.Disconnected},
			screen: "welcome", primary: ActLogin,
			check: func(v View) bool { return v.Title == "Bienvenue sur Retyc" && v.Tone == "" },
		},
		{
			name: "session ended", st: agent.Status{State: agent.Disconnected, Problem: agent.ProblemSessionEnded},
			screen: "welcome", primary: ActLogin,
			check: func(v View) bool { return v.Tone == "warning" && v.Title == "Session terminée" },
		},
		{
			name: "waiting",
			st: agent.Status{
				State: agent.Disconnected, Activity: agent.WaitingLogin,
				Login: &agent.LoginPrompt{UserCode: "ABCD-EFGH", URL: "https://idp/x"},
			},
			screen: "waiting",
			check: func(v View) bool {
				return v.Code == "ABCD-EFGH" && v.Spinner && v.Title == "En attente de validation dans le navigateur…"
			},
		},
		{
			name: "passphrase", st: agent.Status{State: agent.Locked},
			screen: "passphrase", primary: ActUnlock,
			check: func(v View) bool {
				return v.Passphrase && v.Error == "" && v.Title == "Saisissez la passphrase de votre clé"
			},
		},
		{
			name: "wrong passphrase", st: agent.Status{State: agent.Locked, Problem: agent.ProblemWrongPassphrase},
			screen: "passphrase", primary: ActUnlock,
			check: func(v View) bool { return strings.Contains(v.Error, "incorrecte") },
		},
		{
			name: "unlocking", st: agent.Status{State: agent.Locked, Activity: agent.Unlocking},
			screen: "busy", check: func(v View) bool { return v.Spinner },
		},
		{
			name:   "no key with web app",
			st:     agent.Status{State: agent.Error, Problem: agent.ProblemNoKey, WebURL: "https://app.test/"},
			screen: "message", primary: ActOpenWeb,
		},
		{
			name: "no key without web app", st: agent.Status{State: agent.Error, Problem: agent.ProblemNoKey},
			screen: "message", primary: ActRetry,
		},
		{
			name: "mounted", st: agent.Status{State: agent.Mounted, Drive: "R:", Account: "alice@example.test"},
			screen: "status", primary: ActOpenDrive,
			check: func(v View) bool {
				ids := []string{}
				for _, b := range append(append(v.Buttons, *v.Gear), v.Footer...) {
					ids = append(ids, b.ID)
				}

				return v.Title == "Lecteur monté sur R:" && v.Account == "Connecté en tant que alice@example.test" &&
					strings.Join(ids, ",") == "open-drive,open-retyc,settings,logout,quit" &&
					v.Hint == txtStaysInTray.String()
			},
		},
		{
			name: "mounted without account", st: agent.Status{State: agent.Mounted, Drive: "R:"},
			screen: "status", primary: ActOpenDrive,
			check: func(v View) bool { return v.Account == "" },
		},
		{
			name: "mounted, files open", st: agent.Status{State: agent.Mounted, Drive: "R:", Problem: agent.ProblemFilesOpen},
			screen: "message", primary: ActOpenDrive,
		},
		{
			name: "confirm logout", st: agent.Status{State: agent.Mounted, Drive: "R:"}, overlay: ConfirmLogout,
			screen: "message", primary: ActLogoutConfirm,
		},
		{
			name: "busy logout", st: agent.Status{State: agent.Mounted, Drive: "R:"}, overlay: BusyLogout,
			screen: "message", primary: ActLogoutConfirm,
			check: func(v View) bool { return len(v.Buttons) == 3 && v.Buttons[1].ID == ActLogoutForce },
		},
		{
			name: "another keyring", st: agent.Status{State: agent.Error, Problem: agent.ProblemOtherKeyring},
			screen: "message", primary: ActLogin,
			check: func(v View) bool {
				return len(v.Buttons) == 3 && v.Buttons[1].ID == ActRetry && v.Buttons[2].ID == ActLogout
			},
		},
		{
			name: "another keyring, login expired",
			st: agent.Status{
				State: agent.Error, Problem: agent.ProblemOtherKeyring, LoginProblem: agent.ProblemLoginExpired,
			},
			screen: "message", primary: ActLogin,
			check: func(v View) bool {
				title, _ := problemText(agent.ProblemLoginExpired)

				return v.Title == title && v.Hint != "" && len(v.Buttons) == 3 && v.Buttons[1].ID == ActRetry &&
					v.Buttons[2].ID == ActLogout
			},
		},
		{
			name: "driver", st: agent.Status{State: agent.Error, Problem: agent.ProblemDriver},
			screen: "message", primary: ActRetry,
			check: func(v View) bool { return v.Tone == "error" && strings.Contains(v.Title, "WinFsp") },
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v := Describe(tc.st, tc.overlay)
			if v.Screen != tc.screen {
				t.Fatalf("screen = %q, want %q (%+v)", v.Screen, tc.screen, v)
			}
			if tc.primary != "" && (len(v.Buttons) == 0 || v.Buttons[0].ID != tc.primary || !v.Buttons[0].Primary) {
				t.Fatalf("buttons = %+v, want %q first", v.Buttons, tc.primary)
			}
			if tc.check != nil && !tc.check(v) {
				t.Fatalf("view = %+v", v)
			}
		})
	}
}

func TestEveryProblemIsExplained(t *testing.T) {
	generic, _ := problemText(agent.ProblemInternal)
	for _, p := range []agent.Problem{
		agent.ProblemVault, agent.ProblemNoKey, agent.ProblemWrongPassphrase, agent.ProblemKeyChanged,
		agent.ProblemSessionEnded, agent.ProblemLoginExpired, agent.ProblemLoginDenied, agent.ProblemLoginFailed,
		agent.ProblemUnreachable, agent.ProblemUpgrade, agent.ProblemDriver, agent.ProblemMount,
		agent.ProblemFilesOpen, agent.ProblemUnmount, agent.ProblemForbidden, agent.ProblemSpool,
		agent.ProblemRevoke, agent.ProblemKeyring, agent.ProblemOtherKeyring,
	} {
		if title, msg := problemText(p); title == generic || msg == "" {
			t.Errorf("problem %q has no text of its own", p)
		}
	}
}

func TestTooltipAndMenu(t *testing.T) {
	mounted := agent.Status{State: agent.Mounted, Drive: "R:"}
	if got := Tooltip(mounted); got != "Retyc — Lecteur monté sur R:" {
		t.Fatalf("Tooltip = %q", got)
	}
	if got := ShowLabel(mounted); got != MenuShowStatus.String() {
		t.Fatalf("ShowLabel(mounted) = %q", got)
	}
	if got := ShowLabel(agent.Status{State: agent.Disconnected}); got != MenuShowLogin.String() {
		t.Fatalf("ShowLabel = %q", got)
	}
	if got := StatusLine(agent.Status{State: agent.Offline, Drive: "R:"}); got != "Hors ligne" {
		t.Fatalf("StatusLine = %q", got)
	}
	// A tooltip holds 127 characters.
	for _, p := range []agent.Problem{agent.ProblemVault, agent.ProblemDriver, agent.ProblemUpgrade} {
		if n := len([]rune(Tooltip(agent.Status{State: agent.Error, Problem: p}))); n > 127 {
			t.Fatalf("tooltip of %q: %d characters", p, n)
		}
	}
}

func TestNeedsWindow(t *testing.T) {
	mounted := agent.Status{State: agent.Mounted, Drive: "R:"}
	keyChanged := agent.Status{State: agent.Locked, Problem: agent.ProblemKeyChanged}
	if !NeedsWindow(mounted, keyChanged) {
		t.Fatal("a changed key does not open the window")
	}
	if NeedsWindow(mounted, agent.Status{State: agent.Offline, Drive: "R:"}) {
		t.Fatal("going offline opens the window")
	}
	locked := agent.Status{State: agent.Locked}
	wrong := agent.Status{State: agent.Locked, Problem: agent.ProblemWrongPassphrase}
	if !NeedsWindow(locked, wrong) || NeedsWindow(wrong, wrong) {
		t.Fatal("NeedsWindow on the passphrase screen")
	}
	approved := agent.Status{State: agent.Disconnected, Activity: agent.Unlocking}
	if !NeedsWindow(approved, locked) {
		t.Fatal("the window does not come back for the passphrase after the login")
	}
	if NeedsWindow(mounted, agent.Status{State: agent.Locked, Activity: agent.Unlocking}) {
		t.Fatal("a busy state opens the window")
	}
}

func TestReactTo(t *testing.T) {
	locked := agent.Status{State: agent.Locked}
	mounted := agent.Status{State: agent.Mounted, Drive: "R:"}
	// The window on screen shows the status: it stays, and says it all.
	if r := ReactTo(locked, mounted, WindowState{Started: true, Shown: true}); r != (Reaction{}) {
		t.Fatalf("after the passphrase: %+v", r)
	}
	// The window closed while the drive was mounting: a notification.
	if r := ReactTo(locked, mounted, WindowState{Started: true}); r.Show || r.Notice != "Lecteur Retyc monté sur R:" {
		t.Fatalf("after the passphrase, window closed: %+v", r)
	}
	starting := agent.Status{State: agent.Disconnected, Activity: agent.Mounting}
	if r := ReactTo(starting, mounted, WindowState{}); r != (Reaction{}) {
		t.Fatalf("a silent start: %+v", r)
	}
	if r := ReactTo(starting, mounted, WindowState{Shown: true}); r != (Reaction{}) {
		t.Fatalf("a start by the user: %+v", r)
	}
	changed := agent.Status{State: agent.Locked, Problem: agent.ProblemKeyChanged}
	if r := ReactTo(mounted, changed, WindowState{Started: true}); !r.Show || r.Notice == "" {
		t.Fatalf("key changed: %+v", r)
	}
}

func TestLocalFilesScreens(t *testing.T) {
	for overlay, force := range map[Overlay]string{
		BusyLogout | OverlayLocal: ActLogoutForce, BusyRemount | OverlayLocal: ActRemountForce,
		BusyQuit | OverlayLocal: ActQuitForce,
	} {
		v := Describe(agent.Status{State: agent.Mounted, Drive: "R:"}, overlay)
		if v.Title != "Fichiers gardés sur ce poste" || len(v.Buttons) != 2 ||
			v.Buttons[0].ID != ActCancel || v.Buttons[1].ID != force {
			t.Errorf("overlay %d: %+v", overlay, v)
		}
	}
	if v := Describe(agent.Status{State: agent.Mounted}, BusyQuit); v.Title != "Des fichiers sont ouverts" {
		t.Fatalf("BusyQuit = %+v", v)
	}
}

func TestMenuEntries(t *testing.T) {
	byID := func(st agent.Status) map[string]MenuEntry {
		m := map[string]MenuEntry{}
		for _, e := range MenuEntries(st, transfer.Snapshot{}) {
			if !e.Separator {
				m[e.ID] = e
			}
		}

		return m
	}
	m := byID(agent.Status{State: agent.Mounted, Drive: "R:"})
	if !m[MenuIDOpenDrive].Enabled || m[MenuIDShow].Hidden || m[MenuIDShow].Label != MenuShowStatus.String() ||
		!m[MenuIDLogout].Enabled || !m[MenuIDSettings].Enabled {
		t.Fatalf("mounted menu = %+v", m)
	}
	m = byID(agent.Status{State: agent.Disconnected})
	if m[MenuIDOpenDrive].Enabled || m[MenuIDShow].Hidden || m[MenuIDShow].Label != MenuShowLogin.String() ||
		m[MenuIDLogout].Enabled {
		t.Fatalf("disconnected menu = %+v", m)
	}
	if m[MenuIDStatus].Label != "Déconnecté" || m[MenuIDStatus].Enabled {
		t.Fatalf("status line = %+v", m[MenuIDStatus])
	}
}

func TestActionMenuID(t *testing.T) {
	for act, want := range map[string]string{
		ActSettings: MenuIDSettings, ActLogout: MenuIDLogout, ActQuit: MenuIDQuit, ActOpenRetyc: MenuIDOpenRetyc,
		ActTransfer: MenuIDTransfer, ActSent: MenuIDSent, ActReceived: MenuIDReceived,
	} {
		if got, ok := ActionMenuID(act); !ok || got != want {
			t.Errorf("ActionMenuID(%q) = %q, %t; want %q", act, got, ok, want)
		}
	}
	for _, act := range []string{ActOpenDrive, ActClose, ActLogoutConfirm, ActLogin, ActQuitForce} {
		if got, ok := ActionMenuID(act); ok {
			t.Errorf("ActionMenuID(%q) = %q: the window runs it itself", act, got)
		}
	}
	// Every button of the status screen is handled.
	v := Describe(agent.Status{State: agent.Mounted, Drive: "R:"}, NoOverlay)
	for _, b := range append(append(v.Buttons, *v.Gear), v.Footer...) {
		if _, ok := ActionMenuID(b.ID); !ok && b.ID != ActOpenDrive {
			t.Errorf("button %q of the status screen has no handler", b.ID)
		}
	}
}

func TestTrayIcon(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		st   agent.Status
		want TrayBadge
	}{
		{"mounted", agent.Status{State: agent.Mounted, Drive: "R:"}, BadgeOK},
		{"files open", agent.Status{State: agent.Mounted, Drive: "R:", Problem: agent.ProblemFilesOpen}, BadgeWarn},
		{"unmounting", agent.Status{State: agent.Mounted, Activity: agent.Unmounting}, BadgeWarn},
		{"locked", agent.Status{State: agent.Locked}, BadgeWarn},
		{"disconnected", agent.Status{State: agent.Disconnected}, BadgeOff},
		{"session ended", agent.Status{State: agent.Disconnected, Problem: agent.ProblemSessionEnded}, BadgeOff},
		{"logging in", agent.Status{State: agent.Disconnected, Activity: agent.WaitingLogin}, BadgeWarn},
		{"offline", agent.Status{State: agent.Offline}, BadgeOffline},
		{"error", agent.Status{State: agent.Error, Problem: agent.ProblemVault}, BadgeError},
	}
	for _, c := range cases {
		if got := TrayIcon(c.st); got != c.want {
			t.Errorf("%s: TrayIcon = %d, want %d", c.name, got, c.want)
		}
	}
}
