package accounts

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"openspeakeasy/internal/db/dbtest"
	"openspeakeasy/internal/password"
)

// Schwache Hash-Parameter nur für schnelle Tests; das Verhalten ist dasselbe.
var fast = password.Params{Memory: 8, Time: 1, Threads: 1, KeyLen: 32, SaltLen: 16}

func newSvc(t *testing.T) *Service {
	t.Helper()
	s, err := New(dbtest.New(t), Options{Params: fast})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

const pw = "korrektes pferd batterie"

func invite(t *testing.T, s *Service, uses int, ttl time.Duration) string {
	t.Helper()
	_, tok, err := s.CreateInvite(context.Background(), nil, RoleMember, uses, ttl, "")
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func reg(s *Service, tok, name string) (User, string, error) {
	return s.Register(context.Background(), tok, name, "Anna", pw, "Browser", "ua", "198.51.100.1")
}

func TestRegisterLoginAuthenticate(t *testing.T) {
	s := newSvc(t)
	ctx := context.Background()
	u, sess, err := reg(s, invite(t, s, 1, time.Hour), "Anna ")
	if err != nil {
		t.Fatal(err)
	}
	if u.Username != "anna" || u.Role != RoleMember {
		t.Fatalf("Benutzer: %+v", u)
	}
	got, se, err := s.Authenticate(ctx, sess)
	if err != nil || got.ID != u.ID || se.DeviceName != "Browser" {
		t.Fatalf("Authenticate nach Registrierung: %v %+v", err, got)
	}
	u2, tok2, err := s.Login(ctx, "ANNA", pw, "Zweites Gerät", "ua2", "198.51.100.1")
	if err != nil || u2.ID != u.ID || tok2 == sess {
		t.Fatalf("Login: %v", err)
	}
	if list, _ := s.ListSessions(ctx, u.ID); len(list) != 2 {
		t.Fatalf("zwei Sitzungen erwartet, %d", len(list))
	}
}

func TestInviteRules(t *testing.T) {
	s := newSvc(t)
	ctx := context.Background()
	// verbraucht
	tok := invite(t, s, 1, time.Hour)
	if _, _, err := reg(s, tok, "eins"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := reg(s, tok, "zwei"); !errors.Is(err, ErrInviteUnusable) {
		t.Fatalf("verbrauchte Einladung: %v", err)
	}
	// mehrfach verwendbar
	tok3 := invite(t, s, 2, time.Hour)
	for _, n := range []string{"drei", "vier"} {
		if _, _, err := reg(s, tok3, n); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := reg(s, tok3, "fuenf"); !errors.Is(err, ErrInviteUnusable) {
		t.Fatalf("dritte Verwendung: %v", err)
	}
	// zurückgezogen
	inv, tok4, _ := s.CreateInvite(ctx, nil, RoleMember, 1, time.Hour, "")
	if err := s.RevokeInvite(ctx, inv.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := reg(s, tok4, "sechs"); !errors.Is(err, ErrInviteUnusable) {
		t.Fatalf("zurückgezogene Einladung: %v", err)
	}
	// abgelaufen
	tok5 := invite(t, s, 1, time.Hour)
	if _, err := s.db.Pool.Exec(ctx, "UPDATE invites SET expires_at = now() - interval '1 second' WHERE token_hash = $1", HashToken(tok5)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := reg(s, tok5, "sieben"); !errors.Is(err, ErrInviteUnusable) {
		t.Fatalf("abgelaufene Einladung: %v", err)
	}
	// unbekannt
	if _, _, err := reg(s, "gibt-es-nicht", "acht"); !errors.Is(err, ErrInvalidInvite) {
		t.Fatalf("unbekannte Einladung: %v", err)
	}
	// Eine abgewiesene Registrierung legt kein Konto an
	var n int
	_ = s.db.Pool.QueryRow(ctx, "SELECT count(*) FROM users WHERE username IN ('zwei','fuenf','sechs','sieben','acht')").Scan(&n)
	if n != 0 {
		t.Fatalf("%d Konten trotz abgewiesener Einladung", n)
	}
}

// Zehn gleichzeitige Registrierungen mit einer Einladung für eine Verwendung: genau eine gelingt.
func TestInviteCannotBeUsedTwiceConcurrently(t *testing.T) {
	s := newSvc(t)
	tok := invite(t, s, 1, time.Hour)
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			name := "nutzer" + string(rune('a'+i))
			if _, _, err := reg(s, tok, name); err == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if ok != 1 {
		t.Fatalf("genau eine Registrierung erwartet, %d gelungen", ok)
	}
	var users, uses int
	_ = s.db.Pool.QueryRow(context.Background(), "SELECT (SELECT count(*) FROM users), (SELECT uses FROM invites)").Scan(&users, &uses)
	if users != 1 || uses != 1 {
		t.Fatalf("Konten=%d Verwendungen=%d", users, uses)
	}
}

func TestUsernameTakenKeepsInvite(t *testing.T) {
	s := newSvc(t)
	if _, _, err := reg(s, invite(t, s, 1, time.Hour), "anna"); err != nil {
		t.Fatal(err)
	}
	tok := invite(t, s, 1, time.Hour)
	if _, _, err := reg(s, tok, "ANNA"); !errors.Is(err, ErrUsernameTaken) {
		t.Fatalf("vergebener Name: %v", err)
	}
	if _, _, err := reg(s, tok, "berta"); err != nil {
		t.Fatalf("Einladung muss nach Namenskonflikt noch gelten: %v", err)
	}
}

func TestInputValidation(t *testing.T) {
	s := newSvc(t)
	tok := invite(t, s, 10, time.Hour)
	for name, f := range map[string]func() error{
		"Name zu kurz":     func() error { _, _, e := reg(s, tok, "ab"); return e },
		"Name mit Zeichen": func() error { _, _, e := reg(s, tok, "a b!c"); return e },
		"Passwort kurz": func() error {
			_, _, e := s.Register(context.Background(), tok, "pwkurz", "A", "kurz", "d", "u", "198.51.100.1")
			return e
		},
		"Anzeigename leer": func() error {
			_, _, e := s.Register(context.Background(), tok, "leerername", "  ", pw, "d", "u", "198.51.100.1")
			return e
		},
		"Anzeigename Steuerzeichen": func() error {
			_, _, e := s.Register(context.Background(), tok, "steuername", "A\u202eB", pw, "d", "u", "198.51.100.1")
			return e
		},
	} {
		var ie ErrInput
		if err := f(); !errors.As(err, &ie) {
			t.Errorf("%s: ErrInput erwartet, war %v", name, err)
		}
	}
}

func TestLoginThrottleAndUnknownUserSameTreatment(t *testing.T) {
	s := newSvc(t)
	ctx := context.Background()
	if _, _, err := reg(s, invite(t, s, 1, time.Hour), "anna"); err != nil {
		t.Fatal(err)
	}
	ip := "198.51.100.77"
	for i := 0; i < ThrottleMax; i++ {
		name := "anna"
		if i%2 == 0 {
			name = "gibtsnicht" // unbekannt und falsches Passwort werden gleich gezählt
		}
		if _, _, err := s.Login(ctx, name, "falsch-falsch-falsch", "d", "u", ip); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("Versuch %d: %v", i, err)
		}
	}
	// Jetzt ist die Adresse gesperrt, auch mit dem richtigen Passwort
	var th ErrThrottled
	if _, _, err := s.Login(ctx, "anna", pw, "d", "u", ip); !errors.As(err, &th) || th.RetryAfter <= 0 || th.RetryAfter > ThrottleWindow {
		t.Fatalf("Sperre erwartet: %v", err)
	}
	// Anna hat von dieser Adresse 5 Fehlversuche (unter der Grenze von 10): Von einer anderen Adresse darf sie hinein.
	if _, _, err := s.Login(ctx, "anna", pw, "d", "u", "198.51.100.79"); err != nil {
		t.Fatalf("anna darf von anderer Adresse hinein: %v", err)
	}
	// Sperre je Benutzername: 10 Fehlversuche gegen "opfer" von 10 verschiedenen Adressen sperren den Namen
	for i := 0; i < ThrottleMax; i++ {
		ipx := "203.0.113." + string(rune('0'+i))
		if _, _, err := s.Login(ctx, "opfer", "falsch-falsch-falsch", "d", "u", ipx); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("Versuch %d gegen opfer: %v", i, err)
		}
	}
	if _, _, err := s.Login(ctx, "opfer", pw, "d", "u", "203.0.113.99"); !errors.As(err, &th) {
		t.Fatalf("Sperre je Benutzername erwartet (neue Adresse, gleicher Name): %v", err)
	}
	// Nach Ablauf des Fensters ist die Sperre weg
	if _, err := s.db.Pool.Exec(ctx, "UPDATE login_failures SET at = now() - interval '11 minutes'"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Login(ctx, "anna", pw, "d", "u", ip); err != nil {
		t.Fatalf("nach Ablauf muss der Login gehen: %v", err)
	}
}

func TestSessionRevokeExpiryAndOwnership(t *testing.T) {
	s := newSvc(t)
	ctx := context.Background()
	u1, t1, _ := reg(s, invite(t, s, 1, time.Hour), "anna")
	u2, t2, _ := reg(s, invite(t, s, 1, time.Hour), "bob")
	_, se1, _ := s.Authenticate(ctx, t1)
	// Fremde Sitzung beenden geht nicht
	if err := s.RevokeSession(ctx, u2.ID, se1.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("fremde Sitzung: %v", err)
	}
	if _, _, err := s.Authenticate(ctx, t1); err != nil {
		t.Fatal("Sitzung von anna muss noch gelten")
	}
	// Eigene beenden: sofort wirksam
	if err := s.RevokeSession(ctx, u1.ID, se1.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Authenticate(ctx, t1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("beendete Sitzung muss sofort ungültig sein: %v", err)
	}
	// Abgelaufene Sitzung
	if _, err := s.db.Pool.Exec(ctx, "UPDATE sessions SET expires_at = now() - interval '1 second' WHERE user_id = $1", u2.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Authenticate(ctx, t2); !errors.Is(err, ErrNotFound) {
		t.Fatalf("abgelaufene Sitzung: %v", err)
	}
	// Deaktiviertes Konto
	_, t3, _ := s.Login(ctx, "anna", pw, "d", "u", "198.51.100.1")
	if _, err := s.db.Pool.Exec(ctx, "UPDATE users SET disabled_at = now() WHERE id = $1", u1.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Authenticate(ctx, t3); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Sitzung eines deaktivierten Kontos: %v", err)
	}
	if _, _, err := s.Login(ctx, "anna", pw, "d", "u", "198.51.100.1"); !errors.Is(err, ErrDisabled) {
		t.Fatalf("Login deaktiviertes Konto: %v", err)
	}
}

func TestTokensStoredOnlyAsHash(t *testing.T) {
	s := newSvc(t)
	ctx := context.Background()
	inv, itok, _ := s.CreateInvite(ctx, nil, RoleMember, 1, time.Hour, "")
	_, stok, _ := reg(s, itok, "anna")
	for _, q := range []string{"SELECT encode(token_hash,'escape') FROM invites WHERE id = " + "$1", "SELECT encode(token_hash,'escape') FROM sessions WHERE id = (SELECT max(id) FROM sessions) AND $1 > 0"} {
		var v string
		if err := s.db.Pool.QueryRow(ctx, q, inv.ID).Scan(&v); err != nil {
			t.Fatal(err)
		}
		if v == itok || v == stok || strings.Contains(v, itok) || strings.Contains(v, stok) {
			t.Fatal("Token im Klartext gespeichert")
		}
	}
	var dump string
	_ = s.db.Pool.QueryRow(ctx, "SELECT string_agg(password_hash, ',') FROM users").Scan(&dump)
	if strings.Contains(dump, pw) || !strings.HasPrefix(dump, "$argon2id$") {
		t.Fatal("Passwort nicht als Argon2id-Hash gespeichert")
	}
}

func TestChangeAndResetPassword(t *testing.T) {
	s := newSvc(t)
	ctx := context.Background()
	u, t1, _ := reg(s, invite(t, s, 1, time.Hour), "anna")
	_, t2, _ := s.Login(ctx, "anna", pw, "zweites", "u", "198.51.100.1")
	_, se1, _ := s.Authenticate(ctx, t1)
	var ie ErrInput
	if err := s.ChangePassword(ctx, u.ID, "falsch", "ein neues langes Passwort", se1.ID, nil); !errors.As(err, &ie) {
		t.Fatalf("falsches aktuelles Passwort: %v", err)
	}
	if err := s.ChangePassword(ctx, u.ID, pw, "ein neues langes Passwort", se1.ID, nil); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Authenticate(ctx, t1); err != nil {
		t.Fatal("die eigene Sitzung bleibt bestehen")
	}
	if _, _, err := s.Authenticate(ctx, t2); err == nil {
		t.Fatal("andere Sitzungen müssen beendet sein")
	}
	if _, _, err := s.Login(ctx, "anna", pw, "d", "u", "198.51.100.1"); err == nil {
		t.Fatal("altes Passwort darf nicht mehr gehen")
	}
	neu, err := s.ResetPassword(ctx, "anna")
	if err != nil || len(neu) < 16 {
		t.Fatalf("Reset: %q %v", neu, err)
	}
	if _, _, err := s.Authenticate(ctx, t1); err == nil {
		t.Fatal("nach dem Reset sind alle Sitzungen beendet")
	}
	if _, _, err := s.Login(ctx, "anna", neu, "d", "u", "198.51.100.1"); err != nil {
		t.Fatalf("Login mit Reset-Passwort: %v", err)
	}
	if _, err := s.ResetPassword(ctx, "gibtsnicht"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Reset unbekannter Benutzer: %v", err)
	}
}

func TestInviteValidation(t *testing.T) {
	s := newSvc(t)
	ctx := context.Background()
	for name, f := range map[string]func() error{
		"Rolle":   func() error { _, _, e := s.CreateInvite(ctx, nil, "root", 1, time.Hour, ""); return e },
		"Anzahl":  func() error { _, _, e := s.CreateInvite(ctx, nil, RoleMember, 0, time.Hour, ""); return e },
		"zu kurz": func() error { _, _, e := s.CreateInvite(ctx, nil, RoleMember, 1, time.Minute, ""); return e },
		"zu lang": func() error { _, _, e := s.CreateInvite(ctx, nil, RoleMember, 1, 100*24*time.Hour, ""); return e },
		"Notiz": func() error {
			_, _, e := s.CreateInvite(ctx, nil, RoleMember, 1, time.Hour, strings.Repeat("x", 201))
			return e
		},
	} {
		var ie ErrInput
		if err := f(); !errors.As(err, &ie) {
			t.Errorf("%s: ErrInput erwartet: %v", name, err)
		}
	}
	list, err := s.ListInvites(ctx)
	if err != nil || len(list) != 0 {
		t.Fatalf("keine Einladung darf entstanden sein: %v %v", list, err)
	}
}

// Deterministische Prüfung der Zeilensperre: Hält eine andere Transaktion die Einladung gesperrt,
// muss eine Registrierung warten und danach „verbraucht“ melden. Ohne Sperre würde sie sofort
// durchlaufen und ein zweites Konto anlegen.
func TestInviteRowIsLockedDuringRegistration(t *testing.T) {
	s := newSvc(t)
	ctx := context.Background()
	tok := invite(t, s, 1, time.Hour)

	tx, err := s.db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := s.inviteUsable(ctx, tx, HashToken(tok), true); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		_, _, err := reg(s, tok, "wartender")
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("die Registrierung hätte auf die Sperre warten müssen, endete aber sofort: %v", err)
	case <-time.After(400 * time.Millisecond):
	}
	// Die erste Transaktion verbraucht die Einladung
	if _, err := tx.Exec(ctx, "UPDATE invites SET uses = 1"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, ErrInviteUnusable) {
			t.Fatalf("nach der Sperre muss „verbraucht“ gemeldet werden: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("die Registrierung blieb hängen")
	}
	var n int
	_ = s.db.Pool.QueryRow(ctx, "SELECT count(*) FROM users").Scan(&n)
	if n != 0 {
		t.Fatalf("es darf kein Konto entstanden sein, sind %d", n)
	}
}

// Zweite Absicherung: Auch wenn die Zeilensperre fehlte, lässt die Datenbank nie mehr Verwendungen zu.
func TestDatabaseNeverAllowsMoreUsesThanAllowed(t *testing.T) {
	s := newSvc(t)
	ctx := context.Background()
	invite(t, s, 1, time.Hour)
	if _, err := s.db.Pool.Exec(ctx, "UPDATE invites SET uses = uses + 2"); err == nil {
		t.Fatal("die CHECK-Bedingung uses <= max_uses muss greifen")
	}
}

// Prüfbericht B1: Die Sperre darf sich nicht mit gleichzeitigen Anfragen umgehen lassen. Früher zählte die Sperre
// nur lesend und trug den Fehlversuch erst nach der (teuren) Passwortprüfung ein: Alle gleichzeitigen Anfragen sahen
// noch null Fehlversuche, und ein Angreifer konnte in einem Fenster beliebig viele Passwörter probieren.
func TestLoginThrottleHoldsUnderParallelAttempts(t *testing.T) {
	s := newSvc(t)
	ctx := context.Background()
	if _, _, err := reg(s, invite(t, s, 1, time.Hour), "anna"); err != nil {
		t.Fatal(err)
	}
	const n = 60
	var wg sync.WaitGroup
	var geprueft, gesperrt atomic.Int32
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := s.Login(ctx, "anna", "falsch-falsch-falsch", "d", "u", "198.51.100.50")
			var th ErrThrottled
			switch {
			case errors.As(err, &th):
				gesperrt.Add(1)
			case errors.Is(err, ErrInvalidCredentials):
				geprueft.Add(1)
			default:
				t.Errorf("unerwartet: %v", err)
			}
		}()
	}
	wg.Wait()
	if geprueft.Load() > ThrottleMax {
		t.Errorf("%d Passwörter wurden geprüft, erlaubt sind höchstens %d (gesperrt: %d)", geprueft.Load(), ThrottleMax, gesperrt.Load())
	}
	if geprueft.Load()+gesperrt.Load() != n {
		t.Errorf("Summe stimmt nicht: %d + %d", geprueft.Load(), gesperrt.Load())
	}
	// Eine erfolgreiche Anmeldung nimmt ihren Platz in der Zählung wieder zurück: Wer 9 Fehlversuche hatte und sich
	// dann richtig anmeldet, verbraucht nichts. (Eigene Adresse, damit die Sperre oben nicht stört.)
	ip := "198.51.100.51"
	for i := 0; i < ThrottleMax-1; i++ {
		_, _, _ = s.Login(ctx, "berta-gibtsnicht", "falsch-falsch-falsch", "d", "u", ip)
	}
	if _, _, err := reg(s, invite(t, s, 1, time.Hour), "carla"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		if _, _, err := s.Login(ctx, "carla", pw, "d", "u", ip); err != nil {
			t.Fatalf("erfolgreiche Anmeldung %d gesperrt: %v", i, err)
		}
	}
}

// Prüfbericht B2: Wer ein Sitzungs-Cookie erbeutet hat, darf das aktuelle Passwort nicht ungebremst raten können.
func TestChangePasswordCountsWrongAttempts(t *testing.T) {
	s := newSvc(t)
	ctx := context.Background()
	u, _, err := reg(s, invite(t, s, 1, time.Hour), "anna")
	if err != nil {
		t.Fatal(err)
	}
	var th ErrThrottled
	var in ErrInput
	for i := 0; i < ThrottleMax; i++ {
		if err := s.ChangePassword(ctx, u.ID, "falsch-falsch-falsch", "neues geheimes passwort 42", 0, nil); !errors.As(err, &in) {
			t.Fatalf("Versuch %d: %v", i, err)
		}
	}
	if err := s.ChangePassword(ctx, u.ID, pw, "neues geheimes passwort 42", 0, nil); !errors.As(err, &th) {
		t.Fatalf("nach %d Fehlversuchen muss gesperrt sein, auch mit richtigem Passwort: %v", ThrottleMax, err)
	}
	// Die Sperre gilt für dieses Konto, nicht für andere.
	u2, _, err := reg(s, invite(t, s, 1, time.Hour), "berta")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ChangePassword(ctx, u2.ID, pw, "anderes geheimes passwort 43", 0, nil); err != nil {
		t.Fatalf("anderes Konto darf nicht gesperrt sein: %v", err)
	}
	// Nach Ablauf des Fensters geht es wieder.
	if _, err := s.db.Pool.Exec(ctx, "UPDATE login_failures SET at = now() - interval '11 minutes'"); err != nil {
		t.Fatal(err)
	}
	if err := s.ChangePassword(ctx, u.ID, pw, "neues geheimes passwort 42", 0, nil); err != nil {
		t.Fatalf("nach Ablauf: %v", err)
	}
}

// Admin-Befehl „unlock“: Fehlversuche löschen, Passwort und Sitzungen bleiben unverändert.
func TestUnlockRemovesLoginFailuresKeepsPasswordAndSessions(t *testing.T) {
	s := newSvc(t)
	ctx := context.Background()
	u, sess, err := reg(s, invite(t, s, 1, time.Hour), "anna")
	if err != nil {
		t.Fatal(err)
	}
	ip := "198.51.100.5"
	for i := 0; i < ThrottleMax; i++ {
		if _, _, err := s.Login(ctx, "anna", "falsch-falsch-falsch", "d", "u", ip); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("Versuch %d: %v", i, err)
		}
	}
	var th ErrThrottled
	if _, _, err := s.Login(ctx, "anna", pw, "d", "u", ip); !errors.As(err, &th) {
		t.Fatalf("Sperre erwartet: %v", err)
	}
	n, err := s.Unlock(ctx, "ANNA") // Groß-/Kleinschreibung und Leerraum spielen keine Rolle (NormalizeUsername)
	if err != nil {
		t.Fatal(err)
	}
	if n != ThrottleMax {
		t.Fatalf("entfernte Fehlversuche: %d, erwartet %d", n, ThrottleMax)
	}
	// Das Passwort ist unverändert: Login mit dem alten Passwort klappt wieder.
	if _, _, err := s.Login(ctx, "anna", pw, "d", "u", ip); err != nil {
		t.Fatalf("Login nach unlock muss mit altem Passwort klappen: %v", err)
	}
	// Die Sitzung von der Registrierung ist weiterhin gültig (unlock meldet keine Geräte ab).
	if _, se, err := s.Authenticate(ctx, sess); err != nil || se.UserID != u.ID {
		t.Fatalf("Sitzung muss nach unlock bestehen bleiben: %v", err)
	}
	// Unbekannter Benutzer: klarer Fehler statt stillem Nichtstun.
	if _, err := s.Unlock(ctx, "gibtsnicht"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unlock unbekannter Benutzer: %v", err)
	}
	// Ohne Fehlversuche: 0, kein Fehler.
	if n2, err := s.Unlock(ctx, "anna"); err != nil || n2 != 0 {
		t.Fatalf("unlock ohne Fehlversuche: %d %v", n2, err)
	}
}

// Admin-Befehl „disable“/„enable“: Konto sperren widerruft sofort alle Sitzungen, Login liefert ErrDisabled;
// enable hebt die Sperre wieder auf.
func TestDisableRevokesSessionsEnableReverses(t *testing.T) {
	s := newSvc(t)
	ctx := context.Background()
	// Ein zweiter Besitzer, damit "anna" (erster Besitzer) gesperrt werden darf.
	_, _, err := reg(s, invite(t, s, 1, time.Hour), "anna")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Pool.Exec(ctx, "UPDATE users SET role = 'owner' WHERE username = 'anna'"); err != nil {
		t.Fatal(err)
	}
	u2, _, err := reg(s, invite(t, s, 1, time.Hour), "berta")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Pool.Exec(ctx, "UPDATE users SET role = 'owner' WHERE id = $1", u2.ID); err != nil {
		t.Fatal(err)
	}
	_, sess, err := s.Login(ctx, "anna", pw, "Gerät 1", "ua", "198.51.100.9")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Disable(ctx, "ANNA"); err != nil {
		t.Fatal(err)
	}
	// Die Sitzung ist in der Datenbank wirklich widerrufen (nicht nur durch die disabled_at-Prüfung in
	// Authenticate verdeckt): zwei unabhängige Absicherungen, wie im Auftrag verlangt.
	var revoked bool
	if err := s.db.Pool.QueryRow(ctx, "SELECT revoked_at IS NOT NULL FROM sessions WHERE token_hash = $1", HashToken(sess)).Scan(&revoked); err != nil {
		t.Fatal(err)
	}
	if !revoked {
		t.Fatal("disable muss die Sitzung in der Datenbank widerrufen (revoked_at)")
	}
	// Sofort wirksam: die bestehende Sitzung ist beendet.
	if _, _, err := s.Authenticate(ctx, sess); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Sitzung muss nach disable sofort ungültig sein: %v", err)
	}
	// Login liefert ErrDisabled statt eines normalen Fehlschlags.
	if _, _, err := s.Login(ctx, "anna", pw, "d", "u", "198.51.100.9"); !errors.Is(err, ErrDisabled) {
		t.Fatalf("Login eines gesperrten Kontos: %v", err)
	}
	// enable hebt die Sperre wieder auf.
	if err := s.Enable(ctx, "anna"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Login(ctx, "anna", pw, "d", "u", "198.51.100.9"); err != nil {
		t.Fatalf("Login nach enable muss wieder klappen: %v", err)
	}
	// Unbekannter Benutzer: klarer Fehler.
	if err := s.Disable(ctx, "gibtsnicht"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("disable unbekannter Benutzer: %v", err)
	}
	if err := s.Enable(ctx, "gibtsnicht"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("enable unbekannter Benutzer: %v", err)
	}
}

// Der letzte aktive Besitzer darf nicht gesperrt werden, sonst gäbe es keinen Besitzer mehr.
func TestDisableRefusesLastActiveOwner(t *testing.T) {
	s := newSvc(t)
	ctx := context.Background()
	// "anna" ist der erste Besitzer (erste Einladung mit role owner).
	_, tok, err := s.CreateInvite(ctx, nil, RoleOwner, 1, time.Hour, "")
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = reg(s, tok, "anna")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Disable(ctx, "anna"); !errors.Is(err, ErrLastOwner) {
		t.Fatalf("letzter Besitzer darf nicht gesperrt werden: %v", err)
	}
	// Ein zweites Mitglied (kein Besitzer) ändert daran nichts.
	_, _, err = reg(s, invite(t, s, 1, time.Hour), "berta")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Disable(ctx, "anna"); !errors.Is(err, ErrLastOwner) {
		t.Fatalf("ein Mitglied macht anna nicht entbehrlich: %v", err)
	}
	// Ein zweiter Besitzer erlaubt es, den ersten zu sperren.
	u3, _, err := reg(s, invite(t, s, 1, time.Hour), "carla")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Pool.Exec(ctx, "UPDATE users SET role = 'owner' WHERE id = $1", u3.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Disable(ctx, "anna"); err != nil {
		t.Fatalf("mit einem zweiten Besitzer muss das Sperren klappen: %v", err)
	}
	// Jetzt ist carla die letzte aktive Besitzerin: sie darf nicht gesperrt werden.
	if err := s.Disable(ctx, "carla"); !errors.Is(err, ErrLastOwner) {
		t.Fatalf("carla ist jetzt die letzte aktive Besitzerin: %v", err)
	}
}

// Admin-Befehle „invites“/„revoke-invite“ auf Accounts-Ebene (ListInvites, RevokeInvite): Die
// Befehls-Ebene (cmd/speakeasyd) ist hier dünn, die eigentliche Logik steht schon in accounts.go und
// hat eigene Tests (TestInviteRules); dieser Test sichert, dass revoke-invite auf eine schon
// zurückgezogene oder unbekannte Einladung den erwarteten Fehler liefert.
func TestRevokeInviteUnknownOrAlreadyRevoked(t *testing.T) {
	s := newSvc(t)
	ctx := context.Background()
	inv, _, err := s.CreateInvite(ctx, nil, RoleMember, 1, time.Hour, "Test")
	if err != nil {
		t.Fatal(err)
	}
	list, err := s.ListInvites(ctx)
	if err != nil || len(list) != 1 || list[0].ID != inv.ID || list[0].Status() != "offen" {
		t.Fatalf("ListInvites vor dem Zurückziehen: %v %+v", err, list)
	}
	if err := s.RevokeInvite(ctx, inv.ID); err != nil {
		t.Fatal(err)
	}
	list, err = s.ListInvites(ctx)
	if err != nil || len(list) != 1 || list[0].Status() != "zurückgezogen" {
		t.Fatalf("ListInvites nach dem Zurückziehen: %v %+v", err, list)
	}
	// Ein zweites Mal zurückziehen: klarer Fehler statt stillem Erfolg.
	if err := s.RevokeInvite(ctx, inv.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("erneutes Zurückziehen: %v", err)
	}
	// Unbekannte ID.
	if err := s.RevokeInvite(ctx, 9999999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unbekannte ID: %v", err)
	}
}

// Sperren sich zwei Besitzer gleichzeitig gegenseitig, bleibt mindestens einer aktiv (Sperre über alle
// Besitzer-Zeilen in Disable).
func TestDisableTwoOwnersConcurrentlyKeepsOne(t *testing.T) {
	s := newSvc(t)
	ctx := context.Background()
	_, tok, err := s.CreateInvite(ctx, nil, RoleOwner, 1, time.Hour, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := reg(s, tok, "anna"); err != nil {
		t.Fatal(err)
	}
	u2, _, err := reg(s, invite(t, s, 1, time.Hour), "berta")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Pool.Exec(ctx, "UPDATE users SET role = 'owner' WHERE id = $1", u2.ID); err != nil {
		t.Fatal(err)
	}
	for runde := 0; runde < 30; runde++ {
		if _, err := s.db.Pool.Exec(ctx, "UPDATE users SET disabled_at = NULL WHERE username IN ('anna','berta')"); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		for _, u := range []string{"anna", "berta"} {
			wg.Add(1)
			go func(u string) { defer wg.Done(); _ = s.Disable(ctx, u) }(u)
		}
		wg.Wait()
		var aktiv int
		if err := s.db.Pool.QueryRow(ctx, "SELECT count(*) FROM users WHERE role = 'owner' AND disabled_at IS NULL").Scan(&aktiv); err != nil {
			t.Fatal(err)
		}
		if aktiv < 1 {
			t.Fatalf("Runde %d: kein aktiver Besitzer mehr", runde)
		}
	}
}

// TestLoginRacingPasswordResetSeesNewHash (Sicherheitsreview 2026-12-10, Befund B4): Ein Reset/
// ChangePassword, der GLEICHZEITIG mit einem Login auf dasselbe Konto läuft, darf nicht dazu
// führen, dass eine Sitzung mit dem ALTEN Passwort übrig bleibt. Der Test erzwingt die
// Überschneidung über eine eigene, noch offene Transaktion, die die Konto-Zeile per FOR UPDATE
// sperrt (wie ein laufendes UPDATE es implizit tut) und den Hash schon geändert hat, aber noch
// nicht committet: Login muss an der Sperre warten (FOR SHARE blockiert gegen die offene FOR
// UPDATE-Sperre) und nach dem Commit den NEUEN Hash sehen -> scheitert mit dem alten Passwort.
func TestLoginRacingPasswordResetSeesNewHash(t *testing.T) {
	s := newSvc(t)
	ctx := context.Background()
	u, _, err := reg(s, invite(t, s, 1, time.Hour), "anna")
	if err != nil {
		t.Fatal(err)
	}
	newHash, err := s.hash(ctx, "ein ganz anderes neues passwort")
	if err != nil {
		t.Fatal(err)
	}

	tx, err := s.db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "SELECT 1 FROM users WHERE id = $1 FOR UPDATE", u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "UPDATE users SET password_hash = $1 WHERE id = $2", newHash, u.ID); err != nil {
		t.Fatal(err)
	}
	// Die Testtransaktion hält jetzt die Zeilensperre; der Hash in der Datenbank ist noch der ALTE
	// (nicht committet) für jeden, der nicht wartet — aber Login WARTET dank FOR SHARE.

	type loginResult struct {
		user  User
		token string
		err   error
	}
	done := make(chan loginResult, 1)
	go func() {
		user, token, lerr := s.Login(ctx, "anna", pw, "Browser", "ua", "198.51.100.1")
		done <- loginResult{user, token, lerr}
	}()

	// Kurz prüfen, dass Login noch nicht zurück ist (blockiert an der Zeilensperre).
	select {
	case <-done:
		t.Fatal("Login hätte an der offenen Transaktion blockieren müssen, ist aber schon zurück")
	case <-time.After(200 * time.Millisecond):
	}

	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	var res loginResult
	select {
	case res = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Login nach dem Commit nicht zurückgekehrt")
	}
	if !errors.Is(res.err, ErrInvalidCredentials) {
		t.Fatalf("Login mit dem ALTEN Passwort müsste nach dem Reset scheitern: %v", res.err)
	}

	// Gegenprobe: der normale Login mit dem NEUEN Passwort geht.
	if _, _, err := s.Login(ctx, "anna", "ein ganz anderes neues passwort", "Browser", "ua", "198.51.100.1"); err != nil {
		t.Fatalf("Login mit neuem Passwort müsste gehen: %v", err)
	}
}
