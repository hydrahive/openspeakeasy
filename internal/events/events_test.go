package events

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"strings"
	"testing"
)

func canon(t *testing.T, in string) string {
	t.Helper()
	b, err := Canonical([]byte(in))
	if err != nil {
		t.Fatalf("Canonical(%s): %v", in, err)
	}
	return string(b)
}

func TestCanonicalSortsAndStripsWhitespace(t *testing.T) {
	got := canon(t, ` { "b" : 1, "a" : [ true , null, "x" ], "c": {"z":2, "y":1} } `)
	want := `{"a":[true,null,"x"],"b":1,"c":{"y":1,"z":2}}`
	if got != want {
		t.Errorf("got %s want %s", got, want)
	}
}

// Die Sortierung folgt den UTF-8-Bytes, nicht UTF-16: U+FF5E (EF BD 9E) kommt vor U+1F600 (F0 9F 98 80).
func TestCanonicalSortIsByUTF8Bytes(t *testing.T) {
	got := canon(t, "{\"\U0001F600\":1,\"\uFF5E\":2}")
	want := "{\"\uFF5E\":2,\"\U0001F600\":1}"
	if got != want {
		t.Errorf("got %q want %q", got, want)
	}
}

func TestCanonicalEscapes(t *testing.T) {
	got := canon(t, `{"s":"a\"b\\c\n\t\u0001\u007f\u00e4/<>&"}`)
	want := "{\"s\":\"a\\\"b\\\\c\\n\\t\\u0001\x7f\u00e4/<>&\"}"
	if got != want {
		t.Errorf("got %q want %q", got, want)
	}
}

func TestCanonicalIsIdempotentAndOrderIndependent(t *testing.T) {
	a := canon(t, `{"x":1,"y":{"b":[1,2],"a":"é"}}`)
	b := canon(t, `{"y":{"a":"é","b":[1,2]},"x":1}`)
	if a != b {
		t.Errorf("Reihenfolge der Eingabe verändert das Ergebnis: %s vs %s", a, b)
	}
	if again := canon(t, a); again != a {
		t.Errorf("nicht idempotent: %s -> %s", a, again)
	}
}

func TestCanonicalRejects(t *testing.T) {
	cases := map[string]string{
		"Kommazahl":                            `{"a":1.5}`,
		"Exponent":                             `{"a":1e3}`,
		"Ganzzahl mit .0":                      `{"a":1.0}`,
		"zu groß":                              `{"a":9007199254740992}`,
		"zu klein":                             `{"a":-9007199254740992}`,
		"negative Null":                        `{"a":-0}`,
		"doppelter Feldname":                   `{"a":1,"a":2}`,
		"NUL":                                  `{"a":"x\u0000y"}`,
		"einzelnes Surrogat":                   `{"a":"\ud800"}`,
		"untere Hälfte allein":                 `{"a":"\udc00"}`,
		"obere Hälfte, dann Text":              `{"a":"\ud800x"}`,
		"obere Hälfte, dann andere Maskierung": `{"a":"\ud800\n"}`,
		"obere Hälfte, dann obere Hälfte":      `{"a":"\ud800\ud800"}`,
		"Paar verkehrt herum":                  `{"a":"\udc00\ud800"}`,
		"Hälfte in Feldname":                   `{"\ud800":1}`,
		"Rest nach Dokument":                   `{"a":1} {"b":2}`,
		"Müll am Ende":                         `{"a":1}x`,
		"kein JSON":                            `{a:1}`,
		"abgeschnitten":                        `{"a":`,
		"leer":                                 ``,
		"ungültiges UTF-8":                     "{\"a\":\"\xff\"}",
	}
	for name, in := range cases {
		if _, err := Canonical([]byte(in)); err == nil {
			t.Errorf("%s: muss abgelehnt werden: %q", name, in)
		}
	}
	deep := strings.Repeat("[", MaxDepth+2) + strings.Repeat("]", MaxDepth+2)
	if _, err := Canonical([]byte(deep)); err == nil {
		t.Error("zu tiefe Verschachtelung muss abgelehnt werden")
	}
}

func TestCanonicalAcceptsLimits(t *testing.T) {
	canon(t, `{"a":9007199254740991,"b":-9007199254740991,"c":0}`)
}

