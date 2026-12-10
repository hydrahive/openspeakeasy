package httpapi

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"openspeakeasy/internal/accounts"
	"openspeakeasy/internal/config"
	"openspeakeasy/internal/rooms"
)

// png ist ein gültiger, winziger PNG-Kopf (die Erkennung liest nur die ersten Bytes).
var png = append([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"), make([]byte, 40)...)

func (e *env) upload(c *http.Cookie, room, name string, data []byte) resp {
	e.t.Helper()
	r := httptest.NewRequest("POST", "/api/v1/rooms/"+room+"/attachments?name="+url.QueryEscape(name), bytes.NewReader(data))
	r.Header.Set("Content-Type", "application/octet-stream")
	r.Header.Set("Origin", base)
	r.RemoteAddr = "198.51.100.10:4000"
	if c != nil {
		r.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, r)
	return resp{rec}
}

// sendWith sendet eine Nachricht mit Anhängen.
func (e *env) sendWith(c *http.Cookie, room, body, txn string, atts ...map[string]any) resp {
	e.t.Helper()
	list := make([]any, len(atts))
	for i, a := range atts {
		list[i] = a
	}
	return e.post(c, room, evBody("chat.message.v1", map[string]any{"body": body, "attachments": list}, txn))
}

func ref(r resp) map[string]any {
	j := r.json()
	return map[string]any{"id": j["id"], "name": j["name"], "size": j["size"], "type": j["type"]}
}

func (e *env) link(c *http.Cookie, id string) resp {
	return e.do("GET", "/api/v1/attachments/"+id+"/link", nil, c)
}

func (e *env) fetch(path string, mods ...func(*http.Request)) resp {
	return e.do("GET", path, nil, nil, mods...)
}

func TestAttachmentFullFlow(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	room := e.createRoom(owner, "Allgemein", "community")

	up := e.upload(anna, room, "C:\\Users\\anna\\Bilder\\../kaetzchen.png", png)
	if up.Code != 201 {
		t.Fatalf("Hochladen: %d %s", up.Code, up.Body)
	}
	j := up.json()
	if j["name"] != "kaetzchen.png" || j["type"] != "image/png" || int(j["size"].(float64)) != len(png) {
		t.Errorf("Antwort: %v", j)
	}
	id := j["id"].(string)

	// Vor dem Senden sieht ein anderes Konto die Datei nicht.
	if r := e.link(owner, id); r.Code != 403 {
		t.Errorf("fremder Upload vor dem Senden: %d %s", r.Code, r.Body)
	}
	// Der Hochladende bekommt einen Link.
	if r := e.link(anna, id); r.Code != 200 {
		t.Fatalf("Link des Hochladenden: %d %s", r.Code, r.Body)
	}

	// Senden mit Anhang, ohne Text.
	m := e.sendWith(anna, room, "", "a1", ref(up))
	if m.Code != 201 {
		t.Fatalf("Senden: %d %s", m.Code, m.Body)
	}
	lk := e.link(owner, id)
	if lk.Code != 200 {
		t.Fatalf("Link: %d %s", lk.Code, lk.Body)
	}
	u := lk.json()["url"].(string)
	if !strings.HasPrefix(u, "/api/v1/files/"+id+"?t=") || strings.Contains(u, "http") {
		t.Errorf("Link muss ein reiner Pfad sein: %s", u)
	}
	// Abruf ohne Cookie: der Link genügt.
	got := e.fetch(u)
	if got.Code != 200 || !bytes.Equal(got.Body.Bytes(), png) {
		t.Fatalf("Abruf: %d (%d Bytes)", got.Code, got.Body.Len())
	}
	h := got.Header()
	if h.Get("Content-Type") != "image/png" || !strings.HasPrefix(h.Get("Content-Disposition"), "inline") ||
		h.Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(h.Get("Content-Security-Policy"), "sandbox") {
		t.Errorf("Kopfzeilen: %v", h)
	}
	// Teilabruf
	part := e.fetch(u, func(r *http.Request) { r.Header.Set("Range", "bytes=0-3") })
	if part.Code != 206 || part.Body.Len() != 4 {
		t.Errorf("Range: %d %d", part.Code, part.Body.Len())
	}
	// Ein einmal gesendeter Anhang lässt sich nicht mehr einzeln entfernen.
	if r := e.do("DELETE", "/api/v1/attachments/"+id, nil, anna); r.Code != 403 {
		t.Errorf("gesendeten Anhang entfernen: %d", r.Code)
	}
	// Derselbe Anhang an einer zweiten Nachricht: abgelehnt.
	if r := e.sendWith(anna, room, "nochmal", "a2", ref(up)); r.Code != 409 || r.errCode() != "attachment_unavailable" {
		t.Errorf("Doppelverwendung: %d %s", r.Code, r.Body)
	}
}

func TestAttachmentDangerousTypesAreDownloadOnly(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	room := e.createRoom(owner, "Allgemein", "community")
	cases := map[string][]byte{
		"seite.html":  []byte("<html><script>alert(1)</script></html>"),
		"bild.svg":    []byte(`<svg><script>alert(1)</script></svg>`),
		"tarnung.png": []byte("<html><script>alert(1)</script></html>"), // Endung lügt
	}
	for name, data := range cases {
		up := e.upload(owner, room, name, data)
		if up.Code != 201 {
			t.Fatalf("%s: %d %s", name, up.Code, up.Body)
		}
		if e.sendWith(owner, room, "x", "t-"+strings.ReplaceAll(name, ".", "-"), ref(up)).Code != 201 {
			t.Fatalf("%s senden", name)
		}
		u := e.link(owner, up.json()["id"].(string)).json()["url"].(string)
		got := e.fetch(u)
		if got.Code != 200 || got.Header().Get("Content-Type") != "application/octet-stream" ||
			!strings.HasPrefix(got.Header().Get("Content-Disposition"), "attachment") {
			t.Errorf("%s muss nur als Download kommen: %d %v", name, got.Code, got.Header())
		}
	}
	// Das Typ-Feld des Clients zählt nicht: Ein Bild kommt als Bild, auch wenn die Endung .txt lautet.
	up := e.upload(owner, room, "foto.txt", png)
	if up.json()["type"] != "image/png" {
		t.Errorf("Typ aus dem Inhalt erwartet: %v", up.json())
	}
}

func TestAttachmentLimitsAndInput(t *testing.T) {
	// Großer Puffer (Prüfbericht M1): Dieser Test prüft gezielt MaxPendingUploads mit vielen Uploads in
	// Folge, nicht die Rate-Drosselung (siehe TestPendingUploadLimitHoldsUnderParallelUploads).
	e := newEnvWith(t, func(c *config.Config) { c.RateUploadsBurst = 100 })
	owner := e.account(accounts.RoleOwner, "chef")
	room := e.createRoom(owner, "Allgemein", "community")

	if r := e.upload(owner, room, "leer.txt", nil); r.Code != 400 || r.errCode() != "empty_file" {
		t.Errorf("leer: %d %s", r.Code, r.Body)
	}
	big := make([]byte, 25*1024*1024+1)
	if r := e.upload(owner, room, "gross.bin", big); r.Code != 413 || r.errCode() != "file_too_large" {
		t.Errorf("zu groß: %d %s", r.Code, r.errCode())
	}
	exact := make([]byte, 25*1024*1024)
	if r := e.upload(owner, room, "genau.bin", exact); r.Code != 201 {
		t.Errorf("genau an der Grenze: %d %s", r.Code, r.Body)
	}
	// Name: leer wird "Datei", Steuerzeichen und Pfad fallen weg, Länge begrenzt.
	for in, want := range map[string]string{`a\b\c.txt`: "c.txt", `C:\Users\anna\x.png`: "x.png", "": "Datei", "..": "Datei", "a/b/c.txt": "c.txt", "x\x00y\u202e.txt": "xy.txt"} {
		if got := rooms.CleanName(in); got != want {
			t.Errorf("CleanName(%q) = %q, erwartet %q", in, got, want)
		}
	}
	if n := len([]rune(rooms.CleanName(strings.Repeat("ä", 500)))); n != 200 {
		t.Errorf("Namenslänge %d", n)
	}
	// Zu viele ungesendete Uploads: "genau.bin" oben zählt schon mit, es passen also noch genau Max-1 hinein.
	for i := 1; i < rooms.MaxPendingUploads; i++ {
		if r := e.upload(owner, room, "p.txt", []byte("x")); r.Code != 201 {
			t.Fatalf("Upload %d: %d %s", i, r.Code, r.Body)
		}
	}
	if r := e.upload(owner, room, "p.txt", []byte("x")); r.Code != 429 || r.errCode() != "too_many_pending" {
		t.Errorf("Obergrenze: %d %s", r.Code, r.Body)
	}
}

func TestAttachmentMessageValidation(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	room := e.createRoom(owner, "Allgemein", "community")
	other := e.createRoom(owner, "Zweiter", "community")
	up := e.upload(anna, room, "a.txt", []byte("hallo"))
	good := ref(up)

	// Ohne Anhang bleibt ein leerer Text verboten.
	if r := e.send(anna, room, "  ", "v0"); r.Code != 400 || r.errCode() != "empty_body" {
		t.Errorf("leerer Text ohne Anhang: %d %s", r.Code, r.Body)
	}
	mod := func(k string, v any) map[string]any {
		m := map[string]any{}
		for a, b := range good {
			m[a] = b
		}
		m[k] = v
		return m
	}
	n := 0
	for name, a := range map[string]map[string]any{
		"falsche Größe": mod("size", 999), "falscher Name": mod("name", "b.txt"), "falscher Typ": mod("type", "image/png"),
	} {
		if r := e.sendWith(anna, room, "x", "m"+strconv.Itoa(n), a); r.Code != 409 || r.errCode() != "attachment_mismatch" {
			t.Errorf("%s: %d %s", name, r.Code, r.Body)
		}
		n++
	}
	if r := e.sendWith(anna, room, "x", "v1", mod("id", "AAAAAAAAAAAAAAAAAAAAAA")); r.Code != 409 || r.errCode() != "attachment_unavailable" {
		t.Errorf("unbekannte Kennung: %d %s", r.Code, r.Body)
	}
	if r := e.sendWith(anna, room, "x", "v2", mod("id", "../../etc/passwd")); r.Code != 400 || r.errCode() != "invalid_attachments" {
		t.Errorf("Pfad als Kennung: %d %s", r.Code, r.Body)
	}
	if r := e.sendWith(anna, room, "x", "v3", good, good); r.Code != 400 {
		t.Errorf("doppelt in einer Nachricht: %d %s", r.Code, r.Body)
	}
	// Ein anderes Konto kann den Anhang nicht verwenden, auch nicht in einem anderen Raum.
	if r := e.sendWith(owner, room, "x", "v4", good); r.Code != 409 {
		t.Errorf("fremder Anhang: %d %s", r.Code, r.Body)
	}
	if r := e.sendWith(anna, other, "x", "v5", good); r.Code != 409 {
		t.Errorf("Anhang aus anderem Raum: %d %s", r.Code, r.Body)
	}
	// Zu viele Anhänge
	var many []map[string]any
	for i := 0; i <= 10; i++ {
		many = append(many, good)
	}
	if r := e.sendWith(anna, room, "x", "v6", many...); r.Code != 400 || r.errCode() != "too_many_attachments" {
		t.Errorf("zu viele: %d %s", r.Code, r.Body)
	}
	// Nach alledem hängt der Anhang noch frei und lässt sich noch senden (kein halber Zustand).
	if r := e.sendWith(anna, room, "jetzt", "ok", good); r.Code != 201 {
		t.Errorf("gültig senden: %d %s", r.Code, r.Body)
	}
}

func TestAttachmentRightsAndLinks(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	bob := e.account(accounts.RoleMember, "bob")
	priv := e.createRoom(owner, "Geheim", "private")
	if r := e.do("PUT", "/api/v1/rooms/"+priv+"/members/anna", nil, owner); r.Code != 204 && r.Code != 200 {
		t.Fatalf("Mitglied: %d %s", r.Code, r.Body)
	}
	// Bob ist kein Mitglied: kein Hochladen.
	if r := e.upload(bob, priv, "x.txt", []byte("x")); r.Code != 403 {
		t.Errorf("Nicht-Mitglied lädt hoch: %d", r.Code)
	}
	up := e.upload(anna, priv, "geheim.txt", []byte("streng geheim"))
	if up.Code != 201 {
		t.Fatalf("Hochladen: %d %s", up.Code, up.Body)
	}
	id := up.json()["id"].(string)
	if e.sendWith(anna, priv, "Akte", "g1", ref(up)).Code != 201 {
		t.Fatal("senden")
	}
	if r := e.link(bob, id); r.Code != 403 {
		t.Errorf("Link für Nicht-Mitglied: %d %s", r.Code, r.Body)
	}
	u := e.link(anna, id).json()["url"].(string)
	if r := e.fetch(u); r.Code != 200 || r.Body.String() != "streng geheim" {
		t.Fatalf("Abruf: %d", r.Code)
	}
	// Anmeldung ist für den Link-Abruf nicht nötig, aber ohne gültigen Link geht nichts.
	base := strings.SplitN(u, "?", 2)[0]
	bad := []string{"", "?t=", "?t=1.2.3", "?t=" + strings.Repeat("a", 5000)}
	for _, q := range bad {
		if r := e.fetch(base + q); r.Code != 403 {
			t.Errorf("ungültiger Link %q: %d", q, r.Code)
		}
	}
	// Die Signatur gilt nur für diese Datei und dieses Konto.
	up2 := e.upload(owner, priv, "zwei.txt", []byte("zwei"))
	if e.sendWith(owner, priv, "z", "g2", ref(up2)).Code != 201 {
		t.Fatal("senden 2")
	}
	id2 := up2.json()["id"].(string)
	tok := strings.SplitN(u, "?t=", 2)[1]
	if r := e.fetch("/api/v1/files/" + id2 + "?t=" + tok); r.Code != 403 {
		t.Errorf("Link einer anderen Datei: %d", r.Code)
	}
	parts := strings.Split(tok, ".")
	parts[1] = "1" // anderes Konto vortäuschen
	if r := e.fetch(base + "?t=" + strings.Join(parts, ".")); r.Code != 403 {
		t.Errorf("Konto im Link ausgetauscht: %d", r.Code)
	}
	parts = strings.Split(tok, ".")
	parts[0] = "99999999999" // Frist verlängern
	if r := e.fetch(base + "?t=" + strings.Join(parts, ".")); r.Code != 403 {
		t.Errorf("Frist im Link verlängert: %d", r.Code)
	}
	// Wer den Raum verlassen muss, verliert auch mit gültigem Link den Zugriff.
	if r := e.do("DELETE", "/api/v1/rooms/"+priv+"/members/anna", nil, owner); r.Code != 204 && r.Code != 200 {
		t.Fatalf("entfernen: %d %s", r.Code, r.Body)
	}
	if r := e.fetch(u); r.Code != 403 {
		t.Errorf("Abruf nach Entfernen aus dem Raum: %d", r.Code)
	}
	// Ungültige Kennung erreicht nie das Dateisystem.
	if r := e.fetch("/api/v1/files/..%2F..%2Fetc%2Fpasswd?t=" + tok); r.Code != 403 && r.Code != 404 {
		t.Errorf("Pfadkennung: %d", r.Code)
	}
}

func TestAttachmentLinkExpires(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	room := e.createRoom(owner, "Allgemein", "community")
	up := e.upload(owner, room, "a.txt", []byte("hallo"))
	e.sendWith(owner, room, "x", "t1", ref(up))
	u := e.link(owner, up.json()["id"].(string)).json()["url"].(string)
	if r := e.fetch(u); r.Code != 200 {
		t.Fatalf("frisch: %d", r.Code)
	}
	e.rooms.SetClock(func() time.Time { return time.Now().Add(rooms.LinkTTL + time.Second) })
	if r := e.fetch(u); r.Code != 410 || r.errCode() != "link_expired" {
		t.Errorf("abgelaufen: %d %s", r.Code, r.Body)
	}
	e.rooms.SetClock(func() time.Time { return time.Now().Add(rooms.LinkTTL - 30*time.Second) })
	if r := e.fetch(u); r.Code != 200 {
		t.Errorf("kurz vor Ablauf: %d", r.Code)
	}
}

func TestAttachmentDeletedWithMessageAndPendingRemoval(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	room := e.createRoom(owner, "Allgemein", "community")

	up := e.upload(anna, room, "a.txt", []byte("hallo"))
	id := up.json()["id"].(string)
	m := e.sendWith(anna, room, "x", "d1", ref(up))
	u := e.link(anna, id).json()["url"].(string)
	// Löschen der Nachricht entfernt die Datei wirklich.
	if r := e.post(anna, room, evBody(rooms.TypeDelete, map[string]any{"target": eventID(m)}, "d2")); r.Code != 201 {
		t.Fatalf("Löschen: %d %s", r.Code, r.Body)
	}
	if r := e.fetch(u); r.Code != 404 {
		t.Errorf("Abruf nach dem Löschen: %d", r.Code)
	}
	if r := e.link(anna, id); r.Code != 404 {
		t.Errorf("Link nach dem Löschen: %d", r.Code)
	}
	// Ungesendeten Upload wieder wegnehmen: nur der Hochladende.
	up2 := e.upload(anna, room, "b.txt", []byte("b"))
	id2 := up2.json()["id"].(string)
	if r := e.do("DELETE", "/api/v1/attachments/"+id2, nil, owner); r.Code != 403 {
		t.Errorf("Fremder entfernt Upload: %d", r.Code)
	}
	if r := e.do("DELETE", "/api/v1/attachments/"+id2, nil, anna); r.Code != 204 {
		t.Errorf("Entfernen: %d %s", r.Code, r.Body)
	}
	if r := e.do("DELETE", "/api/v1/attachments/"+id2, nil, anna); r.Code != 404 {
		t.Errorf("zweites Entfernen: %d", r.Code)
	}
	if r := e.do("DELETE", "/api/v1/attachments/kurz", nil, anna); r.Code != 404 {
		t.Errorf("ungültige Kennung: %d", r.Code)
	}
}

func TestAttachmentCleanupRemovesOrphansOnly(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	room := e.createRoom(owner, "Allgemein", "community")
	sent := e.upload(owner, room, "gesendet.txt", []byte("bleibt"))
	e.sendWith(owner, room, "x", "c1", ref(sent))
	pending := e.upload(owner, room, "offen.txt", []byte("geht"))
	if pending.Code != 201 {
		t.Fatal(pending.Body)
	}
	// Noch jung: bleibt.
	if n, err := e.rooms.CleanupOrphans(t.Context(), time.Hour); err != nil || n != 0 {
		t.Fatalf("zu früh aufgeräumt: %d %v", n, err)
	}
	e.rooms.SetClock(func() time.Time { return time.Now().Add(2 * time.Hour) })
	n, err := e.rooms.CleanupOrphans(t.Context(), time.Hour)
	if err != nil || n != 1 {
		t.Fatalf("aufgeräumt: %d %v", n, err)
	}
	e.rooms.SetClock(nil)
	if r := e.link(owner, pending.json()["id"].(string)); r.Code != 404 {
		t.Errorf("Link zu aufgeräumtem Upload: %d", r.Code)
	}
	u := e.link(owner, sent.json()["id"].(string))
	if u.Code != 200 || e.fetch(u.json()["url"].(string)).Body.String() != "bleibt" {
		t.Errorf("gesendeter Anhang muss bleiben")
	}
}

// Eine Anfrage ohne Längenangabe (chunked) umgeht die Vorabprüfung; der Dienst muss die Grenze selbst halten, und
// die Antwort ist trotzdem 413.
func TestAttachmentTooLargeWithoutContentLength(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	room := e.createRoom(owner, "Allgemein", "community")
	r := httptest.NewRequest("POST", "/api/v1/rooms/"+room+"/attachments?name=x.bin", bytes.NewReader(make([]byte, 25*1024*1024+1)))
	r.ContentLength = -1
	r.Header.Set("Origin", base)
	r.AddCookie(owner)
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, r)
	if rec.Code != 413 {
		t.Errorf("ohne Längenangabe: %d", rec.Code)
	}
}

// Die Vorabprüfung lehnt eine zu große angekündigte Länge ab, bevor etwas gelesen wird.
func TestAttachmentDeclaredLengthTooLargeIsRefusedUpFront(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	room := e.createRoom(owner, "Allgemein", "community")
	r := httptest.NewRequest("POST", "/api/v1/rooms/"+room+"/attachments?name=x.bin", strings.NewReader("klein"))
	r.ContentLength = 25*1024*1024 + 1
	r.Header.Set("Origin", base)
	r.AddCookie(owner)
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, r)
	if rec.Code != 413 {
		t.Errorf("angekündigt zu groß: %d", rec.Code)
	}
}

