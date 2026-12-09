package rooms

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"openspeakeasy/internal/events"
)

func (f *fixture) say(a Actor, room string, body, txn string) events.Event {
	f.t.Helper()
	ap, err := f.svc.Send(context.Background(), a, room, TypeMessage, msg(body), txn)
	if err != nil {
		f.t.Fatal(err)
	}
	return ap.Event
}

func raw(m map[string]any) json.RawMessage { b, _ := json.Marshal(m); return b }

func (f *fixture) reply(a Actor, room, root, body, txn string) (Appended, error) {
	return f.svc.Send(context.Background(), a, room, TypeMessage, raw(map[string]any{"body": body, "thread_root": root}), txn)
}

func (f *fixture) edit(a Actor, room, target, body, txn string) (Appended, error) {
	return f.svc.Send(context.Background(), a, room, TypeEdit, raw(map[string]any{"target": target, "body": body}), txn)
}

func (f *fixture) del(a Actor, room, target, txn string) (Appended, error) {
	return f.svc.Send(context.Background(), a, room, TypeDelete, raw(map[string]any{"target": target}), txn)
}

func (f *fixture) all(a Actor, room string) []events.Event {
	f.t.Helper()
	evs, _, err := f.svc.Events(context.Background(), a, room, 0, 100)
	if err != nil {
		f.t.Fatal(err)
	}
	return evs
}

func code(err error) string {
	var ie ErrInput
	if errors.As(err, &ie) {
		return ie.Code
	}
	var fb ErrForbidden
	if errors.As(err, &fb) {
		return "forbidden:" + fb.Reason
	}
	if err == nil {
		return ""
	}
	return err.Error()
}

