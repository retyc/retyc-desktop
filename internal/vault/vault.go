// Package vault keeps the secrets of the agent between runs (spec § 8.3): the
// login token, and the decrypted AGE identity of the user's key with what
// tells whether it is still the active key (key ID, public key, SHA-256 of
// PrivateKeyEnc). The key passphrase is never stored.
//
// Each secret is one file of the vault directory, sealed by a Sealer: a key of
// the TPM over DPAPI (user scope) on Windows, DPAPI alone without a usable TPM;
// a key of the login keychain on macOS, or of the Secret Service on Linux. The
// sealer that wrote a file is recorded in it, so that another protection,
// Windows Hello asking for the user's presence for one, can be added without a
// format change.
//
// Changing the protection is opening with the old Sealer and sealing with the
// new one (Vault.Reseal); the passphrase is not asked again. The vault does it
// by itself for the files its Sealer's fallback sealed.
package vault

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"golang.org/x/oauth2"
)

// Sealer protects bytes at rest. Seal and Open must be inverse, and Open
// must fail on data it did not seal: with errNoKey when its key is gone for
// good, and the data with it.
//
// A Sealer may have more methods, which the vault uses: Fallback() Sealer, what
// seals when it cannot, unless a file of the vault is already under it;
// RemoveKey() error, which deletes its key; Ready() error, why it cannot seal on
// this system; AskAgain() and Abandon();
// MayAsk() bool, whether its key is out of reach without the user;
// KeyMayReturn() bool, whether its Open fails with ErrOtherKeyring rather than
// errNoKey; AtSessionStart().
type Sealer interface {
	// Name identifies the protection in the sealed files ("dpapi-user").
	Name() string
	// Seal returns plain protected. purpose binds the result to one use:
	// what was sealed for the token does not open as the identity.
	Seal(purpose string, plain []byte) ([]byte, error)
	// Open returns what Seal protected for purpose.
	Open(purpose string, sealed []byte) ([]byte, error)
}

// ErrUnavailable wraps every failure of the vault but an empty slot
// (os.ErrNotExist): it could not be read, opened, written or wiped. The
// secrets may still be there; the caller must not take it for "logged out".
var ErrUnavailable = errors.New("vault unavailable")

// ErrSealer wraps a sealed file that names another Sealer than the vault's:
// it can be opened once that protection is available again.
var ErrSealer = errors.New("sealed by another protection")

// ErrKeyKept wraps the error of a Wipe that removed the secrets, but not the key
// that sealed them: only a copy made before still needs it. The next Wipe tries
// again.
var ErrKeyKept = errors.New("the key of the vault could not be deleted")

// Identity is the decrypted identity of the user's key, with what the agent
// compares to the active key served by the API.
type Identity struct {
	// KeyID is the ID of the key.
	KeyID string `json:"key_id"`
	// PublicKey is the public key (age1pq1…).
	PublicKey string `json:"public_key"`
	// PrivateKeyEncSHA256 is the hex SHA-256 of PrivateKeyEnc as the API
	// served it: a passphrase change changes it.
	PrivateKeyEncSHA256 string `json:"private_key_enc_sha256"`
	// Secret is the identity, AGE-SECRET-KEY-PQ-1….
	Secret string `json:"identity"`
}

// The files of the vault and the purpose they are sealed for.
const (
	tokenFile    = "token.sealed"
	identityFile = "identity.sealed"
)

// Vault is the store of the secrets of one user, in one directory. It is
// safe for concurrent use.
type Vault struct {
	dir    string
	sealer Sealer
	mu     sync.Mutex
	// upgraded is set once the files of the fallback were sealed again, or
	// could not be: one try per run.
	upgraded bool
	// fellBack is set once the sealer failed and its fallback served: it may
	// take the TPM seconds to fail.
	fellBack bool

	bindMu sync.Mutex // protects what follows; never held for long
	bind   binding
	logTo  func(format string, args ...any)
}

