package httpapi

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"net/http"
	"strconv"
	"testing"

	"openspeakeasy/internal/accounts"
)

// Backend von M2 Scheibe 3 (docs/entwicklung/m2-s3-vertrag.md, Abschnitt 6 "Backend"). Rechte/404/403
// für die neuen Routen deckt TestRoomRoutesDenyNonMembersEverywhere/TestAuthRequiredAndRolesEverywhere
// (T3) ab; hier die S3-spezifischen Fälle (e2e-Anlage, room.member.v1, Quittung, Sperre, Grenze, leave).

// mlsCommitAck ist wie mlsCommit, zusätzlich mit acks_member_seq (M2 S3 Abschnitt 3).
func (e *env) mlsCommitAck(c *http.Cookie, room string, epoch int64, commit []byte, acksMemberSeq *int64) resp {
	e.t.Helper()
	body := map[string]any{
		"epoch": epoch, "commit": base64.RawURLEncoding.EncodeToString(commit), "welcomes": []map[string]any{},
	}
	if acksMemberSeq != nil {
		body["acks_member_seq"] = *acksMemberSeq
	}
	return e.do("POST", "/api/v1/rooms/"+room+"/mls/commits", body, c)
}

// lastMemberEventSeq liefert die seq des letzten room.member.v1 mit dem gegebenen change in roomID
// (Testhilfe, direkt aus der Datenbank: einfacher als die Ereignisliste über HTTP zu durchsuchen).
func (e *env) lastMemberEventSeq(roomID, change string) int64 {
	e.t.Helper()
	var seq int64
	err := e.db.Pool.QueryRow(context.Background(),
		`SELECT e.seq FROM events e JOIN rooms r ON r.id = e.room_pk
		 WHERE r.room_id = $1 AND e.type = 'room.member.v1' AND e.content::jsonb->>'change' = $2
		 ORDER BY e.seq DESC LIMIT 1`, roomID, change).Scan(&seq)
	if err != nil {
		e.t.Fatalf("lastMemberEventSeq: %v", err)
	}
	return seq
}

// createE2ERoom legt einen e2e-Raum über POST /api/v1/rooms an (owner braucht ein registriertes
// Gerät, Vertrag Abschnitt 4).
func (e *env) createE2ERoom(owner *http.Cookie, name string) string {
	e.t.Helper()
	r := e.do("POST", "/api/v1/rooms", map[string]any{"name": name, "visibility": "private", "e2e": true}, owner)
	if r.Code != 201 {
		e.t.Fatalf("e2e-Raum anlegen: %d %s", r.Code, r.Body)
	}
	return r.json()["room"].(map[string]any)["room_id"].(string)
}

func TestCreateRoomE2EOnlyPrivate(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	e.registerDeviceWithKey(owner, "chefs Handy", randBytes(t, ed25519.PublicKeySize))

	// community + e2e: true -> 400 invalid_input, Feld e2e.
	r := e.do("POST", "/api/v1/rooms", map[string]any{"name": "Treff", "visibility": "community", "e2e": true}, owner)
	if r.Code != 400 || r.errCode() != "invalid_input" {
		t.Fatalf("community+e2e: %d %s", r.Code, r.Body)
	}
	if f, _ := r.json()["error"].(map[string]any)["field"].(string); f != "e2e" {
		t.Fatalf("Feld im Fehler: %v", r.json())
	}

	// private + e2e: true -> mls_enabled true.
	r = e.do("POST", "/api/v1/rooms", map[string]any{"name": "Geheim", "visibility": "private", "e2e": true}, owner)
	if r.Code != 201 {
		t.Fatalf("private+e2e: %d %s", r.Code, r.Body)
	}
	room := r.json()["room"].(map[string]any)
	if mls, _ := room["mls_enabled"].(bool); !mls {
		t.Fatalf("mls_enabled müsste true sein: %v", room)
	}

	// private ohne e2e bleibt Klartext (Vorgabe, keine Verhaltensänderung für bestehende Clients).
	r = e.do("POST", "/api/v1/rooms", map[string]any{"name": "Normal", "visibility": "private"}, owner)
	if r.Code != 201 {
		t.Fatalf("private ohne e2e: %d %s", r.Code, r.Body)
	}
	if mls, _ := r.json()["room"].(map[string]any)["mls_enabled"].(bool); mls {
		t.Fatalf("mls_enabled müsste ohne e2e false sein: %v", r.json())
	}
}

