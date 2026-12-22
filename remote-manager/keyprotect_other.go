//go:build !windows

package main

// encodeEncryptionKeyFile returns the key file content unchanged outside Windows
// (ENCRYPTION_KEY_DPAPI is a Windows option).
func encodeEncryptionKeyFile(content []byte, dpapi bool) ([]byte, error) {
	return content, nil
}

func decodeEncryptionKeyFile(data []byte) ([]byte, error) {
	return data, nil
}
