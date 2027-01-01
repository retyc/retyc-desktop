package vault

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	"golang.org/x/oauth2"

	"github.com/retyc/retyc-desktop/internal/xdg/bustest"
)

// secretsTestEnv allows the test that writes to the keyring of the session: it
// may ask the user something.
const secretsTestEnv = "RETYC_TEST_SECRETS" //nolint:gosec // G101: no secret

// fakeSecrets is a Secret Service with one collection at most.
type fakeSecrets struct {
	t    *testing.T
	conn *dbus.Conn

	mu sync.Mutex
	// plainOnly: the service does not know the encrypted transport.
	plainOnly bool
	// silent: a locked collection does not tell what it holds.
	silent bool
	// answer is what the user does of a prompt: "" accepts, "dismiss" refuses,
	// "never" does not answer, "crash" stops the service.
	answer     string
	collection bool
	locked     bool
	items      map[dbus.ObjectPath]*fakeItem
	sessions   map[dbus.ObjectPath]*secretSession
	next       int
	prompts    int
	algorithms []string
}

type fakeItem struct {
	attrs   map[string]string
	value   []byte
	kind    string
	created uint64
}

const fakeCollection = dbus.ObjectPath("/org/freedesktop/secrets/collection/fake")

func newFakeSecrets(t *testing.T) *fakeSecrets {
	t.Helper()
	bustest.Start(t)
	f := &fakeSecrets{
		t: t, conn: bustest.Connect(t), collection: true,
		items: map[dbus.ObjectPath]*fakeItem{}, sessions: map[dbus.ObjectPath]*secretSession{},
	}
	f.export(secretsPath, ifaceService, map[string]any{
		"OpenSession": f.openSession, "SearchItems": f.search, "ReadAlias": f.readAlias,
		"CreateCollection": f.createCollection, "Unlock": f.unlock,
	})
	f.export(fakeCollection, ifaceCollect, map[string]any{"CreateItem": f.createItem})
	f.export(fakeCollection, "org.freedesktop.DBus.Properties", map[string]any{
		"Get": func(_, name string) (dbus.Variant, *dbus.Error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			if name != "Locked" {
				return dbus.Variant{}, dbus.MakeFailedError(errors.New("no such property"))
			}

			return dbus.MakeVariant(f.locked), nil
		},
	})
	if _, err := f.conn.RequestName(secrets, dbus.NameFlagDoNotQueue); err != nil {
		t.Fatal(err)
	}

	return f
}

func (f *fakeSecrets) export(path dbus.ObjectPath, iface string, methods map[string]any) {
	if err := f.conn.ExportMethodTable(methods, path, iface); err != nil {
		f.t.Error(err)
	}
}

func (f *fakeSecrets) path(kind string) dbus.ObjectPath {
	f.next++

	return dbus.ObjectPath(fmt.Sprintf("/org/freedesktop/secrets/%s/%d", kind, f.next))
}

func (f *fakeSecrets) openSession(algorithm string, input dbus.Variant) (dbus.Variant, dbus.ObjectPath, *dbus.Error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.algorithms = append(f.algorithms, algorithm)
	none := dbus.MakeVariant("")
	s := &secretSession{path: f.path("session")}
	f.sessions[s.path] = s
	switch {
	case algorithm == algorithmPlain:
		return none, s.path, nil
	case algorithm != algorithmDH || f.plainOnly:
		return none, noObject, dbus.NewError("org.freedesktop.DBus.Error.NotSupported", nil)
	}
	private, public, err := dhPair()
	if err != nil {
		return none, noObject, dbus.MakeFailedError(err)
	}
	theirs, _ := input.Value().([]byte)
	if s.key, err = transportKey(private, theirs); err != nil {
		return none, noObject, dbus.MakeFailedError(err)
	}

	return dbus.MakeVariant(public), s.path, nil
}