// T5: Fremde Nachrichten sind nicht änderbar und nicht löschbar, auch nicht für den Besitzer.
func TestOnlyAuthorMayEditOrDelete(t *testing.T) {
	f := newFixture(t)
	owner := f.user("owner", "chef")
	anna := f.user("member", "anna")
	bob := f.user("member", "bob")
	r := f.room(owner, "community")
	m := f.say(anna, r.RoomID, "Annas Nachricht", "a1")

	for name, who := range map[string]Actor{"Besitzer": owner, "anderes Mitglied": bob} {
		tag := fmt.Sprint(who.UserID)
		if _, err := f.edit(who, r.RoomID, m.EventID, "gehackt", "e-"+tag); code(err) != "forbidden:not_author" {
			t.Errorf("%s bearbeitet fremde Nachricht: %v", name, err)
		}
		if _, err := f.del(who, r.RoomID, m.EventID, "d-"+tag); code(err) != "forbidden:not_author" {
			t.Errorf("%s löscht fremde Nachricht: %v", name, err)
		}
	}
	// nichts hat sich verändert, nichts wurde geschrieben
	evs := f.all(owner, r.RoomID)
	if len(evs) != 2 || evs[1].Redacted() || !strings.Contains(string(evs[1].Content), "Annas Nachricht") {
		t.Errorf("Zustand nach verweigerten Zugriffen: %+v", evs)
	}
	// die Verfasserin darf
	if _, err := f.edit(anna, r.RoomID, m.EventID, "Annas Nachricht, verbessert", "e1"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.del(anna, r.RoomID, m.EventID, "d1"); err != nil {
		t.Fatal(err)
	}
}

// ADR 0005: Löschen entfernt den Inhalt wirklich, auch aus allen Bearbeitungen; die Kette bleibt gültig.
func TestDeleteReallyRemovesContentFromMessageAndEditsButKeepsChain(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	owner := f.user("owner", "chef")
	anna := f.user("member", "anna")
	r := f.room(owner, "community")

	f.say(owner, r.RoomID, "davor", "x0")
	secret := "AKIAIOSFODNN7EXAMPLE-geheimer-schluessel"
	m := f.say(anna, r.RoomID, "mein Zugang: "+secret, "a1")
	if _, err := f.edit(anna, r.RoomID, m.EventID, "doch lieber: "+secret+"2", "e1"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.edit(anna, r.RoomID, m.EventID, "und nochmal "+secret+"3", "e2"); err != nil {
		t.Fatal(err)
	}
	f.say(owner, r.RoomID, "danach", "x1")
	before := f.all(owner, r.RoomID)

	del, err := f.del(anna, r.RoomID, m.EventID, "d1")
	if err != nil {
		t.Fatal(err)
	}
	if del.Event.Type != TypeDelete || del.Event.Seq != 7 { // created, davor, Nachricht, 2 Bearbeitungen, danach, Löschung
		t.Fatalf("Löschereignis: %+v", del.Event)
	}
	after := f.all(owner, r.RoomID)
	if len(after) != len(before)+1 {
		t.Fatalf("Ereignisse: %d -> %d", len(before), len(after))
	}

	// 1. Über die Schnittstelle ist nichts mehr zu lesen, in keinem Ereignis
	for _, e := range after {
		if strings.Contains(string(e.Content), secret) || strings.Contains(e.ContentSalt+e.ContentHash, "AKIA") {
			t.Errorf("seq %d verrät noch etwas: %s", e.Seq, e.Content)
		}
	}
	// 2. Auch in der Datenbank selbst: nirgends in der Tabelle events steht der Text noch
	var n int
	if err := f.db.Pool.QueryRow(ctx, `SELECT count(*) FROM events WHERE content LIKE '%'||$1||'%'`, secret[:12]).Scan(&n); err != nil || n != 0 {
		t.Errorf("Text steht noch in der Datenbank: %d Zeilen, %v", n, err)
	}
	// 3. Genau Nachricht und Bearbeitungen sind geschwärzt, nichts sonst
	for _, e := range after {
		want := e.Seq == 3 || e.Seq == 4 || e.Seq == 5 // Nachricht und ihre beiden Bearbeitungen
		if e.Redacted() != want {
			t.Errorf("seq %d (%s): geschwärzt=%v, erwartet %v", e.Seq, e.Type, e.Redacted(), want)
		}
	}
	// 4. event_id, Signatur, Hash, Position und Verkettung sind unverändert
	for i := range before {
		b, a := before[i], after[i]
		if b.EventID != a.EventID || b.Sig != a.Sig || b.ContentHash != a.ContentHash || b.PrevHash != a.PrevHash || b.Seq != a.Seq || b.TS != a.TS {
			t.Errorf("seq %d: Kopfdaten haben sich beim Löschen verändert", b.Seq)
		}
	}
	// 5. Die Kette ist weiterhin gültig und lückenlos
	if err := events.VerifyChain(after, 1, "", f.svc.PublicKey()); err != nil {
		t.Fatalf("Kette nach dem Löschen: %v", err)
	}
	// 6. Auch rückwärts geladen und beim Einzelabruf (Wiederholung) kommt nichts zurück
	back, _, _ := f.svc.EventsBefore(ctx, owner, r.RoomID, 0, 100)
	for _, e := range back {
		if strings.Contains(string(e.Content), secret) {
			t.Errorf("rückwärts geladen verrät seq %d den Text", e.Seq)
		}
	}
	// 7. Zweites Löschen und Bearbeiten nach dem Löschen: 409, nichts passiert
	if _, err := f.del(anna, r.RoomID, m.EventID, "d2"); code(err) != "target_deleted" {
		t.Errorf("zweites Löschen: %v", err)
	}
	if _, err := f.edit(anna, r.RoomID, m.EventID, "Wiederbelebung", "e3"); code(err) != "target_deleted" {
		t.Errorf("Bearbeiten nach Löschen: %v", err)
	}
	if n, _ := f.svc.LastSeq(ctx, r.RoomID); n != 7 {
		t.Errorf("abgelehnte Änderungen dürfen nichts schreiben: last_seq=%d", n)
	}
	// 8. Das Löschereignis selbst enthält nur das Ziel, keinen Text
	if string(del.Event.Content) != `{"target":"`+m.EventID+`"}` {
		t.Errorf("Löschereignis: %s", del.Event.Content)
	}
}

// Ein Löschen darf Bearbeitungen und Nachrichten ANDERER nicht anfassen, auch nicht bei gleichem Ziel-Text.
func TestDeleteTouchesOnlyItsOwnTarget(t *testing.T) {
	f := newFixture(t)
	owner := f.user("owner", "chef")
	anna := f.user("member", "anna")
	r := f.room(owner, "community")
	a := f.say(anna, r.RoomID, "gleicher Text", "a1")
	b := f.say(anna, r.RoomID, "gleicher Text", "a2")
	if _, err := f.edit(anna, r.RoomID, b.EventID, "Bearbeitung von b", "e1"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.del(anna, r.RoomID, a.EventID, "d1"); err != nil {
		t.Fatal(err)
	}
	for _, e := range f.all(owner, r.RoomID) {
		switch e.EventID {
		case a.EventID:
			if !e.Redacted() {
				t.Error("a muss geschwärzt sein")
			}
		case b.EventID:
			if e.Redacted() {
				t.Error("b darf nicht geschwärzt sein")
			}
		default:
			if e.Type == TypeEdit && e.Redacted() {
				t.Error("Bearbeitung von b darf nicht geschwärzt sein")
			}
		}
	}
	// Löschen in einem anderen Raum trifft diesen nicht
	r2 := f.room(owner, "community")
	if _, err := f.del(anna, r2.RoomID, b.EventID, "d9"); code(err) != "target_not_found" {
		t.Errorf("Ziel aus anderem Raum: %v", err)
	}
}

func TestEditAndDeleteValidation(t *testing.T) {
	f := newFixture(t)
	owner := f.user("owner", "chef")
	r := f.room(owner, "community")
	m := f.say(owner, r.RoomID, "Text", "a1")
	created := f.all(owner, r.RoomID)[0] // room.created.v1

	cases := map[string]struct {
		typ  string
		c    map[string]any
		want string
	}{
		"Bearbeitung ohne target":         {TypeEdit, map[string]any{"body": "x"}, "invalid_content"},
		"Bearbeitung ohne Text":           {TypeEdit, map[string]any{"target": m.EventID}, "invalid_content"},
		"Bearbeitung mit leerem Text":     {TypeEdit, map[string]any{"target": m.EventID, "body": "  "}, "empty_body"},
		"Bearbeitung mit fremdem Feld":    {TypeEdit, map[string]any{"target": m.EventID, "body": "x", "thread_root": m.EventID}, "invalid_content"},
		"Bearbeitung target keine ID":     {TypeEdit, map[string]any{"target": "abc", "body": "x"}, "invalid_target"},
		"Bearbeitung unbekanntes Ziel":    {TypeEdit, map[string]any{"target": "$" + strings.Repeat("A", 43), "body": "x"}, "target_not_found"},
		"Bearbeitung des Raumereignisses": {TypeEdit, map[string]any{"target": created.EventID, "body": "x"}, "target_not_found"},
		"Löschung des Raumereignisses":    {TypeDelete, map[string]any{"target": created.EventID}, "target_not_found"},
		"Löschung ohne target":            {TypeDelete, map[string]any{}, "invalid_content"},
		"Löschung mit Text":               {TypeDelete, map[string]any{"target": m.EventID, "body": "x"}, "invalid_content"},
		"Löschung unbekanntes Ziel":       {TypeDelete, map[string]any{"target": "$" + strings.Repeat("B", 43)}, "target_not_found"},
	}
	i := 0
	for name, c := range cases {
		i++
		_, err := f.svc.Send(context.Background(), owner, r.RoomID, c.typ, raw(c.c), fmt.Sprintf("val%d", i))
		if code(err) != c.want {
			t.Errorf("%s: %q, erwartet %q", name, code(err), c.want)
		}
	}
	// Bearbeiten und Löschen eines Bearbeitungsereignisses selbst ist verboten (nur Textnachrichten)
	e, err := f.edit(owner, r.RoomID, m.EventID, "neu", "ed")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.edit(owner, r.RoomID, e.Event.EventID, "x", "ed2"); code(err) != "target_not_found" {
		t.Errorf("Bearbeitung einer Bearbeitung: %v", err)
	}
	if _, err := f.del(owner, r.RoomID, e.Event.EventID, "dd"); code(err) != "target_not_found" {
		t.Errorf("Löschung einer Bearbeitung: %v", err)
	}
	if n, _ := f.svc.LastSeq(context.Background(), r.RoomID); n != 3 { // created, Text, Bearbeitung
		t.Errorf("abgelehnte Eingaben haben geschrieben: last_seq=%d", n)
	}
}

func TestEditAndDeleteNeedWriteRightInRoom(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	owner := f.user("owner", "chef")
	anna := f.user("member", "anna")
	r := f.room(owner, "private")
	if err := f.svc.AddMember(ctx, owner, r.RoomID, "anna"); err != nil {
		t.Fatal(err)
	}
	m := f.say(anna, r.RoomID, "Annas Text", "a1")
	if err := f.svc.RemoveMember(ctx, owner, r.RoomID, "anna"); err != nil {
		t.Fatal(err)
	}
	// Anna ist Verfasserin, aber nicht mehr Mitglied: Sie ändert und löscht nichts mehr
	if _, err := f.edit(anna, r.RoomID, m.EventID, "x", "e1"); code(err) != "forbidden:not_member" {
		t.Errorf("Bearbeiten als entferntes Mitglied: %v", err)
	}
	if _, err := f.del(anna, r.RoomID, m.EventID, "d1"); code(err) != "forbidden:not_member" {
		t.Errorf("Löschen als entferntes Mitglied: %v", err)
	}
}

// Agenten S1-Nachtrag „agent-loeschen“: Der Mensch eines Agenten darf dessen Nachrichten löschen,
// aber nicht bearbeiten; ein fremder Mensch (auch der Besitzer des Servers) darf das nicht.
func TestOwnerOfAgentMayDeleteButNotEditAgentsMessage(t *testing.T) {
	f := newFixture(t)
	chef := f.user("owner", "chef")
	bot := f.agentOf(chef, "bot")
	r := f.room(chef, "community")
	m := f.say(bot, r.RoomID, "Testnachricht des Agenten", "a1")

	// Der Mensch (chef) darf die Nachricht seines Agenten NICHT bearbeiten.
	if _, err := f.edit(chef, r.RoomID, m.EventID, "gehackt", "e1"); code(err) != "forbidden:not_author" {
		t.Errorf("Mensch bearbeitet Nachricht seines Agenten: %v", err)
	}
	// Aber löschen darf er.
	if _, err := f.del(chef, r.RoomID, m.EventID, "d1"); err != nil {
		t.Fatalf("Mensch löscht Nachricht seines Agenten: %v", err)
	}
	evs := f.all(chef, r.RoomID)
	for _, e := range evs {
		if e.EventID == m.EventID && !e.Redacted() {
			t.Fatalf("Nachricht müsste gelöscht (geschwärzt) sein: %+v", e)
		}
	}
}

// Gegenprobe: Ein fremder Mensch und der Besitzer des Servers (ohne selbst der Mensch DIESES
// Agenten zu sein) dürfen die Agenten-Nachricht nicht löschen.
func TestForeignHumanAndServerOwnerCannotDeleteAgentsMessage(t *testing.T) {
	f := newFixture(t)
	chef := f.user("owner", "chef")
	anna := f.user("owner", "anna") // ein zweiter Besitzer des Servers, aber nicht der Mensch von bot
	bob := f.user("member", "bob")
	bot := f.agentOf(chef, "bot")
	r := f.room(chef, "community")
	m := f.say(bot, r.RoomID, "Testnachricht des Agenten", "a1")

	cases := map[string]Actor{"fremder-besitzer": anna, "fremdes-mitglied": bob}
	for name, who := range cases {
		if _, err := f.del(who, r.RoomID, m.EventID, "d-"+name); code(err) != "forbidden:not_author" {
			t.Errorf("%s löscht fremde Agenten-Nachricht: %v", name, err)
		}
	}
	// Nach den verweigerten Versuchen ist die Nachricht noch da.
	evs := f.all(chef, r.RoomID)
	found := false
	for _, e := range evs {
		if e.EventID == m.EventID {
			found = true
			if e.Redacted() {
				t.Fatalf("Nachricht dürfte nicht gelöscht sein: %+v", e)
			}
		}
	}
	if !found {
		t.Fatal("Nachricht fehlt")
	}
}

// Der Agent selbst darf seine eigene Nachricht weiterhin löschen (IsAuthor) — die neue Regel kommt
// zusätzlich zur bisherigen, nicht statt ihr.
func TestAgentMayStillDeleteOwnMessage(t *testing.T) {
	f := newFixture(t)
	chef := f.user("owner", "chef")
	bot := f.agentOf(chef, "bot")
	r := f.room(chef, "community")
	m := f.say(bot, r.RoomID, "eigene Nachricht", "a1")
	if _, err := f.del(bot, r.RoomID, m.EventID, "d1"); err != nil {
		t.Fatalf("Agent löscht eigene Nachricht: %v", err)
	}
}

// T12 für Bearbeiten und Löschen: Wiederholungsschutz auch hier; und nach dem Löschen bleibt die Wiederholung der
// ursprünglichen Sendung eine Wiederholung (der Inhalt ist nicht mehr vergleichbar).
func TestIdempotencyOfEditDeleteAndAfterDeletion(t *testing.T) {
	f := newFixture(t)
	owner := f.user("owner", "chef")
	r := f.room(owner, "community")
	m := f.say(owner, r.RoomID, "Original", "orig")
	e1, err := f.edit(owner, r.RoomID, m.EventID, "neu", "ed")
	if err != nil {
		t.Fatal(err)
	}
	e2, err := f.edit(owner, r.RoomID, m.EventID, "neu", "ed")
	if err != nil || !e2.Duplicate || e2.Event.EventID != e1.Event.EventID {
		t.Fatalf("Wiederholung der Bearbeitung: %v %+v", err, e2)
	}
	if _, err := f.edit(owner, r.RoomID, m.EventID, "etwas anderes", "ed"); code(err) != "txn_conflict" {
		t.Errorf("gleiche txn_id, anderer Inhalt: %v", err)
	}
	d1, err := f.del(owner, r.RoomID, m.EventID, "del")
	if err != nil {
		t.Fatal(err)
	}
	d2, err := f.del(owner, r.RoomID, m.EventID, "del")
	if err != nil || !d2.Duplicate || d2.Event.EventID != d1.Event.EventID {
		t.Fatalf("Wiederholung der Löschung: %v %+v", err, d2)
	}
	// Die ursprüngliche Sendung (jetzt geschwärzt) mit derselben txn_id erneut: Wiederholung, nicht Fehler, nichts wird wiederbelebt
	again, err := f.svc.Send(context.Background(), owner, r.RoomID, TypeMessage, msg("Original"), "orig")
	if err != nil || !again.Duplicate {
		t.Fatalf("Wiederholung nach Löschung: %v %+v", err, again)
	}
	if !again.Event.Redacted() || strings.Contains(string(again.Event.Content), "Original") {
		t.Errorf("Wiederholung darf den gelöschten Text nicht zurückbringen: %s", again.Event.Content)
	}
	// Auch mit ANDEREM Text lässt sich ein gelöschter Inhalt nicht prüfen; die Antwort verrät nichts
	other, err := f.svc.Send(context.Background(), owner, r.RoomID, TypeMessage, msg("ganz anders"), "orig")
	if err != nil || !other.Duplicate || strings.Contains(string(other.Event.Content), "ganz") {
		t.Errorf("gleiche txn_id nach Löschung, anderer Text: %v %+v", err, other)
	}
	// anderer Ereignistyp mit derselben txn_id bleibt ein Konflikt
	if _, err := f.edit(owner, r.RoomID, m.EventID, "x", "orig"); code(err) != "txn_conflict" {
		t.Errorf("gleiche txn_id, anderer Typ: %v", err)
	}
}

// T6: Fäden.
func TestThreadRepliesAndRules(t *testing.T) {
	f := newFixture(t)
	owner := f.user("owner", "chef")
	anna := f.user("member", "anna")
	r := f.room(owner, "community")
	root := f.say(owner, r.RoomID, "Frage", "q")

	ap, err := f.reply(anna, r.RoomID, root.EventID, "Antwort", "a1")
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		Body       string `json:"body"`
		ThreadRoot string `json:"thread_root"`
	}
	_ = json.Unmarshal(ap.Event.Content, &c)
	if c.ThreadRoot != root.EventID || c.Body != "Antwort" {
		t.Errorf("Inhalt der Antwort: %s", ap.Event.Content)
	}
	if ap.Event.ThreadRoot != root.EventID || ap.Event.Target != "" {
		t.Errorf("Hülle der Antwort: thread_root=%q target=%q", ap.Event.ThreadRoot, ap.Event.Target)
	}
	var col string
	if err := f.db.Pool.QueryRow(context.Background(), `SELECT thread_root FROM events WHERE event_id = $1`, ap.Event.EventID).Scan(&col); err != nil || col != root.EventID {
		t.Errorf("Spalte thread_root: %q %v", col, err)
	}
	// eine Antwort auf eine Antwort ist verboten (keine verschachtelten Fäden)
	if _, err := f.reply(owner, r.RoomID, ap.Event.EventID, "Antwort auf Antwort", "a2"); code(err) != "thread_root_is_reply" {
		t.Errorf("Antwort auf Antwort: %v", err)
	}
	// Ursprung muss vorhanden und eine Textnachricht sein
	created := f.all(owner, r.RoomID)[0]
	for name, id := range map[string]string{"unbekannt": "$" + strings.Repeat("Z", 43), "Raumereignis": created.EventID} {
		if _, err := f.reply(owner, r.RoomID, id, "x", "t-"+name); code(err) != "thread_root_not_found" {
			t.Errorf("Ursprung %s: %v", name, err)
		}
	}
	// Ursprung aus anderem Raum
	r2 := f.room(owner, "community")
	other := f.say(owner, r2.RoomID, "andere Frage", "q2")
	if _, err := f.reply(owner, r.RoomID, other.EventID, "x", "t-x"); code(err) != "thread_root_not_found" {
		t.Errorf("Ursprung aus anderem Raum: %v", err)
	}
	// ungültige Kennung
	if _, err := f.svc.Send(context.Background(), owner, r.RoomID, TypeMessage, raw(map[string]any{"body": "x", "thread_root": "abc"}), "t-y"); code(err) != "invalid_thread_root" {
		t.Errorf("ungültige thread_root: %v", err)
	}
	// Wird der Ursprung gelöscht, bleiben Antworten bestehen, neue Antworten sind nicht mehr möglich
	if _, err := f.del(owner, r.RoomID, root.EventID, "dq"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.reply(anna, r.RoomID, root.EventID, "zu spät", "a3"); code(err) != "thread_root_deleted" {
		t.Errorf("Antwort auf gelöschten Ursprung: %v", err)
	}
	var left int
	_ = f.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM events WHERE thread_root = $1 AND content_salt <> ''`, root.EventID).Scan(&left)
	if left != 1 {
		t.Errorf("die Antwort muss bestehen bleiben: %d", left)
	}
	evs := f.all(owner, r.RoomID)
	if err := events.VerifyChain(evs, 1, "", f.svc.PublicKey()); err != nil {
		t.Error(err)
	}
}

func TestThreadRepliesInPrivateRoomRespectMembership(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	owner := f.user("owner", "chef")
	anna := f.user("member", "anna")
	r := f.room(owner, "private")
	root := f.say(owner, r.RoomID, "intern", "q")
	if _, err := f.reply(anna, r.RoomID, root.EventID, "ich darf nicht", "a1"); code(err) != "forbidden:not_member" {
		t.Errorf("Antwort ohne Mitgliedschaft: %v", err)
	}
	_ = f.svc.AddMember(ctx, owner, r.RoomID, "anna")
	if _, err := f.reply(anna, r.RoomID, root.EventID, "jetzt schon", "a2"); err != nil {
		t.Errorf("Antwort als Mitglied: %v", err)
	}
}

// Gleichzeitiges Löschen und Bearbeiten derselben Nachricht: Am Ende ist sie gelöscht, die Kette stimmt,
// und keine Bearbeitung hat den Text wiederbelebt.
func TestConcurrentEditAndDeleteEndsDeleted(t *testing.T) {
	f := newFixture(t)
	owner := f.user("owner", "chef")
	r := f.room(owner, "community")
	m := f.say(owner, r.RoomID, "ZUGANGSDATEN-123", "q")
	done := make(chan struct{})
	for i := 0; i < 8; i++ {
		go func() {
			_, _ = f.edit(owner, r.RoomID, m.EventID, fmt.Sprintf("ZUGANGSDATEN-%d", 200+i), fmt.Sprintf("e%d", i))
			done <- struct{}{}
		}()
	}
	go func() {
		_, _ = f.del(owner, r.RoomID, m.EventID, "del")
		done <- struct{}{}
	}()
	for i := 0; i < 9; i++ {
		<-done
	}
	evs := f.all(owner, r.RoomID)
	if err := events.VerifyChain(evs, 1, "", f.svc.PublicKey()); err != nil {
		t.Fatal(err)
	}
	for _, e := range evs {
		if strings.Contains(string(e.Content), "ZUGANGSDATEN") {
			t.Errorf("seq %d enthält nach dem Löschen noch Text: %s", e.Seq, e.Content)
		}
	}
	var n int
	_ = f.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM events WHERE content LIKE '%ZUGANGSDATEN%'`).Scan(&n)
	if n != 0 {
		t.Errorf("in der Datenbank steht der Text noch in %d Zeilen", n)
	}
}

// Struktur bleibt beim Löschen: Eine gelöschte Antwort gehört weiter zu ihrem Faden, ein Löschereignis weiter
// zu seinem Ziel. Nur der Text verschwindet (ADR 0005).
func TestDeleteKeepsStructureThreadRootAndTarget(t *testing.T) {
	f := newFixture(t)
	owner := f.user("owner", "chef")
	anna := f.user("member", "anna")
	r := f.room(owner, "community")
	root := f.say(owner, r.RoomID, "Frage", "q")
	rep, _ := f.reply(anna, r.RoomID, root.EventID, "GEHEIMES PASSWORT hunter2", "a1")
	ed, _ := f.edit(anna, r.RoomID, rep.Event.EventID, "GEHEIMES PASSWORT hunter3", "e1")
	del, err := f.del(anna, r.RoomID, rep.Event.EventID, "d1")
	if err != nil {
		t.Fatal(err)
	}
	if ed.Event.Target != rep.Event.EventID || del.Event.Target != rep.Event.EventID {
		t.Errorf("target in der Hülle: %q %q", ed.Event.Target, del.Event.Target)
	}
	got := f.all(owner, r.RoomID)
	for _, e := range got {
		if strings.Contains(string(e.Content), "hunter") {
			t.Errorf("seq %d verrät noch Text", e.Seq)
		}
		if e.EventID == rep.Event.EventID {
			if !e.Redacted() || e.ThreadRoot != root.EventID {
				t.Errorf("gelöschte Antwort: geschwärzt=%v thread_root=%q (soll bleiben)", e.Redacted(), e.ThreadRoot)
			}
		}
		if e.EventID == ed.Event.EventID && (!e.Redacted() || e.Target != rep.Event.EventID) {
			t.Errorf("gelöschte Bearbeitung: geschwärzt=%v target=%q (soll bleiben)", e.Redacted(), e.Target)
		}
	}
	if err := events.VerifyChain(got, 1, "", f.svc.PublicKey()); err != nil {
		t.Fatal(err)
	}
	// Manipulation der Struktur fällt auf: Wer eine Antwort aus ihrem Faden nimmt, bricht die Signatur
	forged := append([]events.Event{}, got...)
	for i := range forged {
		if forged[i].EventID == rep.Event.EventID {
			forged[i].ThreadRoot = ""
		}
	}
	if events.VerifyChain(forged, 1, "", f.svc.PublicKey()) == nil {
		t.Error("Änderung von thread_root muss auffallen")
	}
	// Nur eines von beiden: Antwort und Ziel gleichzeitig ist ausgeschlossen (die Datenbank erzwingt es)
	_, err = f.db.Pool.Exec(context.Background(), `UPDATE events SET target = thread_root, thread_root = thread_root WHERE event_id = $1`, rep.Event.EventID)
	if err == nil {
		t.Error("thread_root und target zugleich muss die Datenbank ablehnen")
	}
}
