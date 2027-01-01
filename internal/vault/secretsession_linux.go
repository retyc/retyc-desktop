package vault

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"math/big"

	"github.com/godbus/dbus/v5"
)

// The ways to carry a secret over the bus.
const (
	algorithmDH    = "dh-ietf1024-sha256-aes128-cbc-pkcs7"
	algorithmPlain = "plain"
)

// dhPrime is the 1024-bit group of the algorithm (RFC 2409 § 6.2), of generator
// 2. It is weak by the standards of today, and the only one there is: it keeps a
// secret out of what records the messages of the bus, which stay on this
// machine.
var dhPrime, _ = new(big.Int).SetString("FFFFFFFFFFFFFFFFC90FDAA22168C234C4C6628B80DC1CD1"+
	"29024E088A67CC74020BBEA63B139B22514A08798E3404DDEF9519B3CD3A431B302B0A6DF25F1437"+
	"4FE1356D6D51C245E485B576625E7EC6F44C42E9A637ED6B0BFF5CB6F406B7EDEE386BFB5A899FA5"+
	"AE9F24117C4B1FE649286651ECE65381FFFFFFFFFFFFFFFF", 16)

// dhSize is the size of the prime, in bytes.
const dhSize = 128

// secret is the Secret of the specification: (oayays).
type secret struct {
	Session     dbus.ObjectPath
	Parameters  []byte
	Value       []byte
	ContentType string
}

// secretSession is how the secrets of one session with the service are carried.
type secretSession struct {
	path dbus.ObjectPath
	key  []byte // AES-128, nil when they are carried as they are
}

// openSession agrees with the service on a key of transport, or on none when it
// does not know the algorithm.
func (c *secretClient) openSession() (*secretSession, error) {
	private, public, err := dhPair()
	if err != nil {
		return nil, err
	}
	var output dbus.Variant
	s := &secretSession{}
	err = c.call(secretsPath, ifaceService+".OpenSession",
		[]any{algorithmDH, dbus.MakeVariant(public)}, &output, &s.path)
	if err == nil {
		theirs, _ := output.Value().([]byte)
		s.key, err = transportKey(private, theirs)

		return s, err
	}
	if !isBusError(err, "org.freedesktop.DBus.Error.NotSupported", "org.freedesktop.DBus.Error.InvalidArgs") {
		return nil, err
	}

	return s, c.call(secretsPath, ifaceService+".OpenSession",
		[]any{algorithmPlain, dbus.MakeVariant("")}, &output, &s.path)
}

// closeSession ends s, which the end of the connection does too.
func (c *secretClient) closeSession(s *secretSession) {
	clear(s.key)
	_ = c.call(s.path, ifaceSession+".Close", nil)
}

// dhPair returns a random private value and its public one.
func dhPair() (private *big.Int, public []byte, err error) {
	private, err = rand.Int(rand.Reader, dhPrime)
	if err != nil {
		return nil, nil, err
	}

	return private, new(big.Int).Exp(big.NewInt(2), private, dhPrime).FillBytes(make([]byte, dhSize)), nil
}

// transportKey returns the key that private and the public value of the other
// side give.
func transportKey(private *big.Int, public []byte) ([]byte, error) {
	theirs := new(big.Int).SetBytes(public)
	if one := big.NewInt(1); theirs.Cmp(one) <= 0 || theirs.Cmp(new(big.Int).Sub(dhPrime, one)) >= 0 {
		return nil, errors.New("keyring: the answer of the service is not a key")
	}
	shared := new(big.Int).Exp(theirs, private, dhPrime).FillBytes(make([]byte, dhSize))
	defer clear(shared)

	return hkdf.Key(sha256.New, shared, nil, "", aes.BlockSize)
}

// seal returns plain as the service takes it.
func (s *secretSession) seal(plain []byte) (secret, error) {
	out := secret{Session: s.path, Parameters: []byte{}, Value: bytes.Clone(plain), ContentType: "text/plain"}
	if s.key == nil {
		return out, nil
	}
	block, err := aes.NewCipher(s.key)
	if err != nil {
		return secret{}, err
	}
	out.Parameters = make([]byte, aes.BlockSize)
	if _, err := rand.Read(out.Parameters); err != nil {
		return secret{}, err
	}
	pad := aes.BlockSize - len(plain)%aes.BlockSize
	out.Value = append(out.Value, bytes.Repeat([]byte{byte(pad)}, pad)...)
	cipher.NewCBCEncrypter(block, out.Parameters).CryptBlocks(out.Value, out.Value)

	return out, nil
}

// open returns the content of in, which the service gave.
func (s *secretSession) open(in secret) ([]byte, error) {
	if s.key == nil {
		return in.Value, nil
	}
	errBad := errors.New("keyring: the secret does not decrypt")
	block, err := aes.NewCipher(s.key)
	if err != nil {
		return nil, err
	}
	n := len(in.Value)
	if len(in.Parameters) != aes.BlockSize || n == 0 || n%aes.BlockSize != 0 {
		return nil, errBad
	}
	cipher.NewCBCDecrypter(block, in.Parameters).CryptBlocks(in.Value, in.Value)
	pad := int(in.Value[n-1])
	if pad == 0 || pad > aes.BlockSize {
		return nil, errBad
	}

	return in.Value[:n-pad], nil
}
