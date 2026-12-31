package vault

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"testing"

	"golang.org/x/oauth2"
)

// fakeKeys is a keyStore in memory.
type fakeKeys struct {
	key     []byte
	err     error // of load, while set
	loads   int
	created byte
}

func (f *fakeKeys) load() ([]byte, error) {
	f.loads++
	switch {
	case f.err != nil:
		return nil, f.err
	case f.key == nil:
		return nil, errNoKey
	}

	return bytes.Clone(f.key), nil
}

func (f *fakeKeys) create() ([]byte, error) {
	f.created++
	f.key = bytes.Repeat([]byte{f.created}, keySize)

	return bytes.Clone(f.key), nil
}

func (f *fakeKeys) remove() error {
	if f.err != nil {
		return f.err
	}
	f.key = nil

	return nil
}

func TestAESRoundTrip(t *testing.T) {
	keys := &fakeKeys{}
	s := newAESSealer(keys)
	plain := []byte("AGE-SECRET-KEY-PQ-1SECRET")
	sealed, err := s.Seal("identity.sealed", plain)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte("SECRET")) {
		t.Fatal("sealed data holds the secret in clear")
	}
	again, err := s.Seal("identity.sealed", plain)
	if err != nil || bytes.Equal(sealed, again) {
		t.Fatalf("the same nonce was used twice (%v)", err)
	}
	next := newAESSealer(keys) // the next run of the agent
	got, err := next.Open("identity.sealed", sealed)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("Open = %q, %v", got, err)
	}
	if keys.created != 1 {
		t.Errorf("%d keys made, want 1", keys.created)
	}
	if _, err := next.Open("token.sealed", sealed); err == nil {
		t.Error("a blob sealed for one purpose opened for another")
	}
	sealed[len(sealed)-1] ^= 1
	if _, err := next.Open("identity.sealed", sealed); err == nil {
		t.Error("altered data opened")
	}
	if _, err := next.Open("identity.sealed", []byte("short")); err == nil {
		t.Error("truncated data opened")
	}
}

// A key is made when there is none, never because it cannot be read.
func TestAESKeyNeverReplaced(t *testing.T) {
	locked := errors.New("locked")
	keys := &fakeKeys{err: locked}
	s := newAESSealer(keys)
	if _, err := s.Seal("token.sealed", []byte("x")); !errors.Is(err, locked) || keys.created != 0 {
		t.Fatalf("Seal with a locked store: %v, %d keys made", err, keys.created)
	}
	keys.err = nil
	if _, err := s.Open("token.sealed", make([]byte, 64)); !errors.Is(err, errNoKey) || keys.created != 0 {
		t.Fatalf("Open without a key: %v, %d keys made", err, keys.created)
	}
	if _, err := s.Seal("token.sealed", []byte("x")); err != nil || keys.created != 1 {
		t.Fatalf("Seal once unlocked: %v, %d keys made", err, keys.created)
	}
	keys.key = []byte("short")
	if _, err := newAESSealer(keys).Seal("token.sealed", nil); err == nil || keys.created != 1 {
		t.Fatalf("a key of another size: %v, %d keys made", err, keys.created)
	}
}

// A locked or refused store is not a logged out agent.
func TestAESLockedIsUnavailable(t *testing.T) {
	dir, keys := t.TempDir(), &fakeKeys{}
	tok := &oauth2.Token{RefreshToken: "secret"}
	if err := New(dir, newAESSealer(keys)).SaveToken(tok); err != nil {
		t.Fatal(err)
	}
	keys.err = errors.New("locked")
	v := New(dir, newAESSealer(keys))
	if _, err := v.LoadToken(); !errors.Is(err, ErrUnavailable) || errors.Is(err, os.ErrNotExist) {
		t.Fatalf("LoadToken = %v, want ErrUnavailable", err)
	}
	keys.err = nil
	if got, err := v.LoadToken(); err != nil || got.RefreshToken != tok.RefreshToken {
		t.Fatalf("LoadToken once unlocked: %v", err)
	}
	keys.key = nil // the user deleted it
	_, err := New(dir, newAESSealer(keys)).LoadToken()
	if !errors.Is(err, os.ErrNotExist) || errors.Is(err, ErrUnavailable) {
		t.Fatalf("LoadToken without its key = %v, want os.ErrNotExist: it will never open", err)
	}
}

// The user who refused the key is not asked at each use of the vault.
func TestAESRefusalRemembered(t *testing.T) {
	dir, keys := t.TempDir(), &fakeKeys{}
	if err := New(dir, newAESSealer(keys)).SaveToken(&oauth2.Token{}); err != nil {
		t.Fatal(err)
	}
	keys.err, keys.loads = fmt.Errorf("status: %w", errRefused), 0
	s := newAESSealer(keys)
	v := New(dir, s)
	refused := func(loads int) {
		t.Helper()
		_, err := v.LoadToken()
		serr := v.SaveToken(&oauth2.Token{})
		if !errors.Is(err, ErrUnavailable) || !errors.Is(serr, ErrUnavailable) || keys.loads != loads {
			t.Fatalf("load %v, save %v, asked %d times, want %d", err, serr, keys.loads, loads)
		}
	}
	refused(1)
	v.AskAgain()
	refused(2)
	s.refused = s.refused.Add(-refusalTime)
	refused(3)
	keys.err = nil
	v.AskAgain()
	if _, err := v.LoadToken(); err != nil || keys.created != 1 {
		t.Fatalf("LoadToken once allowed: %v, %d keys made", err, keys.created)
	}
}

// blockedKeys is a keyStore whose user never answers.
type blockedKeys struct{ asked chan struct{} }

func (b blockedKeys) load() ([]byte, error) {
	b.asked <- struct{}{}
	select {}
}

func (blockedKeys) remove() error { return nil }

func (blockedKeys) create() ([]byte, error) { return nil, errNoKey }

func TestAbandon(t *testing.T) {
	keys := blockedKeys{asked: make(chan struct{}, 2)}
	v := New(t.TempDir(), newAESSealer(keys))
	saved := make(chan error, 1)
	go func() { saved <- v.SaveToken(&oauth2.Token{AccessToken: "x"}) }()
	<-keys.asked
	v.Abandon()
	v.Abandon()
	if err := <-saved; !errors.Is(err, errAbandoned) {
		t.Errorf("the save that waited: %v", err)
	}
	if err := v.SaveToken(&oauth2.Token{AccessToken: "x"}); !errors.Is(err, errAbandoned) {
		t.Errorf("a later save: %v", err)
	}
	if len(keys.asked) != 0 {
		t.Error("the user was asked again")
	}
}
