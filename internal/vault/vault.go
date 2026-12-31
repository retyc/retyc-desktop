// Package vault keeps the secrets of the agent between runs (spec § 8.3): the
// login token, and the decrypted AGE identity of the user's key with what
// tells whether it is still the active key (key ID, public key, SHA-256 of
// PrivateKeyEnc). The key passphrase is never stored.
//
// Each secret is one file of the vault directory, sealed by a Sealer: DPAPI
// (user scope) on Windows, a key of the login keychain on macOS. The sealer
// that wrote a file is recorded in it, so that another protection can be added
// without a format change:
//
//   - a non-exportable TPM key wrapping the identity, DPAPI being the
//     fallback of a machine without TPM;
//   - Windows Hello, asking for the user's presence before Open.
//
// Changing the protection is opening with the old Sealer and sealing with the
// new one (Vault.Reseal); the passphrase is not asked again.
package vault

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"golang.org/x/oauth2"
)

// Sealer protects bytes at rest. Seal and Open must be inverse, and Open
// must fail on data it did not seal.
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
}

// New returns the vault of dir, sealed by s. The directory is created at the
// first write.
func New(dir string, s Sealer) *Vault {
	return &Vault{dir: dir, sealer: s}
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

// Abandon ends the waits for an answer of the user, now and later: the agent is
// stopping. It does not wait for the vault, which one of them may hold.
func (v *Vault) Abandon() {
	if s, ok := v.sealer.(interface{ Abandon() }); ok {
		s.Abandon()
	}
}

// envelope is the content of a sealed file.
type envelope struct {
	Version int    `json:"v"`
	Sealer  string `json:"sealer"`
	Data    []byte `json:"data"`
}

// LoadToken returns the login token; an error wrapping os.ErrNotExist when
// there is none.
func (v *Vault) LoadToken() (*oauth2.Token, error) {
	var tok oauth2.Token
	if err := v.load(tokenFile, &tok); err != nil {
		return nil, err
	}

	return &tok, nil
}

// SaveToken replaces the login token.
func (v *Vault) SaveToken(tok *oauth2.Token) error { return v.save(tokenFile, tok) }

// DeleteToken removes the login token; none is no error.
func (v *Vault) DeleteToken() error { return v.remove(tokenFile) }

// LoadIdentity returns the stored identity; an error wrapping os.ErrNotExist
// when there is none.
func (v *Vault) LoadIdentity() (*Identity, error) {
	var id Identity
	if err := v.load(identityFile, &id); err != nil {
		return nil, err
	}

	return &id, nil
}

// SaveIdentity replaces the stored identity.
func (v *Vault) SaveIdentity(id *Identity) error { return v.save(identityFile, id) }

// DeleteIdentity removes the stored identity; none is no error.
func (v *Vault) DeleteIdentity() error { return v.remove(identityFile) }

// Wipe removes the token and the identity, and the temporary files an
// interrupted write may have left.
func (v *Vault) Wipe() error {
	err := errors.Join(v.DeleteIdentity(), v.DeleteToken())
	v.mu.Lock()
	defer v.mu.Unlock()

	return errors.Join(err, v.cleanTempsLocked())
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
// changes (DPAPI to TPM, adding Windows Hello) without asking the
// passphrase again.
func (v *Vault) Reseal(s Sealer) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	plain := map[string][]byte{}
	for _, name := range []string{tokenFile, identityFile} {
		b, err := v.openLocked(name)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		plain[name] = b
	}
	old := v.sealer
	v.sealer = s
	for name, b := range plain {
		err := v.writeLocked(name, b)
		clear(b)
		if err != nil {
			v.sealer = old

			return err
		}
	}

	return nil
}

// load opens name and decodes it into dst.
func (v *Vault) load(name string, dst any) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	b, err := v.openLocked(name)
	if err != nil {
		return err
	}
	defer clear(b)
	if err := json.Unmarshal(b, dst); err != nil {
		// The content is a secret: the error does not quote it.
		return fmt.Errorf("%w: %s: unreadable content", ErrUnavailable, name)
	}

	return nil
}

// openLocked returns the plain content of name.
func (v *Vault) openLocked(name string) ([]byte, error) {
	raw, err := os.ReadFile(filepath.Join(v.dir, name)) //nolint:gosec // G304: a file of the vault, by constant name
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("vault %s: %w", name, err)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrUnavailable, name, err)
	}
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil || env.Version != 1 {
		return nil, fmt.Errorf("%w: %s: not a sealed file", ErrUnavailable, name)
	}
	if env.Sealer != v.sealer.Name() {
		return nil, fmt.Errorf("%w: %s: %w (%s)", ErrUnavailable, name, ErrSealer, env.Sealer)
	}
	b, err := v.sealer.Open(name, env.Data)
	if err != nil {
		return nil, fmt.Errorf("%w: %s: opening: %w", ErrUnavailable, name, err)
	}

	return b, nil
}

// save encodes src and seals it into name.
func (v *Vault) save(name string, src any) error {
	b, err := json.Marshal(src)
	if err != nil {
		return fmt.Errorf("%w: %s: encoding: %w", ErrUnavailable, name, err)
	}
	defer clear(b)
	v.mu.Lock()
	defer v.mu.Unlock()

	return v.writeLocked(name, b)
}

// writeLocked seals plain into name, through a temporary file synced to
// disk and renamed over the old one, so that an interrupted write never
// leaves half a secret. Failures wrap ErrUnavailable.
func (v *Vault) writeLocked(name string, plain []byte) error {
	if err := v.writeFileLocked(name, plain); err != nil {
		return fmt.Errorf("%w: %s: %w", ErrUnavailable, name, err)
	}

	return nil
}

func (v *Vault) writeFileLocked(name string, plain []byte) error {
	sealed, err := v.sealer.Seal(name, plain)
	if err != nil {
		return fmt.Errorf("sealing: %w", err)
	}
	raw, err := json.Marshal(envelope{Version: 1, Sealer: v.sealer.Name(), Data: sealed})
	if err != nil {
		return fmt.Errorf("encoding: %w", err)
	}
	if err := os.MkdirAll(v.dir, 0o700); err != nil {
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

// remove deletes name; none is no error.
func (v *Vault) remove(name string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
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
