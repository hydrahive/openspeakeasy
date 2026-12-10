package httpapi

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"net/http"
	"testing"
	"time"

	"openspeakeasy/internal/accounts"
)

// M2 Scheibe 5 (Vertrag docs/entwicklung/m2-s5-vertrag.md): Verlaufssicherung. Rechte/401/403
// deckt TestAuthRequiredAndRolesEverywhere (T3) ab; hier die Endpunkt-spezifischen Fälle (5a–5g,
// 3.3, 10a, 4a, 9) aus Abschnitt 11 (Abnahme).

// mlsRoomFor legt einen verschlüsselten privaten Raum an (Besitzer + weitere Mitglieder mit Gerät) und
// startet die Gruppe (Epoche 1). Gesichert werden nur chat.message.v1 mit enc=mls (Vertrag 5a).
func (e *env) mlsRoomFor(owner *http.Cookie, name string, members map[string]*http.Cookie) string {
	e.t.Helper()
	room := e.createRoom(owner, name, "private")
	e.setMLSEnabled(room, true)
	e.registerDeviceWithKey(owner, "Gerät", randBytes(e.t, ed25519.PublicKeySize))
	for user, c := range members {
		if r := e.do("PUT", "/api/v1/rooms/"+room+"/members/"+user, nil, owner); r.Code != 204 {
			e.t.Fatalf("Mitglied %s: %d %s", user, r.Code, r.Body)
		}
		e.registerDeviceWithKey(c, "Gerät", randBytes(e.t, ed25519.PublicKeySize))
	}
	if r := e.mlsCommit(owner, room, 0, minimalMLSCommit(room), nil); r.Code != 200 {
		e.t.Fatalf("Commit: %d %s", r.Code, r.Body)
	}
	return room
}

// mlsMsg sendet eine verschlüsselte Textnachricht in Epoche 1.
func (e *env) mlsMsg(c *http.Cookie, room, txn string) resp {
	e.t.Helper()
	r := e.mlsSend(c, room, "chat.message.v1", map[string]any{"ciphertext": ciphertextB64(room, 1)}, txn)
	if r.Code != 201 {
		e.t.Fatalf("mls-Nachricht: %d %s", r.Code, r.Body)
	}
	return r
}

func (e *env) putBackupRecord(c *http.Cookie, eventID, roomID, ciphertext string) resp {
	e.t.Helper()
	return e.do("POST", "/api/v1/e2e/backup/records", map[string]any{
		"event_id": eventID, "room_id": roomID, "ciphertext": ciphertext,
	}, c)
}

func (e *env) putBackupWrap(c *http.Cookie, in map[string]any) resp {
	e.t.Helper()
	return e.do("PUT", "/api/v1/e2e/backup/wrap", in, c)
}

// TestBackupRecordUpsertAndRights (5a): Anlegen, zweiter Aufruf ersetzt (kein Duplikat),
// event_id muss zu einem lesbaren Ereignis gehören, Ciphertext > 32 KiB -> 400.
func TestBackupRecordUpsertAndRights(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	room := e.mlsRoomFor(owner, "Geheim1", nil)
	m := e.mlsMsg(owner, room, "m1")
	id := eventID(m)

	// Gegenprobe: Klartext-Nachrichten (offener Raum) werden nicht gesichert (Vertrag 3.3/5a) -> 400.
	open := e.createRoom(owner, "Allgemein", "community")
	om := e.send(owner, open, "Klartext", "o1")
	if r := e.putBackupRecord(owner, eventID(om), open, b64([]byte("0123456789abcdefghijklmnopqrstuv"))); r.Code != 400 {
		t.Fatalf("Klartext-Nachricht darf nicht gesichert werden: %d %s", r.Code, r.Body)
	}

	ct := b64([]byte("0123456789abcdefghijklmnopqrstuv")) // 32 Byte, beliebig als Platzhalter-Ciphertext
	r := e.putBackupRecord(owner, id, room, ct)
	if r.Code != 201 {
		t.Fatalf("erstes Anlegen: %d %s", r.Code, r.Body)
	}
	// zweiter Aufruf mit derselben event_id ersetzt (200 statt 201)
	r = e.putBackupRecord(owner, id, room, ct)
	if r.Code != 200 {
		t.Fatalf("zweiter Aufruf müsste ersetzen (200): %d %s", r.Code, r.Body)
	}

	// Fremdes Ereignis (existiert nicht in diesem Raum) -> 404.
	if r := e.putBackupRecord(owner, "$"+stringsRepeat("Q", 43), room, ct); r.Code != 404 {
		t.Fatalf("unbekannte event_id: %d %s", r.Code, r.Body)
	}

	// anna ist nicht Mitglied eines privaten Raums -> kein Leserecht -> 403/404.
	pid := id
	priv := room
	if r := e.putBackupRecord(anna, pid, priv, ct); r.Code != 403 && r.Code != 404 {
		t.Fatalf("ohne Leserecht: %d %s", r.Code, r.Body)
	}

	// Ciphertext über 32 KiB -> 400.
	tooBig := b64(make([]byte, 32*1024+1))
	if r := e.putBackupRecord(owner, id, room, tooBig); r.Code != 400 {
		t.Fatalf("Ciphertext > 32 KiB: %d %s", r.Code, r.Body)
	}
}

