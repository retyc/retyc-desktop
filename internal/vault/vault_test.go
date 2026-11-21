package vault

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

// fakeSealer seals with AES-GCM under a random key, the purpose as
// additional data: like DPAPI with its entropy, a blob sealed for one
// purpose does not open for another, nor under another key.
type fakeSealer struct {
	name string
	aead cipher.AEAD
}

func newFakeSealer(t *testing.T, name string) *fakeSealer {
	t.Helper()
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}

	return &fakeSealer{name: name, aead: aead}
}

func (s *fakeSealer) Name() string { return s.name }

func (s *fakeSealer) Seal(purpose string, plain []byte) ([]byte, error) {
	nonce := make([]byte, s.aead.NonceSize())
	_, _ = rand.Read(nonce)

	return s.aead.Seal(nonce, nonce, plain, []byte(purpose)), nil
}

func (s *fakeSealer) Open(purpose string, sealed []byte) ([]byte, error) {
	n := s.aead.NonceSize()
	if len(sealed) < n {
		return nil, errors.New("short")
	}

	return s.aead.Open(nil, sealed[:n], sealed[n:], []byte(purpose))
}

const (
	secretToken    = "refresh-SECRET-1234"
	secretIdentity = "AGE-SECRET-KEY-PQ-1SECRETSECRET" //nolint:gosec // G101: a fake secret to look for
)

func TestVaultRoundTrip(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "vault")
	v := New(dir, newFakeSealer(t, "fake"))

	if _, err := v.LoadToken(); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("LoadToken of an empty vault = %v, want os.ErrNotExist", err)
	}
	if _, err := v.LoadIdentity(); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("LoadIdentity of an empty vault = %v, want os.ErrNotExist", err)
	}

	tok := &oauth2.Token{AccessToken: "a", RefreshToken: secretToken, Expiry: time.Unix(1800000000, 0).UTC()}
	if err := v.SaveToken(tok); err != nil {
		t.Fatal(err)
	}
	id := &Identity{KeyID: "k1", PublicKey: "age1pq1x", PrivateKeyEncSHA256: "ab", Secret: secretIdentity}
	if err := v.SaveIdentity(id); err != nil {
		t.Fatal(err)
	}

	got, err := v.LoadToken()
	if err != nil || got.RefreshToken != secretToken || !got.Expiry.Equal(tok.Expiry) {
		t.Fatalf("LoadToken = %+v, %v", got, err)
	}
	gotID, err := v.LoadIdentity()
	if err != nil || *gotID != *id {
		t.Fatalf("LoadIdentity = %+v, %v", gotID, err)
	}

	// Nothing in clear on disk.
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		b, _ := os.ReadFile(filepath.Join(dir, e.Name())) //nolint:gosec // G304: the test's temporary directory
		if bytes.Contains(b, []byte("SECRET")) {
			t.Fatalf("%s holds a secret in clear", e.Name())
		}
	}

	if err := v.Wipe(); err != nil {
		t.Fatal(err)
	}
	if err := v.Wipe(); err != nil {
		t.Fatalf("second Wipe: %v", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("Wipe left %v", entries)
	}
}

func TestVaultPurposeBinding(t *testing.T) {
	dir := t.TempDir()
	v := New(dir, newFakeSealer(t, "fake"))
	if err := v.SaveToken(&oauth2.Token{RefreshToken: "r"}); err != nil {
		t.Fatal(err)
	}
	// The token file copied over the identity does not open as one.
	b, _ := os.ReadFile(filepath.Join(dir, tokenFile)) //nolint:gosec // G304: the test's temporary directory
	//nolint:gosec // G703: the test's temporary directory
	if err := os.WriteFile(filepath.Join(dir, identityFile), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := v.LoadIdentity(); err == nil || errors.Is(err, os.ErrNotExist) {
		t.Fatalf("LoadIdentity of a token blob = %v", err)
	}
}

func TestVaultFailuresAreNotEmpty(t *testing.T) {
	// A vault that cannot be opened is not an empty one: the caller must
	// not read it as "logged out" and wipe it.
	dir := t.TempDir()
	if err := New(dir, newFakeSealer(t, "fake")).SaveToken(&oauth2.Token{RefreshToken: secretToken}); err != nil {
		t.Fatal(err)
	}
	other := New(dir, newFakeSealer(t, "fake"))
	_, err := other.LoadToken()
	if !errors.Is(err, ErrUnavailable) || errors.Is(err, os.ErrNotExist) || strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("LoadToken under another key = %v", err)
	}

	renamed := New(dir, newFakeSealer(t, "tpm"))
	if _, err := renamed.LoadToken(); !errors.Is(err, ErrSealer) {
		t.Fatalf("LoadToken by another sealer = %v, want ErrSealer", err)
	}

	if err := os.WriteFile(filepath.Join(dir, tokenFile), []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := other.LoadToken(); err == nil || errors.Is(err, os.ErrNotExist) {
		t.Fatalf("LoadToken of garbage = %v", err)
	}
}

func TestVaultCleansTemps(t *testing.T) {
	dir := t.TempDir()
	v := New(dir, newFakeSealer(t, "fake"))
	stale := filepath.Join(dir, "."+tokenFile+"-12345")
	if err := os.WriteFile(stale, []byte("sealed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := v.SaveToken(&oauth2.Token{RefreshToken: "r"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a write left a stale temporary file: %v", err)
	}
	if err := os.WriteFile(stale, []byte("sealed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := v.Wipe(); err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("Wipe left %v", entries)
	}
}

func TestVaultReseal(t *testing.T) {
	dir := t.TempDir()
	v := New(dir, newFakeSealer(t, "dpapi"))
	if err := v.SaveIdentity(&Identity{KeyID: "k", Secret: secretIdentity}); err != nil {
		t.Fatal(err)
	}
	next := newFakeSealer(t, "tpm")
	if err := v.Reseal(next); err != nil {
		t.Fatal(err)
	}
	id, err := New(dir, next).LoadIdentity()
	if err != nil || id.Secret != secretIdentity {
		t.Fatalf("after Reseal: %+v, %v", id, err)
	}
	if _, err := v.LoadToken(); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Reseal created a token: %v", err)
	}
}

func TestTokenStore(t *testing.T) {
	s := TokenStore{V: New(t.TempDir(), newFakeSealer(t, "fake"))}
	if _, err := s.Load(); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Load = %v", err)
	}
	if err := s.Save(&oauth2.Token{RefreshToken: "r"}); err != nil {
		t.Fatal(err)
	}
	if tok, err := s.Load(); err != nil || tok.RefreshToken != "r" {
		t.Fatalf("Load = %+v, %v", tok, err)
	}
	if err := s.Delete(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load(); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Load after Delete = %v", err)
	}
}
