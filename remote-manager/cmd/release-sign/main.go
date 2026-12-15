// Command release-sign signs SHA256SUMS.txt for a WRM PRO release without building or
// executing the downloaded WRM binary. It uses the same ed25519 format and context as
// remote-manager/releasesign.go, reads the checksum manifest from stdin and writes the
// signature (FILE.sig format) to stdout.
//
//	WRM_RELEASE_SIGNING_KEY=... go run ./cmd/release-sign -name SHA256SUMS.txt \
//	  [-expect-public wrm-ed25519:...] < dist/SHA256SUMS.txt > dist/SHA256SUMS.txt.sig
package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	releaseSigMagic        = "WRM release signature v1"
	releasePublicPrefix    = "wrm-ed25519:"
	releasePrivatePrefix   = "wrm-ed25519-private:"
	releaseSigningKeyEnv   = "WRM_RELEASE_SIGNING_KEY"
	maxReleaseChecksumSize = 4 << 20
)

func releaseSignedMessage(name string, data []byte) []byte {
	var b bytes.Buffer
	b.WriteString(releaseSigMagic + "\x00" + filepath.Base(name) + "\x00")
	b.Write(data)
	return b.Bytes()
}

func releaseKeyID(pub ed25519.PublicKey) string {
	h := sha256.Sum256(pub)
	return hex.EncodeToString(h[:8])
}

func parseReleasePublicKey(s string) (ed25519.PublicKey, error) {
	s = strings.TrimSpace(s)
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(s, releasePublicPrefix))
	if !strings.HasPrefix(s, releasePublicPrefix) || err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("not a WRM release public key (expected %s<base64>)", releasePublicPrefix)
	}
	return ed25519.PublicKey(raw), nil
}

func parseReleasePrivateKey(s string) (ed25519.PrivateKey, error) {
	s = strings.TrimSpace(s)
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(s, releasePrivatePrefix))
	if !strings.HasPrefix(s, releasePrivatePrefix) || err != nil || len(raw) != ed25519.SeedSize {
		return nil, fmt.Errorf("not a WRM release private key (expected %s<base64>)", releasePrivatePrefix)
	}
	return ed25519.NewKeyFromSeed(raw), nil
}

func formatReleasePublicKey(pub ed25519.PublicKey) string {
	return releasePublicPrefix + base64.StdEncoding.EncodeToString(pub)
}

func signRelease(priv ed25519.PrivateKey, name string, data []byte) []byte {
	pub := priv.Public().(ed25519.PublicKey)
	sig := ed25519.Sign(priv, releaseSignedMessage(name, data))
	return []byte(fmt.Sprintf("%s\nfile: %s\nkey: %s\nsignature: %s\n", releaseSigMagic, filepath.Base(name), releaseKeyID(pub), base64.StdEncoding.EncodeToString(sig)))
}

func verifyReleaseSignature(name string, data, sigFile []byte, pub ed25519.PublicKey) error {
	if len(sigFile) > maxReleaseChecksumSize {
		return errors.New("signature file is too large")
	}
	fields := map[string]string{}
	for _, line := range strings.Split(strings.TrimRight(string(sigFile), "\n"), "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), ":"); ok {
			fields[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	if fields["file"] != filepath.Base(name) {
		return fmt.Errorf("signature is for %q, not %s", fields["file"], filepath.Base(name))
	}
	sig, err := base64.StdEncoding.DecodeString(fields["signature"])
	if err != nil || len(sig) != ed25519.SignatureSize {
		return errors.New("signature is malformed")
	}
	if !ed25519.Verify(pub, releaseSignedMessage(name, data), sig) {
		return fmt.Errorf("signature (key %s) does not verify", fields["key"])
	}
	return nil
}

func sign(data []byte, keyText, name, expectPublic string) ([]byte, error) {
	if strings.TrimSpace(keyText) == "" {
		return nil, fmt.Errorf("%s is empty", releaseSigningKeyEnv)
	}
	priv, err := parseReleasePrivateKey(keyText)
	if err != nil {
		return nil, err
	}
	pub := priv.Public().(ed25519.PublicKey)
	if strings.TrimSpace(expectPublic) != "" {
		want, err := parseReleasePublicKey(expectPublic)
		if err != nil {
			return nil, err
		}
		if !want.Equal(pub) {
			return nil, fmt.Errorf("the signing key %s does not match the expected public key %s", releaseKeyID(pub), releaseKeyID(want))
		}
	}
	sig := signRelease(priv, name, data)
	if err := verifyReleaseSignature(name, data, sig, pub); err != nil {
		return nil, fmt.Errorf("self-check: %v", err)
	}
	return sig, nil
}

func main() {
	name := flag.String("name", "SHA256SUMS.txt", "file name written into the signature (its base name)")
	expect := flag.String("expect-public", "", "optional wrm-ed25519:... public key the signing key must match")
	flag.Parse()
	if flag.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "usage: release-sign [-name SHA256SUMS.txt] [-expect-public wrm-ed25519:...] < SHA256SUMS.txt > SHA256SUMS.txt.sig")
		os.Exit(2)
	}
	data, err := io.ReadAll(io.LimitReader(os.Stdin, maxReleaseChecksumSize+1))
	if err != nil {
		fmt.Fprintln(os.Stderr, "release-sign: read stdin:", err)
		os.Exit(1)
	}
	if len(data) > maxReleaseChecksumSize {
		fmt.Fprintln(os.Stderr, "release-sign: checksum manifest is too large")
		os.Exit(1)
	}
	sig, err := sign(data, os.Getenv(releaseSigningKeyEnv), *name, *expect)
	if err != nil {
		fmt.Fprintln(os.Stderr, "release-sign:", err)
		os.Exit(1)
	}
	if _, err := os.Stdout.Write(sig); err != nil {
		fmt.Fprintln(os.Stderr, "release-sign: write stdout:", err)
		os.Exit(1)
	}
}
