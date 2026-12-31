package vault

import (
	"crypto/rsa"
	"encoding/binary"
	"errors"
	"fmt"
	"math/big"
	"unsafe"

	"golang.org/x/sys/windows"
)

// tpmKeyName names the key of the agent among the persisted keys of the user.
const tpmKeyName = "Retyc Desktop vault"

// DefaultSealer returns the Sealer of the platform: on Windows, a key of the
// TPM over DPAPI, and DPAPI alone when there is no usable TPM.
func DefaultSealer() (Sealer, error) {
	return &tpmSealer{key: platformKey{name: tpmKeyName}, outer: DPAPI{}}, nil
}

// The constants of ncrypt.h and bcrypt.h.
const (
	platformProvider = "Microsoft Platform Crypto Provider" // MS_PLATFORM_KEY_STORAGE_PROVIDER

	ncryptSilent       = 0x40 // NCRYPT_SILENT_FLAG
	ncryptOverwriteKey = 0x80 // NCRYPT_OVERWRITE_KEY_FLAG
	ncryptPadOAEP      = 0x4  // NCRYPT_PAD_OAEP_FLAG
	ncryptAllowDecrypt = 0x1  // NCRYPT_ALLOW_DECRYPT_FLAG

	rsaPublicMagic      = 0x31415352 // BCRYPT_RSAPUBLIC_MAGIC
	rsaPublicHeaderSize = 24         // sizeof(BCRYPT_RSAKEY_BLOB)

	tpmKeyBits = 2048 // what every TPM 2.0 has
)

var (
	ncrypt                    = windows.NewLazySystemDLL("ncrypt.dll")
	ncryptOpenStorageProvider = ncrypt.NewProc("NCryptOpenStorageProvider")
	ncryptOpenKey             = ncrypt.NewProc("NCryptOpenKey")
	ncryptCreatePersistedKey  = ncrypt.NewProc("NCryptCreatePersistedKey")
	ncryptSetProperty         = ncrypt.NewProc("NCryptSetProperty")
	ncryptFinalizeKey         = ncrypt.NewProc("NCryptFinalizeKey")
	ncryptExportKey           = ncrypt.NewProc("NCryptExportKey")
	ncryptDecrypt             = ncrypt.NewProc("NCryptDecrypt")
	ncryptDeleteKey           = ncrypt.NewProc("NCryptDeleteKey")
	ncryptFreeObject          = ncrypt.NewProc("NCryptFreeObject")
)

// ncryptError is a failure of CNG: the function, and its SECURITY_STATUS.
type ncryptError struct {
	fn     string
	status windows.Handle
}

func (e ncryptError) Error() string {
	return fmt.Sprintf("%s: 0x%08X", e.fn, uint32(e.status)) //nolint:gosec // G115: a 32-bit status
}

// lost adds errNoKey to err, the failure of a call on the key, when the key is
// gone for good. What a busy, locked out or absent TPM answers is not among these
// statuses: the key may come back. The provider answers NTE_BAD_KEYSET for any
// key the TPM does not load, so probe must show that it works otherwise.
func lost(err error, probe func() error) error {
	e, ok := errors.AsType[ncryptError](err)
	if !ok {
		return err
	}
	switch e.status {
	case windows.NTE_BAD_KEYSET, // no such key, or of a TPM that was cleared
		windows.NTE_NO_KEY,
		windows.NTE_NOT_FOUND,
		windows.TPM_20_E_INTEGRITY: // not wrapped by this TPM
		if perr := probe(); perr != nil {
			// The statuses of the probe say nothing of the key: not wrapped.
			return fmt.Errorf("%w; the TPM does not answer: %v", err, perr) //nolint:errorlint // on purpose
		}

		return fmt.Errorf("%w: %w", errNoKey, err)
	}

	return err
}