// New returns the vault of dir, sealed by s. The directory is created at the
// first write.
func New(dir string, s Sealer) *Vault {
	return &Vault{dir: dir, sealer: s, logTo: func(string, ...any) {}}
}

// SetLogf sets what receives the messages of the vault, which hold no secret.
func (v *Vault) SetLogf(logf func(format string, args ...any)) {
	v.bindMu.Lock()
	defer v.bindMu.Unlock()
	v.logTo = logf
}

func (v *Vault) logf(format string, args ...any) {
	v.bindMu.Lock()
	logf := v.logTo
	v.bindMu.Unlock()
	logf(format, args...)
}

// AskAgain lets the vault ask the user for its key again after a refusal, which
// it otherwise remembers for a while. It is for an action of the user.
func (v *Vault) AskAgain() {
	v.mu.Lock()
	defer v.mu.Unlock()
	if s, ok := v.sealer.(interface{ AskAgain() }); ok {
		s.AskAgain()
	}
}

// Ready returns why nothing can be kept in the vault on this system, or nil. It
// asks the user nothing.
func (v *Vault) Ready() error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if s, ok := v.sealer.(interface{ Ready() error }); ok {
		if err := s.Ready(); err != nil {
			return fmt.Errorf("%w: %w", ErrUnavailable, err)
		}
	}

	return nil
}

// Abandon ends the waits for an answer of the user, now and later: the agent is
// stopping. It does not wait for the vault, which one of them may hold.
func (v *Vault) Abandon() {
	if s, ok := v.sealer.(interface{ Abandon() }); ok {
		s.Abandon()
	}
}

// AtSessionStart tells the vault that the session is opening: the first read may
// wait for the keyring, which may start after the agent. To be called before any
// use.
func (v *Vault) AtSessionStart() {
	if s, ok := v.sealer.(interface{ AtSessionStart() }); ok {
		s.AtSessionStart()
	}
}

// envelope is the content of a sealed file.
type envelope struct {
	Version int    `json:"v"`
	Sealer  string `json:"sealer"`
	Data    []byte `json:"data"`
}

// DeleteToken removes the login token; none is no error.
func (v *Vault) DeleteToken() error { return v.remove(tokenFile) }

// LoadIdentity returns the stored identity; an error wrapping os.ErrNotExist
// when there is none, or when only another keyring opens it: the passphrase
// makes it again, and nothing is erased meanwhile.
func (v *Vault) LoadIdentity() (*Identity, error) {
	var id Identity
	err := v.load(identityFile, &id)
	if errors.Is(err, ErrOtherKeyring) {
		return nil, fmt.Errorf("vault %s: %w: %w", identityFile, ErrOtherKeyring, os.ErrNotExist)
	}
	if err != nil {
		return nil, err
	}

	return &id, nil
}

// SaveIdentity replaces the stored identity.
func (v *Vault) SaveIdentity(id *Identity) error { return v.save(identityFile, id) }

// DeleteIdentity removes the stored identity; none is no error.
func (v *Vault) DeleteIdentity() error { return v.remove(identityFile) }

// Wipe removes the token and the identity, the temporary files an interrupted
// write may have left, then the key that sealed them: a copy of the files made
// before, in a backup, does not open any more.
//
// The key goes last: a wipe cut short leaves no secret without its key, and the
// next one ends the work. When a file stays, the key goes all the same, and the
// file is worth nothing. The error wraps ErrUnavailable when a file stays,
// ErrKeyKept when the key does.
//
// Every start without a login wipes too. Where the key may only be reached by
// asking the user (Linux), a vault without a file leaves it alone: a key left
// there opens nothing, serves the next login, and goes with it.
func (v *Vault) Wipe() error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if s, ok := v.sealer.(interface{ MayAsk() bool }); ok && s.MayAsk() && v.emptyLocked() {
		return nil
	}
	errs := []error{v.removeLocked(identityFile), v.removeLocked(tokenFile), v.cleanTempsLocked()}
	if s, ok := v.sealer.(interface{ RemoveKey() error }); ok {
		if err := s.RemoveKey(); err != nil {
			errs = append(errs, fmt.Errorf("%w: %w", ErrKeyKept, err))
		}
	}

	return errors.Join(errs...)
}