// Im Host-Modus ist der Abruf nur über https erlaubt (wie alle anderen Routen).
func TestFileFetchNeedsHTTPSInHostMode(t *testing.T) {
	e := hostEnv(t)
	r := e.at("GET", "/api/v1/files/AAAAAAAAAAAAAAAAAAAAAA?t=1.2.3", "192.0.2.10", nil)
	if r.Code != 400 || r.errCode() != "insecure_transport" {
		t.Errorf("Abruf über http: %d %s", r.Code, r.Body)
	}
}

// Prüfbericht A1: Die Grenze für ungesendete Uploads gilt auch bei gleichzeitigen Anfragen. Früher las der Server den
// Zähler, bevor er die Datei speicherte: 100 gleichzeitige Uploads wurden alle angenommen (Grenze 20).
func TestPendingUploadLimitHoldsUnderParallelUploads(t *testing.T) {
	// Große Drosselungs-Puffer (Prüfbericht M1): Dieser Test prüft gezielt die Grenze der ungesendeten
	// Uploads (A1) mit 60 parallelen Anfragen, nicht die Rate-Drosselung; mit den Standardwerten (Puffer
	// 10) würde ein Teil der Anfragen schon vorher mit rate_limited statt too_many_pending abgewiesen.
	e := newEnvWith(t, func(c *config.Config) { c.RateUploadsBurst = 100 })
	owner := e.account(accounts.RoleOwner, "chef")
	room := e.createRoom(owner, "Allgemein", "community")
	const n = 60
	var wg sync.WaitGroup
	var ok, refused atomic.Int32
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			r := e.upload(owner, room, "f"+itoa(i)+".bin", bytes.Repeat([]byte{byte(i + 1)}, 1<<20))
			switch {
			case r.Code == 201:
				ok.Add(1)
			case r.errCode() == "too_many_pending":
				refused.Add(1)
			default:
				t.Errorf("unerwartet: %d %s", r.Code, r.Body)
			}
		}(i)
	}
	wg.Wait()
	if ok.Load() != int32(rooms.MaxPendingUploads) {
		t.Errorf("angenommen: %d, erwartet genau %d (abgewiesen: %d)", ok.Load(), rooms.MaxPendingUploads, refused.Load())
	}
	// Auch die Dateien auf der Platte entsprechen der Grenze: Abgewiesene hinterlassen nichts.
	var inDB int
	if err := e.db.Pool.QueryRow(context.Background(), "SELECT count(*) FROM attachments").Scan(&inDB); err != nil {
		t.Fatal(err)
	}
	if inDB != rooms.MaxPendingUploads {
		t.Errorf("in der Datenbank %d Anhänge, erwartet %d", inDB, rooms.MaxPendingUploads)
	}
	// Ein Fehlschlag gibt seinen Platz zurück: Nach einem zu großen Upload bleibt der Zähler unverändert.
	e2 := newEnvWith(t, func(c *config.Config) { c.RateUploadsBurst = 100 })
	o2 := e2.account(accounts.RoleOwner, "chef")
	r2 := e2.createRoom(o2, "Allgemein", "community")
	for i := 0; i < 25; i++ {
		if r := e2.upload(o2, r2, "gross.bin", make([]byte, 25*1024*1024+1)); r.Code != 413 {
			t.Fatalf("zu groß: %d", r.Code)
		}
	}
	for i := 0; i < rooms.MaxPendingUploads; i++ {
		if r := e2.upload(o2, r2, "x"+itoa(i), []byte("x")); r.Code != 201 {
			t.Fatalf("Platz nach Fehlschlägen nicht zurückgegeben (Upload %d): %d %s", i, r.Code, r.Body)
		}
	}
}

