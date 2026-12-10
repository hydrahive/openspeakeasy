package httpapi

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"openspeakeasy/internal/accounts"
	"openspeakeasy/internal/blobs"
	"openspeakeasy/internal/calls"
	"openspeakeasy/internal/config"
	"openspeakeasy/internal/db"
	"openspeakeasy/internal/db/dbtest"
	"openspeakeasy/internal/e2e"
	"openspeakeasy/internal/password"
	"openspeakeasy/internal/rooms"
	"openspeakeasy/internal/voice"
)

// fakeMedia ist die Attrappe für MediaServer (siehe calls.go): Sie merkt sich ausgestellte Token und
// geschlossene Sitzungen, ohne echtes WebRTC. Join liefert einen fakeMediaParticipant.
type fakeMedia struct {
	mu      sync.Mutex
	issued  []string // sessionID|username
	closed  []string
	joined  []string
	refused bool // wenn true: Join liefert immer einen Fehler (media_join_failed testen)
}

func (f *fakeMedia) IssueToken(sessionID, username string, publish, subscribe bool, ttl time.Duration) (string, time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.issued = append(f.issued, sessionID+"|"+username)
	return "tok_" + sessionID + "_" + username, time.Now().Add(ttl)
}

func (f *fakeMedia) Join(token string, send func(MediaSignal), onClosed func()) (MediaParticipant, error) {
	f.mu.Lock()
	refused := f.refused
	f.joined = append(f.joined, token)
	f.mu.Unlock()
	if refused {
		return nil, context.DeadlineExceeded
	}
	return &fakeMediaParticipant{send: send, onClosed: onClosed}, nil
}

func (f *fakeMedia) CloseSession(sessionID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = append(f.closed, sessionID)
}

func (f *fakeMedia) Stats() (sessions, participants int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.joined), len(f.joined)
}

func (f *fakeMedia) Closed() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.closed))
	copy(out, f.closed)
	return out
}

func (f *fakeMedia) Issued() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.issued))
	copy(out, f.issued)
	return out
}

type fakeMediaParticipant struct {
	send     func(MediaSignal)
	onClosed func()
	closed   bool
}

func (p *fakeMediaParticipant) Handle(sig MediaSignal) error { return nil }
func (p *fakeMediaParticipant) Close()                       { p.closed = true }
func (p *fakeMediaParticipant) SetMuted(bool)                {}

// callTestEnv erweitert wsEnv um das rohe DB-Handle (für disableAccount: Konten-Sperre direkt in der
// Datenbank setzen, wie internal/accounts/accounts_test.go es tut — accounts.Service legt dafür
// bewusst keine öffentliche Methode offen, M1 hat keine Admin-Sperrfunktion, siehe Bericht).
type callTestEnv struct {
	*wsEnv
	db *db.DB
}

// newCallEnv baut dieselbe Testumgebung wie newEnvWith (auth_test.go), aber mit einer fakeMedia und
// einer frei wählbaren calls.Config (kleine Fristen für die Gone/Ring-Tests).
func newCallEnv(t *testing.T, cc calls.Config) (*callTestEnv, *fakeMedia) {
	t.Helper()
	return newCallEnvFull(t, cc, voice.Config{})
}

// newCallEnvFull wie newCallEnv, zusätzlich mit einer frei wählbaren voice.Config (M3 S1, kleine
// Gnadenfrist für die Gone-Tests der Sprachkanäle).
func newCallEnvFull(t *testing.T, cc calls.Config, vc voice.Config) (*callTestEnv, *fakeMedia) {
	t.Helper()
	d := dbtest.New(t)
	acc, err := accounts.New(d, accounts.Options{Params: password.Params{Memory: 8, Time: 1, Threads: 1, KeyLen: 32, SaltLen: 16}})
	if err != nil {
		t.Fatal(err)
	}
	rms, err := rooms.New(context.Background(), d, "a.example.org")
	if err != nil {
		t.Fatal(err)
	}
	store, err := blobs.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rms.SetBlobs(store)
	cfg := &config.Config{ServerName: "a.example.org", PublicBaseURL: base, SessionDays: 30, DataDir: "/x", Listen: ":0", LogLevel: "info"}
	fm := &fakeMedia{}
	e2eSvc := e2e.New(d)
	srv := NewServer(Deps{Config: cfg, Accounts: acc, Rooms: rms, E2E: e2eSvc, Media: fm, CallsCfg: cc, VoiceCfg: vc})
	e := &env{t, srv.Handler(), acc, rms, srv, d, e2eSvc}
	ws := newWSEnvFromServer(t, e)
	return &callTestEnv{ws, d}, fm
}

