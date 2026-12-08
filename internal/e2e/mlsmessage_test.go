package e2e

import (
	"encoding/binary"
	"testing"
)

func tlsVar(b []byte) []byte {
	// Länge als MLS-varint (RFC 9420 §2.1.2); für Testdaten unter 64 Byte reicht ein Byte.
	return append([]byte{byte(len(b))}, b...)
}

func privMsg(group string, epoch uint64, contentType byte) []byte {
	out := []byte{0, 1, 0, 2}
	out = append(out, tlsVar([]byte(group))...)
	out = binary.BigEndian.AppendUint64(out, epoch)
	out = append(out, contentType)
	out = append(out, tlsVar(nil)...)
	out = append(out, tlsVar([]byte("sender"))...)
	out = append(out, tlsVar([]byte("ciphertext"))...)
	return out
}

func TestParseCommit(t *testing.T) {
	p, err := ParseCommit(privMsg("!r:a.example.org", 7, contentTypeCommit))
	if err != nil {
		t.Fatal(err)
	}
	if string(p.GroupID) != "!r:a.example.org" || p.Epoch != 7 {
		t.Fatalf("gelesen: %q %d", p.GroupID, p.Epoch)
	}
	good := privMsg("!r:a.example.org", 7, contentTypeCommit)
	for name, raw := range map[string][]byte{
		"application": privMsg("!r:a.example.org", 7, 1),
		"welcome":     append([]byte{0, 1, 0, 3}, good[4:]...),
		"version":     append([]byte{0, 2}, good[2:]...),
		"überzählig":  append(append([]byte{}, good...), 0),
		"leer":        nil,
	} {
		if _, err := ParseCommit(raw); err == nil {
			t.Errorf("%s: angenommen", name)
		}
	}
	// Jede Kürzung muss abgelehnt werden, ohne Panic.
	for i := 0; i < len(good); i++ {
		if _, err := ParseCommit(good[:i]); err == nil {
			t.Errorf("gekürzt auf %d Byte angenommen", i)
		}
	}
}

func FuzzParseMLSMessage(f *testing.F) {
	f.Add(privMsg("!r:a.example.org", 0, contentTypeCommit))
	f.Add([]byte{0, 1, 0, 3, 0, 1, 0, 0})
	f.Fuzz(func(t *testing.T, raw []byte) {
		_, _ = ParseCommit(raw)
		_ = ParseWelcome(raw)
	})
}