// emptyLocked reports whether the vault holds no file. One that cannot be read
// is not empty.
func (v *Vault) emptyLocked() bool {
	files, err := os.ReadDir(v.dir)

	return len(files) == 0 && (err == nil || errors.Is(err, os.ErrNotExist))
}

// cleanTempsLocked removes the temporary files of writes that did not end
// (".token.sealed-123"): they hold sealed secrets.
func (v *Vault) cleanTempsLocked() error {
	var errs []error
	for _, name := range []string{tokenFile, identityFile} {
		temps, _ := filepath.Glob(filepath.Join(v.dir, "."+name+"-*"))
		for _, tmp := range temps {
			if err := os.Remove(tmp); err != nil && !errors.Is(err, os.ErrNotExist) {
				errs = append(errs, fmt.Errorf("%w: %w", ErrUnavailable, err))
			}
		}
	}

	return errors.Join(errs...)
}

// Reseal seals the stored secrets again with s, opening them with the
// vault's Sealer, and makes s the vault's Sealer. It is how the protection
// changes (adding Windows Hello) without asking the passphrase again.
//
// Nothing is written before everything is sealed again and opens. A write that
// fails puts back the files already replaced. A crash between two of them leaves
// each file under the Sealer it names: a vault whose Sealer has the other one as
// Fallback opens both.
func (v *Vault) Reseal(s Sealer) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := v.resealLocked(s); err != nil {
		return err
	}
	v.sealer, v.fellBack, v.upgraded = s, false, false

	return nil
}

// resealLocked seals again with s the files another Sealer sealed.
func (v *Vault) resealLocked(s Sealer) error {
	type file struct {
		name     string
		old, new []byte
	}
	var files []file
	for _, name := range []string{tokenFile, identityFile} {
		old, err := v.readLocked(name)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		plain, by, err := v.openLocked(name)
		if errors.Is(err, os.ErrNotExist) || err == nil && by == s {
			clear(plain)

			continue
		}
		if err != nil {
			return err
		}
		sealed, err := resealed(s, name, plain)
		clear(plain)
		if err != nil {
			return fmt.Errorf("%w: %s: %w", ErrUnavailable, name, err)
		}
		files = append(files, file{name, old, sealed})
	}
	for i, f := range files {
		err := v.replaceLocked(f.name, f.new)
		if err == nil {
			continue
		}
		errs := []error{fmt.Errorf("%w: %s: %w", ErrUnavailable, f.name, err)}
		for _, done := range slices.Backward(files[:i]) {
			errs = append(errs, v.replaceLocked(done.name, done.old))
		}

		return errors.Join(errs...)
	}

	return nil
}

// resealed returns the content of the file name for plain sealed by s, once it
// proved to open.
func resealed(s Sealer, name string, plain []byte) ([]byte, error) {
	raw, err := seal(s, name, plain)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errCannotSeal, err)
	}
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, err
	}
	again, err := s.Open(name, env.Data)
	defer clear(again)
	if err != nil {
		return nil, fmt.Errorf("%w: opening what was sealed: %w", errCannotSeal, err)
	}
	if !bytes.Equal(again, plain) {
		return nil, fmt.Errorf("%w: what was sealed opens as something else", errCannotSeal)
	}

	return raw, nil
}

// errCannotSeal wraps the failure of a Sealer to seal again, or to open what it
// sealed.
var errCannotSeal = errors.New("cannot seal again")