func TestCreateRoomE2ERequiresDevice(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef") // kein Gerät registriert

	r := e.do("POST", "/api/v1/rooms", map[string]any{"name": "Geheim", "visibility": "private", "e2e": true}, owner)
	if r.Code != 403 || r.errCode() != "device_required" {
		t.Fatalf("e2e ohne Gerät: %d %s", r.Code, r.Body)
	}

	// Ohne e2e geht es weiterhin ohne Gerät (keine neue Anforderung für normale private Räume).
	if r := e.do("POST", "/api/v1/rooms", map[string]any{"name": "Normal", "visibility": "private"}, owner); r.Code != 201 {
		t.Fatalf("ohne e2e, ohne Gerät: %d %s", r.Code, r.Body)
	}
}

func TestMemberAddedWritesRoomMemberEvent(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	e.account(accounts.RoleMember, "anna")
	e.registerDeviceWithKey(owner, "chefs Handy", randBytes(t, ed25519.PublicKeySize))
	room := e.createE2ERoom(owner, "Geheim")

	if r := e.do("PUT", "/api/v1/rooms/"+room+"/members/anna", nil, owner); r.Code != 204 {
		t.Fatalf("Mitglied hinzufügen: %d %s", r.Code, r.Body)
	}

	ev := e.do("GET", "/api/v1/rooms/"+room+"/events", nil, owner)
	items, _ := ev.json()["events"].([]any)
	found := false
	for _, it := range items {
		m := it.(map[string]any)
		if m["type"] == "room.member.v1" {
			found = true
			c := m["content"].(map[string]any)
			if c["username"] != "anna" || c["change"] != "added" {
				t.Fatalf("room.member.v1 Inhalt: %v", c)
			}
			if m["enc"] != "clear" {
				t.Fatalf("room.member.v1 muss enc=clear sein: %v", m)
			}
		}
	}
	if !found {
		t.Fatal("kein room.member.v1 nach dem Hinzufügen gefunden")
	}
}

func TestMemberRemovedWritesRoomMemberEvent(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	e.account(accounts.RoleMember, "anna")
	e.registerDeviceWithKey(owner, "chefs Handy", randBytes(t, ed25519.PublicKeySize))
	room := e.createE2ERoom(owner, "Geheim")
	if r := e.do("PUT", "/api/v1/rooms/"+room+"/members/anna", nil, owner); r.Code != 204 {
		t.Fatalf("Mitglied hinzufügen: %d %s", r.Code, r.Body)
	}

	if r := e.do("DELETE", "/api/v1/rooms/"+room+"/members/anna", nil, owner); r.Code != 204 {
		t.Fatalf("Mitglied entfernen: %d %s", r.Code, r.Body)
	}

	ev := e.do("GET", "/api/v1/rooms/"+room+"/events", nil, owner)
	items, _ := ev.json()["events"].([]any)
	removed := 0
	for _, it := range items {
		m := it.(map[string]any)
		if m["type"] == "room.member.v1" {
			c := m["content"].(map[string]any)
			if c["change"] == "removed" {
				removed++
				if c["username"] != "anna" {
					t.Fatalf("falsches Konto entfernt gemeldet: %v", c)
				}
			}
		}
	}
	if removed != 1 {
		t.Fatalf("erwarte genau ein removed-Ereignis, war %d", removed)
	}
}

