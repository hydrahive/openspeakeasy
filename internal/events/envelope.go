package events

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Enc nennt, ob der Inhalt im Klartext steht. In M1 ist es immer EncClear.
const EncClear = "clear"

// Event ist die Ereignis-Hülle (Nahtstelle N2). Die Felder entsprechen dem Plan, Abschnitt 5.7.
type Event struct {
	EventID  string          `json:"event_id"`
	RoomID   string          `json:"room_id"`
	Seq      int64           `json:"seq"`
	Sender   string          `json:"sender"`
	DeviceID string          `json:"device_id"`
	Type     string          `json:"type"`
	Content  json.RawMessage `json:"content"`
	Enc      string          `json:"enc"`
	TS       int64           `json:"ts"`
	PrevHash string          `json:"prev_hash"`
	Sig      string          `json:"sig"`
}

// signedForm ist die Form, über die der Hash gebildet wird: alle Felder außer event_id und sig.
type signedForm struct {
	RoomID   string          `json:"room_id"`
	Seq      int64           `json:"seq"`
	Sender   string          `json:"sender"`
	DeviceID string          `json:"device_id"`
	Type     string          `json:"type"`
	Content  json.RawMessage `json:"content"`
	Enc      string          `json:"enc"`
	TS       int64           `json:"ts"`
	PrevHash string          `json:"prev_hash"`
}

// CanonicalBytes liefert die kanonische Form ohne event_id und sig.
func (e Event) CanonicalBytes() ([]byte, error) {
	if len(e.Content) == 0 {
		return nil, bad("content fehlt")
	}
	raw, err := json.Marshal(signedForm{e.RoomID, e.Seq, e.Sender, e.DeviceID, e.Type, e.Content, e.Enc, e.TS, e.PrevHash})
	if err != nil {
		return nil, err
	}
	return Canonical(raw)
}

// ComputeID bildet die Ereigniskennung: "$" und der SHA-256 der kanonischen Form in Base64url.
func (e Event) ComputeID() (string, error) {
	c, err := e.CanonicalBytes()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(c)
	return "$" + base64.RawURLEncoding.EncodeToString(sum[:]), nil
}

// Seal setzt event_id und sig (Ed25519 des Servers über die event_id).
func (e *Event) Seal(priv ed25519.PrivateKey) error {
	id, err := e.ComputeID()
	if err != nil {
		return err
	}
	e.EventID = id
	e.Sig = base64.RawURLEncoding.EncodeToString(ed25519.Sign(priv, []byte(id)))
	return nil
}

// Verify prüft event_id und Signatur. Beides muss stimmen.
func (e Event) Verify(pub ed25519.PublicKey) error {
	id, err := e.ComputeID()
	if err != nil {
		return err
	}
	if id != e.EventID {
		return errors.New("event_id passt nicht zum Inhalt (Ereignis wurde verändert)")
	}
	sig, err := base64.RawURLEncoding.DecodeString(e.Sig)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return errors.New("Signatur hat ein ungültiges Format")
	}
	if !ed25519.Verify(pub, []byte(id), sig) {
		return errors.New("Signatur ungültig")
	}
	return nil
}

// VerifyChain prüft eine lückenlose, aufsteigende Folge von Ereignissen eines Raums:
// seq zählt ohne Lücke weiter, prev_hash zeigt auf den Vorgänger, jedes Ereignis ist gültig signiert.
// first ist die erwartete seq des ersten Elements (1 für den Anfang); prevID die erwartete Kennung
// des Vorgängers ("" am Anfang).
func VerifyChain(evs []Event, first int64, prevID string, pub ed25519.PublicKey) error {
	for i, e := range evs {
		want := first + int64(i)
		if e.Seq != want {
			return fmt.Errorf("Lücke oder Umordnung: erwartet seq %d, gefunden %d", want, e.Seq)
		}
		if e.PrevHash != prevID {
			return fmt.Errorf("seq %d: prev_hash %q passt nicht zum Vorgänger %q (Kette gebrochen)", e.Seq, e.PrevHash, prevID)
		}
		if err := e.Verify(pub); err != nil {
			return fmt.Errorf("seq %d: %w", e.Seq, err)
		}
		prevID = e.EventID
	}
	return nil
}

// Typnamen haben die Form bereich.name.vN, z. B. chat.message.v1.
func ValidType(t string) bool {
	parts := strings.Split(t, ".")
	if len(parts) < 3 || len(t) > 64 {
		return false
	}
	last := parts[len(parts)-1]
	if len(last) < 2 || last[0] != 'v' {
		return false
	}
	for _, c := range last[1:] {
		if c < '0' || c > '9' {
			return false
		}
	}
	for _, p := range parts[:len(parts)-1] {
		if p == "" {
			return false
		}
		for _, c := range p {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_') {
				return false
			}
		}
	}
	return true
}
