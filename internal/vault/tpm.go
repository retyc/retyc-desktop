package vault

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
)

// wrapKey is a persisted RSA key whose private half never leaves the TPM.
type wrapKey interface {
	// public returns the public half, errNoKey when there is no key or the
	// TPM will never load it again (cleared, replaced). Any other error says
	// nothing of the key.
	public() (*rsa.PublicKey, error)
	// create makes the key, over one that is lost.
	create() (*rsa.PublicKey, error)
	// unwrap decrypts RSA-OAEP with SHA-256. Its errors are those of public.
	unwrap(wrapped []byte) ([]byte, error)
	// remove deletes the key; none is no error.
	remove() error
}

// tpmSealer seals under a key of the TPM, then under outer (DPAPI): the TPM adds
// to it and never replaces it. Each blob has its own AES-256-GCM key, which the
// key of the TPM wraps.
//
// outer alone is its Fallback, for a machine whose TPM is of no use.
type tpmSealer struct {
	key   wrapKey
	outer Sealer

	mu sync.Mutex
	// tried is set once the key was seen to unwrap what it wraps: sealing only
	// needs the public half, and would not notice that nothing opens again.
	tried bool
}

// tpmName is recorded in the sealed files: it never changes.
const tpmName = "tpm-rsa-oaep+dpapi-user"

// tpmBlob is what outer seals.
type tpmBlob struct {
	// Key is the SHA-256 of the public key that wrapped DataKey: it tells a
	// blob of a former key from a failure of the TPM.
	Key     []byte `json:"key"`
	DataKey []byte `json:"data_key"`
	Data    []byte `json:"data"`
}

// Name implements Sealer.
func (s *tpmSealer) Name() string { return tpmName }

// Fallback returns the Sealer to use when the TPM is of no use (see Vault).
func (s *tpmSealer) Fallback() Sealer { return s.outer }

// RemoveKey deletes the key: nothing it sealed opens any more.
func (s *tpmSealer) RemoveKey() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tried = false

	return s.key.remove()
}

// Seal implements Sealer. It makes the key when there is none.
func (s *tpmSealer) Seal(purpose string, plain []byte) ([]byte, error) {
	pub, err := s.usableKey()
	if err != nil {
		return nil, fmt.Errorf("TPM key: %w", err)
	}
	dataKey := make([]byte, keySize)
	defer clear(dataKey)
	if _, err := rand.Read(dataKey); err != nil {
		return nil, err
	}
	aead, err := newGCM(dataKey)
	if err != nil {
		return nil, err
	}
	data, err := sealGCM(aead, purpose, plain)
	if err != nil {
		return nil, err
	}
	wrapped, err := wrap(pub, dataKey)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(tpmBlob{Key: fingerprint(pub), DataKey: wrapped, Data: data})
	if err != nil {
		return nil, err
	}

	return s.outer.Seal(purpose, b)
}

// Open implements Sealer. Its error is errNoKey when the key that sealed is
// gone for good.
func (s *tpmSealer) Open(purpose string, sealed []byte) ([]byte, error) {
	b, err := s.outer.Open(purpose, sealed)
	if err != nil {
		return nil, err
	}
	var blob tpmBlob
	if err := json.Unmarshal(b, &blob); err != nil {
		return nil, errors.New("unreadable TPM data")
	}
	pub, err := s.key.public()
	if err != nil {
		return nil, fmt.Errorf("TPM key: %w", err)
	}
	if !bytes.Equal(fingerprint(pub), blob.Key) {
		return nil, fmt.Errorf("TPM key: %w: sealed by a former one", errNoKey)
	}
	dataKey, err := s.key.unwrap(blob.DataKey)
	if err != nil {
		return nil, fmt.Errorf("TPM key: %w", err)
	}
	defer clear(dataKey)
	aead, err := newGCM(dataKey)
	if err != nil {
		return nil, err
	}

	return openGCM(aead, purpose, blob.Data)
}

// usableKey returns the key, made when there is none, once it proved to work.
func (s *tpmSealer) usableKey() (*rsa.PublicKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pub, err := s.key.public()
	if err == nil && !s.tried {
		err = s.try(pub)
	}
	if errors.Is(err, errNoKey) {
		if pub, err = s.key.create(); err != nil {
			return nil, err
		}
		if err = s.try(pub); err != nil {
			return nil, errors.Join(err, s.key.remove())
		}
	}
	if err != nil {
		return nil, err
	}
	s.tried = true

	return pub, nil
}

// try wraps and unwraps random bytes.
func (s *tpmSealer) try(pub *rsa.PublicKey) error {
	want := make([]byte, keySize)
	if _, err := rand.Read(want); err != nil {
		return err
	}
	wrapped, err := wrap(pub, want)
	if err != nil {
		return err
	}
	got, err := s.key.unwrap(wrapped)
	if err != nil {
		return err
	}
	if !bytes.Equal(got, want) {
		return errors.New("it does not unwrap what it wraps")
	}

	return nil
}

func wrap(pub *rsa.PublicKey, dataKey []byte) ([]byte, error) {
	return rsa.EncryptOAEP(sha256.New(), rand.Reader, pub, dataKey, nil)
}

func fingerprint(pub *rsa.PublicKey) []byte {
	sum := sha256.Sum256(x509.MarshalPKCS1PublicKey(pub))

	return sum[:]
}
