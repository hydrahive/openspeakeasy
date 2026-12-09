package rooms

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"openspeakeasy/internal/accounts"
	"openspeakeasy/internal/rights"
)

func (f *fixture) listOf(a Actor) map[string]Room {
	f.t.Helper()
	list, err := f.svc.List(context.Background(), a)
	if err != nil {
		f.t.Fatal(err)
	}
	out := map[string]Room{}
	for _, r := range list {
		out[r.RoomID] = r
	}
	return out
}

func (f *fixture) openDM(a Actor, with string) (Room, bool) {
	f.t.Helper()
	r, created, err := f.svc.OpenDM(context.Background(), a, with, false)
	if err != nil {
		f.t.Fatalf("OpenDM(%s): %v", with, err)
	}
	return r, created
}

func (f *fixture) mark(a Actor, room string, seq int64) int64 {
	f.t.Helper()
	m, err := f.svc.MarkRead(context.Background(), a, room, seq)
	if err != nil {
		f.t.Fatal(err)
	}
	return m
}

func (f *fixture) sayMention(a Actor, room, body string, mentions []string, txn string) error {
	_, err := f.svc.Send(context.Background(), a, room, TypeMessage, raw(map[string]any{"body": body, "mentions": mentions}), txn)
	return err
}

// ---- Direktnachrichten ----

func TestDMIsOnePrivateRoomPerPairInEitherDirection(t *testing.T) {
	f := newFixture(t)
	anna := f.user(accounts.RoleMember, "anna")
	bob := f.user(accounts.RoleMember, "bob")
	f.user(accounts.RoleMember, "cleo")

	r1, created1 := f.openDM(anna, "bob")
	r2, created2 := f.openDM(bob, "anna")
	r3, created3 := f.openDM(anna, "BOB")
	if !created1 || created2 || created3 {
		t.Fatalf("nur das erste Öffnen legt an: %v %v %v", created1, created2, created3)
	}
	if r1.RoomID != r2.RoomID || r1.RoomID != r3.RoomID {
		t.Fatalf("ein Paar, ein Raum: %s %s %s", r1.RoomID, r2.RoomID, r3.RoomID)
	}
	if r1.Kind != rights.KindDM || r1.Visibility != rights.VisPrivate {
		t.Fatalf("Art/Sichtbarkeit: %s/%s", r1.Kind, r1.Visibility)
	}
	if r1.Peer == nil || r1.Peer.Username != "bob" || r2.Peer == nil || r2.Peer.Username != "anna" {
		t.Fatalf("das andere Konto: %+v / %+v", r1.Peer, r2.Peer)
	}
	// Ein anderes Paar bekommt einen anderen Raum
	r4, created4 := f.openDM(anna, "cleo")
	if !created4 || r4.RoomID == r1.RoomID {
		t.Fatal("anna/cleo ist ein eigener Raum")
	}
	// Der erste Eintrag ist wie bei jedem Raum room.created
	evs := f.all(anna, r1.RoomID)
	if len(evs) != 1 || evs[0].Type != TypeRoomCreated {
		t.Fatalf("Ereignisse: %+v", evs)
	}
}

