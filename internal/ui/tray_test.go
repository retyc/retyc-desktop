package ui

import (
	"slices"
	"strings"
	"testing"

	"github.com/retyc/retyc-desktop/internal/agent"
	"github.com/retyc/retyc-desktop/internal/transfer"
)

// offered returns the actions of v.
func offered(v View) []string {
	var ids []string
	for _, b := range slices.Concat(v.Buttons, v.Footer) {
		ids = append(ids, b.ID)
	}
	if v.Gear != nil {
		ids = append(ids, v.Gear.ID)
	}

	return ids
}

// On a desktop without icons, all that the menu offers is in the window,
// whatever the state of the agent.
func TestWithoutTray(t *testing.T) {
	var states []agent.Status
	for _, p := range []agent.Problem{agent.NoProblem, agent.ProblemKeyring, agent.ProblemSessionEnded} {
		states = append(states, agent.Status{State: agent.Disconnected, Problem: p})
	}
	for _, a := range []agent.Activity{agent.Starting, agent.WaitingLogin} {
		states = append(states, agent.Status{State: agent.Disconnected, Activity: a})
	}
	for _, p := range []agent.Problem{
		agent.ProblemVault, agent.ProblemKeyring, agent.ProblemNoKey, agent.ProblemUpgrade, agent.ProblemForbidden,
		agent.ProblemOtherKeyring, agent.ProblemInternal,
	} {
		states = append(states, agent.Status{State: agent.Error, Problem: p, WebURL: "https://example.com"})
	}
	states = append(states, agent.Status{State: agent.Ready},
		agent.Status{State: agent.Offline, Problem: agent.ProblemUnreachable})
	for _, st := range states {
		v := WithoutTray(DescribeWindow(st, NoOverlay, transfer.Snapshot{}, NothingCopied), st)
		want := []string{ActSettings, ActQuit}
		if st.State != agent.Disconnected {
			want = append(want, ActLogout)
		}
		if ShowsTransfer(st) {
			want = append(want, ActTransfer, ActTransfers)
		}
		got := offered(v)
		for _, id := range want {
			if n := len(slices.DeleteFunc(slices.Clone(got), func(g string) bool { return g != id })); n != 1 {
				t.Errorf("%s/%s/%q: %q is offered %d times", st.State, st.Activity, st.Problem, id, n)
			}
		}
		if v.Hint == txtStaysInTray.String() {
			t.Errorf("%s: the hint tells of an icon", st.State)
		}
	}
}

// The questions keep to their answers; the other screens lead back.
func TestWithoutTrayOverlays(t *testing.T) {
	ready := agent.Status{State: agent.Ready}
	for _, o := range []Overlay{ConfirmLogout, ConfirmQuit, ConfirmQuitTransfer} {
		v := DescribeWindow(ready, o, transfer.Snapshot{}, NothingCopied)
		if got := WithoutTray(v, ready); got.Gear != nil || len(got.Footer) != 0 {
			t.Errorf("overlay %d offers %q", o, offered(got))
		}
	}
	for _, o := range []Overlay{TransferOverlay, TransfersOverlay} {
		v := WithoutTray(DescribeWindow(ready, o, transfer.Snapshot{}, NothingCopied), ready)
		if got := offered(v); !slices.Contains(got, ActShowState) || !slices.Contains(got, ActQuit) {
			t.Errorf("overlay %d offers %q", o, got)
		}
	}
	if id, ok := ActionMenuID(ActShowState); !ok || id != MenuIDShow {
		t.Errorf("ActShowState is %q", id)
	}
}

func TestWithStaleFileManager(t *testing.T) {
	ready := agent.Status{State: agent.Ready}
	v := DescribeWindow(ready, NoOverlay, transfer.Snapshot{}, NothingCopied)
	if got := WithStaleFileManager(v, ""); got.Hint != v.Hint {
		t.Errorf("without one: %q", got.Hint)
	}
	before := len(v.Buttons)
	if got := WithStaleFileManager(v, "caja"); !slices.Contains(offered(got), ActRestartFiles) ||
		!strings.Contains(got.Hint, "copie en cours") || len(v.Buttons) != before {
		t.Errorf("caja: %+v", got)
	}
	out := DescribeWindow(agent.Status{State: agent.Disconnected}, NoOverlay, transfer.Snapshot{}, NothingCopied)
	if got := WithStaleFileManager(out, "caja"); got.Hint != out.Hint || len(got.Buttons) != len(out.Buttons) {
		t.Errorf("logged out: %q", got.Hint)
	}
}

