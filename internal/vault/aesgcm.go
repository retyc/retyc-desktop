package vault

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"sync"
	"time"
)

// keySize is the size of the key of an aesSealer: AES-256.
const keySize = 32

// errNoKey is returned by a keyStore that holds no key.
var errNoKey = errors.New("no key")

// ErrNoKeyring is wrapped by the error of a system without anything to keep the
// key: the user has to install it, or to start it (Linux).
var ErrNoKeyring = errors.New("no keyring in the session")

// errNoCollection is returned by a keyStore that has nowhere to look for the
// key. Making the key makes the place too; it says nothing of the key made
// before, which another state of the store may still hold.
var errNoCollection = errors.New("the keyring is empty")

// ErrOtherKeyring is wrapped by the error of a secret whose key is not in the
// keyring of the session. On Linux another one may answer in the next session,
// with the key: the secret is not lost.
var ErrOtherKeyring = errors.New("sealed with a key that this keyring does not have")

// errRefused is wrapped by the error of a keyStore whose user refused the key.
var errRefused = errors.New("refused by the user")

// errAbandoned is returned once the agent stops waiting for the key.
var errAbandoned = errors.New("the agent is stopping")

// refusalTime is how long a refusal holds: every use of the vault would ask the
// user again.
const refusalTime = 5 * time.Minute

// keyStore keeps the key of an aesSealer in the vault of the system.
type keyStore interface {
	// load returns the key, errNoKey when there is none. Any other error, a
	// locked store or errNoCollection for one, says nothing of the key.
	load() ([]byte, error)
	// create makes a random key and returns it, or the one another process
	// made meanwhile. It never replaces a key.
	create() ([]byte, error)
	// remove deletes the key; none is no error.
	remove() error
}

// aesSealer seals with AES-256-GCM, for a system whose vault keeps a key
// rather than sealing data itself. A sealed blob is the nonce, then the
// ciphertext and its tag. The key is read at the first use, which may ask the
// user: a success is remembered, and a refusal for refusalTime or until
// AskAgain.
type aesSealer struct {
	keys keyStore
	// abandoned is closed by Abandon.
	abandoned chan struct{}
	abandon   sync.Once

	mu      sync.Mutex // protects what follows
	aead    cipher.AEAD
	refusal error     // the last answer of the user, nil when not a refusal
	refused time.Time // when
}

// aesName is recorded in the sealed files: it never changes.
const aesName = "keychain-aes256gcm"

func newAESSealer(keys keyStore) *aesSealer {
	return &aesSealer{keys: keys, abandoned: make(chan struct{})}
}

// Abandon ends the wait for the key, now and later: the agent is stopping, and
// the user may never answer the question of the system. A key read already
// still serves.
func (s *aesSealer) Abandon() { s.abandon.Do(func() { close(s.abandoned) }) }

// readKey returns the stored key, or the one it makes when there is none and
// create is set.
func (s *aesSealer) readKey(create bool) ([]byte, error) {
	return s.wait(func() ([]byte, error) {
		key, err := s.keys.load()
		if create && (errors.Is(err, errNoKey) || errors.Is(err, errNoCollection)) {
			key, err = s.keys.create()
		}

		return key, err
	})
}

// wait returns the answer of ask, which may wait for the user. It does not
// outlast Abandon, but the call to the system may.
func (s *aesSealer) wait(ask func() ([]byte, error)) ([]byte, error) {
	type answer struct {
		key []byte
		err error
	}
	select {
	case <-s.abandoned:
		return nil, errAbandoned
	default:
	}
	done := make(chan answer, 1)
	go func() {
		key, err := ask()
		done <- answer{key, err}
	}()
	select {
	case a := <-done:
		return a.key, a.err
	case <-s.abandoned:
		return nil, errAbandoned
	}
}

// RemoveKey deletes the key: nothing it sealed opens any more, and the next Seal
// makes another one.
func (s *aesSealer) RemoveKey() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.aead, s.refusal = nil, nil
	_, err := s.wait(func() ([]byte, error) { return nil, s.keys.remove() })

	return err
}

