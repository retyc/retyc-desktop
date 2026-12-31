package vault

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

// fakeTPM is a wrapKey in memory.
type fakeTPM struct {
	key       *rsa.PrivateKey
	err       error // of every call, while set
	unwrapErr error
	created   int
}

func (f *fakeTPM) public() (*rsa.PublicKey, error) {
	switch {
	case f.err != nil:
		return nil, f.err
	case f.key == nil:
		return nil, errNoKey
	}

	return &f.key.PublicKey, nil
}

func (f *fakeTPM) create() (*rsa.PublicKey, error) {
	if f.err != nil {
		return nil, f.err
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, err
	}
	f.created++
	f.key = key

	return &key.PublicKey, nil
}

func (f *fakeTPM) unwrap(wrapped []byte) ([]byte, error) {
	if err := errors.Join(f.err, f.unwrapErr); err != nil {
		return nil, err
	}

	return rsa.DecryptOAEP(sha256.New(), nil, f.key, wrapped, nil)
}

func (f *fakeTPM) remove() error {
	if f.err != nil {
		return f.err
	}
	f.key = nil

	return nil
}

// machine is a vault directory with its TPM and its DPAPI, over the runs of the
// agent.
type machine struct {
	dir   string
	tpm   *fakeTPM
	dpapi *fakeSealer
}

func newMachine(t *testing.T) *machine {
	t.Helper()

	return &machine{dir: t.TempDir(), tpm: &fakeTPM{}, dpapi: newFakeSealer(t, "dpapi-user")}
}

// start returns the vault of another run.
func (m *machine) start() *Vault { return New(m.dir, &tpmSealer{key: m.tpm, outer: m.dpapi}) }

// under returns the Sealer that name names, "" without the file.
func (m *machine) under(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(m.dir, name)) //nolint:gosec // G304: the test's temporary directory
	if errors.Is(err, os.ErrNotExist) {
		return ""
	}
	var env envelope
	if err != nil || json.Unmarshal(raw, &env) != nil {
		t.Fatalf("%s: %v", name, err)
	}

	return env.Sealer
}

func mustSave(t *testing.T, v *Vault) {
	t.Helper()
	if err := errors.Join(v.SaveToken(&oauth2.Token{RefreshToken: secretToken}),
		v.SaveIdentity(&Identity{Secret: secretIdentity})); err != nil {
		t.Fatal(err)
	}
}

func mustLoad(t *testing.T, v *Vault) {
	t.Helper()
	tok, err := v.LoadToken()
	if err != nil || tok.RefreshToken != secretToken {
		t.Fatalf("LoadToken = %v", err)
	}
	id, err := v.LoadIdentity()
	if err != nil || id.Secret != secretIdentity {
		t.Fatalf("LoadIdentity = %v", err)
	}
}

var errBusy = errors.New("TPM busy")

func TestTPMSealer(t *testing.T) {
	m := newMachine(t)
	mustSave(t, m.start())
	mustLoad(t, m.start())
	if m.under(t, tokenFile) != tpmName || m.under(t, identityFile) != tpmName || m.tpm.created != 1 {
		t.Fatalf("under %s, %d keys made", m.under(t, tokenFile), m.tpm.created)
	}
	// DPAPI alone does not give the content.
	raw, _ := os.ReadFile(filepath.Join(m.dir, identityFile))
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatal(err)
	}
	b, err := m.dpapi.Open(identityFile, env.Data)
	if err != nil || bytes.Contains(b, []byte("SECRET")) {
		t.Fatalf("DPAPI alone: %v, or the secret in clear", err)
	}
}

// The files of an older version move under the TPM without a question.
func TestTPMUpgrade(t *testing.T) {
	m := newMachine(t)
	mustSave(t, New(m.dir, m.dpapi))
	mustLoad(t, m.start())
	if m.under(t, tokenFile) != tpmName || m.under(t, identityFile) != tpmName {
		t.Fatal("still under DPAPI")
	}
	mustLoad(t, m.start())
}

// Without a TPM, DPAPI serves, until there is one.
func TestTPMFallback(t *testing.T) {
	m := newMachine(t)
	m.tpm.err = errBusy
	v := m.start()
	mustSave(t, v)
	mustLoad(t, v)
	mustLoad(t, m.start())
	if m.under(t, tokenFile) != "dpapi-user" {
		t.Fatalf("under %q", m.under(t, tokenFile))
	}
	m.tpm.err = nil
	mustLoad(t, m.start())
	if m.under(t, tokenFile) != tpmName {
		t.Fatal("not upgraded")
	}
}

