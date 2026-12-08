// Formprüfung für MLS-Commits und -Welcomes (M2 Scheibe 2, Vertrag Punkt 2, RFC 9420).
//
// Wie internal/e2e/keypackage.go: NUR Form und Bindung, KEINE MLS-Logik (keine kryptografische Prüfung
// des Commits — das kann der Server ohnehin nicht, er hat keinen privaten Schlüssel). Dieselbe
// TLS-Presentation-Kodierung (RFC 9420 §2.1.2) wie beim KeyPackage-Leser, darum hier weiterverwendet
// (cursor, varBytes, u8/u16/u64 aus keypackage.go).
//
// Umsetzungsentscheidung (Vertrag spricht von "wire_format = mls_commit"; dieses Feld gibt es in
// RFC 9420 nicht — ein Commit ist kein eigenes wire_format, sondern eine FramedContent mit
// content_type = commit, verschickt als MLSMessage mit wire_format = mls_private_message, siehe
// ts-mls privateMessage.js/contentType.js, RFC 9420 §6). Dieser Leser prüft deshalb:
// wire_format = mls_private_message UND content_type = commit (aus dem Klartext-Header der
// PrivateMessage lesbar, RFC 9420 §6.3.1: groupId, epoch und content_type sind NICHT verschlüsselt,
// nur der ciphertext-Teil). Das deckt den Vertragstext sinngemäß ab (die Formprüfung ist dieselbe,
// nur der Feldname wire_format=mls_commit existiert in der Spezifikation nicht).
package e2e

import "errors"

const (
	wireFormatMLSPrivateMessage = 2 // wire_format mls_private_message
	wireFormatMLSWelcome        = 3 // wire_format mls_welcome
	contentTypeCommit           = 3 // FramedContent.content_type commit (RFC 9420 §6, ts-mls contentType.js)
)

// ErrMalformedCommit meldet, dass sich die Bytes nicht als MLSMessage mit wire_format =
// mls_private_message und content_type = commit lesen lassen (400 invalid_input).
var ErrMalformedCommit = errors.New("keine lesbare MLSMessage mit wire_format mls_private_message und content_type commit")

// ErrMalformedWelcome meldet, dass sich die Bytes nicht als MLSMessage mit wire_format = mls_welcome
// lesen lassen (400 invalid_input).
var ErrMalformedWelcome = errors.New("keine lesbare MLSMessage mit wire_format mls_welcome")

// ParsedCommit enthält genau die Felder, die der Vertrag am Server prüft (Punkt 2): die Gruppe, auf
// die sich der Commit bezieht, und die Epoche, auf der er aufbaut (für Nachrichten; ein Commit selbst
// trägt die Epoche, die er VERLÄSST — die neue Epoche ist current_epoch+1, nicht im Commit selbst
// codiert, siehe Vertrag Abschnitt 2: "epoch" kommt aus der JSON-Anfrage, nicht aus den Bytes).
type ParsedCommit struct {
	GroupID []byte
	// Epoch ist die Epoche aus dem Klartext-Kopf der PrivateMessage (die Epoche, auf der der Commit
	// aufbaut). Der Aufrufer vergleicht sie mit "epoch" der Anfrage (Vertrag Abschnitt 2).
	Epoch uint64
}

// ParseCommit prüft NUR Form und Bindung (Vertrag Punkt 2):
//   - Bytes lassen sich als MLSMessage mit wire_format = mls_private_message lesen.
//   - Der Klartext-Header (groupId, epoch, content_type) ist lesbar; content_type muss commit sein.
//   - group_id wird gelesen (die Prüfung gegen room_id macht der Aufrufer).
//
// Die kryptografische Gültigkeit des Commits (Signatur, Confirmation-Tag, angewendete Proposals)
// prüft dieser Leser NICHT — das bleibt beim Client (Vertrag: "Der Server prüft nicht, ob der Commit
// kryptografisch gültig ist").
func ParseCommit(raw []byte) (*ParsedCommit, error) {
	outer := &cursor{b: raw}
	version, err := outer.u16() // MLSMessage.version
	if err != nil || version != mlsVersion10 {
		return nil, ErrMalformedCommit
	}
	wireformat, err := outer.u16() // MLSMessage.wire_format
	if err != nil || wireformat != wireFormatMLSPrivateMessage {
		return nil, ErrMalformedCommit
	}
	// PrivateMessage: group_id (var), epoch (8 Byte), content_type (1 Byte), dann authenticated_data,
	// encrypted_sender_data, ciphertext (alle var) — siehe ts-mls privateMessage.js.
	groupID, err := outer.varBytes()
	if err != nil {
		return nil, ErrMalformedCommit
	}
	epoch, err := outer.u64() // epoch, vom Aufrufer gegen "epoch" der Anfrage geprüft
	if err != nil {
		return nil, ErrMalformedCommit
	}
	contentType, err := outer.u8()
	if err != nil || contentType != contentTypeCommit {
		return nil, ErrMalformedCommit
	}
	if err := outer.skipVarBytes(); err != nil { // authenticated_data
		return nil, ErrMalformedCommit
	}
	if err := outer.skipVarBytes(); err != nil { // encrypted_sender_data
		return nil, ErrMalformedCommit
	}
	if err := outer.skipVarBytes(); err != nil { // ciphertext
		return nil, ErrMalformedCommit
	}
	if !outer.atEnd() {
		return nil, ErrMalformedCommit
	}
	return &ParsedCommit{GroupID: groupID, Epoch: epoch}, nil
}

// ParseWelcome prüft NUR Form (Vertrag Punkt 2): Bytes lassen sich als MLSMessage mit
// wire_format = mls_welcome lesen. Der Inhalt (verschlüsselte GroupSecrets/GroupInfo) bleibt
// unangetastet; der Server speichert ihn nur als Chiffrat.
func ParseWelcome(raw []byte) error {
	outer := &cursor{b: raw}
	version, err := outer.u16() // MLSMessage.version
	if err != nil || version != mlsVersion10 {
		return ErrMalformedWelcome
	}
	wireformat, err := outer.u16() // MLSMessage.wire_format
	if err != nil || wireformat != wireFormatMLSWelcome {
		return ErrMalformedWelcome
	}
	// Welcome: cipher_suite (2 Byte), secrets (var, Liste von EncryptedGroupSecrets), encrypted_group_info (var).
	if _, err := outer.u16(); err != nil { // cipher_suite
		return ErrMalformedWelcome
	}
	secretsRaw, err := outer.varBytes() // secrets: Liste, TLS-codiert als ein varLen-Block
	if err != nil {
		return ErrMalformedWelcome
	}
	// Jedes Element: new_member (var) || encrypted_group_secrets (HPKECiphertext = kem_output (var) || ciphertext (var)).
	sc := &cursor{b: secretsRaw}
	for !sc.atEnd() {
		if err := sc.skipVarBytes(); err != nil { // new_member
			return ErrMalformedWelcome
		}
		if err := sc.skipVarBytes(); err != nil { // kem_output
			return ErrMalformedWelcome
		}
		if err := sc.skipVarBytes(); err != nil { // ciphertext
			return ErrMalformedWelcome
		}
	}
	if err := outer.skipVarBytes(); err != nil { // encrypted_group_info
		return ErrMalformedWelcome
	}
	if !outer.atEnd() {
		return ErrMalformedWelcome
	}
	return nil
}
