package vault

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"testing"
)

// keychainTestEnv allows the test that writes to the login keychain: it needs
// the graphical session of the user, and may ask them something.
const keychainTestEnv = "RETYC_TEST_KEYCHAIN"

func TestStatusRefused(t *testing.T) {
	for status, want := range map[statusError]bool{-128: true, -25293: true, -25308: false, -25300: false} {
		if got := errors.Is(fmt.Errorf("x: %w", status), errRefused); got != want {
			t.Errorf("%v is a refusal: %t", status, got)
		}
	}
}

func TestKeychain(t *testing.T) {
	if os.Getenv(keychainTestEnv) == "" {
		t.Skip(keychainTestEnv + " is not set")
	}
	if err := loadSecurity(); err != nil {
		t.Fatal(err)
	}
	k := keychain{service: fmt.Sprintf("%s.test.%d", keychainService, os.Getpid())}
	t.Cleanup(func() {
		if err := k.remove(); err != nil {
			t.Errorf("removing the item: %v", err)
		}
		if _, err := k.load(); !errors.Is(err, errNoKey) {
			t.Errorf("load after the removal = %v, want errNoKey", err)
		}
	})
	if _, err := k.load(); !errors.Is(err, errNoKey) {
		t.Fatalf("load without an item = %v, want errNoKey", err)
	}
	key, err := k.create()
	if err != nil || len(key) != keySize {
		t.Fatalf("create = %d bytes, %v", len(key), err)
	}
	for name, get := range map[string]func() ([]byte, error){"load": k.load, "create again": k.create} {
		if got, err := get(); err != nil || !bytes.Equal(got, key) {
			t.Errorf("%s: %v, or another key", name, err)
		}
	}
	sealed, err := newAESSealer(k).Seal("token.sealed", []byte("secret"))
	if err != nil {
		t.Fatal(err)
	}
	s := newAESSealer(k)
	if got, err := s.Open("token.sealed", sealed); err != nil || string(got) != "secret" {
		t.Errorf("Open = %q, %v", got, err)
	}
	for range 2 {
		if err := s.RemoveKey(); err != nil {
			t.Fatalf("RemoveKey: %v", err)
		}
	}
	if _, err := s.Open("token.sealed", sealed); !errors.Is(err, errNoKey) {
		t.Errorf("Open without the key = %v, want errNoKey", err)
	}
}