// upgradeLocked puts under the vault's Sealer the files its fallback sealed: the
// ones of an older version, or of a start without the TPM. They serve as they
// are when it fails; the next start tries again.
func (v *Vault) upgradeLocked() {
	if v.upgraded {
		return
	}
	v.upgraded = true
	if err := v.resealLocked(v.sealer); err != nil {
		v.fellBack = v.fellBack || errors.Is(err, errCannotSeal)
		v.logf("vault: still under %s, not %s: %v", fallback(v.sealer).Name(), v.sealer.Name(), err)

		return
	}
	v.logf("vault: now under %s", v.sealer.Name())
}

// Retire is for a vault about to be wiped: nothing moves to a better protection
// any more, which would make a key only to delete it.
func (v *Vault) Retire() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.upgraded, v.fellBack = true, true
}

// fallback returns the Fallback of s, nil when it has none.
func fallback(s Sealer) Sealer {
	if f, ok := s.(interface{ Fallback() Sealer }); ok {
		return f.Fallback()
	}

	return nil
}

// load opens name and decodes it into dst.
func (v *Vault) load(name string, dst any) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	return v.loadLocked(name, dst)
}

func (v *Vault) loadLocked(name string, dst any) error {
	b, by, err := v.openLocked(name)
	if err != nil {
		return err
	}
	defer clear(b)
	if by != v.sealer {
		v.upgradeLocked()
	}
	if err := json.Unmarshal(b, dst); err != nil {
		// The content is a secret: the error does not quote it.
		return fmt.Errorf("%w: %s: unreadable content", ErrUnavailable, name)
	}

	return nil
}

// openLocked returns the plain content of name, and the Sealer that opened it.
// Content whose key is gone for good is no content (os.ErrNotExist): it will
// never open, and the user signs in or unlocks again.
func (v *Vault) openLocked(name string) ([]byte, Sealer, error) {
	raw, err := v.readLocked(name)
	if err != nil {
		return nil, nil, err
	}
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil || env.Version != 1 {
		return nil, nil, fmt.Errorf("%w: %s: not a sealed file", ErrUnavailable, name)
	}
	by := v.sealer
	if fb := fallback(by); fb != nil && env.Sealer == fb.Name() {
		by = fb
	}
	if env.Sealer != by.Name() {
		return nil, nil, fmt.Errorf("%w: %s: %w (%s)", ErrUnavailable, name, ErrSealer, env.Sealer)
	}
	b, err := by.Open(name, env.Data)
	if errors.Is(err, errNoKey) {
		v.logf("vault: %s is lost with its key: %v", name, err)

		return nil, nil, fmt.Errorf("vault %s: %w: %w", name, err, os.ErrNotExist)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %s: opening: %w", ErrUnavailable, name, err)
	}

	return b, by, nil
}

// readLocked returns the sealed content of name.
func (v *Vault) readLocked(name string) ([]byte, error) {
	raw, err := os.ReadFile(filepath.Join(v.dir, name)) //nolint:gosec // G304: a file of the vault, by constant name
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("vault %s: %w", name, err)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrUnavailable, name, err)
	}

	return raw, nil
}

// fallbackLocked returns the fallback of the vault's Sealer, nil when it must
// not serve: a vault with a file under the Sealer never goes back to less.
func (v *Vault) fallbackLocked() Sealer {
	fb := fallback(v.sealer)
	if fb == nil {
		return nil
	}
	for _, name := range []string{tokenFile, identityFile} {
		raw, err := v.readLocked(name)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		var env envelope
		if err != nil || json.Unmarshal(raw, &env) == nil && env.Sealer == v.sealer.Name() {
			return nil
		}
	}

	return fb
}