// A TPM that makes a key it cannot use is no TPM.
func TestTPMKeyThatDoesNotWork(t *testing.T) {
	m := newMachine(t)
	m.tpm.unwrapErr = errors.New("OAEP not supported")
	mustSave(t, m.start())
	if m.under(t, tokenFile) != "dpapi-user" || m.tpm.key != nil {
		t.Fatal("the useless key was used, or kept")
	}
}

// A TPM that fails for a while loses nothing and lowers nothing.
func TestTPMTransientFailure(t *testing.T) {
	m := newMachine(t)
	mustSave(t, m.start())
	m.tpm.err = errBusy
	v := m.start()
	if _, err := v.LoadToken(); !errors.Is(err, ErrUnavailable) || errors.Is(err, os.ErrNotExist) {
		t.Fatalf("LoadToken = %v, want ErrUnavailable", err)
	}
	if err := v.SaveToken(&oauth2.Token{RefreshToken: "new"}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("SaveToken = %v, want ErrUnavailable", err)
	}
	// The identity alone under the TPM is enough to refuse less for the token.
	if err := v.DeleteToken(); err != nil {
		t.Fatal(err)
	}
	if err := v.SaveToken(&oauth2.Token{RefreshToken: secretToken}); err == nil {
		t.Fatal("silently back to DPAPI")
	}
	m.tpm.err = nil
	if err := v.SaveToken(&oauth2.Token{RefreshToken: secretToken}); err != nil {
		t.Fatal(err)
	}
	mustLoad(t, v)
}

// A TPM cleared or replaced: the secrets are gone, the user signs in again.
func TestTPMCleared(t *testing.T) {
	for name, clearTPM := range map[string]func(*fakeTPM){
		"no key":      func(f *fakeTPM) { f.key = nil },
		"another key": func(f *fakeTPM) { _, _ = f.create() },
	} {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t)
			mustSave(t, m.start())
			clearTPM(m.tpm)
			v := m.start()
			if _, err := v.LoadToken(); !errors.Is(err, os.ErrNotExist) || errors.Is(err, ErrUnavailable) {
				t.Fatalf("LoadToken = %v, want os.ErrNotExist", err)
			}
			if _, err := v.LoadIdentity(); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("LoadIdentity = %v, want os.ErrNotExist", err)
			}
			mustSave(t, v)
			mustLoad(t, m.start())
		})
	}
}

func TestWipeRemovesTheKey(t *testing.T) {
	m := newMachine(t)
	v := m.start()
	mustSave(t, v)
	old, _ := os.ReadFile(filepath.Join(m.dir, identityFile))
	m.tpm.err = errBusy
	if err := v.Wipe(); !errors.Is(err, ErrKeyKept) || errors.Is(err, ErrUnavailable) {
		t.Fatalf("Wipe = %v, want ErrKeyKept", err)
	}
	if m.under(t, tokenFile)+m.under(t, identityFile) != "" {
		t.Fatal("a file is left")
	}
	m.tpm.err = nil
	if err := v.Wipe(); err != nil || m.tpm.key != nil {
		t.Fatalf("second Wipe = %v, or the key is left", err)
	}
	mustSave(t, v)
	// A copy of before the logout does not open.
	//nolint:gosec // G703: the test's temporary directory
	if err := os.WriteFile(filepath.Join(m.dir, identityFile), old, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := v.LoadIdentity(); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the old identity: %v", err)
	}
}