func (f *fakeSecrets) search(attrs map[string]string) (open, locked []dbus.ObjectPath, _ *dbus.Error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	open, locked = []dbus.ObjectPath{}, []dbus.ObjectPath{}
	for path, item := range f.items {
		switch {
		case !maps.Equal(item.attrs, attrs):
		case !f.locked:
			open = append(open, path)
		case !f.silent:
			locked = append(locked, path)
		}
	}

	return open, locked, nil
}

func (f *fakeSecrets) readAlias(name string) (dbus.ObjectPath, *dbus.Error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if name == defaultAlias && f.collection {
		return fakeCollection, nil
	}

	return noObject, nil
}

func (f *fakeSecrets) createCollection(map[string]dbus.Variant, string) (path, prompt dbus.ObjectPath, _ *dbus.Error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	return noObject, f.ask(func() any {
		f.collection = true

		return fakeCollection
	}), nil
}

func (f *fakeSecrets) unlock(paths []dbus.ObjectPath) ([]dbus.ObjectPath, dbus.ObjectPath, *dbus.Error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.locked {
		return paths, noObject, nil
	}

	return []dbus.ObjectPath{}, f.ask(func() any {
		f.locked = false

		return paths
	}), nil
}

// ask returns a prompt; done is what the service does once the user accepts.
func (f *fakeSecrets) ask(done func() any) dbus.ObjectPath {
	path := f.path("prompt")
	f.export(path, ifacePrompt, map[string]any{"Prompt": func(string) *dbus.Error {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.prompts++
		dismissed, result := false, any("")
		switch f.answer {
		case "":
			result = done()
		case "dismiss":
			dismissed = true
		case "crash":
			go func() { _ = f.conn.Close() }()

			return nil
		default:
			return nil
		}
		if err := f.conn.Emit(path, ifacePrompt+".Completed", dismissed, dbus.MakeVariant(result)); err != nil {
			f.t.Error(err)
		}

		return nil
	}})

	return path
}

func (f *fakeSecrets) createItem(props map[string]dbus.Variant, s secret, _ bool) (
	path, prompt dbus.ObjectPath, _ *dbus.Error,
) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.locked {
		return noObject, noObject, dbus.NewError("org.freedesktop.Secret.Error.IsLocked", nil)
	}
	value, err := f.sessions[s.Session].open(s)
	if err != nil {
		return noObject, noObject, dbus.MakeFailedError(err)
	}
	attrs, _ := props[ifaceItem+".Attributes"].Value().(map[string]string)

	return f.add(attrs, value, s.ContentType, 1), noObject, nil
}

func (f *fakeSecrets) add(attrs map[string]string, value []byte, kind string, created uint64) dbus.ObjectPath {
	path := f.path("item")
	f.items[path] = &fakeItem{attrs: attrs, value: value, kind: kind, created: created}
	f.export(path, ifaceItem, map[string]any{
		"GetSecret": func(session dbus.ObjectPath) (secret, *dbus.Error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.locked {
				return secret{}, dbus.NewError("org.freedesktop.Secret.Error.IsLocked", nil)
			}
			sealed, err := f.sessions[session].seal(value)
			if err != nil {
				return secret{}, dbus.MakeFailedError(err)
			}

			return sealed, nil
		},
		"Delete": func() (dbus.ObjectPath, *dbus.Error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			delete(f.items, path)

			return noObject, nil
		},
	})
	f.export(path, "org.freedesktop.DBus.Properties", map[string]any{
		"Get": func(_, _ string) (dbus.Variant, *dbus.Error) { return dbus.MakeVariant(created), nil },
	})

	return path
}

// set changes the service between two calls.
func (f *fakeSecrets) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

// asked returns how many prompts the user got.
func (f *fakeSecrets) asked() int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.prompts
}

func testStore() *secretService {
	return newSecretService("com.example.test")
}

