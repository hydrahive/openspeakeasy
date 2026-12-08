package e2e

// Prüfwert der Kopplungs-Versiegelung (M2 Scheibe 6, Vertrag docs/entwicklung/m2-s6-vertrag.md,
// Abschnitt 3 + 9): "Der Prüfwert prüft Öffnen, nicht Versiegeln" (HPKE ist zufällig wegen enc). Der
// Server öffnet im Betrieb nichts selbst (er speichert nur sealed) — dieser Test belegt nur, dass das
// Byte-Format zwischen den Geräten stimmt: derselbe Prüfwert, mit @hpke/core im Web-Client
// gegengeprüft (Vertrag).

import (
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/hpke"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

type pairingVector struct {
	AccountKey        string `json:"account_key"`
	AccountSeedHex    string `json:"account_seed_hex"`
	DeviceID          string `json:"device_id"`
	InfoHex           string `json:"info_hex"`
	PairingKey        string `json:"pairing_key"`
	PairingPrivateHex string `json:"pairing_private_hex"`
	SealedAccountKey  string `json:"sealed_account_key"`
	UserID            string `json:"user_id"`
}

func loadPairingVector(t *testing.T) pairingVector {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "pairing-vector.json"))
	if err != nil {
		t.Fatalf("pairing-vector.json: %v", err)
	}
	var v pairingVector
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatalf("pairing-vector.json ist kein gültiges JSON: %v", err)
	}
	return v
}

// TestPairingVectorOpen öffnet den Prüfwert mit dem privaten Kopplungsschlüssel (Ns Sicht) und prüft,
// dass der Klartext ein 32-Byte-Ed25519-Seed ist, dessen öffentlicher Schlüssel genau account_key
// ist (Vertrag Abschnitt 3: "Der aus dem Seed abgeleitete öffentliche Schlüssel muss gleich dem
// account_key des Kontos sein").
func TestPairingVectorOpen(t *testing.T) {
	v := loadPairingVector(t)

	pairingPriv, err := hex.DecodeString(v.PairingPrivateHex)
	if err != nil {
		t.Fatalf("pairing_private_hex: %v", err)
	}
	info, err := hex.DecodeString(v.InfoHex)
	if err != nil {
		t.Fatalf("info_hex: %v", err)
	}
	sealed, err := base64.RawURLEncoding.DecodeString(v.SealedAccountKey)
	if err != nil {
		t.Fatalf("sealed_account_key: %v", err)
	}
	wantAccountKey, err := base64.RawURLEncoding.DecodeString(v.AccountKey)
	if err != nil {
		t.Fatalf("account_key: %v", err)
	}

	x25519priv, err := ecdh.X25519().NewPrivateKey(pairingPriv)
	if err != nil {
		t.Fatalf("X25519 NewPrivateKey: %v", err)
	}
	privKey, err := hpke.NewDHKEMPrivateKey(x25519priv)
	if err != nil {
		t.Fatalf("NewDHKEMPrivateKey: %v", err)
	}

	plain, err := hpke.Open(privKey, hpke.HKDFSHA256(), hpke.AES128GCM(), info, sealed)
	if err != nil {
		t.Fatalf("hpke.Open: %v", err)
	}
	if len(plain) != ed25519.SeedSize {
		t.Fatalf("Klartext ist %d Byte, erwartet %d (Ed25519-Seed)", len(plain), ed25519.SeedSize)
	}

	gotPub := ed25519.NewKeyFromSeed(plain).Public().(ed25519.PublicKey)
	if !gotPub.Equal(ed25519.PublicKey(wantAccountKey)) {
		t.Fatalf("aus dem Seed abgeleiteter Schlüssel passt nicht zu account_key:\n  abgeleitet: %x\n  erwartet:   %x",
			gotPub, wantAccountKey)
	}
}

// TestPairingVectorOpenWrongKeyFails ist die Gegenprobe: Ein fremder (zufälliger) privater
// Kopplungsschlüssel kann sealed_account_key nicht öffnen — sonst würde TestPairingVectorOpen nur
// zeigen, dass hpke.Open irgendetwas liefert, nicht dass der private Schlüssel wirklich geprüft wird.
func TestPairingVectorOpenWrongKeyFails(t *testing.T) {
	v := loadPairingVector(t)

	info, err := hex.DecodeString(v.InfoHex)
	if err != nil {
		t.Fatalf("info_hex: %v", err)
	}
	sealed, err := base64.RawURLEncoding.DecodeString(v.SealedAccountKey)
	if err != nil {
		t.Fatalf("sealed_account_key: %v", err)
	}

	curve := ecdh.X25519()
	wrong, err := curve.GenerateKey(nil)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	privKey, err := hpke.NewDHKEMPrivateKey(wrong)
	if err != nil {
		t.Fatalf("NewDHKEMPrivateKey: %v", err)
	}
	if _, err := hpke.Open(privKey, hpke.HKDFSHA256(), hpke.AES128GCM(), info, sealed); err == nil {
		t.Fatal("ein fremder privater Schlüssel durfte sealed_account_key nicht öffnen können")
	}
}

// TestPairingVectorDeviceIDMatchesInfo prüft, dass das info-Feld des Prüfwerts den Domänentrenner
// und die device_id enthält (Vertrag Abschnitt 3: info = "openspeakeasy-pairing-v1" ‖ 0x00 ‖
// device_id(N, 16 Byte) ‖ user_id) — belegt, dass der Server (der info aus deviceID+userID baut,
// wenn er versiegeln würde) und der Prüfwert dasselbe Format meinen, auch wenn der Server selbst nie
// versiegelt.
func TestPairingVectorDeviceIDMatchesInfo(t *testing.T) {
	v := loadPairingVector(t)
	info, err := hex.DecodeString(v.InfoHex)
	if err != nil {
		t.Fatalf("info_hex: %v", err)
	}
	deviceID, err := base64.RawURLEncoding.DecodeString(v.DeviceID)
	if err != nil {
		t.Fatalf("device_id: %v", err)
	}
	wantPrefix := []byte("openspeakeasy-pairing-v1")
	wantPrefix = append(wantPrefix, 0x00)
	wantPrefix = append(wantPrefix, deviceID...)
	wantPrefix = append(wantPrefix, []byte(v.UserID)...)
	if string(info) != string(wantPrefix) {
		t.Fatalf("info passt nicht zum erwarteten Format:\n  info:     %x\n  erwartet: %x", info, wantPrefix)
	}
}
