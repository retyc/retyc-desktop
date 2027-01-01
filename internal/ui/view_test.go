package ui

import (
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
			name:   "no key with web app",
			st:     agent.Status{State: agent.Error, Problem: agent.ProblemNoKey, WebURL: "https://app.test/"},
			screen: "message", primary: ActOpenWeb,
		},
		{
			name: "no key without web app", st: agent.Status{State: agent.Error, Problem: agent.ProblemNoKey},
			screen: "message", primary: ActRetry,
		},

		{
			name: "ready without account", st: agent.Status{State: agent.Ready},
			screen: "status", primary: ActTransfer,
			check: func(v View) bool { return v.Account == "" && v.Hint == txtStaysInTray.String() },
		},
		{
			name: "confirm logout", st: agent.Status{State: agent.Ready}, overlay: ConfirmLogout,
			screen: "message", primary: ActLogoutConfirm,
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
		agent.ProblemVault, agent.ProblemNoKey, agent.ProblemSessionEnded, agent.ProblemLoginExpired,
		agent.ProblemLoginDenied, agent.ProblemLoginFailed, agent.ProblemUnreachable, agent.ProblemUpgrade,
		agent.ProblemForbidden, agent.ProblemRevoke, agent.ProblemKeyring, agent.ProblemOtherKeyring,
	} {
		if title, msg := problemText(p); title == generic || msg == "" {
			t.Errorf("problem %q has no text of its own", p)
		}
	}
}

func TestTooltipAndMenu(t *testing.T) {
	if got := ShowLabel(agent.Status{State: agent.Disconnected}); got != MenuShowLogin.String() {
		t.Fatalf("ShowLabel = %q", got)
	}
	if got := StatusLine(agent.Status{State: agent.Offline}); got != "Hors ligne" {
		t.Fatalf("StatusLine = %q", got)
	}
	// A tooltip holds 127 characters.
	for _, p := range []agent.Problem{agent.ProblemVault, agent.ProblemKeyring, agent.ProblemUpgrade} {
		if n := len([]rune(Tooltip(agent.Status{State: agent.Error, Problem: p}))); n > 127 {
			t.Fatalf("tooltip of %q: %d characters", p, n)
		}
	}
}

func TestNeedsWindow(t *testing.T) {
	ready := agent.Status{State: agent.Ready}
	noKey := agent.Status{State: agent.Error, Problem: agent.ProblemNoKey}
	if !NeedsWindow(ready, noKey) || NeedsWindow(noKey, noKey) {
		t.Fatal("NeedsWindow on a problem")
	}
	if NeedsWindow(ready, agent.Status{State: agent.Offline}) {
		t.Fatal("going offline opens the window")
	}
	if NeedsWindow(ready, agent.Status{State: agent.Disconnected, Activity: agent.Starting}) {
		t.Fatal("a busy state opens the window")
	}
}

func TestMenuEntries(t *testing.T) {
	byID := func(st agent.Status) map[string]MenuEntry {
		m := map[string]MenuEntry{}
		for _, e := range MenuEntries(st, transfer.Snapshot{}, "") {
			if !e.Separator {
				m[e.ID] = e
			}
		}

		return m
	}
	m := byID(agent.Status{State: agent.Ready})
	if m[MenuIDShow].Hidden || m[MenuIDShow].Label != MenuShowStatus.String() ||
		!m[MenuIDLogout].Enabled || !m[MenuIDSettings].Enabled {
		t.Fatalf("ready menu = %+v", m)
	}
	m = byID(agent.Status{State: agent.Disconnected})
	if m[MenuIDShow].Hidden || m[MenuIDShow].Label != MenuShowLogin.String() ||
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
		ActTransfer: MenuIDTransfer, ActSent: MenuIDSent, ActReceived: MenuIDReceived, ActUpdate: MenuIDUpdate,
	} {
		if got, ok := ActionMenuID(act); !ok || got != want {
			t.Errorf("ActionMenuID(%q) = %q, %t; want %q", act, got, ok, want)
		}
	}
	for _, act := range []string{ActClose, ActLogoutConfirm, ActLogin, ActQuitConfirm} {
		if got, ok := ActionMenuID(act); ok {
			t.Errorf("ActionMenuID(%q) = %q: the window runs it itself", act, got)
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
		{"ready", agent.Status{State: agent.Ready}, BadgeOK},
		{"ready, at work", agent.Status{State: agent.Ready, Activity: agent.Starting}, BadgeWarn},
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