func TestWithRestart(t *testing.T) {
	for _, st := range []agent.Status{{State: agent.Ready}, {State: agent.Disconnected}} {
		v := DescribeWindow(st, NoOverlay, transfer.Snapshot{}, NothingCopied)
		before := len(v.Buttons)
		got := WithRestart(v)
		if !slices.Contains(offered(got), ActRestart) || !strings.Contains(got.Hint, "mis à jour") ||
			len(v.Buttons) != before {
			t.Errorf("%s: %+v", st.State, got)
		}
	}
	v := DescribeWindow(agent.Status{State: agent.Ready}, TransferOverlay, transfer.Snapshot{}, NothingCopied)
	if slices.Contains(offered(WithRestart(v)), ActRestart) {
		t.Error("offered on the transfer")
	}
}

func TestWithUpdate(t *testing.T) {
	for _, st := range []agent.Status{{State: agent.Ready}, {State: agent.Disconnected}} {
		v := DescribeWindow(st, NoOverlay, transfer.Snapshot{}, NothingCopied)
		before := len(v.Buttons)
		if got := WithUpdate(v, ""); slices.Contains(offered(got), ActUpdate) {
			t.Errorf("%s: offered without a release", st.State)
		}
		got := WithUpdate(v, "1.3.0")
		last := got.Buttons[len(got.Buttons)-1]
		if last != (Button{ActUpdate, "Télécharger la version 1.3.0", false}) || len(v.Buttons) != before {
			t.Errorf("%s: %+v", st.State, got)
		}
	}
	v := DescribeWindow(agent.Status{State: agent.Ready}, TransferOverlay, transfer.Snapshot{}, NothingCopied)
	if slices.Contains(offered(WithUpdate(v, "1.3.0")), ActUpdate) {
		t.Error("offered on the transfer")
	}
}

// A version the service refuses always leads to the download, once.
func TestUpgradeRequiredOffersTheDownload(t *testing.T) {
	for _, state := range []agent.State{agent.Error, agent.Disconnected} {
		st := agent.Status{State: state, Problem: agent.ProblemUpgrade}
		for _, version := range []string{"", "1.3.0"} {
			n := 0
			for _, id := range offered(WithUpdate(Describe(st, NoOverlay), version)) {
				if id == ActUpdate {
					n++
				}
			}
			if n != 1 {
				t.Errorf("%s, release %q: offered %d times", state, version, n)
			}
		}
	}
}

func TestUpdateInTheMenu(t *testing.T) {
	for _, version := range []string{"", "1.3.0"} {
		entries := MenuEntries(agent.Status{State: agent.Ready}, transfer.Snapshot{}, version)
		i := slices.IndexFunc(entries, func(e MenuEntry) bool { return e.ID == MenuIDUpdate })
		if i < 0 || entries[i].Hidden != (version == "") || !strings.HasSuffix(entries[i].Label, version) {
			t.Errorf("release %q: %+v", version, entries)
		}
	}
}

func TestLosesTransfer(t *testing.T) {
	for what, c := range map[string]struct {
		tr   transfer.Snapshot
		want bool
	}{
		"nothing":    {transfer.Snapshot{}, false},
		"items":      {transfer.Snapshot{Items: []transfer.Item{{}}}, true},
		"reading":    {transfer.Snapshot{Adding: true}, true},
		"waiting":    {transfer.Snapshot{Waiting: 1}, true},
		"sending":    {transfer.Snapshot{Phase: transfer.Sending}, true},
		"sent":       {transfer.Snapshot{Phase: transfer.Sent, Result: &transfer.Result{}}, false},
		"passphrase": {transfer.Snapshot{Phase: transfer.Sent, Result: &transfer.Result{Passphrase: "x"}}, true},
	} {
		if got := LosesTransfer(c.tr); got != c.want {
			t.Errorf("%s: %t", what, got)
		}
	}
}