// call calls p, whose result is a SECURITY_STATUS. As with LazyProc.Call, what a
// uintptr made in the call points at stays in place until it returns.
//
//go:uintptrescapes
func call(p *windows.LazyProc, args ...uintptr) error {
	if err := p.Find(); err != nil {
		return err
	}
	r, _, _ := p.Call(args...)
	if status := uint32(r); status != 0 { //nolint:gosec // G115: a SECURITY_STATUS has 32 bits
		return ncryptError{fn: p.Name, status: windows.Handle(status)}
	}

	return nil
}

// platformKey is a wrapKey of the Platform Crypto Provider: an RSA key of the
// current user, that the TPM does not export. Nothing it does shows a window.
type platformKey struct{ name string }

// handle is an NCRYPT_HANDLE.
type handle uintptr

func (h handle) free() { _ = call(ncryptFreeObject, uintptr(h)) }

//nolint:gosec // G103: the arguments of ncrypt.dll
func openProvider() (handle, error) {
	name, err := windows.UTF16PtrFromString(platformProvider)
	if err != nil {
		return 0, err
	}
	var prov handle
	err = call(ncryptOpenStorageProvider, uintptr(unsafe.Pointer(&prov)), uintptr(unsafe.Pointer(name)), 0)

	return prov, err
}

// open returns the key, errNoKey when it is gone for good.
//
//nolint:gosec // G103: the arguments of ncrypt.dll
func (k platformKey) open(prov handle) (handle, error) {
	name, err := windows.UTF16PtrFromString(k.name)
	if err != nil {
		return 0, err
	}
	var key handle
	err = call(ncryptOpenKey, uintptr(prov), uintptr(unsafe.Pointer(&key)),
		uintptr(unsafe.Pointer(name)), 0, ncryptSilent)

	return key, lost(err, func() error { return probe(prov) })
}

// probe makes a key that is not kept, to tell whether the TPM works.
//
//nolint:gosec // G103: the arguments of ncrypt.dll
func probe(prov handle) error {
	alg, err := windows.UTF16PtrFromString("ECDSA_P256") // BCRYPT_ECDSA_P256_ALGORITHM, fast to make
	if err != nil {
		return err
	}
	var key handle
	if err := call(ncryptCreatePersistedKey, uintptr(prov), uintptr(unsafe.Pointer(&key)),
		uintptr(unsafe.Pointer(alg)), 0, 0, 0); err != nil {
		return err
	}
	defer key.free()

	return call(ncryptFinalizeKey, uintptr(key), ncryptSilent)
}

// with calls fn with the opened key.
func (k platformKey) with(fn func(key handle) error) error {
	prov, err := openProvider()
	if err != nil {
		return err
	}
	defer prov.free()
	key, err := k.open(prov)
	if err != nil {
		return err
	}
	defer key.free()

	return lost(fn(key), func() error { return probe(prov) })
}

// public implements wrapKey.
func (k platformKey) public() (pub *rsa.PublicKey, err error) {
	err = k.with(func(key handle) error {
		pub, err = exportPublic(key)

		return err
	})

	return pub, err
}

// create implements wrapKey. The TPM may take seconds.
//
//nolint:gosec // G103: the arguments of ncrypt.dll
func (k platformKey) create() (*rsa.PublicKey, error) {
	prov, err := openProvider()
	if err != nil {
		return nil, err
	}
	defer prov.free()
	name, err := windows.UTF16PtrFromString(k.name)
	if err != nil {
		return nil, err
	}
	alg, err := windows.UTF16PtrFromString("RSA") // BCRYPT_RSA_ALGORITHM
	if err != nil {
		return nil, err
	}
	var key handle
	if err := call(ncryptCreatePersistedKey, uintptr(prov), uintptr(unsafe.Pointer(&key)),
		uintptr(unsafe.Pointer(alg)), uintptr(unsafe.Pointer(name)), 0, ncryptOverwriteKey); err != nil {
		return nil, err
	}
	defer key.free()
	for _, p := range []struct {
		name  string
		value uint32
	}{
		{"Length", tpmKeyBits},            // NCRYPT_LENGTH_PROPERTY
		{"Key Usage", ncryptAllowDecrypt}, // NCRYPT_KEY_USAGE_PROPERTY
		{"Export Policy", 0},              // NCRYPT_EXPORT_POLICY_PROPERTY
	} {
		prop, err := windows.UTF16PtrFromString(p.name)
		if err != nil {
			return nil, err
		}
		if err := call(ncryptSetProperty, uintptr(key), uintptr(unsafe.Pointer(prop)),
			uintptr(unsafe.Pointer(&p.value)), unsafe.Sizeof(p.value), ncryptSilent); err != nil {
			return nil, fmt.Errorf("%s: %w", p.name, err)
		}
	}
	if err := call(ncryptFinalizeKey, uintptr(key), ncryptSilent); err != nil {
		return nil, err
	}

	return exportPublic(key)
}

