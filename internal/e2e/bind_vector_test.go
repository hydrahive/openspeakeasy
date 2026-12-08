package e2e

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"testing"
)

// Fester Prüfwert für die Signatur beim Umbinden (Vertrag M2 S1, Abschnitt 1b). Dieselben Werte prüft
// clients/web/src/e2e/bind.test.ts — und jeder fremde Client sollte sie ebenfalls nachrechnen.
func TestBindSignatureVector(t *testing.T) {
	seed := make([]byte, 32)
	for i := range seed {
		seed[i] = byte(i) // 00 01 02 … 1f
	}
	priv := ed25519.NewKeyFromSeed(seed)
	dev := make([]byte, DeviceIDLen)
	for i := range dev {
		dev[i] = 0xd0 + byte(i) // d0 d1 … df
	}
	ch := make([]byte, 32)
	for i := range ch {
		ch[i] = 0xc0
	}
	msg := append([]byte(BindChallengeContext), dev...)
	msg = append(msg, ch...)

	b := base64.RawURLEncoding
	if got := b.EncodeToString(priv.Public().(ed25519.PublicKey)); got != "A6EHv_POEL4dcN0Y50vAmWfk1jCbpQ1fHdyGZBJVMbg" {
		t.Fatalf("device_key: %s", got)
	}
	if got := hex.EncodeToString(msg); got != "6f70656e737065616b656173792d6465766963652d62696e642d763100d0d1d2d3d4d5d6d7d8d9dadbdcdddedf"+"c0c0c0c0c0c0c0c0c0c0c0c0c0c0c0c0c0c0c0c0c0c0c0c0c0c0c0c0c0c0c0c0" {
		t.Fatalf("signierte Bytes: %s", got)
	}
	if got := b.EncodeToString(ed25519.Sign(priv, msg)); got != "pXm1mJi8TSSIe7sXts-CVh9WHJf0RNKrayjeyzHTtiCLtZULjGAAn8GrIGV4h8ZrcOe-oolPx-pp1nNh5shVAw" {
		t.Fatalf("signature: %s", got)
	}
}