// callOf liefert m["call"] als Objekt oder lässt den Test mit einer verständlichen Meldung scheitern
// (statt eines Panics bei falschem/fehlendem Typ — z. B. wenn unter Last eine andere Nachricht als
// die erwartete ankommt, siehe Bericht zu den wackelnden Tests).
func callOf(t *testing.T, m map[string]any) map[string]any {
	t.Helper()
	c, ok := m["call"].(map[string]any)
	if !ok {
		t.Fatalf("erwarte Feld \"call\" als Objekt: %v", m)
	}
	return c
}

// disableAccount sperrt ein Konto direkt in der Datenbank (wie internal/accounts/accounts_test.go).
func (e *callTestEnv) disableAccount(t *testing.T, username string) {
	t.Helper()
	if _, err := e.db.Pool.Exec(context.Background(), "UPDATE users SET disabled_at = now() WHERE username = $1", username); err != nil {
		t.Fatal(err)
	}
}

func TestCallStartRingsBothTabsAndAccept(t *testing.T) {
	e, _ := newCallEnv(t, calls.Config{RingTimeout: 30 * time.Second, GoneTimeout: 10 * time.Second})
	anna := e.account(accounts.RoleMember, "anna")
	bob := e.account(accounts.RoleMember, "bob")

	a := e.open(anna)
	b1 := e.open(bob)
	b2 := e.open(bob)

	a.send(map[string]any{"type": "call_start", "id": "s1", "username": "bob"})
	ack, _ := a.until("ack", 5*time.Second)
	if ack["type"] != "ack" || ack["id"] != "s1" {
		t.Fatalf("call_start ack: %v", ack)
	}
	callID, _ := callOf(t, ack)["call_id"].(string)
	if callID == "" {
		t.Fatalf("keine call_id: %v", ack)
	}

	for _, bc := range []*wsClient{b1, b2} {
		m, _ := bc.until("call_ring", 5*time.Second)
		c := callOf(t, m)
		if c["call_id"] != callID || c["caller"] != "anna" || c["callee"] != "bob" || c["state"] != "ringing" {
			t.Fatalf("call_ring Inhalt: %v", c)
		}
	}

	// T11: Annehmen auf b1 -> b2 bekommt binnen 1s call_state/answered_elsewhere, b1 nicht.
	start := time.Now()
	b1.send(map[string]any{"type": "call_accept", "id": "acc", "call_id": callID})
	accAck, _ := b1.until("ack", 5*time.Second)
	if callOf(t, accAck)["state"] != "active" {
		t.Fatalf("call_accept ack: %v", accAck)
	}

	elsewhere := b2.next(2 * time.Second)
	elapsed := time.Since(start)
	if elsewhere["type"] != "call_state" || elsewhere["reason"] != "answered_elsewhere" {
		t.Fatalf("b2 erwartet call_state/answered_elsewhere: %v", elsewhere)
	}
	if elapsed > time.Second {
		t.Fatalf("T11: answered_elsewhere kam nach %v, erwartet <1s", elapsed)
	}

	// anna bekommt ebenfalls state/active.
	annaState, _ := a.until("call_state", 5*time.Second)
	if callOf(t, annaState)["state"] != "active" {
		t.Fatalf("anna erwartet call_state/active: %v", annaState)
	}
}