func TestSecretService(t *testing.T) {
	for name, plain := range map[string]bool{"encrypted": false, "plain": true} {
		t.Run(name, func(t *testing.T) {
			f := newFakeSecrets(t)
			f.set(func() { f.plainOnly = plain })
			checkKeyStore(t, testStore())
			want := []string{algorithmDH}
			if plain {
				want = append(want, algorithmPlain)
			}
			f.set(func() {
				if len(f.algorithms) == 0 || !slices.Equal(f.algorithms[:len(want)], want) {
					t.Errorf("transports asked for: %q, want %q first", f.algorithms, want)
				}
				if f.prompts != 0 || len(f.items) != 0 {
					t.Errorf("%d prompts, %d items left", f.prompts, len(f.items))
				}
			})
		})
	}
}

// checkKeyStore runs the life of a key in the store k, which has none.
func checkKeyStore(t *testing.T, k keyStore) {
	t.Helper()
	if _, err := k.load(); !errors.Is(err, errNoKey) {
		t.Fatalf("load without an item = %v, want errNoKey", err)
	}
	key, err := k.create()
	if err != nil || len(key) != keySize {
		t.Fatalf("create = %d bytes, %v", len(key), err)
	}
	if got, err := k.load(); err != nil || !bytes.Equal(got, key) {
		t.Errorf("load: %v, or another key", err)
	}
	if got, err := k.create(); err != nil || !bytes.Equal(got, key) {
		t.Errorf("create again: %v, or another key", err)
	}
	for range 2 {
		if err := k.remove(); err != nil {
			t.Fatalf("remove: %v", err)
		}
	}
	if _, err := k.load(); !errors.Is(err, errNoKey) {
		t.Errorf("load after the removal = %v, want errNoKey", err)
	}
}

// The secret crosses the bus encrypted, and is stored as a text.
func TestSecretItem(t *testing.T) {
	f := newFakeSecrets(t)
	if _, err := testStore().create(); err != nil {
		t.Fatal(err)
	}
	f.set(func() {
		for _, item := range f.items {
			if len(item.value) != 44 || item.kind != "text/plain" || item.attrs["application"] != "com.example.test" {
				t.Errorf("item = %d bytes, %s, %v", len(item.value), item.kind, item.attrs)
			}
		}
	})
}

func TestSecretServiceLocked(t *testing.T) {
	for name, silent := range map[string]bool{"locked item": false, "silent collection": true} {
		t.Run(name, func(t *testing.T) {
			f, k := newFakeSecrets(t), testStore()
			key, err := k.create()
			if err != nil {
				t.Fatal(err)
			}
			f.set(func() { f.locked, f.silent, f.answer = true, silent, "dismiss" })
			if _, err := k.load(); !errors.Is(err, errRefused) {
				t.Errorf("load once dismissed = %v, want errRefused", err)
			}
			prompts := f.asked()
			// Nothing names the item of a silent collection: no question for it.
			want, asked := errRefused, 1
			if silent {
				want, asked = errMayRemain, 0
			}
			if err := k.remove(); !errors.Is(err, want) || f.asked()-prompts != asked {
				t.Errorf("remove once dismissed = %v after %d prompts, want %v", err, f.asked()-prompts, want)
			}
			f.set(func() { f.answer = "" })
			if got, err := k.load(); err != nil || !bytes.Equal(got, key) {
				t.Errorf("load once unlocked: %v, or another key", err)
			}
			f.set(func() { f.locked = !silent })
			if err := k.remove(); err != nil {
				t.Errorf("remove: %v", err)
			}
			if _, err := k.load(); !errors.Is(err, errNoKey) {
				t.Errorf("load after the removal = %v, want errNoKey", err)
			}
		})
	}
}

