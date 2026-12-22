//go:build windows

package core

import (
	"encoding/base64"
	"fmt"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	dpapiPrefix          = "dpapi:"
	cryptProtectUIForbid = 0x1
)

var (
	modCrypt32             = windows.NewLazySystemDLL("crypt32.dll")
	procCryptProtectData   = modCrypt32.NewProc("CryptProtectData")
	procCryptUnprotectData = modCrypt32.NewProc("CryptUnprotectData")
)

type dpapiDataBlob struct {
	cbData uint32
	pbData *byte
}

func newDPAPIBlob(b []byte) dpapiDataBlob {
	if len(b) == 0 {
		return dpapiDataBlob{}
	}
	return dpapiDataBlob{
		cbData: uint32(len(b)),
		pbData: &b[0],
	}
}

func (b *dpapiDataBlob) bytes() []byte {
	if b.cbData == 0 || b.pbData == nil {
		return nil
	}
	out := make([]byte, b.cbData)
	copy(out, unsafe.Slice(b.pbData, b.cbData))
	return out
}

// protectSecret encrypts a plaintext secret using Windows DPAPI (current user scope)
// and returns a prefixed base64 string. Already-encrypted or empty values are returned as-is.
func protectSecret(plain string) string {
	if plain == "" || strings.HasPrefix(plain, dpapiPrefix) {
		return plain
	}
	in := newDPAPIBlob([]byte(plain))
	var out dpapiDataBlob
	r1, _, err := procCryptProtectData.Call(
		uintptr(unsafe.Pointer(&in)),
		0,
		0,
		0,
		0,
		cryptProtectUIForbid,
		uintptr(unsafe.Pointer(&out)),
	)
	if r1 == 0 {
		// Fall back to plaintext rather than losing user config if DPAPI is unavailable in a restricted context
		_ = err
		return plain
	}
	defer func() {
		if out.pbData != nil {
			_, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(out.pbData)))
		}
	}()
	return dpapiPrefix + base64.StdEncoding.EncodeToString(out.bytes())
}

// unprotectSecret decrypts a "dpapi:<base64>" secret. Plaintext values without the prefix
// are returned unchanged so legacy settings.json files migrate transparently.
func unprotectSecret(stored string) (string, error) {
	if !strings.HasPrefix(stored, dpapiPrefix) {
		return stored, nil
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stored, dpapiPrefix))
	if err != nil {
		return "", fmt.Errorf("invalid DPAPI secret encoding: %w", err)
	}
	if len(raw) == 0 {
		return "", nil
	}
	in := newDPAPIBlob(raw)
	var out dpapiDataBlob
	r1, _, callErr := procCryptUnprotectData.Call(
		uintptr(unsafe.Pointer(&in)),
		0,
		0,
		0,
		0,
		cryptProtectUIForbid,
		uintptr(unsafe.Pointer(&out)),
	)
	if r1 == 0 {
		return "", fmt.Errorf("DPAPI decrypt failed: %w", callErr)
	}
	defer func() {
		if out.pbData != nil {
			_, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(out.pbData)))
		}
	}()
	return string(out.bytes()), nil
}