// MayAsk reports whether reaching the key, even to delete it, may ask the user
// something.
func (s *aesSealer) MayAsk() bool {
	k, ok := s.keys.(interface{ mayAsk() bool })

	return ok && k.mayAsk()
}

// Ready returns why the key cannot be kept on this system, before the user does
// anything that needs it: only ErrNoKeyring so far.
func (s *aesSealer) Ready() error {
	if k, ok := s.keys.(interface{ ready() error }); ok {
		_, err := s.wait(func() ([]byte, error) { return nil, k.ready() })

		return err
	}

	return nil
}

// KeyMayReturn reports whether a key that is not there may come back: its
// absence then says nothing of what it sealed.
func (s *aesSealer) KeyMayReturn() bool {
	k, ok := s.keys.(interface{ mayReturn() bool })

	return ok && k.mayReturn()
}

// AtSessionStart tells that the session is opening: what keeps the key may start
// after the agent.
func (s *aesSealer) AtSessionStart() {
	if k, ok := s.keys.(interface{ atSessionStart() }); ok {
		k.atSessionStart()
	}
}

// AskAgain forgets a refusal: the user asks for something that needs the key.
func (s *aesSealer) AskAgain() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refusal = nil
}

// Name implements Sealer.
func (s *aesSealer) Name() string { return aesName }

// additional binds a sealed blob to the agent and to its purpose.
func additional(purpose string) []byte { return []byte("retyc-desktop/vault/v1/" + purpose) }

// Seal implements Sealer. It makes the key when there is none.
func (s *aesSealer) Seal(purpose string, plain []byte) ([]byte, error) {
	aead, err := s.cipher(true)
	if err != nil {
		return nil, err
	}

	return sealGCM(aead, purpose, plain)
}

// sealGCM returns a random nonce, then plain encrypted for purpose.
func sealGCM(aead cipher.AEAD, purpose string, plain []byte) ([]byte, error) {
	nonce := make([]byte, aead.NonceSize(), aead.NonceSize()+len(plain)+aead.Overhead())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}

	return aead.Seal(nonce, nonce, plain, additional(purpose)), nil
}

// Open implements Sealer. A key made now would open nothing: without one it
// fails, with ErrOtherKeyring when the key may return, as with another key.
func (s *aesSealer) Open(purpose string, sealed []byte) ([]byte, error) {
	aead, err := s.cipher(false)
	if err != nil {
		if s.KeyMayReturn() && (errors.Is(err, errNoKey) || errors.Is(err, errNoCollection)) {
			// Not errNoKey, which gives up what is sealed.
			err = ErrOtherKeyring
		}

		return nil, err
	}
	plain, err := openGCM(aead, purpose, sealed)
	if err != nil && s.KeyMayReturn() {
		err = fmt.Errorf("%w: %w", ErrOtherKeyring, err)
	}

	return plain, err
}

// openGCM returns what sealGCM encrypted for purpose.
func openGCM(aead cipher.AEAD, purpose string, sealed []byte) ([]byte, error) {
	if len(sealed) < aead.NonceSize() {
		return nil, errors.New("sealed data too short")
	}
	nonce, data := sealed[:aead.NonceSize()], sealed[aead.NonceSize():]

	return aead.Open(nil, nonce, data, additional(purpose))
}

// cipher returns the cipher of the stored key. create makes the key when there
// is none, and only then.
func (s *aesSealer) cipher(create bool) (cipher.AEAD, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.aead != nil {
		return s.aead, nil
	}
	if s.refusal != nil && time.Since(s.refused) < refusalTime {
		return nil, s.refusal
	}
	s.refusal = nil
	key, err := s.readKey(create)
	if err != nil {
		err = fmt.Errorf("vault key: %w", err)
		if errors.Is(err, errRefused) {
			s.refusal, s.refused = err, time.Now()
		}

		return nil, err
	}
	defer clear(key)
	aead, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	s.aead = aead

	return aead, nil
}

// newGCM returns AES-256-GCM under key.
func newGCM(key []byte) (cipher.AEAD, error) {
	if len(key) != keySize {
		return nil, errors.New("vault key: unexpected size")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}

	return cipher.NewGCM(block)
}