func TestNormalPrivateRoomNoMemberEvent(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	e.account(accounts.RoleMember, "anna")
	room := e.createRoom(owner, "Normal", "private") // kein e2e

	if r := e.do("PUT", "/api/v1/rooms/"+room+"/members/anna", nil, owner); r.Code != 204 {
		t.Fatalf("Mitglied hinzufügen: %d %s", r.Code, r.Body)
	}
	ev := e.do("GET", "/api/v1/rooms/"+room+"/events", nil, owner)
	items, _ := ev.json()["events"].([]any)
	for _, it := range items {
		m := it.(map[string]any)
		if m["type"] == "room.member.v1" {
			t.Fatalf("ein normaler privater Raum darf kein room.member.v1 bekommen: %v", m)
		}
	}
}

func TestMembershipPendingBlocksSendingUntilAcked(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	e.account(accounts.RoleMember, "anna")
	e.registerDeviceWithKey(owner, "chefs Handy", randBytes(t, ed25519.PublicKeySize))
	room := e.createE2ERoom(owner, "Geheim")
	if r := e.do("PUT", "/api/v1/rooms/"+room+"/members/anna", nil, owner); r.Code != 204 {
		t.Fatalf("Mitglied hinzufügen: %d %s", r.Code, r.Body)
	}
	// Gruppe gründen (Epoche 0 -> 1), bevor überhaupt entfernt wird.
	if r := e.mlsCommit(owner, room, 0, minimalMLSCommit(room), nil); r.Code != 200 {
		t.Fatalf("Gründungs-Commit: %d %s", r.Code, r.Body)
	}

	if r := e.do("DELETE", "/api/v1/rooms/"+room+"/members/anna", nil, owner); r.Code != 204 {
		t.Fatalf("Mitglied entfernen: %d %s", r.Code, r.Body)
	}
	removedSeq := e.lastMemberEventSeq(room, "removed")

	// Solange unquittiert: chat.* mit enc=mls -> 409 membership_pending.
	r := e.mlsSend(owner, room, "chat.message.v1", map[string]any{"ciphertext": ciphertextB64(room, 1)}, "m1")
	if r.Code != 409 || r.errCode() != "membership_pending" {
		t.Fatalf("Senden vor Quittung: %d %s", r.Code, r.Body)
	}

	// Ein Commit mit passendem acks_member_seq hebt die Sperre auf.
	if r := e.mlsCommitAck(owner, room, 1, minimalMLSPrivate(room, 1, 3), &removedSeq); r.Code != 200 {
		t.Fatalf("Quittungs-Commit: %d %s", r.Code, r.Body)
	}
	if r := e.mlsSend(owner, room, "chat.message.v1", map[string]any{"ciphertext": ciphertextB64(room, 2)}, "m2"); r.Code != 201 {
		t.Fatalf("Senden nach Quittung: %d %s", r.Code, r.Body)
	}
}

// TestAcksMemberSeqMustPointAtRemoval: Gegenprobe — acks_member_seq auf eine seq ohne Entfernung
// (hier: das room.created.v1-Ereignis, seq 1) wird abgelehnt.
func TestAcksMemberSeqMustPointAtRemoval(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	e.registerDeviceWithKey(owner, "chefs Handy", randBytes(t, ed25519.PublicKeySize))
	room := e.createE2ERoom(owner, "Geheim")

	bad := int64(1) // room.created.v1, keine Entfernung
	r := e.mlsCommitAck(owner, room, 0, minimalMLSPrivate(room, 0, 3), &bad)
	if r.Code != 400 || r.errCode() != "invalid_input" {
		t.Fatalf("acks_member_seq ohne Entfernung: %d %s", r.Code, r.Body)
	}
}