// The key of the keychain goes with the secrets, and the next login has another.
func TestWipeRemovesTheAESKey(t *testing.T) {
	dir, keys := t.TempDir(), &fakeKeys{}
	v := New(dir, newAESSealer(keys))
	mustSave(t, v)
	old, _ := os.ReadFile(filepath.Join(dir, identityFile)) //nolint:gosec // G304: the test's temporary directory
	if err := v.Wipe(); err != nil || keys.key != nil {
		t.Fatalf("Wipe = %v, or the key is left", err)
	}
	mustSave(t, v)
	if keys.created != 2 {
		t.Fatalf("%d keys made, want 2", keys.created)
	}
	//nolint:gosec // G703: the test's temporary directory
	if err := os.WriteFile(filepath.Join(dir, identityFile), old, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := v.LoadIdentity(); err == nil {
		t.Fatal("the old identity opened")
	}
}

// A TPM that is busy when a refresh saves its token does not lose it: the login
// read at the start proved the key.
func TestSealWithoutTheTPM(t *testing.T) {
	m := newMachine(t)
	mustSave(t, m.start())
	v := m.start()
	if _, err := v.LoadToken(); err != nil {
		t.Fatal(err)
	}
	m.tpm.err = errBusy
	if err := v.SaveToken(&oauth2.Token{RefreshToken: "rotated"}); err != nil {
		t.Fatalf("SaveToken with a busy TPM: %v", err)
	}
	m.tpm.err = nil
	if tok, err := m.start().LoadToken(); err != nil || tok.RefreshToken != "rotated" {
		t.Fatalf("LoadToken at the next start: %v", err)
	}
}

// A key replaced during the run does not seal for ever with the dead one.
func TestKeyReplacedDuringTheRun(t *testing.T) {
	later := func(s *tpmSealer) { s.checked = s.checked.Add(-recheckTime) }
	for name, c := range map[string]struct {
		replace func(*fakeTPM)
		notice  func(*testing.T, *tpmSealer, []byte)
	}{
		"replaced, noticed in time": {
			func(f *fakeTPM) { _, _ = f.create() },
			func(_ *testing.T, s *tpmSealer, _ []byte) { later(s) },
		},
		"deleted, noticed in time": {
			func(f *fakeTPM) { f.key = nil },
			func(_ *testing.T, s *tpmSealer, _ []byte) { later(s) },
		},
		"replaced, noticed at a read": {
			func(f *fakeTPM) { _, _ = f.create() },
			func(t *testing.T, s *tpmSealer, sealed []byte) {
				t.Helper()
				if _, err := s.Open(tokenFile, sealed); !errors.Is(err, errNoKey) {
					t.Fatalf("Open = %v", err)
				}
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t)
			s := &tpmSealer{key: m.tpm, outer: m.dpapi}
			sealed, err := s.Seal(tokenFile, []byte("x"))
			if err != nil {
				t.Fatal(err)
			}
			c.replace(m.tpm)
			c.notice(t, s, sealed)
			again, err := s.Seal(tokenFile, []byte("y"))
			if err != nil {
				t.Fatal(err)
			}
			if got, err := s.Open(tokenFile, again); err != nil || string(got) != "y" {
				t.Fatalf("sealed with a dead key: %v", err)
			}
		})
	}
	// The TPM not answering when it is time to look changes nothing.
	m := newMachine(t)
	s := &tpmSealer{key: m.tpm, outer: m.dpapi}
	if _, err := s.Seal(tokenFile, nil); err != nil {
		t.Fatal(err)
	}
	m.tpm.err = errBusy
	later(s)
	if _, err := s.Seal(tokenFile, nil); err != nil {
		t.Fatalf("Seal with a busy TPM: %v", err)
	}
	m.tpm.err = nil
	if err := s.RemoveKey(); err != nil || s.proven != nil {
		t.Fatalf("RemoveKey = %v, or the key is still known", err)
	}
}

// An unusable TPM is tried once per run, and a vault about to be wiped makes no
// key.
func TestTPMTriedOnce(t *testing.T) {
	m := newMachine(t)
	mustSave(t, New(m.dir, m.dpapi))
	m.tpm.unwrapErr = errors.New("OAEP not supported")
	v := m.start()
	mustLoad(t, v)
	mustSave(t, v)
	if m.tpm.created != 1 {
		t.Errorf("%d keys made by an unusable TPM, want 1", m.tpm.created)
	}
	m.tpm.unwrapErr = nil
	v = m.start()
	v.Retire()
	v.BindTokens("https://api.test:443", true) // LoadToken saves too
	mustLoad(t, v)
	if m.tpm.created != 1 || m.under(t, tokenFile) != "dpapi-user" {
		t.Errorf("a retired vault made a key (%d)", m.tpm.created)
	}
	mustLoad(t, m.start())
	if m.under(t, tokenFile) != tpmName {
		t.Error("the next start does not try the TPM again")
	}
}

// slowSealer lets another goroutine in while it opens.
type slowSealer struct {
	*fakeSealer
	opening chan struct{}
}

func (s slowSealer) Open(purpose string, sealed []byte) ([]byte, error) {
	b, err := s.fakeSealer.Open(purpose, sealed)
	select {
	case s.opening <- struct{}{}:
		time.Sleep(50 * time.Millisecond)
	default: // told already
	}

	return b, err
}

// A token saved while an older one is bound to its API is not overwritten.
func TestBindDoesNotOverwriteARefresh(t *testing.T) {
	dir := t.TempDir()
	s := slowSealer{newFakeSealer(t, "fake"), make(chan struct{}, 1)}
	v := New(dir, s)
	if err := v.SaveToken(&oauth2.Token{RefreshToken: "old"}); err != nil {
		t.Fatal(err)
	}
	v.BindTokens("https://api.test:443", true)
	saved := make(chan error, 1)
	go func() {
		<-s.opening
		saved <- v.SaveToken(&oauth2.Token{RefreshToken: "new"})
	}()
	if _, err := v.LoadToken(); err != nil {
		t.Fatal(err)
	}
	if err := <-saved; err != nil {
		t.Fatal(err)
	}
	if tok, err := v.LoadToken(); err != nil || tok.RefreshToken != "new" {
		t.Fatalf("LoadToken = %+v, %v, want the newer token", tok, err)
	}
}