// unwrap implements wrapKey.
//
//nolint:gosec // G103: the arguments of ncrypt.dll
func (k platformKey) unwrap(wrapped []byte) (plain []byte, err error) {
	if len(wrapped) == 0 {
		return nil, errors.New("no wrapped key")
	}
	alg, err := windows.UTF16PtrFromString("SHA256") // BCRYPT_SHA256_ALGORITHM
	if err != nil {
		return nil, err
	}
	// BCRYPT_OAEP_PADDING_INFO
	padding := struct {
		alg       *uint16
		label     *byte
		labelSize uint32
	}{alg: alg}
	buf := make([]byte, tpmKeyBits/8)
	defer clear(buf)
	var n uint32
	err = k.with(func(key handle) error {
		return call(ncryptDecrypt, uintptr(key), uintptr(unsafe.Pointer(&wrapped[0])), uintptr(len(wrapped)),
			uintptr(unsafe.Pointer(&padding)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)),
			uintptr(unsafe.Pointer(&n)), ncryptPadOAEP|ncryptSilent)
	})
	if err != nil {
		return nil, err
	}

	return append([]byte(nil), buf[:n]...), nil
}

// remove implements wrapKey.
func (k platformKey) remove() error {
	prov, err := openProvider()
	if err != nil {
		return err
	}
	defer prov.free()
	key, err := k.open(prov)
	if errors.Is(err, errNoKey) {
		return nil
	}
	if err != nil {
		return err
	}
	// It frees the handle, unless it fails. This provider refuses
	// NCRYPT_SILENT_FLAG here (NTE_BAD_FLAGS).
	if err := call(ncryptDeleteKey, uintptr(key), 0); err != nil {
		key.free()

		return err
	}

	return nil
}

// exportPublic returns the public half of key, from its BCRYPT_RSAPUBLIC_BLOB: a
// header of six ULONG, the exponent, then the modulus, both big-endian.
//
//nolint:gosec // G103: the arguments of ncrypt.dll
func exportPublic(key handle) (*rsa.PublicKey, error) {
	kind, err := windows.UTF16PtrFromString("RSAPUBLICBLOB")
	if err != nil {
		return nil, err
	}
	buf := make([]byte, 1024)
	var n uint32
	if err := call(ncryptExportKey, uintptr(key), 0, uintptr(unsafe.Pointer(kind)), 0,
		uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&n)), ncryptSilent); err != nil {
		return nil, err
	}
	b := buf[:n]
	if len(b) < rsaPublicHeaderSize || binary.LittleEndian.Uint32(b) != rsaPublicMagic {
		return nil, errors.New("unexpected public key")
	}
	expSize, modSize := int(binary.LittleEndian.Uint32(b[8:])), int(binary.LittleEndian.Uint32(b[12:]))
	b = b[rsaPublicHeaderSize:]
	if expSize < 1 || expSize > 4 || modSize != tpmKeyBits/8 || len(b) < expSize+modSize {
		return nil, errors.New("unexpected public key size")
	}

	return &rsa.PublicKey{
		E: int(new(big.Int).SetBytes(b[:expSize]).Int64()),
		N: new(big.Int).SetBytes(b[expSize : expSize+modSize]),
	}, nil
}