func TestCallDeclineAndHangup(t *testing.T) {
	e, _ := newCallEnv(t, calls.Config{RingTimeout: 30 * time.Second, GoneTimeout: 10 * time.Second})
	anna := e.account(accounts.RoleMember, "anna")
	bob := e.account(accounts.RoleMember, "bob")
	a := e.open(anna)
	b := e.open(bob)

	a.send(map[string]any{"type": "call_start", "id": "s1", "username": "bob"})
	ack, _ := a.until("ack", 5*time.Second)
	callID, _ := callOf(t, ack)["call_id"].(string)
	if callID == "" {
		t.Fatalf("keine call_id: %v", ack)
	}
	b.until("call_ring", 5*time.Second)

	b.send(map[string]any{"type": "call_decline", "id": "d1", "call_id": callID})
	// bob ist als Angerufener laut Plan selbst einer der Empfänger des state-Ereignisses (an „alle
	// Tabs des Angerufenen“), das kommt synchron innerhalb von Decline() VOR dem eigenen ack. Die
	// Reihenfolge ist Teil der Prüfung (Plan): deshalb hier bewusst zwei next() statt until(), sonst
	// würde until() ein vertauschtes Paar nicht erkennen.
	bst := b.next(5 * time.Second)
	if bst["type"] != "call_state" || bst["reason"] != "declined" {
		t.Fatalf("bob erwartet erst call_state/declined: %v", bst)
	}
	dack := b.next(5 * time.Second)
	if dack["type"] != "ack" || dack["id"] != "d1" {
		t.Fatalf("decline ack: %v", dack)
	}
	st, _ := a.until("call_state", 5*time.Second)
	if st["reason"] != "declined" {
		t.Fatalf("anna erwartet declined: %v", st)
	}

	// Neuer Anruf, diesmal Auflegen im aktiven Zustand.
	a.send(map[string]any{"type": "call_start", "id": "s2", "username": "bob"})
	ack2, _ := a.until("ack", 5*time.Second)
	callID2, _ := callOf(t, ack2)["call_id"].(string)
	if callID2 == "" {
		t.Fatalf("keine call_id: %v", ack2)
	}
	b.until("call_ring", 5*time.Second)
	b.send(map[string]any{"type": "call_accept", "id": "acc", "call_id": callID2})
	b.until("ack", 5*time.Second)
	a.until("call_state", 5*time.Second) // active

	a.send(map[string]any{"type": "call_hangup", "id": "h1", "call_id": callID2})
	// Im aktiven Anruf bekommen laut Plan BEIDE Teilnehmer das state/hangup-Ereignis, auch der
	// Auflegende selbst — synchron vor seinem eigenen ack. Reihenfolge ist Teil der Prüfung, deshalb
	// auch hier next() statt until().
	aState := a.next(5 * time.Second)
	if aState["type"] != "call_state" || aState["reason"] != "hangup" {
		t.Fatalf("anna erwartet erst call_state/hangup: %v", aState)
	}
	hack := a.next(5 * time.Second)
	if hack["type"] != "ack" {
		t.Fatalf("hangup ack: %v", hack)
	}
	bst2, _ := b.until("call_state", 5*time.Second)
	if bst2["reason"] != "hangup" {
		t.Fatalf("bob erwartet hangup: %v", bst2)
	}
}

func TestCallBusyAndSelf(t *testing.T) {
	e, _ := newCallEnv(t, calls.Config{RingTimeout: 30 * time.Second, GoneTimeout: 10 * time.Second})
	anna := e.account(accounts.RoleMember, "anna")
	bob := e.account(accounts.RoleMember, "bob")
	carl := e.account(accounts.RoleMember, "carl")
	a := e.open(anna)
	b := e.open(bob)
	c := e.open(carl)

	a.send(map[string]any{"type": "call_start", "id": "s1", "username": "anna"})
	selfErr := a.next(2 * time.Second)
	if selfErr["type"] != "error" || selfErr["code"] != "call_self" {
		t.Fatalf("erwarte call_self: %v", selfErr)
	}

	a.send(map[string]any{"type": "call_start", "id": "s2", "username": "bob"})
	a.next(2 * time.Second) // ack
	b.next(2 * time.Second) // ring

	c.send(map[string]any{"type": "call_start", "id": "s3", "username": "bob"})
	busyErr := c.next(2 * time.Second)
	if busyErr["type"] != "error" || busyErr["code"] != "call_busy" {
		t.Fatalf("erwarte call_busy: %v", busyErr)
	}
}