func TestSecretServiceNoCollection(t *testing.T) {
	f, k := newFakeSecrets(t), testStore()
	f.set(func() { f.collection, f.answer = false, "dismiss" })
	if _, err := k.load(); !errors.Is(err, errNoCollection) || errors.Is(err, errNoKey) {
		t.Errorf("load = %v, want errNoCollection", err)
	}
	if err := k.remove(); err != nil {
		t.Errorf("remove: %v", err)
	}
	if _, err := k.create(); !errors.Is(err, errRefused) {
		t.Errorf("create once dismissed = %v, want errRefused", err)
	}
	f.set(func() { f.answer = "" })
	if key, err := newAESSealer(k).readKey(true); err != nil || len(key) != keySize {
		t.Errorf("create: %d bytes, %v", len(key), err)
	}
}

func TestSecretServiceStops(t *testing.T) {
	f, k := newFakeSecrets(t), testStore()
	f.set(func() { f.locked, f.answer = true, "crash" })
	if _, err := k.load(); err == nil || errors.Is(err, errNoKey) || errors.Is(err, errRefused) {
		t.Errorf("load = %v, want a failure that says nothing of the key", err)
	}
}

func TestSecretServiceAbandoned(t *testing.T) {
	f := newFakeSecrets(t)
	f.set(func() { f.locked, f.answer = true, "never" })
	s := newAESSealer(testStore())
	done := make(chan error, 1)
	go func() {
		_, err := s.Seal("token.sealed", []byte("secret"))
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("Seal did not wait for the user: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	s.Abandon()
	select {
	case err := <-done:
		if !errors.Is(err, errAbandoned) {
			t.Errorf("Seal = %v, want errAbandoned", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Seal outlasts Abandon")
	}
}

// A prompt that never completes ends as a refusal, which the vault remembers.
func TestSecretServiceNoAnswer(t *testing.T) {
	f, k := newFakeSecrets(t), testStore()
	k.answer = 100 * time.Millisecond
	f.set(func() { f.locked, f.answer = true, "never" })
	s := newAESSealer(k)
	for range 2 {
		if _, err := s.Seal(tokenFile, []byte("secret")); !errors.Is(err, errRefused) {
			t.Errorf("Seal = %v, want errRefused", err)
		}
	}
	if n := f.asked(); n != 1 {
		t.Errorf("%d prompts, want 1", n)
	}
}

// While the session opens, the vault waits for a service that comes late.
func TestSecretServiceLate(t *testing.T) {
	f := newFakeSecrets(t)
	dir := t.TempDir()
	if err := New(dir, newAESSealer(testStore())).SaveToken(&oauth2.Token{RefreshToken: "r"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.conn.ReleaseName(secrets); err != nil {
		t.Fatal(err)
	}
	v := New(dir, newAESSealer(testStore()))
	v.AtSessionStart()
	late := time.AfterFunc(serviceTime+500*time.Millisecond, func() {
		if _, err := f.conn.RequestName(secrets, dbus.NameFlagDoNotQueue); err != nil {
			t.Error(err)
		}
	})
	defer late.Stop()
	if tok, err := v.LoadToken(); err != nil || tok.RefreshToken != "r" {
		t.Errorf("LoadToken = %v", err)
	}
}

// The keyring of the session is not the one of the login: nothing is lost, and a
// new login leaves nothing under the former key.
func TestVaultOfAnotherKeyring(t *testing.T) {
	for name, change := range map[string]func(f *fakeSecrets){
		"without an item": func(*fakeSecrets) {},
		"new":             func(f *fakeSecrets) { f.collection = false },
		"with another key": func(f *fakeSecrets) {
			f.add(testStore().attributes(), []byte(strings.Repeat("A", 43)+"="), "text/plain", 1)
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeSecrets(t)
			dir := t.TempDir()
			start := func() *Vault { return New(dir, newAESSealer(testStore())) }
			v := start()
			if err := errors.Join(v.SaveToken(&oauth2.Token{RefreshToken: "old"}),
				v.SaveIdentity(&Identity{KeyID: "k"})); err != nil {
				t.Fatal(err)
			}
			var usual map[dbus.ObjectPath]*fakeItem
			f.set(func() {
				usual, f.items = f.items, map[dbus.ObjectPath]*fakeItem{}
				change(f)
			})

			v = start()
			if _, err := v.LoadToken(); !errors.Is(err, ErrOtherKeyring) || !errors.Is(err, ErrUnavailable) ||
				errors.Is(err, os.ErrNotExist) {
				t.Errorf("LoadToken = %v, want ErrOtherKeyring", err)
			}
			if _, err := v.LoadIdentity(); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("LoadIdentity = %v, want none", err)
			}

			var other map[dbus.ObjectPath]*fakeItem
			f.set(func() { other, f.items = f.items, usual })
			v = start()
			if tok, err := v.LoadToken(); err != nil || tok.RefreshToken != "old" {
				t.Errorf("LoadToken in the usual session: %v", err)
			}
			if id, err := v.LoadIdentity(); err != nil || id.KeyID != "k" {
				t.Errorf("LoadIdentity in the usual session: %v", err)
			}

			f.set(func() { f.items = other })
			if err := start().SaveToken(&oauth2.Token{RefreshToken: "new"}); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(dir, identityFile)); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("the identity of the former key is left: %v", err)
			}
			v = start()
			if tok, err := v.LoadToken(); err != nil || tok.RefreshToken != "new" {
				t.Errorf("LoadToken after the login: %v", err)
			}
			// A refresh of the token keeps the identity of the same key.
			if err := errors.Join(v.SaveIdentity(&Identity{KeyID: "k2"}), v.SaveToken(&oauth2.Token{})); err != nil {
				t.Fatal(err)
			}
			if id, err := v.LoadIdentity(); err != nil || id.KeyID != "k2" {
				t.Errorf("LoadIdentity after a refresh: %v", err)
			}
			if err := v.Wipe(); err != nil || !v.emptyLocked() {
				t.Errorf("Wipe: %v, or a file is left", err)
			}
		})
	}
}

// Two items, as two launches at once may make: every read takes the same one.
func TestSecretServiceTwoItems(t *testing.T) {
	f, k := newFakeSecrets(t), testStore()
	f.set(func() {
		for i, c := range []string{"C", "A", "B"} {
			f.add(k.attributes(), []byte(strings.Repeat(c, 43)+"="), "text/plain", []uint64{9, 3, 7}[i])
		}
	})
	want := bytes.Repeat([]byte{0}, keySize) // AAAA…
	if got, err := k.load(); err != nil || !bytes.Equal(got, want) {
		t.Errorf("load = %v, or not the oldest", err)
	}
}

// No failure of the service erases the stored login, nor passes for a logout.
func TestVaultWithoutTheKeyring(t *testing.T) {
	f := newFakeSecrets(t)
	dir := t.TempDir()
	v := New(dir, newAESSealer(testStore()))
	if err := v.Ready(); err != nil {
		t.Fatalf("Ready: %v", err)
	}
	if err := v.save(tokenFile, &oauth2.Token{RefreshToken: "r"}); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(){
		"no collection": func() { f.collection, f.items = false, map[dbus.ObjectPath]*fakeItem{} },
		"dismissed":     func() { f.locked, f.answer = true, "dismiss" },
	} {
		items := f.items
		f.set(change)
		var tok oauth2.Token
		if err := New(dir, newAESSealer(testStore())).load(tokenFile, &tok); !errors.Is(err, ErrUnavailable) ||
			errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: %v, want ErrUnavailable", name, err)
		}
		f.set(func() { f.collection, f.locked, f.answer, f.items = true, false, "", items })
	}
	if _, err := os.Stat(filepath.Join(dir, tokenFile)); err != nil {
		t.Errorf("the login is gone: %v", err)
	}
	bustest.Start(t) // another bus, without the service
	late := New(dir, newAESSealer(testStore()))
	if err := late.Ready(); !errors.Is(err, ErrNoKeyring) || !errors.Is(err, ErrUnavailable) {
		t.Errorf("Ready = %v, want ErrNoKeyring", err)
	}
	var tok oauth2.Token
	if err := late.load(tokenFile, &tok); !errors.Is(err, ErrNoKeyring) || errors.Is(err, os.ErrNotExist) {
		t.Errorf("load = %v, want ErrNoKeyring", err)
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/nowhere")
	if err := late.Ready(); !errors.Is(err, ErrNoKeyring) {
		t.Errorf("Ready without a bus = %v, want ErrNoKeyring", err)
	}
}

// A start without a login never reaches the keyring: it could ask to unlock it.
func TestWipeOfAnEmptyVault(t *testing.T) {
	calls := 0
	k := testStore()
	bus := k.bus
	k.bus = func() (*dbus.Conn, error) {
		calls++

		return bus()
	}
	newFakeSecrets(t)
	dir := filepath.Join(t.TempDir(), "vault")
	v := New(dir, newAESSealer(k))
	if err := v.Wipe(); err != nil || calls != 0 {
		t.Errorf("Wipe without a directory: %v, %d calls", err, calls)
	}
	if err := v.save(tokenFile, &oauth2.Token{RefreshToken: "r"}); err != nil {
		t.Fatal(err)
	}
	if err := v.Wipe(); err != nil {
		t.Fatal(err)
	}
	if _, err := testStore().load(); !errors.Is(err, errNoKey) {
		t.Errorf("a logout leaves the key: %v", err)
	}
	calls = 0
	if err := v.Wipe(); err != nil || calls != 0 {
		t.Errorf("Wipe of an empty directory: %v, %d calls", err, calls)
	}
}

func TestTransport(t *testing.T) {
	if !dhPrime.ProbablyPrime(20) || dhPrime.BitLen() != dhSize*8 {
		t.Error("the prime is not the one of the group")
	}
	for _, public := range [][]byte{nil, {0}, {1}, new(big.Int).Sub(dhPrime, big.NewInt(1)).Bytes(), dhPrime.Bytes()} {
		if _, err := transportKey(big.NewInt(5), public); err == nil {
			t.Errorf("the public value %x is accepted", public)
		}
	}
	s := &secretSession{key: bytes.Repeat([]byte{7}, 16)}
	for n := range 40 {
		plain := bytes.Repeat([]byte{'x'}, n)
		sealed, err := s.seal(plain)
		if err != nil {
			t.Fatal(err)
		}
		if n > 8 && bytes.Contains(sealed.Value, plain) {
			t.Errorf("%d bytes are carried in clear", n)
		}
		if got, err := s.open(sealed); err != nil || !bytes.Equal(got, plain) {
			t.Errorf("open of %d bytes = %d bytes, %v", n, len(got), err)
		}
	}
	block := make([]byte, 16)
	for _, bad := range []secret{{}, {Parameters: block}, {Parameters: block[:3], Value: block}} {
		if _, err := s.open(bad); err == nil {
			t.Errorf("%+v is opened", bad)
		}
	}
}

// TestSessionKeyring runs against the keyring of the session.
func TestSessionKeyring(t *testing.T) {
	if os.Getenv(secretsTestEnv) == "" {
		t.Skip(secretsTestEnv + " is not set")
	}
	k := testStore()
	k.name = fmt.Sprintf("com.retyc.desktop.test.%d", os.Getpid())
	t.Cleanup(func() { _ = k.remove() })
	if _, err := k.load(); !errors.Is(err, errNoCollection) && !errors.Is(err, errNoKey) {
		t.Fatalf("load without an item = %v", err)
	}
	if _, err := newAESSealer(k).readKey(true); err != nil {
		t.Fatalf("the first key: %v", err)
	}
	if err := k.remove(); err != nil {
		t.Fatal(err)
	}
	checkKeyStore(t, k)
}
