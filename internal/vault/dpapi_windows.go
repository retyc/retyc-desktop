//go:build windows

package vault

import (
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// DPAPI seals with the Data Protection API of Windows, in the scope of the
// current user: only this user, on this machine, can open what it sealed
// (CryptProtectData without CRYPTPROTECT_LOCAL_MACHINE). It never shows a
// prompt.
type DPAPI struct{}

// DefaultSealer returns the Sealer of the platform: DPAPI on Windows.
func DefaultSealer() (Sealer, error) { return DPAPI{}, nil }

// Name implements Sealer.
func (DPAPI) Name() string { return "dpapi-user" }

// entropy binds a sealed blob to the agent and to its purpose: another
// program of the user calling CryptUnprotectData without it gets nothing.
func entropy(purpose string) []byte {
	return []byte("retyc-desktop/vault/v1/" + purpose)
}

// Seal implements Sealer.
func (DPAPI) Seal(purpose string, plain []byte) ([]byte, error) {
	ent := entropy(purpose)
	in := blob(plain)
	entBlob := blob(ent)
	var out windows.DataBlob
	desc, err := windows.UTF16PtrFromString("Retyc")
	if err != nil {
		return nil, err
	}
	if err := windows.CryptProtectData(in, desc, entBlob, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, fmt.Errorf("CryptProtectData: %w", err)
	}

	return take(&out, false), nil
}

// Open implements Sealer.
func (DPAPI) Open(purpose string, sealed []byte) ([]byte, error) {
	if len(sealed) == 0 {
		return nil, errors.New("CryptUnprotectData: empty data")
	}
	ent := entropy(purpose)
	in := blob(sealed)
	entBlob := blob(ent)
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(in, nil, entBlob, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, fmt.Errorf("CryptUnprotectData: %w", err)
	}

	return take(&out, true), nil
}

// blob points a DataBlob at b, which must outlive the call.
func blob(b []byte) *windows.DataBlob {
	if len(b) == 0 {
		return &windows.DataBlob{}
	}

	return &windows.DataBlob{Size: uint32(len(b)), Data: &b[0]} //nolint:gosec // G115: secrets are small
}

// take copies the content of a DataBlob that Windows allocated and frees it,
// wiping it first when it holds plain data.
func take(out *windows.DataBlob, wipe bool) []byte {
	if out.Data == nil {
		return nil
	}
	src := unsafe.Slice(out.Data, out.Size) //nolint:gosec // G103: the buffer DPAPI returned
	b := make([]byte, len(src))
	copy(b, src)
	if wipe {
		clear(src)
	}
	_, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data))) //nolint:gosec // G103: memory DPAPI allocated

	return b
}
