package ui

import (
	"strings"
	"testing"

	"github.com/retyc/retyc-desktop/internal/agent"
	"github.com/retyc/retyc-desktop/internal/unsent"
)

func TestUnsentNotice(t *testing.T) {
	for _, tc := range []struct {
		b    unsent.Batch
		want string
	}{
		{unsent.Batch{Saved: 1}, "Un fichier n'a pas pu être envoyé."},
		{unsent.Batch{Saved: 100}, "100 fichiers n'ont pas pu être envoyés."},
		{unsent.Batch{Held: 2}, "2 fichiers n'ont pu être ni envoyés, ni copiés."},
		{unsent.Batch{Exposed: 1}, "Un fichier n'a pu être ni envoyé, ni gardé."},
		{unsent.Batch{Unchanged: 1}, "Un fichier n'a pas pu être redimensionné."},
	} {
		if got := UnsentNotice(tc.b); !strings.HasPrefix(got, tc.want) {
			t.Errorf("%+v: %q", tc.b, got)
		}
	}
}

func TestWithUnsent(t *testing.T) {
	offers := func(v View) bool {
		for _, b := range v.Buttons {
			if b.ID == ActOpenUnsent {
				return !b.Primary
			}
		}

		return false
	}
	mounted := agent.Status{State: agent.Mounted, Drive: "R:"}
	files := unsent.State{Files: true}
	for name, st := range map[string]agent.Status{
		"mounted": mounted, "logged out": {State: agent.Disconnected}, "locked": {State: agent.Locked},
		"offline": {State: agent.Offline},
	} {
		if v := WithUnsent(Describe(st, NoOverlay), NoOverlay, files); !offers(v) {
			t.Errorf("%s: the folder is not offered", name)
		}
	}
	if offers(WithUnsent(Describe(mounted, NoOverlay), NoOverlay, unsent.State{})) {
		t.Error("an empty folder is offered")
	}
	if offers(WithUnsent(Describe(mounted, ConfirmLogout), ConfirmLogout, files)) {
		t.Error("the folder is offered in a question")
	}
	v := WithUnsent(Describe(mounted, NoOverlay), NoOverlay, unsent.State{Held: 1})
	if offers(v) || v.Tone != "warning" || v.Message != txtUnsentHeld.String() {
		t.Errorf("held files: %+v", v)
	}
}
