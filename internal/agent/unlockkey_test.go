package agent

import (
	"errors"
	"testing"
)

func TestUnlockKeyStaysReady(t *testing.T) {
	s := noDriveSession()
	s.passphrase = "right"
	a := newNoMountAgent(t, &fakeBackend{session: s})
	if err := a.UnlockKey(nil); !errors.Is(err, ErrNotNow) {
		t.Fatalf("before the login = %v", err)
	}
	a.Start()
	seen := recordStates(a)
	wrong, right := []byte("wrong"), []byte("right")
	if err := a.UnlockKey(nil); !errors.Is(err, ErrNeedPassphrase) {
		t.Fatalf("locked = %v", err)
	}
	if err := a.UnlockKey(wrong); !errors.Is(err, ErrWrongPassphrase) {
		t.Fatalf("wrong = %v", err)
	}
	if err := a.UnlockKey([]byte{}); !errors.Is(err, ErrWrongPassphrase) {
		t.Fatalf("empty = %v", err)
	}
	if err := a.UnlockKey(right); err != nil {
		t.Fatalf("right = %v", err)
	}
	if string(wrong) != "\x00\x00\x00\x00\x00" || string(right) != "\x00\x00\x00\x00\x00" {
		t.Error("a passphrase was not wiped")
	}
	if st := a.Status(); st.State != Ready || st.Activity != Idle || len(seen()) != 0 {
		t.Errorf("status = %+v, states seen %v", st, seen())
	}
	if s.Mounted() {
		t.Error("the unlock mounted a drive")
	}
}

func TestUnlockKeyWithTheDrive(t *testing.T) {
	s := &fakeSession{unlockErr: ErrNeedPassphrase, passphrase: "right"}
	a, _ := newAgent(t, &fakeBackend{session: s})
	a.Start()
	if err := a.UnlockKey(nil); !errors.Is(err, ErrNeedPassphrase) || a.Status().State != Locked {
		t.Fatalf("locked = %v, %+v", err, a.Status())
	}
	if err := a.UnlockKey([]byte("right")); err != nil || a.Status().State != Mounted {
		t.Fatalf("unlock = %v, %+v", err, a.Status())
	}
	if err := a.UnlockKey(nil); err != nil {
		t.Fatalf("mounted = %v", err)
	}
}