func TestDMConcurrentOpenCreatesExactlyOneRoom(t *testing.T) {
	f := newFixture(t)
	anna := f.user(accounts.RoleMember, "anna")
	bob := f.user(accounts.RoleMember, "bob")
	var wg sync.WaitGroup
	ids := make([]string, 20)
	created := make([]bool, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			a, other := anna, "bob"
			if i%2 == 1 {
				a, other = bob, "anna"
			}
			r, c, err := f.svc.OpenDM(context.Background(), a, other, false)
			if err != nil {
				t.Errorf("OpenDM %d: %v", i, err)
				return
			}
			ids[i], created[i] = r.RoomID, c
		}(i)
	}
	wg.Wait()
	n := 0
	for i := range ids {
		if ids[i] != ids[0] {
			t.Fatalf("verschiedene Räume: %v", ids)
		}
		if created[i] {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("genau ein Aufruf legt an, es waren %d", n)
	}
	var cnt int
	if err := f.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM rooms WHERE kind = 'dm'`).Scan(&cnt); err != nil || cnt != 1 {
		t.Fatalf("Räume in der Datenbank: %d %v", cnt, err)
	}
}

func TestDMNobodyElseCanReadOrWrite_NotEvenTheOwner(t *testing.T) {
	f := newFixture(t)
	chef := f.user(accounts.RoleOwner, "chef")
	anna := f.user(accounts.RoleMember, "anna")
	bob := f.user(accounts.RoleMember, "bob")
	cleo := f.user(accounts.RoleMember, "cleo")
	dm, _ := f.openDM(anna, "bob")
	f.say(anna, dm.RoomID, "geheim", "t1")

	for name, who := range map[string]Actor{"Besitzer": chef, "Dritte": cleo} {
		if _, _, err := f.svc.Events(context.Background(), who, dm.RoomID, 0, 10); code(err) != "forbidden:not_member" {
			t.Errorf("%s liest: %v", name, err)
		}
		if _, err := f.svc.Send(context.Background(), who, dm.RoomID, TypeMessage, msg("x"), "tx"); code(err) != "forbidden:not_member" {
			t.Errorf("%s schreibt: %v", name, err)
		}
		if _, ok := f.listOf(who)[dm.RoomID]; ok {
			t.Errorf("%s sieht die Direktnachricht in der Liste", name)
		}
		if _, err := f.svc.MarkRead(context.Background(), who, dm.RoomID, 1); code(err) != "forbidden:not_member" {
			t.Errorf("%s setzt Lesemarke: %v", name, err)
		}
	}
	// Teilnehmer können lesen und schreiben
	for _, who := range []Actor{anna, bob} {
		if _, ok := f.listOf(who)[dm.RoomID]; !ok {
			t.Error("Teilnehmer sieht die Direktnachricht nicht")
		}
	}
	// Mitglieder lassen sich nicht ändern, auch vom Besitzer nicht
	if err := f.svc.AddMember(context.Background(), chef, dm.RoomID, "cleo"); code(err) != "forbidden:dm_fixed" {
		t.Errorf("Besitzer trägt in Direktnachricht ein: %v", err)
	}
	if err := f.svc.RemoveMember(context.Background(), chef, dm.RoomID, "bob"); code(err) != "forbidden:dm_fixed" {
		t.Errorf("Besitzer entfernt aus Direktnachricht: %v", err)
	}
	// Und die Fähigkeit sagt es dem Client
	if f.listOf(anna)[dm.RoomID].Member != true || Capabilities(anna, f.listOf(anna)[dm.RoomID])["room.manage"] {
		t.Error("Teilnehmer darf nicht verwalten")
	}
}

func TestDMErrors(t *testing.T) {
	f := newFixture(t)
	anna := f.user(accounts.RoleMember, "anna")
	if _, _, err := f.svc.OpenDM(context.Background(), anna, "anna", false); code(err) != "dm_with_self" {
		t.Errorf("mit sich selbst: %v", err)
	}
	if _, _, err := f.svc.OpenDM(context.Background(), anna, "niemand", false); err != ErrUnknown {
		t.Errorf("unbekanntes Konto: %v", err)
	}
	// Ein abgeschaltetes Konto ist wie unbekannt
	f.user(accounts.RoleMember, "bob")
	if _, err := f.db.Pool.Exec(context.Background(), `UPDATE users SET disabled_at = now() WHERE username = 'bob'`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.OpenDM(context.Background(), anna, "bob", false); err != ErrUnknown {
		t.Errorf("abgeschaltetes Konto: %v", err)
	}
}

func TestDMDatabaseRefusesBadShapes(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	// kind dm ohne Schlüssel, Schlüssel ohne dm, dm als offener Raum: alles verboten
	for name, q := range map[string]string{
		"dm ohne Schlüssel": `INSERT INTO rooms (room_id, name, visibility, kind) VALUES ('!a:x', 'n', 'private', 'dm')`,
		"Schlüssel ohne dm": `INSERT INTO rooms (room_id, name, visibility, kind, dm_key) VALUES ('!b:x', 'n', 'private', 'room', '1:2')`,
		"dm offen":          `INSERT INTO rooms (room_id, name, visibility, kind, dm_key) VALUES ('!c:x', 'n', 'community', 'dm', '1:2')`,
		"unbekannte Art":    `INSERT INTO rooms (room_id, name, visibility, kind) VALUES ('!d:x', 'n', 'private', 'chat')`,
	} {
		if _, err := f.db.Pool.Exec(ctx, q); err == nil {
			t.Errorf("%s: die Datenbank hat es angenommen", name)
		}
	}
	// derselbe Schlüssel zweimal
	if _, err := f.db.Pool.Exec(ctx, `INSERT INTO rooms (room_id, name, visibility, kind, dm_key) VALUES ('!e:x', 'n', 'private', 'dm', '1:2')`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Pool.Exec(ctx, `INSERT INTO rooms (room_id, name, visibility, kind, dm_key) VALUES ('!f:x', 'n', 'private', 'dm', '1:2')`); err == nil {
		t.Error("zweiter Raum für dasselbe Paar angenommen")
	}
}

// ---- Kontensuche ----

func TestListUsersSearchAndRoomFilter(t *testing.T) {
	f := newFixture(t)
	chef := f.user(accounts.RoleOwner, "chef")
	anna := f.user(accounts.RoleMember, "anna")
	f.user(accounts.RoleMember, "anton")
	bob := f.user(accounts.RoleMember, "bob")
	ctx := context.Background()
	names := func(h []UserHit) []string {
		var o []string
		for _, x := range h {
			o = append(o, x.Username)
		}
		return o
	}

	hits, err := f.svc.ListUsers(ctx, anna, "an", "")
	if err != nil || len(hits) != 1 || hits[0].Username != "anton" {
		t.Fatalf("Suche 'an' (ohne das eigene Konto): %v %v", names(hits), err)
	}
	if hits[0].ID != "@anton:"+server {
		t.Errorf("Kennung: %s", hits[0].ID)
	}
	all, _ := f.svc.ListUsers(ctx, anna, "", "")
	if len(all) != 3 {
		t.Errorf("leere Suche liefert alle anderen: %v", names(all))
	}
	// Sonderzeichen sind keine Muster
	for _, q := range []string{"%", "_", `\`, "a%", "an_on"} {
		h, err := f.svc.ListUsers(ctx, anna, q, "")
		if err != nil || len(h) != 0 {
			t.Errorf("Suche %q darf nichts finden: %v %v", q, names(h), err)
		}
	}
	// Anzeigename (Teilstück, ohne Beachtung der Schreibweise)
	h, _ := f.svc.ListUsers(ctx, anna, "TON", "")
	if len(h) != 1 || h[0].Username != "anton" {
		t.Errorf("Anzeigename: %v", names(h))
	}
	// Raumfilter: im privaten Raum nur Mitglieder
	priv, _ := f.svc.CreateRoom(ctx, chef, "Geheim", rights.VisPrivate, "", false)
	if err := f.svc.AddMember(ctx, chef, priv.RoomID, "bob"); err != nil {
		t.Fatal(err)
	}
	h, err = f.svc.ListUsers(ctx, chef, "", priv.RoomID)
	if err != nil || len(h) != 1 || h[0].Username != "bob" {
		t.Errorf("privater Raum: %v %v", names(h), err)
	}
	// Wer den Raum nicht lesen darf, bekommt nichts
	if _, err := f.svc.ListUsers(ctx, anna, "", priv.RoomID); code(err) != "forbidden:not_member" {
		t.Errorf("Nicht-Mitglied fragt: %v", err)
	}
	if _, err := f.svc.ListUsers(ctx, anna, "", "!gibtsnicht:"+server); err != ErrNotFound {
		t.Errorf("unbekannter Raum: %v", err)
	}
	// offener Raum: alle
	pub, _ := f.svc.CreateRoom(ctx, chef, "Offen", rights.VisCommunity, "", false)
	h, _ = f.svc.ListUsers(ctx, bob, "", pub.RoomID)
	if len(h) != 3 {
		t.Errorf("offener Raum: %v", names(h))
	}
	// Abgeschaltete Konten erscheinen nicht
	if _, err := f.db.Pool.Exec(ctx, `UPDATE users SET disabled_at = now() WHERE username = 'anton'`); err != nil {
		t.Fatal(err)
	}
	h, _ = f.svc.ListUsers(ctx, anna, "an", "")
	if len(h) != 0 {
		t.Errorf("abgeschaltetes Konto in der Suche: %v", names(h))
	}
}

func TestListUsersIsCappedAt20(t *testing.T) {
	f := newFixture(t)
	me := f.user(accounts.RoleMember, "ich")
	for i := 0; i < 25; i++ {
		f.user(accounts.RoleMember, "nutzer"+string(rune('a'+i)))
	}
	h, err := f.svc.ListUsers(context.Background(), me, "nutzer", "")
	if err != nil || len(h) != MaxUserList {
		t.Fatalf("erwartet %d, bekam %d (%v)", MaxUserList, len(h), err)
	}
}

// ---- Ungelesen und Lesemarken ----

func TestUnreadCountsOthersMessagesOnly_AndMarkRead(t *testing.T) {
	f := newFixture(t)
	chef := f.user(accounts.RoleOwner, "chef")
	anna := f.user(accounts.RoleMember, "anna")
	room := f.room(chef, rights.VisCommunity)

	f.say(chef, room.RoomID, "eins", "a")
	f.say(chef, room.RoomID, "zwei", "b")
	f.say(anna, room.RoomID, "eigene", "c")

	if got := f.listOf(anna)[room.RoomID]; got.Unread != 2 || got.Mentions != 0 {
		t.Fatalf("anna: ungelesen %d, Erwähnungen %d (erwartet 2/0)", got.Unread, got.Mentions)
	}
	if got := f.listOf(chef)[room.RoomID]; got.Unread != 1 {
		t.Fatalf("chef sieht Annas Nachricht als ungelesen: %d (erwartet 1)", got.Unread)
	}
	// bis zur ersten gelesen
	evs := f.all(anna, room.RoomID)
	var first int64
	for _, e := range evs {
		if e.Type == TypeMessage {
			first = e.Seq
			break
		}
	}
	f.mark(anna, room.RoomID, first)
	if got := f.listOf(anna)[room.RoomID].Unread; got != 1 {
		t.Fatalf("nach Lesemarke auf die erste: %d (erwartet 1)", got)
	}
	// alles gelesen
	if m := f.mark(anna, room.RoomID, room.LastSeq+100); m <= first {
		t.Fatalf("Marke: %d", m)
	}
	if got := f.listOf(anna)[room.RoomID].Unread; got != 0 {
		t.Fatalf("alles gelesen, ungelesen = %d", got)
	}
	// neue Nachricht zählt wieder
	f.say(chef, room.RoomID, "drei", "d")
	if got := f.listOf(anna)[room.RoomID].Unread; got != 1 {
		t.Fatalf("nach neuer Nachricht: %d", got)
	}
}

func TestReadMarkOnlyMovesForwardAndIsClamped(t *testing.T) {
	f := newFixture(t)
	chef := f.user(accounts.RoleOwner, "chef")
	anna := f.user(accounts.RoleMember, "anna")
	room := f.room(chef, rights.VisCommunity)
	for i := 0; i < 5; i++ {
		f.say(chef, room.RoomID, "m", "t"+string(rune('a'+i)))
	}
	last, _ := f.svc.LastSeq(context.Background(), room.RoomID)
	if m := f.mark(anna, room.RoomID, 4); m != 4 {
		t.Fatalf("Marke 4: %d", m)
	}
	if m := f.mark(anna, room.RoomID, 2); m != 4 {
		t.Fatalf("ein alter Stand darf die Marke nicht zurücksetzen: %d", m)
	}
	if m := f.mark(anna, room.RoomID, 0); m != 4 {
		t.Fatalf("0 setzt nicht zurück: %d", m)
	}
	if m := f.mark(anna, room.RoomID, 1_000_000); m != last {
		t.Fatalf("hinter dem Ende wird gekürzt: %d (Ende %d)", m, last)
	}
	if _, err := f.svc.MarkRead(context.Background(), anna, room.RoomID, -1); code(err) != "invalid_seq" {
		t.Errorf("negativ: %v", err)
	}
	// Die Marke gehört dem Konto: die des Besitzers bleibt unberührt
	if got := f.listOf(chef)[room.RoomID].Unread; got != 0 {
		t.Errorf("chef: %d", got)
	}
}

func TestUnreadIgnoresDeletedMessagesEditsAndSystemEvents(t *testing.T) {
	f := newFixture(t)
	chef := f.user(accounts.RoleOwner, "chef")
	anna := f.user(accounts.RoleMember, "anna")
	room := f.room(chef, rights.VisCommunity)
	m1 := f.say(chef, room.RoomID, "bleibt", "a")
	m2 := f.say(chef, room.RoomID, "wird gelöscht", "b")
	root := f.say(chef, room.RoomID, "faden", "c")
	if _, err := f.edit(chef, room.RoomID, m1.EventID, "bearbeitet", "e1"); err != nil {
		t.Fatal(err)
	}
	if got := f.listOf(anna)[room.RoomID].Unread; got != 3 {
		t.Fatalf("Bearbeitung und room.created zählen nicht: %d (erwartet 3)", got)
	}
	if _, err := f.del(chef, room.RoomID, m2.EventID, "d1"); err != nil {
		t.Fatal(err)
	}
	if got := f.listOf(anna)[room.RoomID].Unread; got != 2 {
		t.Fatalf("gelöschte Nachricht zählt nicht mehr: %d (erwartet 2)", got)
	}
	// Antworten im Faden zählen als ungelesene Nachricht des Raums (der Zähler gehört zum Raum)
	if _, err := f.reply(chef, room.RoomID, root.EventID, "antwort", "r1"); err != nil {
		t.Fatal(err)
	}
	if got := f.listOf(anna)[room.RoomID].Unread; got != 3 {
		t.Fatalf("Antwort im Faden: %d (erwartet 3)", got)
	}
}

func TestUnreadStartsAtJoiningNotAtBeginningOfTime(t *testing.T) {
	f := newFixture(t)
	chef := f.user(accounts.RoleOwner, "chef")
	ctx := context.Background()
	// Verlauf, bevor es das Konto gibt
	pub := f.room(chef, rights.VisCommunity)
	for i := 0; i < 4; i++ {
		f.say(chef, pub.RoomID, "alt", "alt"+string(rune('a'+i)))
	}
	time.Sleep(10 * time.Millisecond) // offene Räume vergleichen auf die Millisekunde
	late := f.user(accounts.RoleMember, "spaet")
	time.Sleep(10 * time.Millisecond)
	if got := f.listOf(late)[pub.RoomID].Unread; got != 0 {
		t.Fatalf("ein neues Konto beginnt nicht mit %d ungelesenen Nachrichten", got)
	}
	f.say(chef, pub.RoomID, "neu", "neu1")
	if got := f.listOf(late)[pub.RoomID].Unread; got != 1 {
		t.Fatalf("nach dem Beitritt: %d (erwartet 1)", got)
	}
	// Privater Raum: Nachrichten vor der Aufnahme zählen nicht
	priv, err := f.svc.CreateRoom(ctx, chef, "Geheim", rights.VisPrivate, "", false)
	if err != nil {
		t.Fatal(err)
	}
	f.say(chef, priv.RoomID, "vorher", "p1")
	if err := f.svc.AddMember(ctx, chef, priv.RoomID, "spaet"); err != nil {
		t.Fatal(err)
	}
	if got := f.listOf(late)[priv.RoomID].Unread; got != 0 {
		t.Fatalf("Nachrichten vor der Aufnahme zählen nicht: %d", got)
	}
	f.say(chef, priv.RoomID, "nachher", "p2")
	if got := f.listOf(late)[priv.RoomID].Unread; got != 1 {
		t.Fatalf("nach der Aufnahme: %d (erwartet 1)", got)
	}
}

func TestUnreadInDMAndPeerShowsInList(t *testing.T) {
	f := newFixture(t)
	anna := f.user(accounts.RoleMember, "anna")
	bob := f.user(accounts.RoleMember, "bob")
	dm, _ := f.openDM(anna, "bob")
	// bob sieht die neue Unterhaltung auch ohne Nachricht, mit dem anderen Konto als Gegenüber
	got, ok := f.listOf(bob)[dm.RoomID]
	if !ok || got.Peer == nil || got.Peer.Username != "anna" || got.Kind != rights.KindDM || got.Unread != 0 {
		t.Fatalf("bob sieht: %+v %v", got, ok)
	}
	f.say(anna, dm.RoomID, "hallo bob", "h1")
	f.say(anna, dm.RoomID, "noch da?", "h2")
	if got := f.listOf(bob)[dm.RoomID].Unread; got != 2 {
		t.Fatalf("bob: %d (erwartet 2)", got)
	}
	if got := f.listOf(anna)[dm.RoomID].Unread; got != 0 {
		t.Fatalf("anna liest ihre eigenen Nachrichten nicht als neu: %d", got)
	}
}

// ---- Erwähnungen ----

func TestMentionsCountPerPersonAndSelfMentionDoesNot(t *testing.T) {
	f := newFixture(t)
	chef := f.user(accounts.RoleOwner, "chef")
	anna := f.user(accounts.RoleMember, "anna")
	bob := f.user(accounts.RoleMember, "bob")
	room := f.room(chef, rights.VisCommunity)

	if err := f.sayMention(chef, room.RoomID, "hallo @anna", []string{"@anna:" + server}, "m1"); err != nil {
		t.Fatal(err)
	}
	f.say(chef, room.RoomID, "ohne Erwähnung", "m2")
	if err := f.sayMention(chef, room.RoomID, "@anna und @bob", []string{"@anna:" + server, "@bob:" + server}, "m3"); err != nil {
		t.Fatal(err)
	}
	a := f.listOf(anna)[room.RoomID]
	if a.Unread != 3 || a.Mentions != 2 {
		t.Fatalf("anna: ungelesen %d, Erwähnungen %d (erwartet 3/2)", a.Unread, a.Mentions)
	}
	if b := f.listOf(bob)[room.RoomID]; b.Unread != 3 || b.Mentions != 1 {
		t.Fatalf("bob: ungelesen %d, Erwähnungen %d (erwartet 3/1)", b.Unread, b.Mentions)
	}
	if c := f.listOf(chef)[room.RoomID]; c.Mentions != 0 {
		t.Fatalf("chef wurde nicht erwähnt: %d", c.Mentions)
	}
	// Wer sich selbst erwähnt, bekommt keine Zahl (und keinen Fehler)
	if err := f.sayMention(anna, room.RoomID, "ich @anna", []string{"@anna:" + server}, "s1"); err != nil {
		t.Fatal(err)
	}
	if got := f.listOf(anna)[room.RoomID].Mentions; got != 2 {
		t.Fatalf("Selbsterwähnung zählt: %d", got)
	}
	// Die Selbsterwähnung wird gar nicht erst gespeichert
	var own int
	if err := f.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM event_mentions em JOIN users u ON u.id = em.user_id WHERE u.username = 'anna' AND em.seq = (SELECT max(seq) FROM events)`).Scan(&own); err != nil || own != 0 {
		t.Fatalf("gespeicherte Selbsterwähnungen: %d %v", own, err)
	}
	// Lesen setzt beide Zähler zurück
	f.mark(anna, room.RoomID, 1000)
	if a := f.listOf(anna)[room.RoomID]; a.Unread != 0 || a.Mentions != 0 {
		t.Fatalf("nach dem Lesen: %d/%d", a.Unread, a.Mentions)
	}
}

