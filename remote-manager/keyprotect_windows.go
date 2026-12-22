//go:build windows

package main

import (
	"bytes"
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

// keyFileDPAPIPrefix marks an encryption key file protected with Windows DPAPI in
// machine scope (ENCRYPTION_KEY_DPAPI=1).
const keyFileDPAPIPrefix = "WRMDPAPI1\n"

var keyFileDPAPIEntropy = []byte("wrm-pro-encryption-key-v1")

// encodeEncryptionKeyFile protects the generated key file content with Windows DPAPI in
// machine scope when ENCRYPTION_KEY_DPAPI=1, so a copied database and key file cannot be
// decrypted on another machine. Without the option the plain content is written as before.
func encodeEncryptionKeyFile(content []byte, dpapi bool) ([]byte, error) {
	if !dpapi || len(content) == 0 {
		return content, nil
	}
	blob, err := dpapiProtect(content)
	if err != nil {
		return nil, err
	}
	return append([]byte(keyFileDPAPIPrefix), blob...), nil
}

// decodeEncryptionKeyFile reads both DPAPI-protected and existing plain key files.
func decodeEncryptionKeyFile(data []byte) ([]byte, error) {
	prefix := []byte(keyFileDPAPIPrefix)
	if !bytes.HasPrefix(data, prefix) {
		return data, nil
	}
	raw := data[len(prefix):]
	if len(raw) == 0 {
		return nil, errors.New("empty DPAPI-protected key")
	}
	return dpapiUnprotect(raw)
}

func dpapiProtect(content []byte) ([]byte, error) {
	entropy := keyFileDPAPIEntropy
	in := windows.DataBlob{Size: uint32(len(content)), Data: &content[0]}  // #nosec G115 -- DPAPI blob length is the small key file content
	ent := windows.DataBlob{Size: uint32(len(entropy)), Data: &entropy[0]} // #nosec G115 -- fixed small application entropy
	var out windows.DataBlob
	err := windows.CryptProtectData(&in, nil, &ent, 0, nil,
		windows.CRYPTPROTECT_LOCAL_MACHINE|windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data))) // #nosec G103 -- Win32 DPAPI output blob returned by CryptProtectData
	blob := unsafe.Slice(out.Data, out.Size)                          // #nosec G103 -- Win32 DPAPI output blob returned by CryptProtectData
	return append([]byte(nil), blob...), nil
}

func dpapiUnprotect(raw []byte) ([]byte, error) {
	entropy := keyFileDPAPIEntropy
	in := windows.DataBlob{Size: uint32(len(raw)), Data: &raw[0]}          // #nosec G115 -- DPAPI blob length is the small key file content
	ent := windows.DataBlob{Size: uint32(len(entropy)), Data: &entropy[0]} // #nosec G115 -- fixed small application entropy
	var out windows.DataBlob
	err := windows.CryptUnprotectData(&in, nil, &ent, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data))) // #nosec G103 -- Win32 DPAPI output blob returned by CryptUnprotectData
	blob := unsafe.Slice(out.Data, out.Size)                          // #nosec G103 -- Win32 DPAPI output blob returned by CryptUnprotectData
	return append([]byte(nil), blob...), nil
}
