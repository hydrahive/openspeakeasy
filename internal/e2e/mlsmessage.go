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
	// FramedContent.content_type (RFC 9420 §6, ts-mls contentType.js).
	contentTypeApplication = 1 // Nachrichten (chat.*, Vertrag Abschnitt 3)
	contentTypeCommit      = 3 // Commits (Vertrag Abschnitt 2)
)

// ErrMalformedCommit meldet, dass sich die Bytes nicht als MLSMessage mit wire_format =
// mls_private_message und content_type = commit lesen lassen (400 invalid_input).
var ErrMalformedCommit = errors.New("keine lesbare MLSMessage mit wire_format mls_private_message und content_type commit")

// ErrMalformedApplication meldet, dass sich die Bytes nicht als MLSMessage mit wire_format =
// mls_private_message und content_type = application lesen lassen (400 invalid_input).
var ErrMalformedApplication = errors.New("keine lesbare MLSMessage mit wire_format mls_private_message und content_type application")

// ErrMalformedWelcome meldet, dass sich die Bytes nicht als MLSMessage mit wire_format = mls_welcome
// lesen lassen (400 invalid_input).
var ErrMalformedWelcome = errors.New("keine lesbare MLSMessage mit wire_format mls_welcome")

// ParsedPrivateMessage enthält genau die Felder, die der Vertrag am Server prüft (Abschnitt 2/3): die
// Gruppe, auf die sich die Nachricht bezieht, und die Epoche (für einen Commit die Epoche, auf der er
// AUFBAUT; für eine Nachricht die Epoche, in der sie verschlüsselt wurde — beide vom Aufrufer gegen
// current_epoch bzw. die Anfrage geprüft, nicht hier).
type ParsedPrivateMessage struct {
	GroupID []byte
	Epoch   uint64
}

// parsePrivateHeader liest den unverschlüsselten Kopf einer PrivateMessage (RFC 9420 §6.3.1:
// group_id, epoch und content_type sind NICHT verschlüsselt, nur der ciphertext-Teil) und prüft, dass
// content_type genau wantContentType ist. Gemeinsame Grundlage für ParseCommit (content_type=commit,
// Vertrag Abschnitt 2) und ParseApplicationMessage (content_type=application, Vertrag Abschnitt 3) —
// beide sind dieselbe Form, nur mit verschiedenem erwarteten content_type, darum hier nicht verdoppelt.
func parsePrivateHeader(raw []byte, wantContentType byte, malformed error) (*ParsedPrivateMessage, error) {
	outer := &cursor{b: raw}
	version, err := outer.u16() // MLSMessage.version
	if err != nil || version != mlsVersion10 {
		return nil, malformed
	}
	wireformat, err := outer.u16() // MLSMessage.wire_format
	if err != nil || wireformat != wireFormatMLSPrivateMessage {
		return nil, malformed
	}
	// PrivateMessage: group_id (var), epoch (8 Byte), content_type (1 Byte), dann authenticated_data,
	// encrypted_sender_data, ciphertext (alle var) — siehe ts-mls privateMessage.js.
	groupID, err := outer.varBytes()
	if err != nil {
		return nil, malformed
	}
	epoch, err := outer.u64() // epoch, vom Aufrufer gegen current_epoch bzw. die Anfrage geprüft
	if err != nil {
		return nil, malformed
	}
	contentType, err := outer.u8()
	if err != nil || contentType != wantContentType {
		return nil, malformed
	}
	if err := outer.skipVarBytes(); err != nil { // authenticated_data
		return nil, malformed
	}
	if err := outer.skipVarBytes(); err != nil { // encrypted_sender_data
		return nil, malformed
	}
	if err := outer.skipVarBytes(); err != nil { // ciphertext
		return nil, malformed
	}
	if !outer.atEnd() {
		return nil, malformed
	}
	return &ParsedPrivateMessage{GroupID: groupID, Epoch: epoch}, nil
}

// ParsedCommit ist ParsedPrivateMessage, beibehalten als eigener Name für den Aufrufer (Commits und
// Nachrichten werden an unterschiedlichen Stellen geprüft, auch wenn die Form identisch ist).
type ParsedCommit = ParsedPrivateMessage

// ParseCommit prüft NUR Form und Bindung (Vertrag Abschnitt 2):
//   - Bytes lassen sich als MLSMessage mit wire_format = mls_private_message lesen.
//   - Der Klartext-Header (groupId, epoch, content_type) ist lesbar; content_type muss commit sein.
//   - group_id wird gelesen (die Prüfung gegen room_id macht der Aufrufer).
//
// Die kryptografische Gültigkeit des Commits (Signatur, Confirmation-Tag, angewendete Proposals)
// prüft dieser Leser NICHT — das bleibt beim Client (Vertrag: "Der Server prüft nicht, ob der Commit
// kryptografisch gültig ist").
func ParseCommit(raw []byte) (*ParsedCommit, error) {
	return parsePrivateHeader(raw, contentTypeCommit, ErrMalformedCommit)
}

// ParseApplicationMessage prüft NUR Form und Bindung (Vertrag Abschnitt 3):
//   - Bytes lassen sich als MLSMessage mit wire_format = mls_private_message lesen.
//   - Der Klartext-Header (groupId, epoch, content_type) ist lesbar; content_type muss application sein
//     (ein Commit im Nachrichtenweg wird so mit demselben Fehler abgelehnt wie jede andere Falschform).
//
// Die kryptografische Gültigkeit (Entschlüsseln, AEAD-Prüfung) prüft dieser Leser NICHT — das bleibt
// beim Client (Vertrag Abschnitt 5: Manipulation ist eine reine Client-Prüfung).
func ParseApplicationMessage(raw []byte) (*ParsedPrivateMessage, error) {
	return parsePrivateHeader(raw, contentTypeApplication, ErrMalformedApplication)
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