// sealLocked returns the content of the file name for plain, sealed by the
// vault's Sealer, or by its fallback when it may serve.
func (v *Vault) sealLocked(name string, plain []byte) ([]byte, error) {
	fb := v.fallbackLocked()
	if fb != nil && v.fellBack {
		return seal(fb, name, plain)
	}
	raw, err := seal(v.sealer, name, plain)
	if err == nil || fb == nil {
		return raw, err
	}
	v.fellBack = true
	v.logf("vault: under %s, %s being of no use: %v", fb.Name(), v.sealer.Name(), err)

	return seal(fb, name, plain)
}

// seal returns the content of the file name for plain sealed by s.
func seal(s Sealer, name string, plain []byte) ([]byte, error) {
	sealed, err := s.Seal(name, plain)
	if err != nil {
		return nil, fmt.Errorf("sealing: %w", err)
	}
	raw, err := json.Marshal(envelope{Version: 1, Sealer: s.Name(), Data: sealed})
	if err != nil {
		return nil, fmt.Errorf("encoding: %w", err)
	}

	return raw, nil
}

// save encodes src and seals it into name.
func (v *Vault) save(name string, src any) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	return v.saveLocked(name, src)
}

func (v *Vault) saveLocked(name string, src any) error {
	b, err := json.Marshal(src)
	if err != nil {
		return fmt.Errorf("%w: %s: encoding: %w", ErrUnavailable, name, err)
	}
	defer clear(b)

	return v.writeLocked(name, b)
}

// writeLocked seals plain into name. Failures wrap ErrUnavailable.
func (v *Vault) writeLocked(name string, plain []byte) error {
	raw, err := v.sealLocked(name, plain)
	if err == nil {
		err = v.replaceLocked(name, raw)
	}
	if err != nil {
		return fmt.Errorf("%w: %s: %w", ErrUnavailable, name, err)
	}

	return nil
}

// replaceLocked writes raw into name, through a temporary file synced to disk
// and renamed over the old one, so that an interrupted write never leaves half a
// secret.
func (v *Vault) replaceLocked(name string, raw []byte) error {
	if err := os.MkdirAll(v.dir, 0o700); err != nil {
		return err
	}
	// MkdirAll leaves a directory that exists as it is.
	if err := os.Chmod(v.dir, 0o700); err != nil { //nolint:gosec // G302: a directory, for its owner alone
		return err
	}
	_ = v.cleanTempsLocked()
	tmp, err := os.CreateTemp(v.dir, "."+name+"-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = tmp.Write(raw)
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}

	return os.Rename(tmp.Name(), filepath.Join(v.dir, name))
}

// dropOrphanLocked removes the identity that the key in use, which has just
// sealed the token, does not open: it is of a login that this one replaces, and
// the files of the vault never need two keys.
func (v *Vault) dropOrphanLocked() {
	if s, ok := v.sealer.(interface{ KeyMayReturn() bool }); !ok || !s.KeyMayReturn() {
		return
	}
	plain, _, err := v.openLocked(identityFile)
	clear(plain)
	if !errors.Is(err, ErrOtherKeyring) {
		return
	}
	v.logf("vault: %s is of a former key, erased", identityFile)
	if err := v.removeLocked(identityFile); err != nil {
		v.logf("vault: it could not be: %v", err)
	}
}

// remove deletes name; none is no error.
func (v *Vault) remove(name string) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	return v.removeLocked(name)
}

func (v *Vault) removeLocked(name string) error {
	if err := os.Remove(filepath.Join(v.dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%w: %s: %w", ErrUnavailable, name, err)
	}

	return nil
}

// TokenStore is the auth.TokenStore of the vault, for auth.SetTokenStore:
// the core reads and refreshes the login token through it.
type TokenStore struct {
	V *Vault
}

// Load implements auth.TokenStore.
func (s TokenStore) Load() (*oauth2.Token, error) { return s.V.LoadToken() }

// Save implements auth.TokenStore.
func (s TokenStore) Save(tok *oauth2.Token) error { return s.V.SaveToken(tok) }

// Delete implements auth.TokenStore.
func (s TokenStore) Delete() error { return s.V.DeleteToken() }