// TestBackupRecordTargetDeleted (3.3/5a): Löschen entfernt die Sicherungsdatensätze ALLER Konten;
// ein neuer Versuch für die gelöschte Nachricht bekommt 409 target_deleted.
func TestBackupRecordTargetDeleted(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	room := e.mlsRoomFor(owner, "Geheim2", map[string]*http.Cookie{"anna": anna})
	m := e.mlsMsg(owner, room, "m1")
	id := eventID(m)
	ct := b64([]byte("0123456789abcdefghijklmnopqrstuv"))

	// Zwei Konten sichern dieselbe Nachricht; das Löschen muss BEIDE Datensätze entfernen (Vertrag 3.3).
	if r := e.putBackupRecord(owner, id, room, ct); r.Code != 201 {
		t.Fatalf("Anlegen: %d %s", r.Code, r.Body)
	}
	if r := e.putBackupRecord(anna, id, room, ct); r.Code != 201 {
		t.Fatalf("Anlegen anna: %d %s", r.Code, r.Body)
	}
	if r := e.mlsSend(owner, room, "chat.delete.v1", map[string]any{"target": id, "ciphertext": ciphertextB64(room, 1)}, "d1"); r.Code != 201 {
		t.Fatalf("Löschen: %d %s", r.Code, r.Body)
	}
	// Datensatz ist weg (Server hat ihn in derselben Transaktion gelöscht).
	lr := e.do("GET", "/api/v1/e2e/backup/records?room_id="+room, nil, owner)
	if lr.Code != 200 {
		t.Fatalf("Lesen: %d %s", lr.Code, lr.Body)
	}
	if recs, _ := lr.json()["records"].([]any); len(recs) != 0 {
		t.Fatalf("Sicherungsdatensatz müsste nach dem Löschen weg sein: %v", recs)
	}
	var all int
	if err := e.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM e2e_backup_records WHERE event_id = $1`, id).Scan(&all); err != nil {
		t.Fatal(err)
	}
	if all != 0 {
		t.Fatalf("Löschen muss die Datensätze ALLER Konten entfernen, übrig: %d", all)
	}
	// Erneutes Anlegen für die gelöschte Nachricht -> 409 target_deleted.
	if r := e.putBackupRecord(owner, id, room, ct); r.Code != 409 || r.errCode() != "target_deleted" {
		t.Fatalf("Anlegen für gelöschte Nachricht: %d %s", r.Code, r.Body)
	}
}

// TestBackupRecordDeleteIdempotentAndOwnOnly (5c): Löschen idempotent, löscht nur die eigene Zeile.
func TestBackupRecordDeleteIdempotentAndOwnOnly(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	room := e.mlsRoomFor(owner, "Geheim3", map[string]*http.Cookie{"anna": anna})
	m := e.mlsMsg(owner, room, "m1")
	id := eventID(m)
	ct := b64([]byte("0123456789abcdefghijklmnopqrstuv"))

	// Beide Konten sichern dieselbe Nachricht unabhängig.
	if r := e.putBackupRecord(owner, id, room, ct); r.Code != 201 {
		t.Fatalf("Anlegen owner: %d %s", r.Code, r.Body)
	}
	if r := e.putBackupRecord(anna, id, room, ct); r.Code != 201 {
		t.Fatalf("Anlegen anna: %d %s", r.Code, r.Body)
	}

	// anna löscht ihren Datensatz; der von owner bleibt.
	if r := e.do("DELETE", "/api/v1/e2e/backup/records/"+id, nil, anna); r.Code != 204 {
		t.Fatalf("Löschen: %d %s", r.Code, r.Body)
	}
	if r := e.do("DELETE", "/api/v1/e2e/backup/records/"+id, nil, anna); r.Code != 204 {
		t.Fatalf("zweites Löschen (idempotent): %d %s", r.Code, r.Body)
	}
	lr := e.do("GET", "/api/v1/e2e/backup/records?room_id="+room, nil, owner)
	recs, _ := lr.json()["records"].([]any)
	if len(recs) != 1 {
		t.Fatalf("owner-Datensatz müsste bleiben: %v", recs)
	}
}

// TestBackupRecordsListPagination (5d): before_seq/limit, has_more, nur mit room.read.
func TestBackupRecordsListPagination(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	room := e.mlsRoomFor(owner, "Geheim4", nil)
	ct := b64([]byte("0123456789abcdefghijklmnopqrstuv"))
	var ids []string
	for i := 0; i < 3; i++ {
		m := e.mlsMsg(owner, room, "m"+itoa(i))
		id := eventID(m)
		ids = append(ids, id)
		if r := e.putBackupRecord(owner, id, room, ct); r.Code != 201 {
			t.Fatalf("Anlegen: %d %s", r.Code, r.Body)
		}
	}

	lr := e.do("GET", "/api/v1/e2e/backup/records?room_id="+room+"&limit=2", nil, owner)
	if lr.Code != 200 {
		t.Fatalf("Lesen: %d %s", lr.Code, lr.Body)
	}
	recs, _ := lr.json()["records"].([]any)
	if len(recs) != 2 {
		t.Fatalf("limit=2: %d Datensätze", len(recs))
	}
	if lr.json()["has_more"] != true {
		t.Fatalf("has_more müsste true sein: %v", lr.json())
	}
	// Weiterblättern mit der seq des ältesten Datensatzes liefert den verbleibenden (Nachtrag: seq in 5d).
	first := recs[0].(map[string]any)
	seq, ok := first["seq"].(float64)
	if !ok || seq <= 0 {
		t.Fatalf("seq fehlt im Datensatz: %v", first)
	}
	nr := e.do("GET", "/api/v1/e2e/backup/records?room_id="+room+"&limit=2&before_seq="+itoa(int(seq)), nil, owner)
	rest, _ := nr.json()["records"].([]any)
	if len(rest) != 1 || nr.json()["has_more"] != false || rest[0].(map[string]any)["event_id"] != ids[0] {
		t.Fatalf("zweite Seite: %v", nr.json())
	}

	// anna ist nicht Mitglied -> kein Leserecht.
	priv := e.createRoom(owner, "Geheim", "private")
	if r := e.do("GET", "/api/v1/e2e/backup/records?room_id="+priv, nil, anna); r.Code != 403 && r.Code != 404 {
		t.Fatalf("ohne Leserecht: %d %s", r.Code, r.Body)
	}
}

// TestBackupRecordsBatch (5b): bis zu 200 Einträge auf einmal, ungültiger Eintrag landet in
// errors, die anderen werden trotzdem angelegt.
func TestBackupRecordsBatch(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	room := e.mlsRoomFor(owner, "Geheim5", nil)
	ct := b64([]byte("0123456789abcdefghijklmnopqrstuv"))
	m1 := e.mlsMsg(owner, room, "m1")
	m2 := e.mlsMsg(owner, room, "m2")
	id1, id2 := eventID(m1), eventID(m2)

	r := e.do("POST", "/api/v1/e2e/backup/records/batch", map[string]any{
		"records": []map[string]any{
			{"event_id": id1, "room_id": room, "ciphertext": ct},
			{"event_id": id2, "room_id": room, "ciphertext": ct},
			{"event_id": "$" + stringsRepeat("Q", 43), "room_id": room, "ciphertext": ct}, // unbekannt
		},
	}, owner)
	if r.Code != 200 {
		t.Fatalf("Batch: %d %s", r.Code, r.Body)
	}
	if r.json()["created"] != float64(2) {
		t.Fatalf("created: %v", r.json())
	}
	errs, _ := r.json()["errors"].([]any)
	if len(errs) != 1 {
		t.Fatalf("ein ungültiger Eintrag müsste in errors landen: %v", r.json())
	}
}

// TestBackupWrapWriteReadDelete (5e/5f/5g/9): Einpackung schreiben/lesen/löschen; recovery
// löschbar, password nicht; has_recovery_key in der Admin-Kontenliste.
func TestBackupWrapWriteReadDelete(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")

	salt := make([]byte, 16)
	wrapped := make([]byte, 60)
	if r := e.putBackupWrap(owner, map[string]any{
		"kind": "password", "salt": b64(salt), "wrapped": b64(wrapped),
		"kdf_m": 19456, "kdf_t": 2, "kdf_p": 1, "current_password": pw,
	}); r.Code != 204 {
		t.Fatalf("password-Wrap schreiben: %d %s", r.Code, r.Body)
	}
	// Zu schwache KDF-Parameter -> 400.
	if r := e.putBackupWrap(owner, map[string]any{
		"kind": "password", "salt": b64(salt), "wrapped": b64(wrapped),
		"kdf_m": 100, "kdf_t": 2, "kdf_p": 1, "current_password": pw,
	}); r.Code != 400 {
		t.Fatalf("zu schwache KDF-Parameter: %d %s", r.Code, r.Body)
	}

	gr := e.do("GET", "/api/v1/e2e/backup/wrap?kind=password", nil, owner)
	if gr.Code != 200 {
		t.Fatalf("Lesen password: %d %s", gr.Code, gr.Body)
	}

	// recovery-Einpackung: kein salt. create_only legt nur an, wenn es für das Konto NOCH KEINE
	// Einpackung irgendeiner Art gibt (Abschnitt 5f) — owner hat schon die password-Einpackung oben,
	// darum scheitert create_only hier erwartungsgemäß mit wrap_exists; ohne create_only geht es.
	if r := e.putBackupWrap(owner, map[string]any{
		"kind": "recovery", "wrapped": b64(wrapped), "create_only": true, "current_password": pw,
	}); r.Code != 409 || r.errCode() != "wrap_exists" {
		t.Fatalf("create_only mit schon vorhandener (anderer) Einpackung: %d %s", r.Code, r.Body)
	}
	if r := e.putBackupWrap(owner, map[string]any{
		"kind": "recovery", "wrapped": b64(wrapped), "current_password": pw,
	}); r.Code != 204 {
		t.Fatalf("recovery-Wrap anlegen: %d %s", r.Code, r.Body)
	}
	// Für ein frisches Konto (noch keine Einpackung) funktioniert create_only.
	member := e.account(accounts.RoleMember, "anna")
	if r := e.putBackupWrap(member, map[string]any{
		"kind": "recovery", "wrapped": b64(wrapped), "create_only": true, "current_password": pw,
	}); r.Code != 204 {
		t.Fatalf("create_only ohne vorhandene Einpackung: %d %s", r.Code, r.Body)
	}

	// Admin-Kontenliste zeigt has_recovery_key=true (Abschnitt 9).
	ar := e.do("GET", "/api/v1/admin/users", nil, owner)
	if ar.Code != 200 {
		t.Fatalf("admin/users: %d %s", ar.Code, ar.Body)
	}
	users, _ := ar.json()["users"].([]any)
	found := false
	for _, u := range users {
		um := u.(map[string]any)
		if um["username"] == "chef" {
			found = true
			if um["has_recovery_key"] != true {
				t.Fatalf("has_recovery_key müsste true sein: %v", um)
			}
		}
	}
	if !found {
		t.Fatal("chef nicht in der Kontenliste gefunden")
	}

	// recovery löschbar, password nicht (current_password ist seit B3 Pflicht im Rumpf).
	if r := e.do("DELETE", "/api/v1/e2e/backup/wrap?kind=recovery", map[string]any{"current_password": pw}, owner); r.Code != 204 {
		t.Fatalf("recovery löschen: %d %s", r.Code, r.Body)
	}
	if r := e.do("DELETE", "/api/v1/e2e/backup/wrap?kind=password", map[string]any{"current_password": pw}, owner); r.Code != 409 || r.errCode() != "wrap_protected" {
		t.Fatalf("password löschen müsste scheitern: %d %s", r.Code, r.Body)
	}

	// Nach dem Löschen hat die Kontenliste has_recovery_key=false.
	ar = e.do("GET", "/api/v1/admin/users", nil, owner)
	users, _ = ar.json()["users"].([]any)
	for _, u := range users {
		um := u.(map[string]any)
		if um["username"] == "chef" && um["has_recovery_key"] != false {
			t.Fatalf("has_recovery_key müsste nach dem Löschen false sein: %v", um)
		}
	}
}

// TestBackupWrapStaleAfterAdminReset (4c): wrap_stale nach einem Admin-Passwort-Reset; die
// Antwort enthält trotzdem salt/wrapped/kdf_*. Neu schreiben setzt den Vergleich zurück.
func TestBackupWrapStaleAfterAdminReset(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	member := e.account(accounts.RoleMember, "anna")

	salt := make([]byte, 16)
	wrapped := make([]byte, 60)
	if r := e.putBackupWrap(member, map[string]any{
		"kind": "password", "salt": b64(salt), "wrapped": b64(wrapped),
		"kdf_m": 19456, "kdf_t": 2, "kdf_p": 1, "current_password": pw,
	}); r.Code != 204 {
		t.Fatalf("Wrap schreiben: %d %s", r.Code, r.Body)
	}

	// Admin setzt annas Passwort zurück -> password_reset_at gesetzt, alle ihre Sitzungen beendet
	// (speakeasyd reset-password-Verhalten, unverändert durch M2 S5) — darum meldet sich anna mit
	// dem neuen Passwort neu an, um die Einpackung weiter abzufragen.
	rr := e.do("POST", "/api/v1/admin/users/anna/reset-password", nil, owner)
	if rr.Code != 200 {
		t.Fatalf("reset-password: %d %s", rr.Code, rr.Body)
	}
	newPw, _ := rr.json()["password"].(string)
	lr := e.do("POST", "/api/v1/login", map[string]any{"username": "anna", "password": newPw}, nil)
	if lr.Code != 200 {
		t.Fatalf("Anmeldung mit neuem Passwort: %d %s", lr.Code, lr.Body)
	}
	member = lr.cookie()

	gr := e.do("GET", "/api/v1/e2e/backup/wrap?kind=password", nil, member)
	if gr.Code != 410 || gr.errCode() != "wrap_stale" {
		t.Fatalf("wrap_stale nach Admin-Reset: %d %s", gr.Code, gr.Body)
	}
	wrap, _ := gr.json()["wrap"].(map[string]any)
	if wrap == nil || wrap["wrapped"] == nil || wrap["salt"] == nil {
		t.Fatalf("Antwort müsste salt/wrapped trotzdem enthalten: %v", gr.json())
	}

	// Neu schreiben setzt den Vergleich zurück: kein wrap_stale mehr.
	if r := e.putBackupWrap(member, map[string]any{
		"kind": "password", "salt": b64(salt), "wrapped": b64(wrapped),
		"kdf_m": 19456, "kdf_t": 2, "kdf_p": 1, "current_password": newPw,
	}); r.Code != 204 {
		t.Fatalf("Wrap neu schreiben: %d %s", r.Code, r.Body)
	}
	if r := e.do("GET", "/api/v1/e2e/backup/wrap?kind=password", nil, member); r.Code != 200 {
		t.Fatalf("nach Neuschreiben kein wrap_stale mehr: %d %s", r.Code, r.Body)
	}
}

// TestChangePasswordWithBackupWrap (4a): POST /api/v1/password mit backup_wrap schreibt Passwort
// und Einpackung in einer Anfrage.
func TestChangePasswordWithBackupWrap(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	salt := make([]byte, 16)
	wrapped := make([]byte, 60)
	r := e.do("POST", "/api/v1/password", map[string]any{
		"current_password": pw, "new_password": "ein ganz neues langes passwort",
		"backup_wrap": map[string]any{
			"salt": b64(salt), "wrapped": b64(wrapped), "kdf_m": 19456, "kdf_t": 2, "kdf_p": 1,
		},
	}, owner)
	if r.Code != 204 {
		t.Fatalf("Passwort mit backup_wrap ändern: %d %s", r.Code, r.Body)
	}
	// Erneute Anmeldung mit dem neuen Passwort.
	lr := e.do("POST", "/api/v1/login", map[string]any{"username": "chef", "password": "ein ganz neues langes passwort"}, nil)
	if lr.Code != 200 {
		t.Fatalf("Anmeldung mit neuem Passwort: %d %s", lr.Code, lr.Body)
	}
	c := lr.cookie()
	gr := e.do("GET", "/api/v1/e2e/backup/wrap?kind=password", nil, c)
	if gr.Code != 200 {
		t.Fatalf("Wrap wurde mitgeschrieben: %d %s", gr.Code, gr.Body)
	}
}

// TestBackupRecordsRemovedOnMembershipRemoval (10a): Entfernen aus einem Raum löscht die
// Sicherungsdatensätze dieses Kontos für diesen Raum.
func TestBackupRecordsRemovedOnMembershipRemoval(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	priv := e.mlsRoomFor(owner, "Geheim6", map[string]*http.Cookie{"anna": anna})
	m := e.mlsMsg(owner, priv, "m1")
	id := eventID(m)
	ct := b64([]byte("0123456789abcdefghijklmnopqrstuv"))
	if r := e.putBackupRecord(anna, id, priv, ct); r.Code != 201 {
		t.Fatalf("Anlegen: %d %s", r.Code, r.Body)
	}

	if r := e.do("DELETE", "/api/v1/rooms/"+priv+"/members/anna", nil, owner); r.Code != 204 {
		t.Fatalf("anna entfernen: %d %s", r.Code, r.Body)
	}

	var cnt int
	if err := e.db.Pool.QueryRow(context.Background(), `
		SELECT count(*) FROM e2e_backup_records br JOIN users u ON u.id = br.user_id
		WHERE u.username = 'anna'`).Scan(&cnt); err != nil {
		t.Fatal(err)
	}
	if cnt != 0 {
		t.Fatalf("Sicherungsdatensätze von anna müssten nach Entfernen weg sein, sind noch %d", cnt)
	}
}

func stringsRepeat(s string, n int) string {
	out := make([]byte, 0, len(s)*n)
	for i := 0; i < n; i++ {
		out = append(out, s...)
	}
	return string(out)
}

// TestAccountResetKeepsBackup (Vertrag 7): „Verschlüsselung zurücksetzen“ lässt Einpackungen und
// Sicherungsdatensätze stehen.
func TestAccountResetKeepsBackup(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	room := e.mlsRoomFor(owner, "Geheim7", nil)
	id := eventID(e.mlsMsg(owner, room, "m1"))
	if r := e.putBackupRecord(owner, id, room, b64([]byte("0123456789abcdefghijklmnopqrstuv"))); r.Code != 201 {
		t.Fatalf("Anlegen: %d %s", r.Code, r.Body)
	}
	if r := e.putBackupWrap(owner, map[string]any{"kind": "recovery", "wrapped": b64(make([]byte, 60)), "current_password": pw}); r.Code/100 != 2 {
		t.Fatalf("Einpackung: %d %s", r.Code, r.Body)
	}
	if r := e.resetAccountReq(owner, pw); r.Code != 204 {
		t.Fatalf("Reset: %d %s", r.Code, r.Body)
	}
	var recs, wraps int
	ctx := context.Background()
	if err := e.db.Pool.QueryRow(ctx, `SELECT count(*) FROM e2e_backup_records`).Scan(&recs); err != nil {
		t.Fatal(err)
	}
	if err := e.db.Pool.QueryRow(ctx, `SELECT count(*) FROM e2e_backup_wraps`).Scan(&wraps); err != nil {
		t.Fatal(err)
	}
	if recs != 1 || wraps != 1 {
		t.Fatalf("nach dem Reset müssen Sicherung und Einpackung bleiben: records=%d wraps=%d", recs, wraps)
	}
}

// TestChangePasswordBadWrapKeepsPassword (Vertrag 4a, atomar): Ist die mitgeschickte Einpackung
// ungültig, ändert sich auch das Passwort nicht.
func TestChangePasswordBadWrapKeepsPassword(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	r := e.do("POST", "/api/v1/password", map[string]any{
		"current_password": pw, "new_password": "ein ganz neues langes passwort",
		"backup_wrap": map[string]any{"salt": b64(make([]byte, 16)), "wrapped": b64(make([]byte, 59)), "kdf_m": 19456, "kdf_t": 2, "kdf_p": 1},
	}, owner)
	if r.Code != 400 {
		t.Fatalf("ungültige Einpackung muss abgelehnt werden: %d %s", r.Code, r.Body)
	}
	if lr := e.do("POST", "/api/v1/login", map[string]any{"username": "chef", "password": pw}, nil); lr.Code != 200 {
		t.Fatalf("altes Passwort muss weiter gelten: %d %s", lr.Code, lr.Body)
	}
	var n int
	if err := e.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM e2e_backup_wraps`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("keine Einpackung darf gespeichert sein: %d", n)
	}
}

