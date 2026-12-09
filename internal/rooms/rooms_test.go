package rooms

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"openspeakeasy/internal/accounts"
	"openspeakeasy/internal/db"
	"openspeakeasy/internal/db/dbtest"
	"openspeakeasy/internal/events"
	"openspeakeasy/internal/password"
)

const (
	server = "a.example.org"
	pw     = "korrektes pferd batterie"
)

type fixture struct {
	t   *testing.T
	db  *db.DB
	acc *accounts.Service
	svc *Service
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	d := dbtest.New(t)
	acc, err := accounts.New(d, accounts.Options{Params: password.Params{Memory: 8, Time: 1, Threads: 1, KeyLen: 32, SaltLen: 16}})
	if err != nil {
		t.Fatal(err)
	}
	svc, err := New(context.Background(), d, server)
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{t, d, acc, svc}
}

// user legt ein Konto an und liefert den Handelnden samt Sitzung.
func (f *fixture) user(role, name string) Actor {
	f.t.Helper()
	ctx := context.Background()
	_, tok, err := f.acc.CreateInvite(ctx, nil, role, 1, time.Hour, "")
	if err != nil {
		f.t.Fatal(err)
	}
	u, sess, err := f.acc.Register(ctx, tok, name, name, pw, "Test", "ua", "198.51.100.10")
	if err != nil {
		f.t.Fatal(err)
	}
	_, se, err := f.acc.Authenticate(ctx, sess)
	if err != nil {
		f.t.Fatal(err)
	}
	return Actor{UserID: u.ID, Username: u.Username, Role: u.Role, SessionID: se.ID}
}

// agentOf legt einen Agenten für den Menschen owner an (Agenten S1-Nachtrag „agent-loeschen“,
// Tests für message.delete durch den Menschen des Agenten) und liefert den Handelnden samt Rolle.
func (f *fixture) agentOf(owner Actor, name string) Actor {
	f.t.Helper()
	ctx := context.Background()
	a, err := f.acc.CreateAgent(ctx, owner.UserID, name, "Bot "+name)
	if err != nil {
		f.t.Fatal(err)
	}
	return Actor{UserID: a.ID, Username: a.Username, Role: a.Role, Agent: true}
}

func msg(body string) json.RawMessage {
	b, _ := json.Marshal(map[string]string{"body": body})
	return b
}

func (f *fixture) room(a Actor, vis string) Room {
	f.t.Helper()
	r, err := f.svc.CreateRoom(context.Background(), a, "Allgemein", vis, "", false)
	if err != nil {
		f.t.Fatal(err)
	}
	return r
}

func TestCreateRoomWritesFirstEventAndKeyIsStable(t *testing.T) {
	f := newFixture(t)
	owner := f.user("owner", "chef")
	r := f.room(owner, "community")
	if !strings.HasPrefix(r.RoomID, "!") || !strings.HasSuffix(r.RoomID, ":"+server) {
		t.Fatalf("Raumkennung: %s", r.RoomID)
	}
	evs, _, err := f.svc.Events(context.Background(), owner, r.RoomID, 0, 10)
	if err != nil || len(evs) != 1 {
		t.Fatalf("Ereignisse: %v %d", err, len(evs))
	}
	e := evs[0]
	if e.Seq != 1 || e.Type != TypeRoomCreated || e.PrevHash != "" || e.Sender != "@chef:"+server {
		t.Errorf("erstes Ereignis: %+v", e)
	}
	if err := e.Verify(f.svc.PublicKey()); err != nil {
		t.Errorf("Signatur: %v", err)
	}
	// Ein zweiter Dienst auf derselben Datenbank (Neustart) nutzt denselben Schlüssel
	svc2, err := New(context.Background(), f.db, server)
	if err != nil {
		t.Fatal(err)
	}
	if !svc2.PublicKey().Equal(f.svc.PublicKey()) {
		t.Error("Der Server-Schlüssel muss einen Neustart überstehen")
	}
	if err := e.Verify(svc2.PublicKey()); err != nil {
		t.Errorf("Prüfung nach Neustart: %v", err)
	}
}

