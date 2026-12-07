// KeyPackage-Formprüfung (M2 Scheibe 1, Vertrag Punkt 2, RFC 9420).
//
// Dieser Leser prüft NUR Form und Bindung einer MLSMessage mit wire_format = mls_key_package, KEINE
// MLS-Logik (keine Signaturprüfung des KeyPackage, keine Prüfung von Lifetime/Capabilities/Extensions
// im Detail). Er kennt die TLS-Presentation-Kodierung aus RFC 9420 §2.1.2 (variable-length vector:
// die oberen 2 Bit des ersten Bytes wählen 1/2/4 Byte Länge, danach folgen genau so viele Bytes
// Inhalt — unabhängig davon, ob der Inhalt selbst weiter strukturiert ist). Weil diese Kodierung immer
// "Byte-Länge, dann Inhalt" ist, muss dieser Leser Felder mit unbekanntem inneren Aufbau
// (Capabilities, Extensions, Credential-Daten, Signaturen) nicht selbst verstehen — er überspringt sie
// als Block und braucht dafür keine neue Abhängigkeit.
package e2e

import (
	"crypto/sha256"
	"errors"
)

// Werte aus RFC 9420 (und ts-mls, siehe _work/m2/spike/node_modules/ts-mls).
const (
	mlsVersion10             = 1 // protocol_version mls10
	wireFormatMLSKeyPackage  = 5 // wire_format mls_key_package
	cipherSuite0001          = 1 // 0x0001, MLS_128_DHKEMX25519_AES128GCM_SHA256_Ed25519
	leafNodeSourceKeyPackage = 1 // leaf_node_source key_package
)

// ErrMalformedKeyPackage meldet, dass sich die Bytes nicht als MLSMessage mit
// wire_format = mls_key_package lesen lassen (400 invalid_key_package).
var ErrMalformedKeyPackage = errors.New("keine lesbare MLSMessage mit wire_format mls_key_package")

// ParsedKeyPackage enthält genau die Felder, die der Vertrag am Server prüft.
type ParsedKeyPackage struct {
	CipherSuite   uint16
	EncryptionKey []byte // LeafNode.hpke_public_key (nur gelesen, nicht geprüft)
	SignatureKey  []byte // LeafNode.signature_public_key
	Ref           []byte // KeyPackageRef, SHA-256 (RFC 9420 §5.2)
}

// cursor liest TLS-Presentation-Felder, ohne ihre MLS-Bedeutung zu interpretieren.
type cursor struct {
	b   []byte
	pos int
}

func (c *cursor) remaining() int { return len(c.b) - c.pos }

func (c *cursor) u8() (byte, error) {
	if c.remaining() < 1 {
		return 0, ErrMalformedKeyPackage
	}
	v := c.b[c.pos]
	c.pos++
	return v, nil
}

func (c *cursor) u16() (uint16, error) {
	if c.remaining() < 2 {
		return 0, ErrMalformedKeyPackage
	}
	v := uint16(c.b[c.pos])<<8 | uint16(c.b[c.pos+1])
	c.pos += 2
	return v, nil
}

func (c *cursor) u64() (uint64, error) {
	if c.remaining() < 8 {
		return 0, ErrMalformedKeyPackage
	}
	var v uint64
	for i := 0; i < 8; i++ {
		v = v<<8 | uint64(c.b[c.pos+i])
	}
	c.pos += 8
	return v, nil
}

// varBytes liest ein längenprefixiertes Feld (RFC 9420 §2.1.2): die oberen 2 Bit des ersten Bytes
// wählen 1 Byte (<64), 2 Byte (<16384) oder 4 Byte (<2^30) Länge, danach folgt der Inhalt. 8-Byte-
// Längen (Präfix 11) unterstützt dieser Leser nicht — bei höchstens 4 KiB je KeyPackage (Vertrag)
// kommen sie nicht vor.
func (c *cursor) varBytes() ([]byte, error) {
	if c.remaining() < 1 {
		return nil, ErrMalformedKeyPackage
	}
	first := c.b[c.pos]
	prefix := first >> 6
	var length, fieldLen int
	switch prefix {
	case 0:
		length, fieldLen = int(first&0x3F), 1
	case 1:
		if c.remaining() < 2 {
			return nil, ErrMalformedKeyPackage
		}
		length, fieldLen = int(first&0x3F)<<8|int(c.b[c.pos+1]), 2
	case 2:
		if c.remaining() < 4 {
			return nil, ErrMalformedKeyPackage
		}
		length = int(first&0x3F)<<24 | int(c.b[c.pos+1])<<16 | int(c.b[c.pos+2])<<8 | int(c.b[c.pos+3])
		fieldLen = 4
	default:
		return nil, ErrMalformedKeyPackage
	}
	if c.remaining() < fieldLen+length {
		return nil, ErrMalformedKeyPackage
	}
	start := c.pos + fieldLen
	out := c.b[start : start+length]
	c.pos = start + length
	return out, nil
}

func (c *cursor) skipVarBytes() error { _, err := c.varBytes(); return err }

func (c *cursor) atEnd() bool { return c.pos == len(c.b) }

