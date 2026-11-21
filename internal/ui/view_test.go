package ui

import (
	"strings"
	"testing"

	"github.com/retyc/retyc-desktop/internal/agent"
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
			name: "mounted", st: agent.Status{State: agent.Mounted, Drive: "R:"},
			screen: "message", primary: ActOpenDrive,
			check: func(v View) bool { return strings.Contains(v.Message, "R:") },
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
	if ShowLabel(mounted) != "" {
		t.Fatal("the window is offered while the drive is mounted")
	}
	if got := ShowLabel(agent.Status{State: agent.Disconnected}); got != MenuShowLogin {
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
	r := ReactTo(locked, mounted, WindowState{Started: true, Shown: true})
	if !r.Hide || r.Notice != "Lecteur Retyc monté sur R:" {
		t.Fatalf("after the passphrase: %+v", r)
	}
	if r := ReactTo(locked, mounted, WindowState{Started: true, Shown: true, Settings: true}); r.Hide {
		t.Fatal("a remount from the settings closed them")
	}
	if r := ReactTo(locked, mounted, WindowState{}); r.Hide || r.Notice != "" {
		t.Fatalf("a silent start: %+v", r)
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
		for _, e := range MenuEntries(st) {
			if !e.Separator {
				m[e.ID] = e
			}
		}

		return m
	}
	m := byID(agent.Status{State: agent.Mounted, Drive: "R:"})
	if !m[MenuIDOpenDrive].Enabled || !m[MenuIDShow].Hidden || !m[MenuIDLogout].Enabled || !m[MenuIDSettings].Enabled {
		t.Fatalf("mounted menu = %+v", m)
	}
	m = byID(agent.Status{State: agent.Disconnected})
	if m[MenuIDOpenDrive].Enabled || m[MenuIDShow].Hidden || m[MenuIDShow].Label != MenuShowLogin ||
		m[MenuIDLogout].Enabled {
		t.Fatalf("disconnected menu = %+v", m)
	}
	if m[MenuIDStatus].Label != "Déconnecté" || m[MenuIDStatus].Enabled {
		t.Fatalf("status line = %+v", m[MenuIDStatus])
	}
}