func TestMentionValidation(t *testing.T) {
	f := newFixture(t)
	chef := f.user(accounts.RoleOwner, "chef")
	f.user(accounts.RoleMember, "anna")
	f.user(accounts.RoleMember, "bob")
	room := f.room(chef, rights.VisCommunity)
	priv, _ := f.svc.CreateRoom(context.Background(), chef, "Geheim", rights.VisPrivate, "", false)

	many := make([]string, 0, MaxMentions+1)
	for i := 0; i <= MaxMentions; i++ {
		many = append(many, "@anna:"+server)
	}
	cases := []struct {
		name, room, body string
		m                []string
		want             string
	}{
		{"ohne @name im Text", room.RoomID, "hallo", []string{"@anna:" + server}, "mention_not_in_body"},
		{"falsche Form", room.RoomID, "@anna", []string{"anna"}, "invalid_mentions"},
		{"Großbuchstaben", room.RoomID, "@Anna", []string{"@Anna:" + server}, "invalid_mentions"},
		{"doppelt", room.RoomID, "@anna", []string{"@anna:" + server, "@anna:" + server}, "invalid_mentions"},
		{"zu viele", room.RoomID, "@anna", many, "too_many_mentions"},
		{"unbekanntes Konto", room.RoomID, "@niemand", []string{"@niemand:" + server}, "mention_unknown_user"},
		{"fremder Server", room.RoomID, "@anna", []string{"@anna:b.example.org"}, "mention_foreign_server"},
		{"darf den Raum nicht lesen", priv.RoomID, "@anna", []string{"@anna:" + server}, "mention_cannot_read"},
	}
	for i, c := range cases {
		err := f.sayMention(chef, c.room, c.body, c.m, "v"+string(rune('a'+i)))
		if code(err) != c.want {
			t.Errorf("%s: %v (erwartet %s)", c.name, err, c.want)
		}
	}
	// Nichts davon hat eine Position verbraucht
	if last, _ := f.svc.LastSeq(context.Background(), room.RoomID); last != 1 {
		t.Errorf("abgelehnte Nachrichten verbrauchen keine Position: %d", last)
	}
	// Im privaten Raum geht es, wenn die Person Mitglied ist
	if err := f.svc.AddMember(context.Background(), chef, priv.RoomID, "anna"); err != nil {
		t.Fatal(err)
	}
	if err := f.sayMention(chef, priv.RoomID, "@anna", []string{"@anna:" + server}, "ok1"); err != nil {
		t.Errorf("Mitglied erwähnen: %v", err)
	}
	// Leere Liste und fehlendes Feld sind gleich erlaubt
	if err := f.sayMention(chef, room.RoomID, "ohne", []string{}, "ok2"); err != nil {
		t.Errorf("leere Liste: %v", err)
	}
}