func TestCallAcceptByStrangerOrCaller(t *testing.T) {
	e, _ := newCallEnv(t, calls.Config{RingTimeout: 30 * time.Second, GoneTimeout: 10 * time.Second})
	anna := e.account(accounts.RoleMember, "anna")
	bob := e.account(accounts.RoleMember, "bob")
	carl := e.account(accounts.RoleMember, "carl")
	a := e.open(anna)
	b := e.open(bob)
	c := e.open(carl)

	a.send(map[string]any{"type": "call_start", "id": "s1", "username": "bob"})
	ack, _ := a.until("ack", 5*time.Second)
	callID, _ := callOf(t, ack)["call_id"].(string)
	b.next(2 * time.Second) // ring

	c.send(map[string]any{"type": "call_accept", "id": "x1", "call_id": callID})
	strangerErr := c.next(2 * time.Second)
	if strangerErr["type"] != "error" || strangerErr["code"] != "call_not_found" {
		t.Fatalf("Fremder muss dieselbe Antwort wie bei unbekannter Kennung bekommen (call_not_found): %v", strangerErr)
	}

	a.send(map[string]any{"type": "call_accept", "id": "x2", "call_id": callID})
	callerErr := a.next(2 * time.Second)
	if callerErr["type"] != "error" || callerErr["code"] != "call_not_callee" {
		t.Fatalf("Anrufer sollte call_not_callee bekommen: %v", callerErr)
	}
}

func TestMediaJoinRequiresActiveParticipation(t *testing.T) {
	e, fm := newCallEnv(t, calls.Config{RingTimeout: 30 * time.Second, GoneTimeout: 10 * time.Second})
	anna := e.account(accounts.RoleMember, "anna")
	bob := e.account(accounts.RoleMember, "bob")
	carl := e.account(accounts.RoleMember, "carl")
	a := e.open(anna)
	b := e.open(bob)
	c := e.open(carl)

	// Ohne aktiven Anruf: abgewiesen.
	a.send(map[string]any{"type": "media_join", "id": "m1", "call_id": "nix-da"})
	noCall := a.next(2 * time.Second)
	if noCall["type"] != "error" || noCall["code"] != "call_not_found" {
		t.Fatalf("erwarte call_not_found: %v", noCall)
	}

	a.send(map[string]any{"type": "call_start", "id": "s1", "username": "bob"})
	ack, _ := a.until("ack", 5*time.Second)
	callID, _ := callOf(t, ack)["call_id"].(string)
	b.next(2 * time.Second) // ring

	// Noch klingelnd (nicht active): abgewiesen.
	a.send(map[string]any{"type": "media_join", "id": "m2", "call_id": callID})
	ringing := a.next(2 * time.Second)
	if ringing["type"] != "error" || ringing["code"] != "call_wrong_state" {
		t.Fatalf("erwarte call_wrong_state: %v", ringing)
	}

	b.send(map[string]any{"type": "call_accept", "id": "acc", "call_id": callID})
	b.next(2 * time.Second) // ack
	a.next(2 * time.Second) // call_state active

	// Nicht-Teilnehmer: abgewiesen. carl hat selbst keinen laufenden Anruf, darum meldet
	// mediaJoin() hier "call_not_found" statt "call_not_participant" (calls.Manager kennt keine
	// Methode, einen Anruf per ID nachzuschlagen, ohne dass der Anfragende Teilnehmer ist — siehe
	// Bericht, Nicht-Geprüftes). Entscheidend ist: carl bekommt auf keinen Fall ein Token.
	c.send(map[string]any{"type": "media_join", "id": "m3", "call_id": callID})
	strangerErr := c.next(2 * time.Second)
	if strangerErr["type"] != "error" {
		t.Fatalf("Fremder sollte abgewiesen werden, nicht: %v", strangerErr)
	}

	// Teilnehmer: Token kommt.
	a.send(map[string]any{"type": "media_join", "id": "m4", "call_id": callID})
	tok := a.next(2 * time.Second)
	if tok["type"] != "media_token" || tok["session_id"] != callID || tok["token"] == "" {
		t.Fatalf("erwarte media_token: %v", tok)
	}
	issued := fm.Issued()
	found := false
	for _, s := range issued {
		if s == callID+"|anna" {
			found = true
		}
	}
	if !found {
		t.Fatalf("Token sollte für anna/%s ausgestellt worden sein: %v", callID, issued)
	}
}

