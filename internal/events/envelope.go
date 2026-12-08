package events

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Enc nennt, ob der Inhalt im Klartext steht. In M1 ist es immer EncClear.
const EncClear = "clear"

// EncMLS nennt, dass content Chiffrat ist (MLS, M2 Scheibe 2, Vertrag docs/entwicklung/m2-s2-vertrag.md):
// bei chat.message.v1/chat.edit.v1/chat.delete.v1 ist content dann {"ciphertext":"…"}, bei
// mls.commit.v1 ist content {"commit":"…"}. Der Server prüft dabei nur Form (lesbare MLSMessage),
// nicht den Inhalt — die Hülle selbst (dieses Package) bleibt in jedem Fall Klartext-Metadaten.
const EncMLS = "mls"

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

	// ContentHash steht in der Hülle und geht in die event_id ein; Content und ContentSalt nicht.
	// Dadurch bleibt die Kette gültig, wenn ein Inhalt gelöscht (geschwärzt) wird (ADR 0005).
	ContentHash string `json:"content_hash"`
	// ContentSalt ist leer bei einem geschwärzten Ereignis; dann ist Content immer {}.
	ContentSalt string `json:"content_salt"`

	// ThreadRoot (Antwort im Faden: event_id der Ursprungsnachricht) und Target (Ziel einer Bearbeitung oder
	// Löschung) sind Struktur, kein Text: Sie stehen in der Hülle, gehen in die event_id ein und bleiben, wenn
	// der Inhalt gelöscht wird. Leer, wenn nicht zutreffend (ADR 0005).
	ThreadRoot string `json:"thread_root"`
	Target     string `json:"target"`
}

// signedForm ist die Form, über die der Hash gebildet wird: alle Felder außer event_id und sig.
type signedForm struct {
	RoomID      string `json:"room_id"`
	Seq         int64  `json:"seq"`
	Sender      string `json:"sender"`
	DeviceID    string `json:"device_id"`
	Type        string `json:"type"`
	ContentHash string `json:"content_hash"`
	Enc         string `json:"enc"`
	TS          int64  `json:"ts"`
	PrevHash    string `json:"prev_hash"`
	ThreadRoot  string `json:"thread_root"`
	Target      string `json:"target"`
}

// CanonicalBytes liefert die kanonische Form ohne event_id und sig.
func (e Event) CanonicalBytes() ([]byte, error) {
	if e.ContentHash == "" {
		return nil, bad("content_hash fehlt")
	}
	raw, err := json.Marshal(signedForm{e.RoomID, e.Seq, e.Sender, e.DeviceID, e.Type, e.ContentHash, e.Enc, e.TS, e.PrevHash, e.ThreadRoot, e.Target})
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

// SaltLen ist die Länge des Salzes in Bytes.
const SaltLen = 16

// NewSalt erzeugt ein Salz: 16 Zufallsbytes, Base64url ohne Füllzeichen (22 Zeichen).
func NewSalt() (string, error) {
	b := make([]byte, SaltLen)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// HashContent bildet den Inhalts-Hash: SHA-256 über salt, "\n" und die kanonische Form, Base64url ohne Füllzeichen.
func HashContent(salt string, canonical []byte) string {
	h := sha256.New()
	h.Write([]byte(salt))
	h.Write([]byte{'\n'})
	h.Write(canonical)
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}

// SetContent setzt Inhalt, Salz und Inhalts-Hash. content muss kanonisch sein (Canonical).
func (e *Event) SetContent(content json.RawMessage) error {
	canon, err := Canonical(content)
	if err != nil {
		return err
	}
	salt, err := NewSalt()
	if err != nil {
		return err
	}
	e.Content = canon
	e.ContentSalt = salt
	e.ContentHash = HashContent(salt, canon)
	return nil
}

// Redacted sagt, ob der Inhalt entfernt wurde.
func (e Event) Redacted() bool { return e.ContentSalt == "" }

// Redact entfernt den Inhalt. event_id, Signatur und alle übrigen Felder bleiben, die Kette bleibt prüfbar.
func (e Event) Redact() Event {
	e.Content = json.RawMessage(`{}`)
	e.ContentSalt = ""
	return e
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

// Verify prüft event_id und Signatur. Beides muss stimmen. Bei einem Ereignis mit Inhalt muss dieser zum
// content_hash passen; bei einem geschwärzten Ereignis ist der Inhalt immer {} und es gibt kein Salz.
func (e Event) Verify(pub ed25519.PublicKey) error {
	if e.Redacted() {
		if string(e.Content) != "{}" {
			return errors.New("geschwärztes Ereignis trägt noch einen Inhalt")
		}
	} else {
		canon, err := Canonical(e.Content)
		if err != nil {
			return err
		}
		if string(canon) != string(e.Content) {
			return errors.New("content ist nicht in kanonischer Form")
		}
		if HashContent(e.ContentSalt, canon) != e.ContentHash {
			return errors.New("content passt nicht zu content_hash (Inhalt wurde verändert)")
		}
	}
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