// TestAttachmentUploadRefusedInMLSRoom (Sicherheitsreview 2026-12-10, Befund B2): Anhänge liegen im
// Blob-Store unverschlüsselt (Vertrag M2 S5 Abschnitt 3.3); ein mls_enabled-Raum lehnt JEDEN Upload
// mit 403 encryption_attachments_unsupported ab, auch für einen Agenten. Gegenprobe: ein normaler
// (Klartext-)Raum lässt den Upload unverändert durch.
func TestAttachmentUploadRefusedInMLSRoom(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	room := e.createRoom(owner, "Geheim", "private")
	e.setMLSEnabled(room, true)

	if r := e.upload(owner, room, "foto.png", png); r.Code != 403 || r.errCode() != "encryption_attachments_unsupported" {
		t.Fatalf("Upload in MLS-Raum müsste abgelehnt werden: %d %s", r.Code, r.Body)
	}

	// Ein Agent ist davon nicht ausgenommen (gilt für jeden Handelnden gleich).
	_, agentSecret, _ := e.agent("chef", "t3bot")
	ra := e.asAgent("POST", "/api/v1/rooms/"+room+"/attachments?name="+url.QueryEscape("foto.png"), map[string]any{}, agentSecret)
	if ra.Code != 403 {
		t.Fatalf("Agent in MLS-Raum: %d %s", ra.Code, ra.Body)
	}

	// Gegenprobe: ein normaler Raum lässt den Upload unverändert durch.
	clearRoom := e.createRoom(owner, "Allgemein", "community")
	if r := e.upload(owner, clearRoom, "foto.png", png); r.Code != 201 {
		t.Fatalf("Upload in Klartext-Raum müsste weiter gehen: %d %s", r.Code, r.Body)
	}
}