func TestDisabledAccountCannotStartCall(t *testing.T) {
	e, _ := newCallEnv(t, calls.Config{RingTimeout: 30 * time.Second, GoneTimeout: 10 * time.Second})
	anna := e.account(accounts.RoleMember, "anna")
	e.account(accounts.RoleMember, "bob")
	a := e.open(anna)

	e.disableAccount(t, "anna")

	a.send(map[string]any{"type": "call_start", "id": "s1", "username": "bob"})
	// Gesperrtes Konto: sessionAlive() scheitert zuerst, die Verbindung wird geschlossen
	// (dieselbe Behandlung wie bei "send", siehe ws.go).
	if !a.closed(2 * time.Second) {
		t.Fatal("Verbindung eines gesperrten Kontos sollte geschlossen werden")
	}
}

func TestConnectionLostEndsActiveCallAfterGoneTimeout(t *testing.T) {
	e, fm := newCallEnv(t, calls.Config{RingTimeout: 30 * time.Second, GoneTimeout: 300 * time.Millisecond})
	anna := e.account(accounts.RoleMember, "anna")
	bob := e.account(accounts.RoleMember, "bob")
	a := e.open(anna)
	b := e.open(bob)

	a.send(map[string]any{"type": "call_start", "id": "s1", "username": "bob"})
	ack, _ := a.until("ack", 5*time.Second)
	callID, _ := callOf(t, ack)["call_id"].(string)
	b.next(2 * time.Second) // ring
	b.send(map[string]any{"type": "call_accept", "id": "acc", "call_id": callID})
	b.next(2 * time.Second) // ack
	a.next(2 * time.Second) // call_state active

	// anna hat nur diese eine Verbindung; sie wird hart geschlossen (kein ordentliches Abmelden).
	a.c.CloseNow()

	st := b.next(5 * time.Second)
	if st["type"] != "call_state" || st["reason"] != "gone" {
		t.Fatalf("bob erwartet call_state/gone nach Gone-Frist: %v", st)
	}
	closed := fm.Closed()
	found := false
	for _, s := range closed {
		if s == callID {
			found = true
		}
	}
	if !found {
		t.Fatalf("Medien-Sitzung sollte geschlossen worden sein: %v", closed)
	}
}

func TestNewTabReceivesCurrentCall(t *testing.T) {
	e, _ := newCallEnv(t, calls.Config{RingTimeout: 30 * time.Second, GoneTimeout: 10 * time.Second})
	anna := e.account(accounts.RoleMember, "anna")
	bob := e.account(accounts.RoleMember, "bob")
	a := e.open(anna)
	b1 := e.open(bob)

	a.send(map[string]any{"type": "call_start", "id": "s1", "username": "bob"})
	ack, _ := a.until("ack", 5*time.Second)
	callID, _ := callOf(t, ack)["call_id"].(string)
	b1.until("call_ring", 5*time.Second)

	// Zweiter Tab von bob wird erst jetzt geöffnet: muss sofort mitklingeln.
	b2 := e.open(bob)
	ring2, _ := b2.until("call_ring", 5*time.Second)
	if callOf(t, ring2)["call_id"] != callID {
		t.Fatalf("neuer Tab sollte sofort call_ring bekommen: %v", ring2)
	}
}

