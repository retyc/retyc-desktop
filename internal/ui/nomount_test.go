package ui

import (
	"strings"
	"testing"

	"github.com/retyc/retyc-desktop/internal/agent"
	"github.com/retyc/retyc-desktop/internal/transfer"
)

func TestReadyScreen(t *testing.T) {
	ready := agent.Status{State: agent.Ready, NoMount: true, Account: "alice@example.test"}
	v := Describe(ready, NoOverlay)
	ids := []string{}
	for _, b := range append(append(v.Buttons, *v.Gear), v.Footer...) {
		ids = append(ids, b.ID)
		if _, ok := ActionMenuID(b.ID); !ok && b.ID != ActTransfers {
			t.Errorf("button %q of the ready screen has no handler", b.ID)
		}
	}
	if v.Screen != "status" || v.Tone != "success" || v.Title != "Prêt" ||
		v.Account != "Connecté en tant que alice@example.test" || !v.Buttons[0].Primary ||
		strings.Join(ids, ",") != "transfer,transfers,open-retyc,settings,logout,quit" {
		t.Fatalf("view = %+v", v)
	}
	if got := Tooltip(ready); got != "Retyc — Prêt" {
		t.Errorf("Tooltip = %q", got)
	}
	if got := ShowLabel(ready); got != MenuShowStatus.String() {
		t.Errorf("ShowLabel = %q", got)
	}
	if got := TrayIcon(ready); got != BadgeOK {
		t.Errorf("TrayIcon = %d", got)
	}
	ready.Activity = agent.Starting
	if got := TrayIcon(ready); got != BadgeWarn {
		t.Errorf("TrayIcon at work = %d", got)
	}
}

func TestNoMountMenuHidesTheDrive(t *testing.T) {
	for _, state := range []agent.State{agent.Disconnected, agent.Ready, agent.Offline, agent.Error} {
		for _, noMount := range []bool{false, true} {
			for _, e := range MenuEntries(agent.Status{State: state, NoMount: noMount}, transfer.Snapshot{}) {
				if e.ID == MenuIDOpenDrive && e.Hidden != noMount {
					t.Errorf("%s, NoMount %t: open-drive hidden = %t", state, noMount, e.Hidden)
				}
			}
		}
	}
}

// TestNoMountTextsNameNoDrive walks what an agent without the drive can
// show: none of it speaks of the drive, nor of a passphrase.
func TestNoMountTextsNameNoDrive(t *testing.T) {
	var statuses []agent.Status
	add := func(state agent.State, activity agent.Activity, problems ...agent.Problem) {
		for _, p := range problems {
			statuses = append(statuses, agent.Status{State: state, Activity: activity, Problem: p, NoMount: true})
		}
	}
	add(agent.Disconnected, agent.Idle, agent.NoProblem, agent.ProblemSessionEnded, agent.ProblemLoginExpired,
		agent.ProblemLoginDenied, agent.ProblemLoginFailed, agent.ProblemUnreachable, agent.ProblemUpgrade,
		agent.ProblemVault, agent.ProblemKeyring)
	add(agent.Disconnected, agent.Starting, agent.NoProblem)
	add(agent.Disconnected, agent.WaitingLogin, agent.NoProblem)
	add(agent.Ready, agent.Idle, agent.NoProblem)
	add(agent.Offline, agent.Idle, agent.ProblemUnreachable)
	add(agent.Error, agent.Idle, agent.ProblemVault, agent.ProblemKeyring, agent.ProblemNoKey, agent.ProblemUpgrade,
		agent.ProblemOtherKeyring, agent.ProblemForbidden, agent.ProblemInternal)
	statuses = append(statuses, agent.Status{
		State: agent.Error, Problem: agent.ProblemOtherKeyring, LoginProblem: agent.ProblemLoginExpired, NoMount: true,
	})

	check := func(what string, st agent.Status, texts ...string) {
		for _, text := range texts {
			low := strings.ToLower(text)
			for _, word := range []string{
				"lecteur", "explorateur", "winfsp", "mont", "passphrase", "drive", "explorer",
			} {
				if strings.Contains(low, word) {
					t.Errorf("%s, %s/%s/%q: %q", what, st.State, st.Activity, st.Problem, text)
				}
			}
		}
	}
	for _, st := range statuses {
		for _, overlay := range []Overlay{NoOverlay, ConfirmLogout, SettingsOverlay, ConfirmQuit, TransfersOverlay} {
			v := DescribeWindow(st, overlay, transfer.Snapshot{}, NothingCopied)
			check("screen", st, v.Title, v.Message, v.Hint)
			for _, b := range v.Buttons {
				check("button", st, b.Label)
			}
		}
		check("notice", st, Tooltip(st), AttentionNotice(st), ConfirmReloginText(st, transfer.Snapshot{}))
		for _, e := range MenuEntries(st, transfer.Snapshot{}) {
			if !e.Hidden {
				check("menu", st, e.Label)
			}
		}
	}
}

func TestReactToReady(t *testing.T) {
	ready := agent.Status{State: agent.Ready, NoMount: true}
	starting := agent.Status{State: agent.Disconnected, Activity: agent.Starting, NoMount: true}
	offline := agent.Status{State: agent.Offline, Problem: agent.ProblemUnreachable, NoMount: true}
	cases := []struct {
		name   string
		before agent.Status
		w      WindowState
		want   Reaction
	}{
		{"silent start", starting, WindowState{}, Reaction{}},
		{"login, window shown", starting, WindowState{Started: true, Shown: true}, Reaction{}},
		{"login, window closed", starting, WindowState{Started: true}, Reaction{Notice: "Retyc est prêt"}},
		{"network back", offline, WindowState{Started: true}, Reaction{}},
	}
	for _, tc := range cases {
		if got := ReactTo(tc.before, ready, tc.w); got != tc.want {
			t.Errorf("%s: %+v, want %+v", tc.name, got, tc.want)
		}
	}
	ended := agent.Status{State: agent.Disconnected, Problem: agent.ProblemSessionEnded, NoMount: true}
	if r := ReactTo(ready, ended, WindowState{Started: true}); !r.Show || r.Notice == "" {
		t.Errorf("session ended: %+v", r)
	}
}