// TestAckedMemberSeqOnlyRises: Gegenprobe — eine kleinere Quittung senkt acked_member_seq nicht
// (zwei Entfernungen, zuerst die zweite [höhere] quittiert, dann versucht, mit der ersten [kleineren]
// erneut zu quittieren: die Sperre bleibt aufgehoben, Senden funktioniert weiter).
func TestAckedMemberSeqOnlyRises(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	_ = e.account(accounts.RoleMember, "anna")
	_ = e.account(accounts.RoleMember, "bob")
	e.registerDeviceWithKey(owner, "chefs Handy", randBytes(t, ed25519.PublicKeySize))
	room := e.createE2ERoom(owner, "Geheim")
	for _, u := range []string{"anna", "bob"} {
		if r := e.do("PUT", "/api/v1/rooms/"+room+"/members/"+u, nil, owner); r.Code != 204 {
			t.Fatalf("Mitglied %s: %d %s", u, r.Code, r.Body)
		}
	}
	if r := e.mlsCommit(owner, room, 0, minimalMLSCommit(room), nil); r.Code != 200 {
		t.Fatalf("Gründungs-Commit: %d %s", r.Code, r.Body)
	}

	if r := e.do("DELETE", "/api/v1/rooms/"+room+"/members/anna", nil, owner); r.Code != 204 {
		t.Fatalf("anna entfernen: %d %s", r.Code, r.Body)
	}
	firstRemoved := e.lastMemberEventSeq(room, "removed")
	if r := e.do("DELETE", "/api/v1/rooms/"+room+"/members/bob", nil, owner); r.Code != 204 {
		t.Fatalf("bob entfernen: %d %s", r.Code, r.Body)
	}
	secondRemoved := e.lastMemberEventSeq(room, "removed")
	if secondRemoved <= firstRemoved {
		t.Fatalf("zweite Entfernung müsste eine höhere seq haben: %d <= %d", secondRemoved, firstRemoved)
	}

	// Die höhere (zweite) Entfernung quittieren.
	if r := e.mlsCommitAck(owner, room, 1, minimalMLSPrivate(room, 1, 3), &secondRemoved); r.Code != 200 {
		t.Fatalf("Quittung der zweiten Entfernung: %d %s", r.Code, r.Body)
	}
	if r := e.mlsSend(owner, room, "chat.message.v1", map[string]any{"ciphertext": ciphertextB64(room, 2)}, "ok1"); r.Code != 201 {
		t.Fatalf("Senden nach hoher Quittung: %d %s", r.Code, r.Body)
	}

	// Jetzt mit der KLEINEREN (ersten) seq erneut "quittieren": acked_member_seq darf nicht sinken,
	// die Sperre bleibt also weiter aufgehoben (secondRemoved <= acked_member_seq gilt unverändert).
	if r := e.mlsCommitAck(owner, room, 2, minimalMLSPrivate(room, 2, 3), &firstRemoved); r.Code != 200 {
		t.Fatalf("Commit mit kleinerer seq: %d %s", r.Code, r.Body)
	}
	if r := e.mlsSend(owner, room, "chat.message.v1", map[string]any{"ciphertext": ciphertextB64(room, 3)}, "ok2"); r.Code != 201 {
		t.Fatalf("Senden bleibt nach kleinerer Quittung erlaubt: %d %s", r.Code, r.Body)
	}
}