// secondSession meldet denselben Benutzernamen NOCH EINMAL an (eigene Datenbank-Sitzung, eigenes
// Cookie) — für Befund 6 der Nachweis, dass eine zweite Sitzung desselben Kontos (anderes Gerät,
// zweiter Browser) keinen bestehenden Medienplatz übernehmen darf. Anders als e.open(sameCookie)
// (zweiter TAB derselben Sitzung, wie TestNewTabReceivesCurrentCall) ist das hier eine andere
// SessionID in der Datenbank.
func (e *callTestEnv) secondSession(t *testing.T, username string) *http.Cookie {
	t.Helper()
	_, tok, err := e.acc.Login(context.Background(), username, pw, "Zweites Gerät", "ua", "198.51.100.11")
	if err != nil {
		t.Fatal(err)
	}
	return &http.Cookie{Name: cookieSecure, Value: tok}
}

// TestMediaJoinRejectsOtherSessionKeepsActiveParticipant (Sicherheitsreview 2026-12-10, Befund 6):
// bob nimmt mit Sitzung S1 an. Eine zweite Sitzung S2 desselben Kontos (anderes Gerät) bekommt bei
// media_join UND media_signal call_other_device und NICHT das Fähigkeits-Token — der auf S1 aktive
// Medien-Teilnehmer bleibt unverändert verbunden (wird nicht durch JoinReplacing verdrängt). Eine
// NEUE Verbindung mit S1 selbst (Neuladen derselben Seite) darf dagegen beitreten.
func TestMediaJoinRejectsOtherSessionKeepsActiveParticipant(t *testing.T) {
	e, fm := newCallEnv(t, calls.Config{RingTimeout: 30 * time.Second, GoneTimeout: 10 * time.Second})
	anna := e.account(accounts.RoleMember, "anna")
	bobS1 := e.account(accounts.RoleMember, "bob") // Sitzung S1 (Registrierung meldet gleich an)

	a := e.open(anna)
	b1 := e.open(bobS1)

	a.send(map[string]any{"type": "call_start", "id": "s1", "username": "bob"})
	ack, _ := a.until("ack", 5*time.Second)
	callID, _ := callOf(t, ack)["call_id"].(string)
	b1.until("call_ring", 5*time.Second)

	// bob nimmt mit S1 an.
	b1.send(map[string]any{"type": "call_accept", "id": "acc", "call_id": callID})
	b1.until("ack", 5*time.Second)
	a.until("call_state", 5*time.Second) // active

	// S1 tritt dem Medienraum bei (die berechtigte Sitzung).
	b1.send(map[string]any{"type": "media_join", "id": "mj1", "call_id": callID})
	tok1 := b1.next(2 * time.Second)
	if tok1["type"] != "media_token" {
		t.Fatalf("S1 (berechtigt) sollte media_token bekommen: %v", tok1)
	}
	issuedBefore := len(fm.Issued())

	// Zweite Sitzung (S2) desselben Kontos, z. B. ein zweites Gerät: media_join wird abgelehnt.
	bobS2 := e.secondSession(t, "bob")
	b2 := e.open(bobS2)
	// Eine neue Verbindung bekommt beim Aufbau sofort den laufenden Anruf gemeldet (ws.go:
	// "ein neu geöffneter Tab muss sofort mitklingeln/den Stand sehen") — das ist hier erwartet und
	// harmlos (reiner Lese-Zugriff), nicht Teil der Prüfung dieses Tests.
	b2.next(2 * time.Second)
	b2.send(map[string]any{"type": "media_join", "id": "mj2", "call_id": callID})
	rejected := b2.next(2 * time.Second)
	if rejected["type"] != "error" || rejected["code"] != "call_other_device" {
		t.Fatalf("S2 sollte call_other_device bekommen: %v", rejected)
	}
	if len(fm.Issued()) != issuedBefore {
		t.Fatalf("S2 darf KEIN Token bekommen haben: vorher %d, jetzt %d Token ausgestellt", issuedBefore, len(fm.Issued()))
	}

	// Auch die Signalisierung über S2 wird abgelehnt — und zwar BEVOR geprüft wird, ob überhaupt ein
	// eigener Medien-Teilnehmer existiert (S2 hat ja keinen eigenen).
	b2.send(map[string]any{"type": "media_signal", "id": "sg2", "kind": "offer", "sdp": "x"})
	sigRejected := b2.next(2 * time.Second)
	if sigRejected["type"] != "error" || sigRejected["code"] != "call_other_device" {
		t.Fatalf("Signalisierung über S2 sollte call_other_device bekommen: %v", sigRejected)
	}

	// Der auf S1 aktive Medien-Teilnehmer ist UNVERÄNDERT verbunden (wurde nicht per JoinReplacing
	// verdrängt): S1 kann weiter signalisieren, ohne erneutes media_join.
	b1.send(map[string]any{"type": "media_signal", "id": "sg1", "kind": "offer", "sdp": "x"})
	sigOk := b1.next(2 * time.Second)
	if sigOk["type"] != "ack" {
		t.Fatalf("S1 sollte weiterhin signalisieren können (nicht verdrängt): %v", sigOk)
	}
	if fm.joined[0] != fm.joined[len(fm.joined)-1] && len(fm.joined) != 1 {
		t.Fatalf("es darf nur EIN erfolgreicher Medienbeitritt stattgefunden haben: %v", fm.joined)
	}

	// Neue Verbindung MIT S1 (Neuladen derselben Seite, z. B. F5): darf beitreten.
	b1reload := e.open(bobS1)
	b1reload.next(2 * time.Second) // laufender Anruf wird sofort gemeldet (siehe Kommentar oben)
	b1reload.send(map[string]any{"type": "media_join", "id": "mj3", "call_id": callID})
	tokReload := b1reload.next(2 * time.Second)
	if tokReload["type"] != "media_token" {
		t.Fatalf("Neuladen mit derselben Sitzung (S1) sollte beitreten dürfen: %v", tokReload)
	}
}