// ParseKeyPackage prüft NUR Form und Bindung (Vertrag Punkt 2), keine MLS-Logik:
//   - Bytes lassen sich als MLSMessage mit wire_format = mls_key_package lesen.
//   - cipher_suite und signature_key werden gelesen (die Prüfung gegen 0x0001 bzw. device_key macht
//     der Aufrufer, damit er die passenden Fehlercodes wrong_ciphersuite/key_mismatch vergeben kann).
//   - ref = KeyPackageRef (RFC 9420 §5.2, SHA-256) wird berechnet.
//
// Die Signatur des KeyPackage prüft dieser Leser NICHT — das bleibt beim Client (Vertrag).
func ParseKeyPackage(raw []byte) (*ParsedKeyPackage, error) {
	outer := &cursor{b: raw}
	version, err := outer.u16() // MLSMessage.version
	if err != nil || version != mlsVersion10 {
		return nil, ErrMalformedKeyPackage
	}
	wireformat, err := outer.u16() // MLSMessage.wire_format
	if err != nil || wireformat != wireFormatMLSKeyPackage {
		return nil, ErrMalformedKeyPackage
	}
	// Bei wire_format = mls_key_package folgt direkt das KeyPackage selbst (kein weiterer Umschlag,
	// siehe ts-mls message.js mlsKeyPackageEncoder); diese Restbytes sind GENAU der Eingang für den
	// KeyPackageRef (RFC 9420 §5.2: RefHash über die Bytes des KeyPackage).
	kpBytes := raw[outer.pos:]
	kp := &cursor{b: kpBytes}

	if _, err := kp.u16(); err != nil { // KeyPackageTBS.version
		return nil, ErrMalformedKeyPackage
	}
	cipherSuite, err := kp.u16() // KeyPackageTBS.cipher_suite
	if err != nil {
		return nil, ErrMalformedKeyPackage
	}
	if err := kp.skipVarBytes(); err != nil { // KeyPackageTBS.init_key
		return nil, ErrMalformedKeyPackage
	}
	encKey, err := kp.varBytes() // LeafNode.encryption_key (hpke_public_key)
	if err != nil {
		return nil, ErrMalformedKeyPackage
	}
	sigKey, err := kp.varBytes() // LeafNode.signature_key (signature_public_key)
	if err != nil {
		return nil, ErrMalformedKeyPackage
	}
	if _, err := kp.u16(); err != nil { // Credential.credential_type
		return nil, ErrMalformedKeyPackage
	}
	if err := kp.skipVarBytes(); err != nil { // Credential-Daten (identity bzw. certificates)
		return nil, ErrMalformedKeyPackage
	}
	for i := 0; i < 5; i++ { // Capabilities: versions, ciphersuites, extensions, proposals, credentials
		if err := kp.skipVarBytes(); err != nil {
			return nil, ErrMalformedKeyPackage
		}
	}
	leafSource, err := kp.u8() // LeafNode.leaf_node_source
	if err != nil || leafSource != leafNodeSourceKeyPackage {
		// Im KeyPackage muss das Blatt die Quelle "key_package" haben; alles andere ist kein gültiges
		// KeyPackage (RFC 9420 §7.2).
		return nil, ErrMalformedKeyPackage
	}
	if _, err := kp.u64(); err != nil { // Lifetime.not_before
		return nil, ErrMalformedKeyPackage
	}
	if _, err := kp.u64(); err != nil { // Lifetime.not_after
		return nil, ErrMalformedKeyPackage
	}
	if err := kp.skipVarBytes(); err != nil { // LeafNode-Extensions
		return nil, ErrMalformedKeyPackage
	}
	if err := kp.skipVarBytes(); err != nil { // LeafNode.signature
		return nil, ErrMalformedKeyPackage
	}
	if err := kp.skipVarBytes(); err != nil { // KeyPackageTBS.extensions
		return nil, ErrMalformedKeyPackage
	}
	if err := kp.skipVarBytes(); err != nil { // KeyPackage.signature
		return nil, ErrMalformedKeyPackage
	}
	if !kp.atEnd() {
		return nil, ErrMalformedKeyPackage
	}

	return &ParsedKeyPackage{
		CipherSuite:   cipherSuite,
		EncryptionKey: encKey,
		SignatureKey:  sigKey,
		Ref:           keyPackageRef(kpBytes),
	}, nil
}

// keyPackageRefLabel ist das Label aus RFC 9420 §5.2.
const keyPackageRefLabel = "MLS 1.0 KeyPackage Reference"

// keyPackageRef berechnet KeyPackageRef = RefHash("MLS 1.0 KeyPackage Reference", keyPackageBytes),
// RFC 9420 §5.2, mit SHA-256: Hash(varlen(label) || varlen(value)).
func keyPackageRef(keyPackageBytes []byte) []byte {
	h := sha256.New()
	writeVarBytesLen(h, []byte(keyPackageRefLabel))
	writeVarBytesLen(h, keyPackageBytes)
	return h.Sum(nil)
}

// varBytesWriter ist das Minimum, das writeVarBytesLen braucht (sha256.New() liefert es).
type varBytesWriter interface{ Write(p []byte) (int, error) }

func writeVarBytesLen(w varBytesWriter, b []byte) {
	n := len(b)
	switch {
	case n < 64:
		_, _ = w.Write([]byte{byte(n)})
	case n < 16384:
		_, _ = w.Write([]byte{byte(n>>8) | 0x40, byte(n)})
	default: // < 2^30; bei höchstens 4 KiB je KeyPackage (Vertrag) reicht das
		_, _ = w.Write([]byte{byte(n>>24) | 0x80, byte(n >> 16), byte(n >> 8), byte(n)})
	}
	_, _ = w.Write(b)
}
