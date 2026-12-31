package vault

import (
	"crypto/rand"
	"errors"
	"fmt"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// keychainService names the item of the agent in the login keychain.
const keychainService = "com.retyc.desktop"

// DefaultSealer returns the Sealer of the platform: on macOS, AES-256-GCM with
// a random key kept in the login keychain of the user.
func DefaultSealer() (Sealer, error) {
	if err := loadSecurity(); err != nil {
		return nil, err
	}

	return newAESSealer(keychain{service: keychainService}), nil
}

// The OSStatus the keychain is asked about.
const (
	errSecSuccess       = 0
	errSecDuplicateItem = -25299
	errSecItemNotFound  = -25300
	errSecUserCanceled  = -128
	errSecAuthFailed    = -25293
)

// statusError is a failure of the keychain, by its OSStatus alone: -25308 for a
// locked keychain that cannot ask.
type statusError int32

func (e statusError) Error() string { return fmt.Sprintf("keychain: status %d", int32(e)) }

// Is makes a refusal of the user an errRefused.
func (e statusError) Is(target error) bool {
	return target == errRefused && (e == errSecUserCanceled || e == errSecAuthFailed)
}

// keychain keeps the key as a generic password of the login keychain. The item
// is not synchronizable (iCloud), and only the application that made it reads
// it without asking the user.
type keychain struct{ service string }

const keychainAccount = "vault"

// load implements keyStore.
func (k keychain) load() ([]byte, error) {
	refs := make(releasePool, 0, 4)
	defer refs.release()
	query := refs.dict(append(k.item(&refs),
		pair{sec.returnData, sec.yes},
	))
	var data uintptr
	switch status := sec.copyMatching(query, &data); {
	case status == errSecItemNotFound:
		return nil, errNoKey
	case status != errSecSuccess:
		return nil, statusError(status)
	case data == 0:
		return nil, errors.New("keychain: no data")
	}
	refs = append(refs, data)
	n, p := sec.dataLength(data), sec.dataBytes(data)
	if n <= 0 || p == nil {
		return nil, errors.New("keychain: empty item")
	}

	return append([]byte(nil), unsafe.Slice(p, n)...), nil //nolint:gosec // G103: the bytes of the CFData
}

// create implements keyStore.
func (k keychain) create() ([]byte, error) {
	key := make([]byte, keySize)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	var refs releasePool
	defer refs.release()
	item := refs.dict(append(k.item(&refs),
		pair{sec.attrLabel, refs.str("Retyc")},
		pair{sec.valueData, refs.data(key)},
	))
	switch status := sec.add(item, nil); status {
	case errSecSuccess:
		return key, nil
	case errSecDuplicateItem:
		return k.load()
	default:
		return nil, statusError(status)
	}
}

// remove deletes the item; none is no error.
func (k keychain) remove() error {
	var refs releasePool
	defer refs.release()
	if status := sec.del(refs.dict(k.item(&refs))); status != errSecSuccess && status != errSecItemNotFound {
		return statusError(status)
	}

	return nil
}

// item returns what identifies the item.
func (k keychain) item(refs *releasePool) []pair {
	return []pair{
		{sec.class, sec.genericPassword},
		{sec.attrService, refs.str(k.service)},
		{sec.attrAccount, refs.str(keychainAccount)},
		{sec.attrSynchronizable, sec.no},
	}
}

// pair is an entry of a CFDictionary.
type pair struct{ key, value uintptr }

// releasePool holds the CoreFoundation objects made for one call.
type releasePool []uintptr

func (r *releasePool) release() {
	for _, ref := range *r {
		if ref != 0 {
			sec.release(ref)
		}
	}
}

func (r *releasePool) keep(ref uintptr) uintptr {
	*r = append(*r, ref)

	return ref
}

func (r *releasePool) str(s string) uintptr {
	const utf8 = 0x08000100 // kCFStringEncodingUTF8

	return r.keep(sec.newString(0, unsafe.StringData(s), len(s), utf8, false)) //nolint:gosec // G103: copied by the call
}

func (r *releasePool) data(b []byte) uintptr { return r.keep(sec.newData(0, &b[0], len(b))) }

func (r *releasePool) dict(pairs []pair) uintptr {
	keys, values := make([]uintptr, len(pairs)), make([]uintptr, len(pairs))
	for i, p := range pairs {
		keys[i], values[i] = p.key, p.value
	}

	return r.keep(sec.newDict(0, &keys[0], &values[0], len(pairs), sec.keyCallbacks, sec.valueCallbacks))
}

// sec holds what is used of Security.framework and CoreFoundation, called
// without cgo.
var sec struct {
	copyMatching func(query uintptr, result *uintptr) int32
	add          func(item uintptr, result *uintptr) int32
	del          func(query uintptr) int32

	release    func(ref uintptr)
	newString  func(alloc uintptr, bytes *byte, n int, encoding uint32, external bool) uintptr
	newData    func(alloc uintptr, bytes *byte, n int) uintptr
	dataLength func(data uintptr) int
	dataBytes  func(data uintptr) *byte
	newDict    func(alloc uintptr, keys, values *uintptr, n int, keyCallbacks, valueCallbacks uintptr) uintptr

	keyCallbacks, valueCallbacks uintptr

	class, genericPassword, attrService, attrAccount, attrLabel uintptr
	attrSynchronizable, valueData, returnData, yes, no          uintptr
}

// loadSecurity binds sec, once.
var loadSecurity = sync.OnceValue(func() error {
	const flags = purego.RTLD_NOW | purego.RTLD_GLOBAL
	security, err := purego.Dlopen("/System/Library/Frameworks/Security.framework/Security", flags)
	if err != nil {
		return fmt.Errorf("keychain: %w", err)
	}
	foundation, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", flags)
	if err != nil {
		return fmt.Errorf("keychain: %w", err)
	}
	for _, f := range []struct {
		fn   any
		lib  uintptr
		name string
	}{
		{&sec.copyMatching, security, "SecItemCopyMatching"},
		{&sec.add, security, "SecItemAdd"},
		{&sec.del, security, "SecItemDelete"},
		{&sec.release, foundation, "CFRelease"},
		{&sec.newString, foundation, "CFStringCreateWithBytes"},
		{&sec.newData, foundation, "CFDataCreate"},
		{&sec.dataLength, foundation, "CFDataGetLength"},
		{&sec.dataBytes, foundation, "CFDataGetBytePtr"},
		{&sec.newDict, foundation, "CFDictionaryCreate"},
	} {
		addr, err := purego.Dlsym(f.lib, f.name)
		if err != nil {
			return fmt.Errorf("keychain: %w", err)
		}
		purego.RegisterFunc(f.fn, addr)
	}
	for _, v := range []struct {
		dst  *uintptr
		lib  uintptr
		name string
		// address: the symbol itself, rather than the object it points at.
		address bool
	}{
		{&sec.keyCallbacks, foundation, "kCFTypeDictionaryKeyCallBacks", true},
		{&sec.valueCallbacks, foundation, "kCFTypeDictionaryValueCallBacks", true},
		{&sec.yes, foundation, "kCFBooleanTrue", false},
		{&sec.no, foundation, "kCFBooleanFalse", false},
		{&sec.class, security, "kSecClass", false},
		{&sec.genericPassword, security, "kSecClassGenericPassword", false},
		{&sec.attrService, security, "kSecAttrService", false},
		{&sec.attrAccount, security, "kSecAttrAccount", false},
		{&sec.attrLabel, security, "kSecAttrLabel", false},
		{&sec.attrSynchronizable, security, "kSecAttrSynchronizable", false},
		{&sec.valueData, security, "kSecValueData", false},
		{&sec.returnData, security, "kSecReturnData", false},
	} {
		addr, err := purego.Dlsym(v.lib, v.name)
		if err != nil {
			return fmt.Errorf("keychain: %w", err)
		}
		if !v.address {
			addr = **(**uintptr)(unsafe.Pointer(&addr)) //nolint:gosec // G103: the value of a C variable
		}
		*v.dst = addr
	}

	return nil
})