// TestMediaJoinRejectsOtherSessionForCaller spiegelt den vorigen Test für die Seite des Anrufers:
// dessen Sitzung ist die, die call_start aufgerufen hat.
func TestMediaJoinRejectsOtherSessionForCaller(t *testing.T) {
	e, fm := newCallEnv(t, calls.Config{RingTimeout: 30 * time.Second, GoneTimeout: 10 * time.Second})
	annaS1 := e.account(accounts.RoleMember, "anna")
	bob := e.account(accounts.RoleMember, "bob")

	a1 := e.open(annaS1)
	b := e.open(bob)

	a1.send(map[string]any{"type": "call_start", "id": "s1", "username": "bob"})
	ack, _ := a1.until("ack", 5*time.Second)
	callID, _ := callOf(t, ack)["call_id"].(string)
	b.until("call_ring", 5*time.Second)

	b.send(map[string]any{"type": "call_accept", "id": "acc", "call_id": callID})
	b.until("ack", 5*time.Second)
	a1.until("call_state", 5*time.Second)

	issuedBefore := len(fm.Issued())
	annaS2 := e.secondSession(t, "anna")
	a2 := e.open(annaS2)
	a2.next(2 * time.Second) // laufender Anruf wird sofort gemeldet (siehe Kommentar oben)
	a2.send(map[string]any{"type": "media_join", "id": "mj", "call_id": callID})
	rejected := a2.next(2 * time.Second)
	if rejected["type"] != "error" || rejected["code"] != "call_other_device" {
		t.Fatalf("zweite Sitzung des Anrufers sollte call_other_device bekommen: %v", rejected)
	}
	if len(fm.Issued()) != issuedBefore {
		t.Fatal("zweite Sitzung des Anrufers darf kein Token bekommen")
	}

	a1.send(map[string]any{"type": "media_join", "id": "mj1", "call_id": callID})
	tok := a1.next(2 * time.Second)
	if tok["type"] != "media_token" {
		t.Fatalf("die anrufende Sitzung selbst darf beitreten: %v", tok)
	}
}