// TestBackupWrapCreateOnlyConcurrent (Vertrag 3.4/5f): Zwei Geräte legen gleichzeitig an, genau
// eines gewinnt, das andere bekommt 409 wrap_exists — nie zwei Sicherungsschlüssel je Konto.
func TestBackupWrapCreateOnlyConcurrent(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	in := map[string]any{"kind": "password", "salt": b64(make([]byte, 16)), "wrapped": b64(make([]byte, 60)),
		"kdf_m": 19456, "kdf_t": 2, "kdf_p": 1, "create_only": true, "current_password": pw}
	codes := make(chan int, 2)
	for i := 0; i < 2; i++ {
		go func() { codes <- e.putBackupWrap(owner, in).Code }()
	}
	a, b := <-codes, <-codes
	if !((a/100 == 2 && b == 409) || (b/100 == 2 && a == 409)) {
		t.Fatalf("genau eine Anfrage darf anlegen: %d und %d", a, b)
	}
}

// TestBackupWrapCreateOnlyAtomicUnderForcedOverlap (Sicherheitsreview 2026-12-10, Befund B5): Vorher
// prüfte create_only per SELECT EXISTS und schrieb danach per Upsert, der überschreibt — zwischen
// den beiden Schritten konnte eine gleichzeitige Anfrage genau dieselbe Lücke sehen. Der Test
// erzwingt die Überschneidung über eine eigene, noch offene Transaktion, die die Konto-Zeile per
// FOR UPDATE sperrt und schon eine (recovery-)Einpackung angelegt, aber noch nicht committet hat:
// die HTTP-Anfrage (create_only, kind=password) muss an der Sperre warten, nach dem Commit den
// vorhandenen Stand sehen und mit 409 wrap_exists scheitern — in der Datenbank bleibt NUR die
// Einpackung der Testtransaktion stehen, nichts wird überschrieben.
func TestBackupWrapCreateOnlyAtomicUnderForcedOverlap(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	u, err := e.acc.UserByUsername(context.Background(), "chef")
	if err != nil {
		t.Fatal(err)
	}
	recoveryWrapped := bytes.Repeat([]byte{0x7a}, 60)

	tx, err := e.db.Pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(context.Background(), "SELECT 1 FROM users WHERE id = $1 FOR UPDATE", u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(context.Background(), `
		INSERT INTO e2e_backup_wraps (user_id, kind, wrapped, updated_at) VALUES ($1, 'recovery', $2, now())`,
		u.ID, recoveryWrapped); err != nil {
		t.Fatal(err)
	}
	// Die Testtransaktion hält jetzt die Zeilensperre und hat (noch nicht committet) schon eine
	// recovery-Einpackung angelegt.

	done := make(chan resp, 1)
	go func() {
		done <- e.putBackupWrap(owner, map[string]any{
			"kind": "password", "salt": b64(make([]byte, 16)), "wrapped": b64(make([]byte, 60)),
			"kdf_m": 19456, "kdf_t": 2, "kdf_p": 1, "create_only": true, "current_password": pw,
		})
	}()

	select {
	case <-done:
		t.Fatal("PUT .../wrap hätte an der offenen Transaktion blockieren müssen, ist aber schon zurück")
	case <-time.After(200 * time.Millisecond):
	}

	if err := tx.Commit(context.Background()); err != nil {
		t.Fatal(err)
	}

	var r resp
	select {
	case r = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("PUT .../wrap nach dem Commit nicht zurückgekehrt")
	}
	if r.Code != 409 || r.errCode() != "wrap_exists" {
		t.Fatalf("create_only müsste nach dem Commit scheitern: %d %s", r.Code, r.Body)
	}

	// In der Datenbank steht NUR die Einpackung der Testtransaktion (recovery), nichts wurde durch
	// die HTTP-Anfrage überschrieben oder zusätzlich angelegt.
	rows, err := e.db.Pool.Query(context.Background(), `SELECT kind, wrapped FROM e2e_backup_wraps WHERE user_id = $1`, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var kinds []string
	for rows.Next() {
		var kind string
		var wrapped []byte
		if err := rows.Scan(&kind, &wrapped); err != nil {
			t.Fatal(err)
		}
		kinds = append(kinds, kind)
		if kind == "recovery" && !bytes.Equal(wrapped, recoveryWrapped) {
			t.Fatalf("recovery-Einpackung wurde verändert: %x", wrapped)
		}
	}
	if len(kinds) != 1 || kinds[0] != "recovery" {
		t.Fatalf("erwartet genau eine (recovery-)Einpackung, gefunden: %v", kinds)
	}
}

// TestBackupWrapWriteRequiresFreshPassword (Sicherheitsreview 2026-12-10, Befund B3): PUT …/wrap
// verlangt current_password im Rumpf — ohne 400, mit falschem 403 password_mismatch, mit richtigem
// geht es durch. Eine erbeutete Sitzung ohne das Passwort kann den Wiederherstellungsweg also nicht
// ersetzen.
func TestBackupWrapWriteRequiresFreshPassword(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	in := map[string]any{"kind": "recovery", "wrapped": b64(make([]byte, 60))}

	if r := e.putBackupWrap(owner, in); r.Code != 400 || r.errCode() != "invalid_input" {
		t.Fatalf("ohne current_password: %d %s", r.Code, r.Body)
	}
	withWrong := map[string]any{"kind": "recovery", "wrapped": b64(make([]byte, 60)), "current_password": "ganz falsch und daneben"}
	if r := e.putBackupWrap(owner, withWrong); r.Code != 403 || r.errCode() != "password_mismatch" {
		t.Fatalf("falsches current_password: %d %s", r.Code, r.Body)
	}
	withRight := map[string]any{"kind": "recovery", "wrapped": b64(make([]byte, 60)), "current_password": pw}
	if r := e.putBackupWrap(owner, withRight); r.Code != 204 {
		t.Fatalf("richtiges current_password müsste gehen: %d %s", r.Code, r.Body)
	}

	// In der Datenbank darf ohne/mit falschem Passwort NICHTS geschrieben worden sein (keine
	// stillschweigende Teilausführung vor der Passwortprüfung).
	var n int
	if err := e.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM e2e_backup_wraps`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("erwartet genau eine Einpackung (von der erfolgreichen Anfrage), gefunden %d", n)
	}
}

// TestBackupWrapDeleteRequiresFreshPassword (Sicherheitsreview 2026-12-10, Befund B3): DELETE
// …/wrap?kind=recovery verlangt dieselbe frische Bestätigung; eine erbeutete Sitzung ohne das
// Passwort kann den Wiederherstellungsweg also auch nicht löschen.
func TestBackupWrapDeleteRequiresFreshPassword(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	if r := e.putBackupWrap(owner, map[string]any{"kind": "recovery", "wrapped": b64(make([]byte, 60)), "current_password": pw}); r.Code != 204 {
		t.Fatalf("Einpackung anlegen: %d %s", r.Code, r.Body)
	}

	if r := e.do("DELETE", "/api/v1/e2e/backup/wrap?kind=recovery", map[string]any{}, owner); r.Code != 400 || r.errCode() != "invalid_input" {
		t.Fatalf("ohne current_password: %d %s", r.Code, r.Body)
	}
	if r := e.do("DELETE", "/api/v1/e2e/backup/wrap?kind=recovery", map[string]any{"current_password": "ganz falsch"}, owner); r.Code != 403 || r.errCode() != "password_mismatch" {
		t.Fatalf("falsches current_password: %d %s", r.Code, r.Body)
	}
	// Die Einpackung ist nach den gescheiterten Versuchen unverändert noch da.
	if r := e.do("GET", "/api/v1/e2e/backup/wrap?kind=recovery", nil, owner); r.Code != 200 {
		t.Fatalf("Einpackung müsste noch da sein: %d %s", r.Code, r.Body)
	}
	if r := e.do("DELETE", "/api/v1/e2e/backup/wrap?kind=recovery", map[string]any{"current_password": pw}, owner); r.Code != 204 {
		t.Fatalf("richtiges current_password müsste löschen: %d %s", r.Code, r.Body)
	}
}