func sample() Event {
	return Event{
		RoomID: "!abc:a.example.org", Seq: 1, Sender: "@anna:a.example.org", DeviceID: "D0123456789abcdef",
		Type: "chat.message.v1", Content: json.RawMessage(`{"body":"Hallo","txn":"t1"}`), Enc: EncClear, TS: 1700000000000, PrevHash: "",
	}
}

func keys(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return pub, priv
}

// Bekannter Wert: schlägt an, wenn sich die kanonische Form oder der Hash unbemerkt ändert.
// Er ist auch die Vorlage für eine Gegenprobe in einer anderen Sprache (z. B. im Browser).
func TestEventIDKnownValue(t *testing.T) {
	e := sample()
	c, err := e.CanonicalBytes()
	if err != nil {
		t.Fatal(err)
	}
	wantCanon := `{"content":{"body":"Hallo","txn":"t1"},"device_id":"D0123456789abcdef","enc":"clear","prev_hash":"","room_id":"!abc:a.example.org","sender":"@anna:a.example.org","seq":1,"ts":1700000000000,"type":"chat.message.v1"}`
	if string(c) != wantCanon {
		t.Fatalf("kanonische Form:\n got %s\nwant %s", c, wantCanon)
	}
	id, _ := e.ComputeID()
	// Unabhängig nachgerechnet mit Python (hashlib.sha256 über dieselbe Form) und sha256sum.
	const wantID = "$RDcq23LWXF7kgFSltAFlAeD0RPDuKcicaKtsIiYs9yI"
	if id != wantID {
		t.Logf("event_id = %s", id)
		t.Fatalf("event_id weicht vom festgeschriebenen Wert ab")
	}
}

func TestEventIDIgnoresEventIDAndSigButNothingElse(t *testing.T) {
	base := sample()
	id0, _ := base.ComputeID()

	withJunk := base
	withJunk.EventID, withJunk.Sig = "$egal", "egal"
	if id, _ := withJunk.ComputeID(); id != id0 {
		t.Error("event_id und sig dürfen den Hash nicht beeinflussen")
	}
	mut := map[string]func(*Event){
		"room_id":   func(e *Event) { e.RoomID = "!xyz:a.example.org" },
		"seq":       func(e *Event) { e.Seq = 2 },
		"sender":    func(e *Event) { e.Sender = "@bob:a.example.org" },
		"device_id": func(e *Event) { e.DeviceID = "D1111111111111111" },
		"type":      func(e *Event) { e.Type = "chat.message.v2" },
		"content":   func(e *Event) { e.Content = json.RawMessage(`{"body":"Hallo!","txn":"t1"}`) },
		"enc":       func(e *Event) { e.Enc = "mls" },
		"ts":        func(e *Event) { e.TS++ },
		"prev_hash": func(e *Event) { e.PrevHash = "$x" },
	}
	for name, f := range mut {
		e := base
		f(&e)
		id, err := e.ComputeID()
		if err != nil {
			t.Fatal(err)
		}
		if id == id0 {
			t.Errorf("Änderung an %s verändert die event_id nicht", name)
		}
	}
}

func TestSealVerifyAndTamper(t *testing.T) {
	pub, priv := keys(t)
	e := sample()
	if err := e.Seal(priv); err != nil {
		t.Fatal(err)
	}
	if err := e.Verify(pub); err != nil {
		t.Fatalf("frisch versiegeltes Ereignis muss gültig sein: %v", err)
	}
	tampered := e
	tampered.Content = json.RawMessage(`{"body":"Ich war's nicht","txn":"t1"}`)
	if tampered.Verify(pub) == nil {
		t.Error("verändertes content muss auffallen")
	}
	forged := e
	forged.Seq = 9
	if id, _ := forged.ComputeID(); true {
		forged.EventID = id // Angreifer rechnet die Kennung neu aus
	}
	if forged.Verify(pub) == nil {
		t.Error("neu berechnete event_id ohne gültige Signatur muss auffallen")
	}
	otherPub, _ := keys(t)
	if e.Verify(otherPub) == nil {
		t.Error("Signatur eines anderen Schlüssels muss auffallen")
	}
	bad := e
	bad.Sig = "kaputt!"
	if bad.Verify(pub) == nil {
		t.Error("kaputtes Signaturformat muss auffallen")
	}
}

