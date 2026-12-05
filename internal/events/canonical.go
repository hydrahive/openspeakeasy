// Package events definiert die Ereignis-Hülle (Nahtstelle N2 im Plan, ADR 0004).
//
// Die Kennung eines Ereignisses ist der Hash seiner kanonischen Form. Die Form muss in jeder
// Sprache und auf jedem Server byte-genau gleich entstehen; deshalb ist sie bewusst eng:
// sortierte Feldnamen, kein Leerraum, nur ganze Zahlen, keine doppelten Feldnamen.
package events

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"unicode/utf8"
)

// Grenzen der kanonischen Form.
const (
	MaxSafeInt = 1<<53 - 1 // größte ganze Zahl, die auch JavaScript genau darstellt
	MaxDepth   = 32
)

// ErrNotCanonical meldet Inhalt, der sich nicht kanonisch darstellen lässt.
type ErrNotCanonical struct{ Reason string }

func (e ErrNotCanonical) Error() string { return "nicht kanonisch darstellbar: " + e.Reason }

func bad(format string, a ...any) error { return ErrNotCanonical{fmt.Sprintf(format, a...)} }

// Canonical prüft ein JSON-Dokument und gibt seine kanonische Form zurück.
func Canonical(raw []byte) ([]byte, error) {
	if !utf8.Valid(raw) {
		return nil, bad("ungültiges UTF-8")
	}
	if err := checkSurrogates(raw); err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var out bytes.Buffer
	if err := encodeValue(dec, &out, 0); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, bad("nach dem JSON-Dokument folgt weiterer Inhalt")
	}
	return out.Bytes(), nil
}

func encodeValue(dec *json.Decoder, out *bytes.Buffer, depth int) error {
	if depth > MaxDepth {
		return bad("tiefer als %d Ebenen verschachtelt", MaxDepth)
	}
	tok, err := dec.Token()
	if err != nil {
		return bad("kein gültiges JSON: %v", err)
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			return encodeObject(dec, out, depth)
		case '[':
			out.WriteByte('[')
			first := true
			for dec.More() {
				if !first {
					out.WriteByte(',')
				}
				first = false
				if err := encodeValue(dec, out, depth+1); err != nil {
					return err
				}
			}
			if _, err := dec.Token(); err != nil {
				return bad("kein gültiges JSON: %v", err)
			}
			out.WriteByte(']')
			return nil
		}
		return bad("unerwartetes Zeichen %q", t)
	case string:
		return writeString(out, t)
	case json.Number:
		return writeNumber(out, t)
	case bool:
		out.WriteString(strconv.FormatBool(t))
		return nil
	case nil:
		out.WriteString("null")
		return nil
	}
	return bad("unbekannter Wert")
}

func encodeObject(dec *json.Decoder, out *bytes.Buffer, depth int) error {
	type member struct {
		name string
		val  []byte
	}
	var members []member
	seen := map[string]bool{}
	for dec.More() {
		nameTok, err := dec.Token()
		if err != nil {
			return bad("kein gültiges JSON: %v", err)
		}
		name, ok := nameTok.(string)
		if !ok {
			return bad("Feldname ist keine Zeichenkette")
		}
		if seen[name] {
			return bad("Feldname %q kommt doppelt vor", name)
		}
		seen[name] = true
		var v bytes.Buffer
		if err := encodeValue(dec, &v, depth+1); err != nil {
			return err
		}
		members = append(members, member{name, v.Bytes()})
	}
	if _, err := dec.Token(); err != nil {
		return bad("kein gültiges JSON: %v", err)
	}
	// Sortierung nach den Bytes des UTF-8-Feldnamens (nicht nach UTF-16 wie in JavaScript)
	sort.Slice(members, func(i, j int) bool { return members[i].name < members[j].name })
	out.WriteByte('{')
	for i, m := range members {
		if i > 0 {
			out.WriteByte(',')
		}
		if err := writeString(out, m.name); err != nil {
			return err
		}
		out.WriteByte(':')
		out.Write(m.val)
	}
	out.WriteByte('}')
	return nil
}

func writeNumber(out *bytes.Buffer, n json.Number) error {
	s := n.String()
	i, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return bad("Zahl %q ist keine ganze Zahl (Kommazahlen und Exponenten sind verboten)", s)
	}
	if i > MaxSafeInt || i < -MaxSafeInt {
		return bad("Zahl %s liegt außerhalb von ±2^53−1", s)
	}
	if i == 0 && len(s) > 0 && s[0] == '-' {
		return bad("negative Null ist verboten")
	}
	out.WriteString(strconv.FormatInt(i, 10))
	return nil
}

const hexdigits = "0123456789abcdef"

func writeString(out *bytes.Buffer, s string) error {
	out.WriteByte('"')
	for _, r := range s {
		switch {
		case r == 0:
			return bad("das Zeichen U+0000 ist verboten")
		case r == '"':
			out.WriteString(`\"`)
		case r == '\\':
			out.WriteString(`\\`)
		case r == '\b':
			out.WriteString(`\b`)
		case r == '\f':
			out.WriteString(`\f`)
		case r == '\n':
			out.WriteString(`\n`)
		case r == '\r':
			out.WriteString(`\r`)
		case r == '\t':
			out.WriteString(`\t`)
		case r < 0x20:
			out.WriteString(`\u00`)
			out.WriteByte(hexdigits[r>>4])
			out.WriteByte(hexdigits[r&0xf])
		default:
			out.WriteRune(r)
		}
	}
	out.WriteByte('"')
	return nil
}

// checkSurrogates lehnt einzelne UTF-16-Hälften in \u-Maskierungen ab. Der Decoder der Standardbibliothek
// ersetzt sie still durch U+FFFD; danach wäre ein echtes U+FFFD nicht mehr von einem Fehler zu unterscheiden.
// Deshalb wird der Rohtext geprüft, und ein echtes U+FFFD bleibt erlaubt.
func checkSurrogates(raw []byte) error {
	inString := false
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if !inString {
			if c == '"' {
				inString = true
			}
			continue
		}
		switch c {
		case '"':
			inString = false
		case '\\':
			i++
			if i >= len(raw) {
				return nil // abgeschnittener Text: der Decoder meldet den Fehler
			}
			if raw[i] != 'u' {
				continue
			}
			u, ok := hex4(raw, i+1)
			if !ok {
				return nil // ungültige Maskierung: der Decoder meldet den Fehler
			}
			i += 4
			switch {
			case u >= 0xD800 && u <= 0xDBFF:
				// muss unmittelbar von einer unteren Hälfte gefolgt werden
				if i+2 < len(raw) && raw[i+1] == '\\' && raw[i+2] == 'u' {
					if lo, ok := hex4(raw, i+3); ok && lo >= 0xDC00 && lo <= 0xDFFF {
						i += 6
						continue
					}
				}
				return bad("einzelne obere UTF-16-Hälfte \\u%04x", u)
			case u >= 0xDC00 && u <= 0xDFFF:
				return bad("einzelne untere UTF-16-Hälfte \\u%04x", u)
			}
		}
	}
	return nil
}

func hex4(b []byte, at int) (rune, bool) {
	if at+4 > len(b) {
		return 0, false
	}
	var v rune
	for _, c := range b[at : at+4] {
		switch {
		case c >= '0' && c <= '9':
			v = v<<4 | rune(c-'0')
		case c >= 'a' && c <= 'f':
			v = v<<4 | rune(c-'a'+10)
		case c >= 'A' && c <= 'F':
			v = v<<4 | rune(c-'A'+10)
		default:
			return 0, false
		}
	}
	return v, true
}