func TestMentionsVanishWithDeletedMessage(t *testing.T) {
	f := newFixture(t)
	chef := f.user(accounts.RoleOwner, "chef")
	anna := f.user(accounts.RoleMember, "anna")
	room := f.room(chef, rights.VisCommunity)
	ev, err := f.svc.Send(context.Background(), chef, room.RoomID, TypeMessage, raw(map[string]any{"body": "@anna schau mal", "mentions": []string{"@anna:" + server}}), "m1")
	if err != nil {
		t.Fatal(err)
	}
	if got := f.listOf(anna)[room.RoomID].Mentions; got != 1 {
		t.Fatalf("vor dem Löschen: %d", got)
	}
	if _, err := f.del(chef, room.RoomID, ev.Event.EventID, "d1"); err != nil {
		t.Fatal(err)
	}
	if got := f.listOf(anna)[room.RoomID]; got.Mentions != 0 || got.Unread != 0 {
		t.Fatalf("nach dem Löschen: %d/%d", got.Mentions, got.Unread)
	}
	var n int
	if err := f.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM event_mentions`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("Erwähnungen in der Datenbank nach dem Löschen: %d %v", n, err)
	}
}

func TestMentionRetryWithSameTxnIsOneMention(t *testing.T) {
	f := newFixture(t)
	chef := f.user(accounts.RoleOwner, "chef")
	anna := f.user(accounts.RoleMember, "anna")
	room := f.room(chef, rights.VisCommunity)
	for i := 0; i < 3; i++ {
		if err := f.sayMention(chef, room.RoomID, "@anna", []string{"@anna:" + server}, "same"); err != nil {
			t.Fatal(err)
		}
	}
	if got := f.listOf(anna)[room.RoomID]; got.Mentions != 1 || got.Unread != 1 {
		t.Fatalf("Wiederholung: %d/%d", got.Mentions, got.Unread)
	}
}

// Die Erwähnungen stehen im signierten Inhalt: Wer die Liste nachträglich ändert, bricht die Kette.
func TestMentionsAreInsideTheSignedContent(t *testing.T) {
	f := newFixture(t)
	chef := f.user(accounts.RoleOwner, "chef")
	f.user(accounts.RoleMember, "anna")
	room := f.room(chef, rights.VisCommunity)
	if err := f.sayMention(chef, room.RoomID, "@anna", []string{"@anna:" + server}, "m1"); err != nil {
		t.Fatal(err)
	}
	evs := f.all(chef, room.RoomID)
	var c struct {
		Mentions []string `json:"mentions"`
	}
	if err := json.Unmarshal(evs[1].Content, &c); err != nil || len(c.Mentions) != 1 || c.Mentions[0] != "@anna:"+server {
		t.Fatalf("Inhalt: %s (%v)", evs[1].Content, err)
	}
}

func TestMembersListAndDisabledAccountsAreSkipped(t *testing.T) {
	f := newFixture(t)
	chef := f.user(accounts.RoleOwner, "chef")
	anna := f.user(accounts.RoleMember, "anna")
	f.user(accounts.RoleMember, "bob")
	ctx := context.Background()
	room := f.room(chef, rights.VisCommunity)
	names := func(ms []Member) []string {
		var o []string
		for _, m := range ms {
			o = append(o, m.Username)
		}
		return o
	}
	ms, err := f.svc.Members(ctx, anna, room.RoomID)
	if err != nil || len(ms) != 3 || ms[0].Username != "chef" || !ms[0].Owner || ms[1].Owner {
		t.Fatalf("Mitglieder: %v %v", names(ms), err)
	}
	if _, err := f.db.Pool.Exec(ctx, `UPDATE users SET disabled_at = now() WHERE username = 'bob'`); err != nil {
		t.Fatal(err)
	}
	ms, _ = f.svc.Members(ctx, anna, room.RoomID)
	if len(ms) != 2 {
		t.Errorf("abgeschaltetes Konto in der Liste: %v", names(ms))
	}
	// Eingetragene eines privaten Raums, deren Konto abgeschaltet wurde, fehlen ebenso
	priv, _ := f.svc.CreateRoom(ctx, chef, "Intern", rights.VisPrivate, "", false)
	f.svc.AddMember(ctx, chef, priv.RoomID, "anna")
	ms, _ = f.svc.Members(ctx, chef, priv.RoomID)
	if len(ms) != 2 || ms[1].Username != "anna" {
		t.Errorf("privat: %v", names(ms))
	}
	if _, err := f.svc.Members(ctx, f.user(accounts.RoleMember, "cleo"), priv.RoomID); code(err) != "forbidden:not_member" {
		t.Errorf("Nicht-Mitglied: %v", err)
	}
}