// TestTwoRemovalsOnlyFirstAckedStaysBlocked: Gegenprobe — zwei Entfernungen, nur die erste (kleinere)
// quittiert: weiter gesperrt, weil die LETZTE Entfernung zählt.
func TestTwoRemovalsOnlyFirstAckedStaysBlocked(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	_ = e.account(accounts.RoleMember, "anna")
	_ = e.account(accounts.RoleMember, "bob")
	e.registerDeviceWithKey(owner, "chefs Handy", randBytes(t, ed25519.PublicKeySize))
	room := e.createE2ERoom(owner, "Geheim")
	for _, u := range []string{"anna", "bob"} {
		if r := e.do("PUT", "/api/v1/rooms/"+room+"/members/"+u, nil, owner); r.Code != 204 {
			t.Fatalf("Mitglied %s: %d %s", u, r.Code, r.Body)
		}
	}
	if r := e.mlsCommit(owner, room, 0, minimalMLSCommit(room), nil); r.Code != 200 {
		t.Fatalf("Gründungs-Commit: %d %s", r.Code, r.Body)
	}

	if r := e.do("DELETE", "/api/v1/rooms/"+room+"/members/anna", nil, owner); r.Code != 204 {
		t.Fatalf("anna entfernen: %d %s", r.Code, r.Body)
	}
	firstRemoved := e.lastMemberEventSeq(room, "removed")
	if r := e.do("DELETE", "/api/v1/rooms/"+room+"/members/bob", nil, owner); r.Code != 204 {
		t.Fatalf("bob entfernen: %d %s", r.Code, r.Body)
	}

	// Nur die erste (kleinere) Entfernung quittieren.
	if r := e.mlsCommitAck(owner, room, 1, minimalMLSPrivate(room, 1, 3), &firstRemoved); r.Code != 200 {
		t.Fatalf("Quittung der ersten Entfernung: %d %s", r.Code, r.Body)
	}
	// Die zweite, spätere Entfernung ist unquittiert: weiterhin gesperrt.
	r := e.mlsSend(owner, room, "chat.message.v1", map[string]any{"ciphertext": ciphertextB64(room, 2)}, "m1")
	if r.Code != 409 || r.errCode() != "membership_pending" {
		t.Fatalf("nach nur der ersten Quittung müsste weiter gesperrt sein: %d %s", r.Code, r.Body)
	}
}

