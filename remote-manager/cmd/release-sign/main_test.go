package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"strings"
	"testing"
)

func testKey(seed byte) (ed25519.PrivateKey, string, string) {
	var raw [ed25519.SeedSize]byte
	for i := range raw {
		raw[i] = seed + byte(i)
	}
	priv := ed25519.NewKeyFromSeed(raw[:])
	pub := priv.Public().(ed25519.PublicKey)
	return priv, releasePrivatePrefix + base64.StdEncoding.EncodeToString(raw[:]), formatReleasePublicKey(pub)
}

func TestSignFormatAndVerify(t *testing.T) {
	_, privText, pubText := testKey(7)
	data := []byte(strings.Repeat("a", 64) + "  wrm-pro-v1.0.0-linux-amd64\n")
	sig, err := sign(data, privText, "dist/SHA256SUMS.txt", pubText)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(sig), "\n"), "\n")
	if len(lines) != 4 || lines[0] != releaseSigMagic || lines[1] != "file: SHA256SUMS.txt" || !strings.HasPrefix(lines[2], "key: ") || !strings.HasPrefix(lines[3], "signature: ") {
		t.Fatalf("unexpected signature file:\n%s", sig)
	}
	if err := verifyReleaseSignature("SHA256SUMS.txt", data, sig, testPub(pubText)); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if err := verifyReleaseSignature("SHA256SUMS.txt", append([]byte("x"), data[1:]...), sig, testPub(pubText)); err == nil {
		t.Fatal("a changed manifest verified")
	}
	if _, err := sign(data, privText, "SHA256SUMS.txt", releasePublicPrefix+base64.StdEncoding.EncodeToString(make([]byte, ed25519.PublicKeySize))); err == nil {
		t.Fatal("a different expected public key was accepted")
	}
}

func testPub(s string) ed25519.PublicKey {
	k, err := parseReleasePublicKey(s)
	if err != nil {
		panic(err)
	}
	return k
}

func TestSignRejectsEmptyKey(t *testing.T) {
	if _, err := sign([]byte("data"), "", "SHA256SUMS.txt", ""); err == nil || !strings.Contains(err.Error(), releaseSigningKeyEnv) {
		t.Fatalf("empty key: %v", err)
	}
}

func TestReleaseSignedMessageContext(t *testing.T) {
	data := []byte("abc")
	got := string(releaseSignedMessage("dist/SHA256SUMS.txt", data))
	want := "WRM release signature v1\x00SHA256SUMS.txt\x00abc"
	if !bytes.Equal([]byte(got), []byte(want)) {
		t.Fatalf("message: %q", got)
	}
}