func TestOnlyOwnerCreatesRooms(t *testing.T) {
	f := newFixture(t)
	m := f.user("member", "anna")
	_, err := f.svc.CreateRoom(context.Background(), m, "X", "community", "", false)
	var fb ErrForbidden
	if !errors.As(err, &fb) {
		t.Fatalf("Mitglied darf keinen Raum anlegen: %v", err)
	}
	owner := f.user("owner", "chef")
	for _, bad := range []string{"", "   ", strings.Repeat("a", 65), "x\x00y", "a\nb"} {
		if _, err := f.svc.CreateRoom(context.Background(), owner, bad, "community", "", false); err == nil {
			t.Errorf("Name %q muss abgelehnt werden", bad)
		}
	}
	if _, err := f.svc.CreateRoom(context.Background(), owner, "ok", "geheim", "", false); err == nil {
		t.Error("unbekannte Sichtbarkeit muss abgelehnt werden")
	}
}

func TestSendProducesGaplessSignedChain(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	owner := f.user("owner", "chef")
	anna := f.user("member", "anna")
	r := f.room(owner, "community")
	for i := 0; i < 10; i++ {
		who := owner
		if i%2 == 1 {
			who = anna
		}
		if _, err := f.svc.Send(ctx, who, r.RoomID, TypeMessage, msg(fmt.Sprintf("m%d", i)), fmt.Sprintf("t%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	evs, _, err := f.svc.Events(ctx, anna, r.RoomID, 0, 100)
	if err != nil || len(evs) != 11 {
		t.Fatalf("erwartet 11 Ereignisse, %d, %v", len(evs), err)
	}
	if err := events.VerifyChain(evs, 1, "", f.svc.PublicKey()); err != nil {
		t.Fatalf("Kette aus der Datenbank: %v", err)
	}
	if evs[2].Sender != "@anna:"+server || evs[1].Sender != "@chef:"+server {
		t.Errorf("Absender: %s %s", evs[1].Sender, evs[2].Sender)
	}
	if evs[1].DeviceID == evs[2].DeviceID || !strings.HasPrefix(evs[1].DeviceID, "D") || len(evs[1].DeviceID) != 17 {
		t.Errorf("device_id: %s %s", evs[1].DeviceID, evs[2].DeviceID)
	}
}

// T12: Dieselbe txn_id fünfmal, sequenziell und gleichzeitig, erzeugt genau ein Ereignis.
func TestIdempotencySequentialAndConcurrent(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	owner := f.user("owner", "chef")
	r := f.room(owner, "community")

	var first events.Event
	for i := 0; i < 5; i++ {
		ap, err := f.svc.Send(ctx, owner, r.RoomID, TypeMessage, msg("einmal"), "same")
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = ap.Event
			if ap.Duplicate {
				t.Fatal("erste Sendung ist kein Duplikat")
			}
		} else if !ap.Duplicate || ap.Event.EventID != first.EventID || ap.Event.Seq != first.Seq {
			t.Fatalf("Wiederholung %d: %+v", i, ap)
		}
	}
	// gleichzeitig
	var wg sync.WaitGroup
	ids := make(chan string, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ap, err := f.svc.Send(ctx, owner, r.RoomID, TypeMessage, msg("parallel"), "par")
			if err != nil {
				t.Error(err)
				return
			}
			ids <- ap.Event.EventID
		}()
	}
	wg.Wait()
	close(ids)
	seen := map[string]bool{}
	for id := range ids {
		seen[id] = true
	}
	if len(seen) != 1 {
		t.Errorf("20 gleichzeitige Sendungen mit derselben txn_id müssen ein Ereignis ergeben, %d verschiedene", len(seen))
	}
	evs, _, _ := f.svc.Events(ctx, owner, r.RoomID, 0, 100)
	if len(evs) != 3 { // room.created + "einmal" + "parallel"
		t.Errorf("erwartet 3 Ereignisse, %d", len(evs))
	}
	// gleiche txn_id, anderer Inhalt: abgelehnt, nichts gespeichert
	_, err := f.svc.Send(ctx, owner, r.RoomID, TypeMessage, msg("anders"), "same")
	var ie ErrInput
	if !errors.As(err, &ie) || ie.Code != "txn_conflict" {
		t.Errorf("gleiche txn_id mit anderem Inhalt: %v", err)
	}
	// dieselbe txn_id eines ANDEREN Kontos ist unabhängig
	anna := f.user("member", "anna")
	ap, err := f.svc.Send(ctx, anna, r.RoomID, TypeMessage, msg("einmal"), "same")
	if err != nil || ap.Duplicate {
		t.Errorf("txn_id gilt je Konto: %v %+v", err, ap)
	}
}

// T4 (Kern): Gleichzeitige Sendungen vieler Konten ergeben eine lückenlose seq ohne Doppelte.
func TestConcurrentSendsAreGapless(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	owner := f.user("owner", "chef")
	r := f.room(owner, "community")
	var users []Actor
	for i := 0; i < 5; i++ {
		users = append(users, f.user("member", fmt.Sprintf("user%d", i)))
	}
	const per = 20
	var wg sync.WaitGroup
	for ui, u := range users {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < per; i++ {
				if _, err := f.svc.Send(ctx, u, r.RoomID, TypeMessage, msg("x"), fmt.Sprintf("u%d-%d", ui, i)); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Wait()
	evs, _, err := f.svc.Events(ctx, owner, r.RoomID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	// 1 + 100 Ereignisse, in Seiten zu 100 gelesen
	more, _ := f.svc.EventsAfter(ctx, r, evs[len(evs)-1].Seq, 100)
	all := append(evs, more...)
	if len(all) != 1+len(users)*per {
		t.Fatalf("erwartet %d Ereignisse, %d", 1+len(users)*per, len(all))
	}
	if err := events.VerifyChain(all, 1, "", f.svc.PublicKey()); err != nil {
		t.Fatalf("Kette nach paralleler Last: %v", err)
	}
}

func TestPrivateRoomAccessAndMembership(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	owner := f.user("owner", "chef")
	anna := f.user("member", "anna")
	bob := f.user("member", "bob")
	r := f.room(owner, "private")

	// Ersteller ist Mitglied und darf senden
	if _, err := f.svc.Send(ctx, owner, r.RoomID, TypeMessage, msg("geheim"), "a"); err != nil {
		t.Fatal(err)
	}
	// Nicht-Mitglied: weder lesen noch senden, auch nicht auflisten
	var fb ErrForbidden
	if _, _, err := f.svc.Events(ctx, anna, r.RoomID, 0, 10); !errors.As(err, &fb) {
		t.Errorf("Lesen ohne Mitgliedschaft: %v", err)
	}
	if _, err := f.svc.Send(ctx, anna, r.RoomID, TypeMessage, msg("x"), "b"); !errors.As(err, &fb) {
		t.Errorf("Senden ohne Mitgliedschaft: %v", err)
	}
	if l, _ := f.svc.List(ctx, anna); len(l) != 0 {
		t.Errorf("privater Raum steht in der Liste eines Nicht-Mitglieds: %v", l)
	}
	// Ein Besitzer, der NICHT Mitglied ist, hat ebenfalls keinen Zugriff
	owner2 := f.user("owner", "chef2")
	if _, _, err := f.svc.Events(ctx, owner2, r.RoomID, 0, 10); !errors.As(err, &fb) {
		t.Errorf("Besitzer ohne Mitgliedschaft darf nicht lesen: %v", err)
	}
	// Mitglieder verwalten: nur Besitzer
	if err := f.svc.AddMember(ctx, anna, r.RoomID, "anna"); !errors.As(err, &fb) {
		t.Errorf("Mitglied darf nicht verwalten: %v", err)
	}
	if err := f.svc.AddMember(ctx, owner, r.RoomID, "gibtsnicht"); !errors.Is(err, ErrUnknown) {
		t.Errorf("unbekanntes Konto: %v", err)
	}
	if err := f.svc.AddMember(ctx, owner, r.RoomID, "ANNA "); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.AddMember(ctx, owner, r.RoomID, "anna"); err != nil {
		t.Errorf("doppeltes Hinzufügen ist harmlos: %v", err)
	}
	if _, err := f.svc.Send(ctx, anna, r.RoomID, TypeMessage, msg("hallo"), "c"); err != nil {
		t.Errorf("Mitglied darf senden: %v", err)
	}
	if l, _ := f.svc.List(ctx, anna); len(l) != 1 {
		t.Errorf("Mitglied sieht den Raum: %v", l)
	}
	if _, _, err := f.svc.Events(ctx, bob, r.RoomID, 0, 10); !errors.As(err, &fb) {
		t.Errorf("Bob ist kein Mitglied: %v", err)
	}
	// Entfernen wirkt sofort
	if err := f.svc.RemoveMember(ctx, owner, r.RoomID, "anna"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Send(ctx, anna, r.RoomID, TypeMessage, msg("noch da?"), "d"); !errors.As(err, &fb) {
		t.Errorf("entferntes Mitglied darf nicht mehr senden: %v", err)
	}
	// unbekannter Raum
	if _, _, err := f.svc.Events(ctx, anna, "!gibtsnicht:"+server, 0, 10); !errors.Is(err, ErrNotFound) {
		t.Errorf("unbekannter Raum: %v", err)
	}
	// Mitgliederliste gibt es nur bei privaten Räumen
	pub := f.room(owner, "community")
	if err := f.svc.AddMember(ctx, owner, pub.RoomID, "anna"); err == nil {
		t.Error("Community-Raum hat keine Mitgliederliste")
	}
}

func TestSendValidation(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	owner := f.user("owner", "chef")
	r := f.room(owner, "community")
	big := msg(strings.Repeat("a", MaxBodyBytes+1))
	cases := map[string]struct {
		typ string
		c   json.RawMessage
		txn string
	}{
		"fremder Typ":             {"room.created.v1", msg("x"), "t"},
		"Typ unbekannt":           {"chat.reaction.v1", msg("x"), "t"},
		"leerer Text":             {TypeMessage, msg(""), "t"},
		"nur Leerzeichen":         {TypeMessage, msg("  \n "), "t"},
		"zu lang":                 {TypeMessage, big, "t"},
		"fehlendes body":          {TypeMessage, json.RawMessage(`{}`), "t"},
		"zusätzliches Feld":       {TypeMessage, json.RawMessage(`{"body":"x","admin":true}`), "t"},
		"body keine Zeichenkette": {TypeMessage, json.RawMessage(`{"body":5}`), "t"},
		"Kommazahl im Inhalt":     {TypeMessage, json.RawMessage(`{"body":"x"}  `), ""},
		"NUL im Text":             {TypeMessage, json.RawMessage(`{"body":"a\u0000b"}`), "t"},
		"txn fehlt":               {TypeMessage, msg("x"), ""},
		"txn mit Leerzeichen":     {TypeMessage, msg("x"), "a b"},
		"txn zu lang":             {TypeMessage, msg("x"), strings.Repeat("a", 65)},
		"kein JSON":               {TypeMessage, json.RawMessage(`nope`), "t"},
	}
	for name, c := range cases {
		if _, err := f.svc.Send(ctx, owner, r.RoomID, c.typ, c.c, c.txn); err == nil {
			t.Errorf("%s: muss abgelehnt werden", name)
		}
	}
	// nichts davon hat eine seq verbraucht
	if n, _ := f.svc.LastSeq(ctx, r.RoomID); n != 1 {
		t.Errorf("abgelehnte Sendungen dürfen keine seq verbrauchen, last_seq = %d", n)
	}
	// Sonderzeichen im Text bleiben erhalten und die Kette ist trotzdem gültig
	text := "Zeile 1\n\tEingerückt \"zitiert\" \\ <script>alert(1)</script> ä 😀"
	ap, err := f.svc.Send(ctx, owner, r.RoomID, TypeMessage, msg(text), "ok")
	if err != nil {
		t.Fatal(err)
	}
	evs, _, _ := f.svc.Events(ctx, owner, r.RoomID, 0, 10)
	var back struct{ Body string }
	if err := json.Unmarshal(evs[len(evs)-1].Content, &back); err != nil || back.Body != text {
		t.Errorf("Text nach Rundlauf verändert: %q", back.Body)
	}
	if err := events.VerifyChain(evs, 1, "", f.svc.PublicKey()); err != nil {
		t.Error(err)
	}
	_ = ap
}

// Bricht ein Schreibvorgang NACH dem Anhängen des Ereignisses ab (Rollback), bleibt keine Spur und keine seq
// ist verbraucht: Die nächste Nachricht bekommt die Nummer, die der Abbruch freigelassen hat.
func TestAbortedAppendLeavesNoGapAndNoTrace(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	owner := f.user("owner", "chef")
	r := f.room(owner, "community")
	if _, err := f.svc.Send(ctx, owner, r.RoomID, TypeMessage, msg("eins"), "a"); err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 3; i++ {
		tx, err := f.db.Pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		room, _, err := f.svc.roomLookup(ctx, tx, r.RoomID, owner.UserID, true)
		if err != nil {
			t.Fatal(err)
		}
		canon, _ := events.Canonical(msg("wird zurückgerollt"))
		ev, err := f.svc.appendTx(ctx, tx, &room, owner, TypeMessage, events.EncClear, canon, meta{txn: fmt.Sprintf("abort%d", i)})
		if err != nil || ev.Seq != 3 {
			t.Fatalf("Anhängen im Abbruchfall: seq=%d err=%v", ev.Seq, err)
		}
		if err := tx.Rollback(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if n, _ := f.svc.LastSeq(ctx, r.RoomID); n != 2 {
		t.Errorf("nach drei Abbrüchen muss last_seq 2 sein, ist %d", n)
	}
	var count int
	if err := f.db.Pool.QueryRow(ctx, `SELECT count(*) FROM events WHERE txn_id LIKE 'abort%'`).Scan(&count); err != nil || count != 0 {
		t.Errorf("zurückgerollte Ereignisse dürfen nicht gespeichert sein: %d %v", count, err)
	}
	ap, err := f.svc.Send(ctx, owner, r.RoomID, TypeMessage, msg("zwei"), "b")
	if err != nil || ap.Event.Seq != 3 {
		t.Fatalf("nächste Nachricht: seq=%d err=%v", ap.Event.Seq, err)
	}
	evs, _, _ := f.svc.Events(ctx, owner, r.RoomID, 0, 10)
	if err := events.VerifyChain(evs, 1, "", f.svc.PublicKey()); err != nil || len(evs) != 3 { // room.created, eins, zwei
		t.Errorf("Kette nach Abbrüchen: %d Ereignisse, %v", len(evs), err)
	}
}

// Abgelehnte Eingaben verbrauchen keine seq.
func TestRejectedInputConsumesNoSeq(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	owner := f.user("owner", "chef")
	r := f.room(owner, "community")
	for i := 0; i < 5; i++ {
		_, _ = f.svc.Send(ctx, owner, r.RoomID, "chat.unknown.v1", msg("x"), fmt.Sprintf("x%d", i))
	}
	if _, err := f.svc.Send(ctx, owner, r.RoomID, TypeMessage, msg("nach Fehlern"), "good"); err != nil {
		t.Fatal(err)
	}
	evs, _, _ := f.svc.Events(ctx, owner, r.RoomID, 0, 10)
	if len(evs) != 2 || evs[1].Seq != 2 {
		t.Errorf("seq nach abgelehnten Versuchen: %+v", evs)
	}
}

func TestEventsPagingAndHistoryBackwards(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	owner := f.user("owner", "chef")
	r := f.room(owner, "community")
	for i := 0; i < 25; i++ {
		if _, err := f.svc.Send(ctx, owner, r.RoomID, TypeMessage, msg(fmt.Sprint(i)), fmt.Sprintf("p%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	// vorwärts in Seiten zu 10
	var all []events.Event
	after := int64(0)
	for {
		page, _, err := f.svc.Events(ctx, owner, r.RoomID, after, 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(page) == 0 {
			break
		}
		all = append(all, page...)
		after = page[len(page)-1].Seq
	}
	if len(all) != 26 || events.VerifyChain(all, 1, "", f.svc.PublicKey()) != nil {
		t.Fatalf("vorwärts: %d Ereignisse", len(all))
	}
	// rückwärts: jüngste 10, dann davor
	last, _, _ := f.svc.EventsBefore(ctx, owner, r.RoomID, 0, 10)
	if len(last) != 10 || last[0].Seq != 17 || last[9].Seq != 26 {
		t.Fatalf("jüngste: %d %d..%d", len(last), last[0].Seq, last[len(last)-1].Seq)
	}
	prev, _, _ := f.svc.EventsBefore(ctx, owner, r.RoomID, last[0].Seq, 10)
	if len(prev) != 10 || prev[9].Seq != 16 || prev[0].Seq != 7 {
		t.Fatalf("davor: %d %d..%d", len(prev), prev[0].Seq, prev[len(prev)-1].Seq)
	}
	if err := events.VerifyChain(prev, 7, all[5].EventID, f.svc.PublicKey()); err != nil {
		t.Errorf("rückwärts geladenes Stück: %v", err)
	}
	if first, _, _ := f.svc.EventsBefore(ctx, owner, r.RoomID, 1, 10); len(first) != 0 {
		t.Errorf("vor seq 1 gibt es nichts: %d", len(first))
	}
}

// Die Datenbank hindert selbst einen fehlerhaften Dienst daran, Lücken oder Doppelte zu schreiben.
func TestDatabaseRejectsDuplicateSeqAndEventID(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	owner := f.user("owner", "chef")
	r := f.room(owner, "community")
	_, err := f.db.Pool.Exec(ctx, `INSERT INTO events (room_pk, seq, event_id, sender_id, sender, device_id, type, content, content_hash, content_salt, enc, ts_ms, prev_hash, sig)
		SELECT room_pk, seq, 'anders', sender_id, sender, device_id, type, content, content_hash, content_salt, enc, ts_ms, prev_hash, sig FROM events LIMIT 1`)
	if !db.IsUniqueViolation(err) {
		t.Errorf("doppelte seq muss die Datenbank ablehnen: %v", err)
	}
	_, err = f.db.Pool.Exec(ctx, `INSERT INTO events (room_pk, seq, event_id, sender_id, sender, device_id, type, content, content_hash, content_salt, enc, ts_ms, prev_hash, sig)
		SELECT room_pk, 99, event_id, sender_id, sender, device_id, type, content, content_hash, content_salt, enc, ts_ms, prev_hash, sig FROM events LIMIT 1`)
	if !db.IsUniqueViolation(err) {
		t.Errorf("doppelte event_id muss die Datenbank ablehnen: %v", err)
	}
	// enc ist seit M2 S2 "clear" oder "mls" (Vertrag docs/entwicklung/m2-s2-vertrag.md); nur andere
	// Werte lehnt die Datenbank ab.
	if _, err = f.db.Pool.Exec(ctx, `UPDATE events SET enc = 'mls'`); err != nil {
		t.Errorf("enc = mls muss seit M2 S2 erlaubt sein: %v", err)
	}
	_, err = f.db.Pool.Exec(ctx, `UPDATE events SET enc = 'geheim'`)
	if !db.IsCheckViolation(err) {
		t.Errorf("enc ∉ {clear, mls} muss abgelehnt werden: %v", err)
	}
	// Ein geschwärztes Ereignis (kein Salz) muss leer sein; ein Inhalt ohne Salz ist unmöglich
	_, err = f.db.Pool.Exec(ctx, `UPDATE events SET content_salt = '' WHERE seq = 1`)
	if !db.IsCheckViolation(err) {
		t.Errorf("Salz entfernen, Inhalt behalten: muss die Datenbank ablehnen: %v", err)
	}
	_, err = f.db.Pool.Exec(ctx, `UPDATE events SET content_hash = 'zu kurz'`)
	if !db.IsCheckViolation(err) {
		t.Errorf("content_hash mit falschem Format: muss die Datenbank ablehnen: %v", err)
	}
	_, err = f.db.Pool.Exec(ctx, `UPDATE events SET content_salt = 'kein Salz'`)
	if !db.IsCheckViolation(err) {
		t.Errorf("content_salt mit falschem Format: muss die Datenbank ablehnen: %v", err)
	}
	_ = r
}

func TestHubNotifiesAndCancels(t *testing.T) {
	h := NewHub()
	ch, cancel := h.Subscribe()
	h.Notify()
	h.Notify() // zweiter Weckruf verschmilzt mit dem ersten
	select {
	case <-ch:
	case <-time.After(time.Second):
		t.Fatal("Weckruf fehlt")
	}
	select {
	case <-ch:
		t.Error("zwei Weckrufe sollen zu einem verschmelzen")
	default:
	}
	cancel()
	h.Notify()
	select {
	case <-ch:
		t.Error("nach cancel kein Weckruf mehr")
	default:
	}
}