func TestLeaveRemovesMemberAndWritesEvent(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	e.registerDeviceWithKey(owner, "chefs Handy", randBytes(t, ed25519.PublicKeySize))
	room := e.createE2ERoom(owner, "Geheim")
	if r := e.do("PUT", "/api/v1/rooms/"+room+"/members/anna", nil, owner); r.Code != 204 {
		t.Fatalf("Mitglied hinzufügen: %d %s", r.Code, r.Body)
	}

	if r := e.do("POST", "/api/v1/rooms/"+room+"/leave", nil, anna); r.Code != 204 {
		t.Fatalf("leave: %d %s", r.Code, r.Body)
	}

	// anna ist nicht mehr Mitglied: Leserecht weg.
	if r := e.do("GET", "/api/v1/rooms/"+room+"/events", nil, anna); r.Code != 403 {
		t.Fatalf("anna nach leave: %d %s", r.Code, r.Body)
	}
	// room.member.v1 removed für anna wurde geschrieben (gleicher Weg wie eine Entfernung durch den
	// Besitzer).
	ev := e.do("GET", "/api/v1/rooms/"+room+"/events", nil, owner)
	items, _ := ev.json()["events"].([]any)
	found := false
	for _, it := range items {
		m := it.(map[string]any)
		if m["type"] == "room.member.v1" {
			c := m["content"].(map[string]any)
			if c["username"] == "anna" && c["change"] == "removed" {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("kein room.member.v1 removed nach leave gefunden")
	}
}

func TestLeaveRejectedForDM(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	dm := e.do("PUT", "/api/v1/dm/anna", nil, owner).json()["room"].(map[string]any)["room_id"].(string)

	if r := e.do("POST", "/api/v1/rooms/"+dm+"/leave", nil, owner); r.Code != 400 || r.errCode() != "invalid_input" {
		t.Fatalf("leave bei DM: %d %s", r.Code, r.Body)
	}
	// Die andere Seite (anna) ebenfalls.
	if r := e.do("POST", "/api/v1/rooms/"+dm+"/leave", nil, anna); r.Code != 400 || r.errCode() != "invalid_input" {
		t.Fatalf("leave bei DM (anna): %d %s", r.Code, r.Body)
	}
}

func TestLeaveRejectedForCommunity(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	room := e.createRoom(owner, "Treff", "community")

	if r := e.do("POST", "/api/v1/rooms/"+room+"/leave", nil, owner); r.Code != 400 {
		t.Fatalf("leave bei community: %d %s", r.Code, r.Body)
	}
}

// TestTooManyMembersInE2ERoom: das 51. Mitglied in einem e2e-Raum wird abgelehnt (Vertrag Abschnitt
// 4, 50er-Grenze). Der Ersteller zählt mit, also reichen 50 Add-Aufrufe für weitere Konten, um die
// Grenze zu erreichen.
func TestTooManyMembersInE2ERoom(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	e.registerDeviceWithKey(owner, "chefs Handy", randBytes(t, ed25519.PublicKeySize))
	room := e.createE2ERoom(owner, "Riesig")

	// Der Ersteller ist schon Mitglied (1); 49 weitere füllen den Raum auf 50.
	for i := 0; i < 49; i++ {
		name := "user" + strconv.Itoa(i)
		e.account(accounts.RoleMember, name)
		if r := e.do("PUT", "/api/v1/rooms/"+room+"/members/"+name, nil, owner); r.Code != 204 {
			t.Fatalf("Mitglied %s: %d %s", name, r.Code, r.Body)
		}
	}
	// Das 51. Mitglied (50 bestehende + 1) wird abgelehnt.
	e.account(accounts.RoleMember, "ueberzaehlig")
	r := e.do("PUT", "/api/v1/rooms/"+room+"/members/ueberzaehlig", nil, owner)
	if r.Code != 400 || r.errCode() != "too_many_members" {
		t.Fatalf("51. Mitglied: %d %s", r.Code, r.Body)
	}
}

// Nur echte Änderungen schreiben room.member.v1: doppeltes Hinzufügen und das Entfernen eines
// Nicht-Mitglieds dürfen weder ein Ereignis schreiben noch den Raum sperren (Buddy-Befund: sonst
// entstünde eine Sperre, die kein Commit quittieren kann).
func TestMemberNoOpWritesNoEventAndNoLock(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	_ = e.account(accounts.RoleMember, "anna")
	_ = e.account(accounts.RoleMember, "bob")
	e.registerDeviceWithKey(owner, "chefs Handy", randBytes(t, ed25519.PublicKeySize))
	r := e.do("POST", "/api/v1/rooms", map[string]any{"name": "Geheim", "visibility": "private", "e2e": true}, owner)
	if r.Code != 201 {
		t.Fatalf("e2e-Raum anlegen: %d %s", r.Code, r.Body)
	}
	room := r.json()["room"].(map[string]any)["room_id"].(string)
	count := func() int {
		var n int
		if err := e.db.Pool.QueryRow(context.Background(),
			`SELECT count(*) FROM events e JOIN rooms r ON r.id = e.room_pk WHERE r.room_id = $1 AND e.type = 'room.member.v1'`, room).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for i := 0; i < 2; i++ {
		if r := e.do("PUT", "/api/v1/rooms/"+room+"/members/anna", nil, owner); r.Code != 204 {
			t.Fatalf("anna hinzufügen: %d %s", r.Code, r.Body)
		}
	}
	if n := count(); n != 1 {
		t.Fatalf("doppeltes Hinzufügen: %d room.member.v1 statt 1", n)
	}
	if r := e.do("DELETE", "/api/v1/rooms/"+room+"/members/bob", nil, owner); r.Code != 204 {
		t.Fatalf("Nicht-Mitglied entfernen: %d %s", r.Code, r.Body)
	}
	if n := count(); n != 1 {
		t.Fatalf("Entfernen eines Nicht-Mitglieds schrieb ein Ereignis: %d", n)
	}
	var removed int
	if err := e.db.Pool.QueryRow(context.Background(),
		`SELECT count(*) FROM events e JOIN rooms r ON r.id = e.room_pk WHERE r.room_id = $1 AND e.type = 'room.member.v1' AND e.content::jsonb->>'change' = 'removed'`, room).Scan(&removed); err != nil {
		t.Fatal(err)
	}
	if removed != 0 {
		t.Fatalf("Sperre durch Nicht-Mitglied: %d Entfernungen", removed)
	}
}
