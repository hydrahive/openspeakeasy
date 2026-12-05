// Fähigkeits-Token für den Medienbeitritt (N5, Plan 5.7, ADR 0010): `media.join(session_id, rechte)`.
//
// Der Medienserver prüft nur das Token und kennt keine Konten (Plan 4.6, wie LiveKit). Signiert wird mit
// demselben Verfahren wie die Anhang-Links (internal/rooms/attach.go, HMAC-SHA256 über einen aus dem
// Serverschlüssel abgeleiteten Schlüssel, siehe rooms.Service.MediaSigningKey). Es wird absichtlich nichts
// Neues erfunden.
package media

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"time"
)

// capRights sind die Rechte, die ein Token trägt (Plan N5: Senden/Empfangen Audio). In M1 gibt es nur Audio;
// das Feld heißt bewusst nicht „audio“, weil spätere Meilensteine (Video, Freigabe) dieselbe Unterscheidung
// brauchen.
type capRights struct {
	Send bool // darf Medien zur Sitzung senden
	Recv bool // darf Medien aus der Sitzung empfangen
}

func (r capRights) encode() string {
	s := ""
	if r.Send {
		s += "s"
	}
	if r.Recv {
		s += "r"
	}
	return s
}

func decodeRights(s string) (capRights, error) {
	var r capRights
	for _, c := range s {
		switch c {
		case 's':
			r.Send = true
		case 'r':
			r.Recv = true
		default:
			return capRights{}, errors.New("unbekanntes Rechte-Zeichen")
		}
	}
	return r, nil
}

// Claims ist der Inhalt eines Fähigkeits-Token (N5): Er trägt Sitzung, Konto (Benutzername), Rechte und Ablauf.
type Claims struct {
	SessionID string
	Username  string
	Publish   bool // darf Medien senden
	Subscribe bool // darf Medien empfangen
	Expires   time.Time
}

// ErrInvalid und ErrExpired unterscheiden sich nur für Tests und das Protokoll; nach außen (Client) meldet der
// Server beides gleich, damit ein Angreifer daraus nichts lernt. Beide lassen sich mit errors.Is erkennen.
var (
	ErrInvalid = errors.New("ungültiges Fähigkeits-Token")
	ErrExpired = errors.New("abgelaufenes Fähigkeits-Token")
)

const tokenVersion = "1"

func (c Claims) rights() capRights { return capRights{Send: c.Publish, Recv: c.Subscribe} }

func encodePayload(c Claims) string {
	// Benutzername und Sitzung stehen base64-codiert im Token, damit kein Trennzeichen sie verwechseln kann.
	enc := base64.RawURLEncoding.EncodeToString
	return strings.Join([]string{tokenVersion, strconv.FormatInt(c.Expires.Unix(), 10), enc([]byte(c.SessionID)), enc([]byte(c.Username)), c.rights().encode()}, ".")
}

func mac(secret []byte, payload string) string {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// IssueToken erzeugt ein signiertes, kurzlebiges Token (HMAC-SHA256, N5). Der Aufrufer legt Claims.Expires fest (Standard-
// Gültigkeit: DefaultTokenTTL); wer Expires nicht setzt, bekommt ein sofort abgelaufenes Token.
func IssueToken(secret []byte, c Claims) string {
	p := encodePayload(c)
	return p + "." + mac(secret, p)
}

// VerifyToken prüft Form, Signatur und Frist. Es prüft NICHTS über Konten hinaus (die SFU kennt keine Konten,
// Plan 4.6). Ein Token ohne Senden- und Empfangsrecht ist ungültig.
func VerifyToken(secret []byte, tok string, now time.Time) (Claims, error) {
	i := strings.LastIndex(tok, ".")
	if i < 0 {
		return Claims{}, ErrInvalid
	}
	payload, sig := tok[:i], tok[i+1:]
	if !hmac.Equal([]byte(mac(secret, payload)), []byte(sig)) {
		return Claims{}, ErrInvalid
	}
	parts := strings.Split(payload, ".")
	if len(parts) != 5 || parts[0] != tokenVersion {
		return Claims{}, ErrInvalid
	}
	exp, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return Claims{}, ErrInvalid
	}
	dec := base64.RawURLEncoding.DecodeString
	sess, err1 := dec(parts[2])
	user, err2 := dec(parts[3])
	if err1 != nil || err2 != nil || len(sess) == 0 || len(user) == 0 {
		return Claims{}, ErrInvalid
	}
	r, err := decodeRights(parts[4])
	if err != nil || (!r.Send && !r.Recv) {
		return Claims{}, ErrInvalid
	}
	if now.Unix() >= exp {
		return Claims{}, ErrExpired
	}
	return Claims{SessionID: string(sess), Username: string(user), Publish: r.Send, Subscribe: r.Recv, Expires: time.Unix(exp, 0)}, nil
}
