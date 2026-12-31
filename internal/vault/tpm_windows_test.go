package vault

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/oauth2"
	"golang.org/x/sys/windows"
)

// tpmTestEnv is set where there is a TPM: the tests fail without a usable one,
// instead of being skipped.
const tpmTestEnv = "RETYC_TEST_TPM"

// testPlatformKey returns a key of the TPM of its own, deleted at the end; it
// skips without a TPM, unless tpmTestEnv is set.
func testPlatformKey(t *testing.T) platformKey {
	t.Helper()
	k := platformKey{name: fmt.Sprintf("%s test %d %s", tpmKeyName, os.Getpid(), t.Name())}
	if _, err := k.create(); err != nil {
		if os.Getenv(tpmTestEnv) != "" {
			t.Fatalf("no usable TPM: %v", err)
		}
		t.Skipf("no usable TPM: %v", err)
	}
	t.Cleanup(func() {
		if err := k.remove(); err != nil {
			t.Errorf("removing the key: %v", err)
		}
	})

	return k
}

func TestPlatformKey(t *testing.T) {
	k := testPlatformKey(t)
	s := &tpmSealer{key: k, outer: DPAPI{}}
	plain := []byte("AGE-SECRET-KEY-PQ-1SECRET")
	sealed, err := s.Seal(identityFile, plain)
	if err != nil {
		t.Fatal(err)
	}
	next := &tpmSealer{key: k, outer: DPAPI{}}
	if got, err := next.Open(identityFile, sealed); err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("Open = %q, %v", got, err)
	}
	if _, err := next.Open(tokenFile, sealed); err == nil {
		t.Fatal("a blob sealed for one purpose opened for another")
	}
	// Another key, as after a logout.
	if _, err := k.create(); err != nil {
		t.Fatal(err)
	}
	if _, err := next.Open(identityFile, sealed); !errors.Is(err, errNoKey) {
		t.Fatalf("Open under another key = %v, want errNoKey", err)
	}
	for range 2 {
		if err := k.remove(); err != nil {
			t.Fatalf("remove: %v", err)
		}
	}
	if _, err := next.Open(identityFile, sealed); !errors.Is(err, errNoKey) {
		t.Fatalf("Open without the key = %v, want errNoKey", err)
	}
}

// A vault an older version left under DPAPI moves under the TPM.
func TestPlatformUpgrade(t *testing.T) {
	k, dir := testPlatformKey(t), t.TempDir()
	if err := New(dir, DPAPI{}).SaveToken(&oauth2.Token{RefreshToken: secretToken}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		tok, err := New(dir, &tpmSealer{key: k, outer: DPAPI{}}).LoadToken()
		if err != nil || tok.RefreshToken != secretToken {
			t.Fatalf("LoadToken = %v", err)
		}
		raw, _ := os.ReadFile(filepath.Join(dir, tokenFile)) //nolint:gosec // G304: the test's temporary directory
		if !bytes.Contains(raw, []byte(tpmName)) {
			t.Fatal("not under the TPM")
		}
	}
}

// What the provider answers for a key file of another TPM, or damaged.
func TestPlatformKeyFileDamaged(t *testing.T) {
	k := testPlatformKey(t)
	pattern := filepath.Join(os.Getenv("LOCALAPPDATA"), "Microsoft", "Crypto", "PCPKSP", "*", "*.PCPKEY")
	files, _ := filepath.Glob(pattern)
	var mine string
	needle := utf16Bytes(k.name)
	for _, f := range files {
		if b, err := os.ReadFile(f); err == nil && bytes.Contains(b, needle) { //nolint:gosec // G304: a key file of the user
			mine = f
		}
	}
	if mine == "" {
		t.Fatal("the file of the test key was not found")
	}
	orig, err := os.ReadFile(mine) //nolint:gosec // G304: the file of the test key
	if err != nil {
		t.Fatal(err)
	}
	pub, err := k.public()
	if err != nil {
		t.Fatal(err)
	}
	wrapped, err := wrap(pub, make([]byte, keySize))
	if err != nil {
		t.Fatal(err)
	}
	for i := range 8 {
		b := bytes.Clone(orig)
		at := (i*len(b) + len(b)/2) / 8
		b[at] ^= 0xff
		if err := os.WriteFile(mine, b, 0o600); err != nil { //nolint:gosec // G703: the file of the test key
			t.Fatal(err)
		}
		if _, err := k.unwrap(wrapped); !errors.Is(err, errNoKey) {
			t.Errorf("unwrap with byte %d of %d altered = %v, want errNoKey", at, len(b), err)
		}
	}
	// A lost key is replaced.
	s := &tpmSealer{key: k, outer: DPAPI{}}
	sealed, err := s.Seal(tokenFile, []byte("x"))
	if err != nil {
		t.Fatalf("Seal over a lost key: %v", err)
	}
	if _, err := s.Open(tokenFile, sealed); err != nil {
		t.Fatal(err)
	}
}

func TestProbe(t *testing.T) {
	testPlatformKey(t)
	prov, err := openProvider()
	if err != nil {
		t.Fatal(err)
	}
	defer prov.free()
	if err := probe(prov); err != nil {
		t.Fatal(err)
	}
}

// Only a TPM that works tells that a key is gone: the statuses of the probe are
// not those of the key.
func TestLost(t *testing.T) {
	status := func(s windows.Handle) error { return ncryptError{fn: "f", status: s} }
	works := func() error { return nil }
	fails := func(s windows.Handle) func() error { return func() error { return status(s) } }
	for name, c := range map[string]struct {
		err   error
		probe func() error
		want  bool
	}{
		"no key":                 {status(windows.NTE_BAD_KEYSET), works, true},
		"no key, probe the same": {status(windows.NTE_BAD_KEYSET), fails(windows.NTE_BAD_KEYSET), false},
		"probe not found":        {status(windows.NTE_BAD_KEYSET), fails(windows.NTE_NOT_FOUND), false},
		"probe no key":           {status(windows.NTE_NO_KEY), fails(windows.NTE_NO_KEY), false},
		"busy":                   {status(windows.NTE_DEVICE_NOT_READY), works, false},
		"none":                   {nil, works, false},
	} {
		err := lost(c.err, c.probe)
		if errors.Is(err, errNoKey) != c.want || (err == nil) != (c.err == nil) {
			t.Errorf("%s: %v, want lost: %t", name, err, c.want)
		}
	}
	// The provider itself missing is no lost key either.
	if errors.Is(status(windows.NTE_NOT_FOUND), errNoKey) {
		t.Error("a bare status reads as a lost key")
	}
}

func utf16Bytes(s string) []byte {
	b := make([]byte, 0, 2*len(s))
	for _, c := range []byte(s) {
		b = append(b, c, 0)
	}

	return b
}