func chain(t *testing.T, n int) ([]Event, ed25519.PublicKey) {
	t.Helper()
	pub, priv := keys(t)
	var out []Event
	prev := ""
	for i := 1; i <= n; i++ {
		e := sample()
		e.Seq = int64(i)
		e.PrevHash = prev
		e.Content = json.RawMessage(`{"body":"m` + string(rune('0'+i%10)) + `"}`)
		if err := e.Seal(priv); err != nil {
			t.Fatal(err)
		}
		prev = e.EventID
		out = append(out, e)
	}
	return out, pub
}

func TestVerifyChain(t *testing.T) {
	evs, pub := chain(t, 5)
	if err := VerifyChain(evs, 1, "", pub); err != nil {
		t.Fatalf("gültige Kette: %v", err)
	}
	if err := VerifyChain(evs[2:], 3, evs[1].EventID, pub); err != nil {
		t.Fatalf("Teilstück mit bekanntem Vorgänger: %v", err)
	}
	// Lücke
	gap := append(append([]Event{}, evs[:2]...), evs[3:]...)
	if VerifyChain(gap, 1, "", pub) == nil {
		t.Error("Lücke muss auffallen")
	}
	// Umordnung
	sw := append([]Event{}, evs...)
	sw[1], sw[2] = sw[2], sw[1]
	if VerifyChain(sw, 1, "", pub) == nil {
		t.Error("Umordnung muss auffallen")
	}
	// Fälschung in der Mitte (gültig neu signiert, aber Kette zeigt weiter auf das Original)
	_, priv2 := keys(t)
	f := append([]Event{}, evs...)
	f[2].Content = json.RawMessage(`{"body":"gefälscht"}`)
	_ = f[2].Seal(priv2)
	if VerifyChain(f, 1, "", pub) == nil {
		t.Error("Fälschung in der Mitte muss auffallen")
	}
	// falscher Vorgänger beim Teilstück
	if VerifyChain(evs[2:], 3, "$falsch", pub) == nil {
		t.Error("falscher Vorgänger muss auffallen")
	}
	// Ereignis entfernt am Ende fällt NICHT auf: bekannte Grenze, nur der Vergleich mit der letzten seq des Servers deckt das auf
	if err := VerifyChain(evs[:4], 1, "", pub); err != nil {
		t.Errorf("abgeschnittene Kette ist in sich gültig: %v", err)
	}
}

func TestValidType(t *testing.T) {
	ok := []string{"chat.message.v1", "room.member.joined.v1", "chat.message_edit.v12"}
	bad := []string{"", "chat.message", "chat.message.v", "chat.message.v1a", "Chat.message.v1", "chat..v1", ".chat.v1", "chat.message.v1 ", strings.Repeat("a.", 40) + "v1", "chat.message.1"}
	for _, s := range ok {
		if !ValidType(s) {
			t.Errorf("%q muss gültig sein", s)
		}
	}
	for _, s := range bad {
		if ValidType(s) {
			t.Errorf("%q muss ungültig sein", s)
		}
	}
}

// Ein echtes Zeichen U+FFFD ist erlaubt (es kommt z. B. beim Einfügen kaputten Texts vor) und bleibt erhalten;
// einzelne UTF-16-Hälften in Maskierungen sind verboten. Beides darf der Decoder nicht verwechseln.
func TestCanonicalReplacementCharacterVersusLoneSurrogate(t *testing.T) {
	for name, in := range map[string]string{
		"roh":             "{\"a\":\"x\uFFFDy\"}",
		"maskiert":        `{"a":"x\ufffdy"}`,
		"maskiert, groß":  `{"a":"x\uFFFDy"}`,
		"gültiges Paar":   `{"a":"\ud83d\ude00"}`,
		"Backslash davor": `{"a":"\\ud800"}`, // der Text \ud800, keine Maskierung
		"Paar, dann Text": `{"a":"\ud83d\ude00\ud83d\ude00x"}`,
	} {
		if _, err := Canonical([]byte(in)); err != nil {
			t.Errorf("%s muss erlaubt sein: %v", name, err)
		}
	}
	got := canon(t, `{"a":"x\ufffdy"}`)
	if got != "{\"a\":\"x\uFFFDy\"}" {
		t.Errorf("U+FFFD muss unverändert erhalten bleiben: %q", got)
	}
	if canon(t, `{"a":"\ud83d\ude00"}`) != "{\"a\":\"\U0001F600\"}" {
		t.Error("gültiges Paar muss zum echten Zeichen werden")
	}
}
