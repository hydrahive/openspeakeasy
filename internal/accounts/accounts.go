// Package accounts verwaltet Konten, Sitzungen und Einladungen.
//
// Sicherheitsgrundsätze:
//   - Passwörter nur als Argon2id-Hash (Paket password).
//   - Sitzungs- und Einladungstoken sind 256 Bit Zufall und werden nur als SHA-256-Hash gespeichert;
//     ein Datenbankabzug enthält keine nutzbaren Token.
//   - Fehlversuche werden gezählt (Sperre nach 10 in 10 Minuten je Benutzername und je Adresse).
//   - Eine Anmeldung mit unbekanntem Benutzer dauert ebenso lang wie mit falschem Passwort.
//   - Die Anzahl gleichzeitiger Passwort-Hashes ist begrenzt (Speicherbedarf von Argon2id).
//
// Zeitangaben (Ablauf, Sperrfenster) stammen aus der Datenbankuhr, nicht aus der Serveruhr.
package accounts

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"openspeakeasy/internal/db"
	"openspeakeasy/internal/e2e"
	"openspeakeasy/internal/password"
)

// Rollen. Weitere Rollen mit Rechte-Overrides folgen mit M3 (Plan 6.4).
const (
	RoleOwner  = "owner"
	RoleMember = "member"
)

// Sperrparameter.
const (
	ThrottleMax    = 10
	ThrottleWindow = 10 * time.Minute
)

// Fehler, die der Aufrufer unterscheiden muss.
var (
	ErrInvalidCredentials = errors.New("Benutzername oder Passwort falsch")
	ErrInvalidInvite      = errors.New("Einladung unbekannt")
	ErrInviteUnusable     = errors.New("Einladung abgelaufen, verbraucht oder zurückgezogen")
	ErrUsernameTaken      = errors.New("Benutzername ist schon vergeben")
	ErrNotFound           = errors.New("nicht gefunden")
	ErrDisabled           = errors.New("Konto ist deaktiviert")
	ErrLastOwner          = errors.New("der letzte aktive Besitzer kann nicht gesperrt werden")

	// Agenten S1 (Vertrag Abschnitt A1/A2).
	ErrNameTaken     = errors.New("dieser Agentenname ist schon vergeben")
	ErrTooManyAgents = errors.New("zu viele Agenten für dieses Konto")
	ErrTooManyKeys   = errors.New("zu viele aktive Schlüssel für diesen Agenten")
)

// Grenzen für Agenten (Vertrag Abschnitt A1).
const (
	MaxAgentsPerOwner     = 10
	MaxActiveKeysPerAgent = 5
)

// ErrThrottled meldet eine Sperre und wie lange sie noch dauert.
type ErrThrottled struct{ RetryAfter time.Duration }

func (e ErrThrottled) Error() string {
	return fmt.Sprintf("zu viele Fehlversuche, bitte in %d Minuten erneut versuchen", int(e.RetryAfter.Minutes())+1)
}

// ErrInput beschreibt eine unzulässige Eingabe (Feld und Grund, für Anzeige im Client).
type ErrInput struct{ Field, Msg string }

func (e ErrInput) Error() string { return e.Msg }

// User ist ein Konto (ohne Passwort-Hash).
type User struct {
	ID          int64
	Username    string
	DisplayName string
	Role        string
	CreatedAt   time.Time
	Kind        string // KindHuman oder KindAgent (Agenten S1, Vertrag Abschnitt A1)
	OwnerID     int64  // nur bei Kind == KindAgent: der Mensch, der den Agenten besitzt; sonst 0
}

// Kennarten eines Kontos (Agenten S1, Vertrag Abschnitt A1).
const (
	KindHuman = "human"
	KindAgent = "agent"
)

// Session ist eine angemeldete Sitzung eines Geräts.
type Session struct {
	ID         int64
	UserID     int64
	DeviceName string
	UserAgent  string
	CreatedAt  time.Time
	LastSeenAt time.Time
	ExpiresAt  time.Time
}

// Invite ist eine Einladung (ohne Token).
type Invite struct {
	ID        int64
	Role      string
	MaxUses   int
	Uses      int
	Note      string
	CreatedAt time.Time
	ExpiresAt time.Time
	RevokedAt *time.Time
	Expired   bool
}

// Status nennt den Zustand für Anzeige und API.
func (i Invite) Status() string {
	switch {
	case i.RevokedAt != nil:
		return "zurückgezogen"
	case i.Expired:
		return "abgelaufen"
	case i.Uses >= i.MaxUses:
		return "verbraucht"
	}
	return "offen"
}

// Service ist die Schnittstelle zu Konten.
type Service struct {
	db         *db.DB
	params     password.Params
	sessionTTL time.Duration
	hashSem    chan struct{}
	dummyHash  string
}

// Options steuern den Dienst.
type Options struct {
	Params        password.Params // Kosten der Passwort-Hashes (Tests nutzen schwache Werte)
	SessionTTL    time.Duration
	MaxConcurrent int // gleichzeitige Passwort-Hashes
}

// New erzeugt den Dienst.
func New(d *db.DB, o Options) (*Service, error) {
	if o.Params.Memory == 0 {
		o.Params = password.Default
	}
	if o.SessionTTL <= 0 {
		o.SessionTTL = 30 * 24 * time.Hour
	}
	if o.MaxConcurrent <= 0 {
		o.MaxConcurrent = 4
	}
	dummy, err := password.Hash("kein echtes Passwort", o.Params)
	if err != nil {
		return nil, err
	}
	return &Service{db: d, params: o.Params, sessionTTL: o.SessionTTL, hashSem: make(chan struct{}, o.MaxConcurrent), dummyHash: dummy}, nil
}

// ---- Token ----

// NewToken erzeugt ein Token mit 256 Bit Zufall und liefert es samt Hash für die Datenbank.
func NewToken() (token string, hash []byte, err error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", nil, err
	}
	token = base64.RawURLEncoding.EncodeToString(b[:])
	return token, HashToken(token), nil
}

// HashToken berechnet den gespeicherten Hash eines Tokens.
func HashToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// ---- Eingaben ----

var usernameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{2,31}$`)

// agentNameRE prüft nur den Agenten-Teil eines Agentennamens <agent>_von_<mensch> (Vertrag A1):
// 2-16 Zeichen a-z/0-9/-, am Anfang ein Buchstabe, kein _ und kein . (die trennen das Schema).
var agentNameRE = regexp.MustCompile(`^[a-z][a-z0-9-]{1,15}$`)

// NormalizeUsername macht aus Eingaben die gespeicherte Form (klein, ohne Leerraum an den Rändern).
func NormalizeUsername(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// ValidateUsername prüft einen bereits normalisierten Benutzernamen. Namen mit "_von_" sind
// Menschen vorbehalten, weil sie Agenten vorgaukeln würden (Vertrag A1, "Vortäuschen verhindern").
func ValidateUsername(u string) error {
	if !usernameRE.MatchString(u) {
		return ErrInput{"username", "Der Benutzername muss 3 bis 32 Zeichen lang sein und darf nur a–z, 0–9, Punkt, Unterstrich und Bindestrich enthalten (am Anfang ein Buchstabe oder eine Ziffer)."}
	}
	if strings.Contains(u, "_von_") {
		return ErrInput{"username", "Der Benutzername darf \"_von_\" nicht enthalten (dieses Schema ist für Agenten reserviert)."}
	}
	return nil
}

// ValidateDisplayName prüft den Anzeigenamen.
func ValidateDisplayName(s string) (string, error) {
	s = strings.TrimSpace(s)
	n := utf8.RuneCountInString(s)
	if n < 1 || n > 64 {
		return "", ErrInput{"display_name", "Der Anzeigename muss 1 bis 64 Zeichen lang sein."}
	}
	for _, r := range s {
		if unicode.IsControl(r) || r == '\u202e' || r == '\u202d' {
			return "", ErrInput{"display_name", "Der Anzeigename enthält unzulässige Steuerzeichen."}
		}
	}
	return s, nil
}

func cleanDevice(s string) string {
	s = strings.TrimSpace(s)
	var b strings.Builder
	n := 0
	for _, r := range s {
		if unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
		if n++; n >= 64 {
			break
		}
	}
	if b.Len() == 0 {
		return "Unbekanntes Gerät"
	}
	return b.String()
}

func cut(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// ---- Passwort-Hash mit Begrenzung ----

func (s *Service) hash(ctx context.Context, pw string) (string, error) {
	select {
	case s.hashSem <- struct{}{}:
		defer func() { <-s.hashSem }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	return password.Hash(pw, s.params)
}

func (s *Service) verify(ctx context.Context, pw, hash string) (bool, error) {
	select {
	case s.hashSem <- struct{}{}:
		defer func() { <-s.hashSem }()
	case <-ctx.Done():
		return false, ctx.Err()
	}
	return password.Verify(pw, hash)
}

// VerifyCurrentPassword prüft das AKTUELLE Passwort eines Kontos — für Endpunkte, die laut
// Sicherheitsreview (2026-12-10, Befund B3) eine frische Bestätigung verlangen, bevor sie etwas
// Riskantes tun (hier: den Wiederherstellungsweg der Verlaufssicherung ändern/löschen), aber selbst
// nichts am Passwort ändern — anders als ChangePassword, das den Hash gleich ersetzt. Dieselbe
// Drosselung wie bei ChangePassword/Login (Prüfbericht B1/B2): Wer ein Sitzungs-Cookie erbeutet hat,
// soll das aktuelle Passwort nicht ungebremst raten können. ErrInput{"current_password", …} bei
// falschem Passwort, dieselbe Form wie ChangePassword.
func (s *Service) VerifyCurrentPassword(ctx context.Context, userID int64, current string) error {
	var username, hash string
	if err := s.db.Pool.QueryRow(ctx, "SELECT username, password_hash FROM users WHERE id = $1", userID).Scan(&username, &hash); err != nil {
		return err
	}
	slot, err := s.throttleReserve(ctx, "password", username, fmt.Sprintf("konto-%d", userID))
	if err != nil {
		return err
	}
	ok, err := s.verify(ctx, current, hash)
	if err != nil {
		s.throttleRelease(slot)
		return err
	}
	if !ok {
		return ErrInput{"current_password", "Das aktuelle Passwort ist falsch."}
	}
	s.throttleRelease(slot)
	return nil
}

// ---- Sperre ----

// throttleReserve prüft die Sperre UND merkt den Versuch im selben Schritt vor. Das Vormerken passiert vor der teuren
// Passwortprüfung: Würde erst danach gezählt, sähen alle gleichzeitig eintreffenden Anfragen noch null Fehlversuche,
// und ein Angreifer könnte in einem Fenster beliebig viele Passwörter probieren (Prüfbericht B1). Eine kurze
// Datenbanksperre je Art macht „zählen und eintragen“ unteilbar. Wer sich richtig ausweist, gibt seinen Platz mit
// throttleRelease zurück; ein Fehlversuch behält ihn. Gesperrte Anfragen tragen nichts ein.
// Grenze: Melden sich mehrere Personen hinter derselben Adresse gleichzeitig an und stehen schon 9 Fehlversuche in der
// Zählung, kann auch eine richtige Anmeldung für einen Augenblick gesperrt werden.
func (s *Service) throttleReserve(ctx context.Context, kind, username, ip string) (int64, error) {
	tx, err := s.db.Pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext('speakeasy.throttle.' || $1))", kind); err != nil {
		return 0, err
	}
	var n int
	var oldest *time.Time
	err = tx.QueryRow(ctx, `
		SELECT count(*), min(at) FROM login_failures
		WHERE kind = $1 AND at > now() - make_interval(secs => $4) AND (ip = $2 OR ($3 <> '' AND username = $3))`,
		kind, ip, username, ThrottleWindow.Seconds()).Scan(&n, &oldest)
	if err != nil {
		return 0, err
	}
	if n >= ThrottleMax && oldest != nil {
		var wait time.Duration
		if err := tx.QueryRow(ctx, `SELECT make_interval(secs => $1) - (now() - $2::timestamptz)`, ThrottleWindow.Seconds(), *oldest).Scan(&wait); err != nil {
			wait = ThrottleWindow
		}
		if wait <= 0 {
			wait = time.Second
		}
		return 0, ErrThrottled{RetryAfter: wait}
	}
	var id int64
	if err := tx.QueryRow(ctx, "INSERT INTO login_failures (kind, username, ip) VALUES ($1, $2, $3) RETURNING id", kind, cut(username, 64), cut(ip, 64)).Scan(&id); err != nil {
		return 0, err
	}
	_, _ = tx.Exec(ctx, "DELETE FROM login_failures WHERE at < now() - interval '1 day'")
	return id, tx.Commit(ctx)
}

// throttleRelease gibt einen vorgemerkten Versuch zurück (richtig ausgewiesen oder kein Rateversuch).
func (s *Service) throttleRelease(id int64) {
	if id == 0 {
		return
	}
	// Eigener Zeitrahmen: Auch wenn die Anfrage inzwischen abgebrochen wurde, soll der Platz zurückkommen.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = s.db.Pool.Exec(ctx, "DELETE FROM login_failures WHERE id = $1", id)
}

// ---- Einladungen ----

// CreateInvite legt eine Einladung an. Das Token wird nur hier zurückgegeben und nie gespeichert.
func (s *Service) CreateInvite(ctx context.Context, createdBy *int64, role string, maxUses int, ttl time.Duration, note string) (Invite, string, error) {
	if role != RoleOwner && role != RoleMember {
		return Invite{}, "", ErrInput{"role", "Unbekannte Rolle."}
	}
	if maxUses < 1 || maxUses > 1000 {
		return Invite{}, "", ErrInput{"max_uses", "Die Zahl der Verwendungen muss zwischen 1 und 1000 liegen."}
	}
	if ttl < time.Hour || ttl > 90*24*time.Hour {
		return Invite{}, "", ErrInput{"days", "Die Gültigkeit muss zwischen 1 Stunde und 90 Tagen liegen."}
	}
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > 200 {
		return Invite{}, "", ErrInput{"note", "Die Notiz darf höchstens 200 Zeichen lang sein."}
	}
	token, hash, err := NewToken()
	if err != nil {
		return Invite{}, "", err
	}
	var inv Invite
	err = s.db.Pool.QueryRow(ctx, `
		INSERT INTO invites (token_hash, created_by, role, max_uses, note, expires_at)
		VALUES ($1, $2, $3, $4, $5, now() + make_interval(secs => $6))
		RETURNING id, role, max_uses, uses, note, created_at, expires_at, revoked_at, false`,
		hash, createdBy, role, maxUses, note, ttl.Seconds()).
		Scan(&inv.ID, &inv.Role, &inv.MaxUses, &inv.Uses, &inv.Note, &inv.CreatedAt, &inv.ExpiresAt, &inv.RevokedAt, &inv.Expired)
	return inv, token, err
}

// ListInvites liefert alle Einladungen, neueste zuerst.
func (s *Service) ListInvites(ctx context.Context) ([]Invite, error) {
	rows, err := s.db.Pool.Query(ctx, `
		SELECT id, role, max_uses, uses, note, created_at, expires_at, revoked_at, expires_at <= now()
		FROM invites ORDER BY created_at DESC, id DESC LIMIT 200`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Invite
	for rows.Next() {
		var i Invite
		if err := rows.Scan(&i.ID, &i.Role, &i.MaxUses, &i.Uses, &i.Note, &i.CreatedAt, &i.ExpiresAt, &i.RevokedAt, &i.Expired); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

// RevokeInvite zieht eine Einladung zurück. Bereits angelegte Konten bleiben bestehen.
func (s *Service) RevokeInvite(ctx context.Context, id int64) error {
	tag, err := s.db.Pool.Exec(ctx, "UPDATE invites SET revoked_at = now() WHERE id = $1 AND revoked_at IS NULL", id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ---- Registrieren ----

// Register legt mit einer Einladung ein Konto und eine erste Sitzung an. Alles geschieht in einer
// Transaktion: Eine Einladung mit einer Verwendung kann nicht zweimal verbraucht werden.
func (s *Service) Register(ctx context.Context, inviteToken, username, displayName, pw, device, ua, ip string) (User, string, error) {
	username = NormalizeUsername(username)
	if err := ValidateUsername(username); err != nil {
		return User{}, "", err
	}
	displayName, err := ValidateDisplayName(displayName)
	if err != nil {
		return User{}, "", err
	}
	if err := password.Check(pw, username); err != nil {
		return User{}, "", ErrInput{"password", err.Error()}
	}
	slot, err := s.throttleReserve(ctx, "register", "", ip)
	if err != nil {
		return User{}, "", err
	}
	// Vorabprüfung ohne Sperre, damit ungültige Einladungen keinen teuren Hash auslösen. Nur ein unbekanntes Token
	// zählt als Rateversuch; abgelaufen, verbraucht oder zurückgezogen gibt den Platz zurück.
	if err := s.inviteUsable(ctx, s.db.Pool, HashToken(inviteToken), false); err != nil {
		if !errors.Is(err, ErrInvalidInvite) {
			s.throttleRelease(slot)
		}
		return User{}, "", err
	}
	s.throttleRelease(slot)
	hash, err := s.hash(ctx, pw)
	if err != nil {
		return User{}, "", err
	}
	tx, err := s.db.Pool.Begin(ctx)
	if err != nil {
		return User{}, "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var inviteID int64
	var role string
	err = tx.QueryRow(ctx, "SELECT id, role FROM invites WHERE token_hash = $1", HashToken(inviteToken)).Scan(&inviteID, &role)
	if err != nil {
		return User{}, "", ErrInvalidInvite
	}
	if err := s.inviteUsable(ctx, tx, HashToken(inviteToken), true); err != nil {
		return User{}, "", err
	}
	var u User
	err = tx.QueryRow(ctx, `
		INSERT INTO users (username, display_name, password_hash, role) VALUES ($1, $2, $3, $4)
		RETURNING id, username, display_name, role, created_at`, username, displayName, hash, role).
		Scan(&u.ID, &u.Username, &u.DisplayName, &u.Role, &u.CreatedAt)
	u.Kind = KindHuman
	if err != nil {
		if db.IsUniqueViolation(err) {
			return User{}, "", ErrUsernameTaken
		}
		return User{}, "", err
	}
	if _, err := tx.Exec(ctx, "INSERT INTO invite_uses (invite_id, user_id) VALUES ($1, $2)", inviteID, u.ID); err != nil {
		return User{}, "", err
	}
	if _, err := tx.Exec(ctx, "UPDATE invites SET uses = uses + 1 WHERE id = $1", inviteID); err != nil {
		// Zweite Absicherung neben der Zeilensperre: Die Datenbank lässt nie mehr Verwendungen als erlaubt zu.
		if db.IsCheckViolation(err) {
			return User{}, "", ErrInviteUnusable
		}
		return User{}, "", err
	}
	token, _, err := s.newSession(ctx, tx, u.ID, device, ua)
	if err != nil {
		return User{}, "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return User{}, "", err
	}
	return u, token, nil
}

type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// inviteUsable prüft, ob eine Einladung verwendet werden darf. Mit lock wird die Zeile gesperrt.
func (s *Service) inviteUsable(ctx context.Context, q querier, hash []byte, lock bool) error {
	sql := "SELECT uses >= max_uses, expires_at <= now(), revoked_at IS NOT NULL FROM invites WHERE token_hash = $1"
	if lock {
		sql += " FOR UPDATE"
	}
	var used, expired, revoked bool
	if err := q.QueryRow(ctx, sql, hash).Scan(&used, &expired, &revoked); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInvalidInvite
		}
		return err
	}
	if used || expired || revoked {
		return ErrInviteUnusable
	}
	return nil
}

// ---- Sitzungen ----

func (s *Service) newSession(ctx context.Context, q interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, userID int64, device, ua string) (string, int64, error) {
	token, hash, err := NewToken()
	if err != nil {
		return "", 0, err
	}
	var id int64
	err = q.QueryRow(ctx, `
		INSERT INTO sessions (user_id, token_hash, device_name, user_agent, expires_at)
		VALUES ($1, $2, $3, $4, now() + make_interval(secs => $5)) RETURNING id`,
		userID, hash, cleanDevice(device), cut(ua, 300), s.sessionTTL.Seconds()).Scan(&id)
	return token, id, err
}

// Login prüft die Zugangsdaten und legt eine Sitzung an.
func (s *Service) Login(ctx context.Context, username, pw, device, ua, ip string) (User, string, error) {
	username = NormalizeUsername(username)
	slot, err := s.throttleReserve(ctx, "login", username, ip)
	if err != nil {
		return User{}, "", err
	}
	var u User
	var hash string
	var disabled bool
	err = s.db.Pool.QueryRow(ctx, `
		SELECT id, username, display_name, role, created_at, password_hash, disabled_at IS NOT NULL, kind
		FROM users WHERE username = $1`, username).Scan(&u.ID, &u.Username, &u.DisplayName, &u.Role, &u.CreatedAt, &hash, &disabled, &u.Kind)
	known := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		s.throttleRelease(slot)
		return User{}, "", err
	}
	if !known || u.Kind == KindAgent {
		// Unbekannter Benutzer oder Agent (keine benutzbare Anmeldung, fester Platzhalter-Hash in der
		// Datenbank): dieselbe Rechenzeit wie bei einem echten Passwort-Hash, ohne dass das Format des
		// Platzhalters geprüft werden müsste (kein Zeitorakel über "ist das ein Agent?").
		hash = s.dummyHash
	}
	ok, verr := s.verify(ctx, pw, hash)
	if verr != nil && known {
		s.throttleRelease(slot) // Rechenfehler, kein Rateversuch
		return User{}, "", verr
	}
	if !known || !ok || u.Kind == KindAgent {
		return User{}, "", ErrInvalidCredentials // der vorgemerkte Platz bleibt als Fehlversuch stehen
	}
	s.throttleRelease(slot)
	if disabled {
		return User{}, "", ErrDisabled
	}
	// Sicherheitsreview 2026-12-10, Befund B4: Die Argon2-Prüfung oben braucht keine Transaktion (sie
	// liest nur), aber zwischen ihr und dem Anlegen der Sitzung konnte bisher ein gleichzeitiger
	// Reset/ChangePassword den Hash ändern — die neue Sitzung wäre dann mit dem ALTEN Passwort
	// entstanden, ohne dass der Reset sie erfasst (sein "revoke all" lief vorher). Ab hier eine
	// Transaktion: SELECT … FOR SHARE auf die Konto-Zeile wartet, falls Reset/ChangePassword schon
	// eine Schreibsperre auf dieselbe Zeile halten (ihr UPDATE sperrt implizit); kommt die Sitzung
	// zuerst, hält SIE die Sperre, und ein später startender Reset wartet seinerseits und widerruft
	// danach korrekt auch diese neue Sitzung.
	tx, err := s.db.Pool.Begin(ctx)
	if err != nil {
		return User{}, "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var freshHash string
	if err := tx.QueryRow(ctx, "SELECT password_hash FROM users WHERE id = $1 FOR SHARE", u.ID).Scan(&freshHash); err != nil {
		return User{}, "", err
	}
	if freshHash != hash {
		// Ein Reset/ChangePassword kam dazwischen: der geprüfte Hash ist nicht mehr aktuell.
		return User{}, "", ErrInvalidCredentials
	}
	if password.NeedsRehash(hash) {
		if nh, herr := s.hash(ctx, pw); herr == nil {
			// Nur ersetzen, wenn der Hash seit der obigen Prüfung unverändert ist (derselbe Schutz wie
			// beim eigentlichen Login-Hash-Vergleich).
			_, _ = tx.Exec(ctx, "UPDATE users SET password_hash = $1 WHERE id = $2 AND password_hash = $3", nh, u.ID, hash)
		}
	}
	token, _, err := s.newSession(ctx, tx, u.ID, device, ua)
	if err != nil {
		return User{}, "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return User{}, "", err
	}
	return u, token, nil
}

// Authenticate findet zu einem Sitzungstoken Benutzer und Sitzung. „Zuletzt gesehen“ wird höchstens
// alle fünf Minuten aktualisiert, damit nicht jede Anfrage schreibt.
func (s *Service) Authenticate(ctx context.Context, token string) (User, Session, error) {
	if token == "" || len(token) > 100 {
		return User{}, Session{}, ErrNotFound
	}
	var u User
	var se Session
	var ownerID *int64
	err := s.db.Pool.QueryRow(ctx, `
		SELECT u.id, u.username, u.display_name, u.role, u.created_at, u.kind, u.owner_id,
		       s.id, s.user_id, s.device_name, s.user_agent, s.created_at, s.last_seen_at, s.expires_at
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $1 AND s.revoked_at IS NULL AND s.expires_at > now() AND u.disabled_at IS NULL`,
		HashToken(token)).Scan(&u.ID, &u.Username, &u.DisplayName, &u.Role, &u.CreatedAt, &u.Kind, &ownerID,
		&se.ID, &se.UserID, &se.DeviceName, &se.UserAgent, &se.CreatedAt, &se.LastSeenAt, &se.ExpiresAt)
	if ownerID != nil {
		u.OwnerID = *ownerID
	}
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return User{}, Session{}, ErrNotFound
		}
		return User{}, Session{}, err
	}
	_, _ = s.db.Pool.Exec(ctx, "UPDATE sessions SET last_seen_at = now() WHERE id = $1 AND last_seen_at < now() - interval '5 minutes'", se.ID)
	return u, se, nil
}

// ListSessions liefert die aktiven Sitzungen eines Benutzers.
func (s *Service) ListSessions(ctx context.Context, userID int64) ([]Session, error) {
	rows, err := s.db.Pool.Query(ctx, `
		SELECT id, user_id, device_name, user_agent, created_at, last_seen_at, expires_at FROM sessions
		WHERE user_id = $1 AND revoked_at IS NULL AND expires_at > now() ORDER BY last_seen_at DESC, id DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Session
	for rows.Next() {
		var x Session
		if err := rows.Scan(&x.ID, &x.UserID, &x.DeviceName, &x.UserAgent, &x.CreatedAt, &x.LastSeenAt, &x.ExpiresAt); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// RevokeSession beendet eine Sitzung des Benutzers (sofort wirksam). Fremde Sitzungen sind tabu.
func (s *Service) RevokeSession(ctx context.Context, userID, sessionID int64) error {
	tag, err := s.db.Pool.Exec(ctx, "UPDATE sessions SET revoked_at = now() WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL", sessionID, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ChangePassword ändert das Passwort und beendet alle anderen Sitzungen. backupWrap ist optional
// (Vertrag M2 S5 Abschnitt 4a: "Der Client packt mit dem neuen Passwort neu ein ... und schickt die
// Einpackung in derselben Anfrage mit"); nil heißt: keine Einpackung mitschicken (Gerät kennt den
// Sicherungsschlüssel nicht lokal, oder es gibt noch keine Verlaufssicherung). Passwort und
// Einpackung werden in EINER Transaktion geschrieben, damit es kein Zeitfenster gibt, in dem beide
// nicht zusammenpassen.
func (s *Service) ChangePassword(ctx context.Context, userID int64, current, next string, keepSession int64, backupWrap *e2e.PutBackupWrapInput) error {
	var username, hash string
	if err := s.db.Pool.QueryRow(ctx, "SELECT username, password_hash FROM users WHERE id = $1", userID).Scan(&username, &hash); err != nil {
		return err
	}
	if err := password.Check(next, username); err != nil {
		return ErrInput{"new_password", err.Error()}
	}
	// Auch hier wird gezählt (Prüfbericht B2): Wer ein Sitzungs-Cookie erbeutet hat, soll das aktuelle Passwort nicht
	// ungebremst raten können. Gezählt wird je Konto; die „Adresse“ der Zählung ist die Kennung des Kontos.
	slot, err := s.throttleReserve(ctx, "password", username, fmt.Sprintf("konto-%d", userID))
	if err != nil {
		return err
	}
	ok, err := s.verify(ctx, current, hash)
	if err != nil {
		s.throttleRelease(slot)
		return err
	}
	if !ok {
		return ErrInput{"current_password", "Das aktuelle Passwort ist falsch."}
	}
	s.throttleRelease(slot)
	nh, err := s.hash(ctx, next)
	if err != nil {
		return err
	}
	tx, err := s.db.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "UPDATE users SET password_hash = $1 WHERE id = $2", nh, userID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "UPDATE sessions SET revoked_at = now() WHERE user_id = $1 AND id <> $2 AND revoked_at IS NULL", userID, keepSession); err != nil {
		return err
	}
	if backupWrap != nil {
		if err := e2e.WriteBackupWrapTx(ctx, tx, userID, *backupWrap); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// ResetPassword setzt für den Betreiber ein neues Zufallspasswort und beendet alle Sitzungen.
// Das neue Passwort wird einmal zurückgegeben; der Nutzer ändert es nach der Anmeldung.
func (s *Service) ResetPassword(ctx context.Context, username string) (string, error) {
	username = NormalizeUsername(username)
	var b [15]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	pw := base64.RawURLEncoding.EncodeToString(b[:])
	hash, err := s.hash(ctx, pw)
	if err != nil {
		return "", err
	}
	tx, err := s.db.Pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var id int64
	// password_reset_at (M2 S5, Vertrag Abschnitt 4a/8): markiert, dass ein ADMIN das Passwort
	// zurückgesetzt hat (nicht der Nutzer selbst über ChangePassword) — die password-Einpackung des
	// Sicherungsschlüssels gilt ab diesem Zeitpunkt als veraltet (wrap_stale), bis ein gekoppeltes
	// Gerät sich mit dem neuen Passwort anmeldet und automatisch neu einpackt.
	if err := tx.QueryRow(ctx, "UPDATE users SET password_hash = $1, password_reset_at = now() WHERE username = $2 RETURNING id", hash, username).Scan(&id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrNotFound
		}
		return "", err
	}
	if _, err := tx.Exec(ctx, "UPDATE sessions SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL", id); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, "DELETE FROM login_failures WHERE kind = 'login' AND username = $1", username); err != nil {
		return "", err
	}
	return pw, tx.Commit(ctx)
}

// Unlock hebt die Anmeldesperre eines Kontos auf: Es löscht die vorgemerkten Fehlversuche (kind
// 'login') für diesen Benutzernamen, wie es ResetPassword bereits nebenbei tut. Das Passwort bleibt
// unverändert, bestehende Sitzungen bleiben bestehen. Gibt zurück, wie viele Einträge entfernt wurden.
func (s *Service) Unlock(ctx context.Context, username string) (int64, error) {
	username = NormalizeUsername(username)
	var exists bool
	if err := s.db.Pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM users WHERE username = $1)", username).Scan(&exists); err != nil {
		return 0, err
	}
	if !exists {
		return 0, ErrNotFound
	}
	tag, err := s.db.Pool.Exec(ctx, "DELETE FROM login_failures WHERE kind = 'login' AND username = $1", username)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// Disable sperrt ein Konto (disabled_at = now()) und widerruft alle seine Sitzungen sofort; Authenticate
// prüft disabled_at zusätzlich ohnehin bei jeder Anfrage, Login liefert danach ErrDisabled. Der letzte
// aktive Besitzer kann nicht gesperrt werden, sonst gäbe es keinen Besitzer mehr, der Konten verwalten kann.
func (s *Service) Disable(ctx context.Context, username string) error {
	username = NormalizeUsername(username)
	tx, err := s.db.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var id int64
	var role string
	if err := tx.QueryRow(ctx, "SELECT id, role FROM users WHERE username = $1 FOR UPDATE", username).Scan(&id, &role); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if role == RoleOwner {
		// Alle aktiven Besitzer-Zeilen sperren, nicht nur die eigene: Sperren sich zwei Besitzer gleichzeitig
		// gegenseitig, sähe sonst jeder den anderen noch als aktiv, und am Ende wären beide gesperrt.
		rows, err := tx.Query(ctx, "SELECT id FROM users WHERE role = 'owner' AND disabled_at IS NULL ORDER BY id FOR UPDATE")
		if err != nil {
			return err
		}
		otherOwners := 0
		for rows.Next() {
			var oid int64
			if err := rows.Scan(&oid); err != nil {
				rows.Close()
				return err
			}
			if oid != id {
				otherOwners++
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if otherOwners == 0 {
			return ErrLastOwner
		}
	}
	if _, err := tx.Exec(ctx, "UPDATE users SET disabled_at = now() WHERE id = $1", id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "UPDATE sessions SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL", id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Enable hebt eine Sperre wieder auf (disabled_at = NULL). Sitzungen, die vor der Sperre schon beendet
// waren, bleiben beendet; der Benutzer meldet sich mit seinem bisherigen Passwort neu an.
func (s *Service) Enable(ctx context.Context, username string) error {
	username = NormalizeUsername(username)
	tag, err := s.db.Pool.Exec(ctx, "UPDATE users SET disabled_at = NULL WHERE username = $1", username)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ---- Verwaltungs-Schnittstelle (nur Besitzer, Plan 5.8 Admin-Konsole Stufe 1) ----

// AdminUser ist die Sicht eines Kontos für die Verwaltungs-Schnittstelle.
type AdminUser struct {
	ID             int64
	Username       string
	DisplayName    string
	Role           string
	Disabled       bool
	LockedUntil    *time.Time // Anmeldesperre nach Fehlversuchen (login_failures); nil = nicht gesperrt
	CreatedAt      time.Time
	LastLoginAt    *time.Time // jüngste Sitzung (angelegt bei Login/Registrierung), nil = noch nie angemeldet
	ActiveSessions int
}

// UserByUsername findet ein Konto über den Benutzernamen (für die Verwaltung).
func (s *Service) UserByUsername(ctx context.Context, username string) (User, error) {
	username = NormalizeUsername(username)
	var u User
	var ownerID *int64
	err := s.db.Pool.QueryRow(ctx, "SELECT id, username, display_name, role, created_at, kind, owner_id FROM users WHERE username = $1", username).
		Scan(&u.ID, &u.Username, &u.DisplayName, &u.Role, &u.CreatedAt, &u.Kind, &ownerID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return User{}, ErrNotFound
		}
		return User{}, err
	}
	if ownerID != nil {
		u.OwnerID = *ownerID
	}
	return u, nil
}

// ListAdminUsers liefert alle Konten mit dem Zustand, den die Verwaltungs-Schnittstelle zeigt: Anmeldesperre
// (abgeleitet aus login_failures, dieselbe Regel wie throttleReserve), letzte Anmeldung (jüngste Sitzung,
// auch wenn sie inzwischen beendet oder abgelaufen ist) und Zahl der aktiven Sitzungen. Keine eigene
// Tabelle und keine Migration nötig: alles steht schon in users, sessions und login_failures.
func (s *Service) ListAdminUsers(ctx context.Context) ([]AdminUser, error) {
	rows, err := s.db.Pool.Query(ctx, `
		SELECT u.id, u.username, u.display_name, u.role, u.disabled_at IS NOT NULL, u.created_at,
		       (SELECT max(se.created_at) FROM sessions se WHERE se.user_id = u.id),
		       (SELECT count(*) FROM sessions se WHERE se.user_id = u.id AND se.revoked_at IS NULL AND se.expires_at > now()),
		       (SELECT count(*) FROM login_failures WHERE kind = 'login' AND username = u.username
		               AND at > now() - make_interval(secs => $1)),
		       (SELECT min(at) FROM login_failures WHERE kind = 'login' AND username = u.username
		               AND at > now() - make_interval(secs => $1))
		FROM users u ORDER BY u.username`, ThrottleWindow.Seconds())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AdminUser
	for rows.Next() {
		var u AdminUser
		var lastLogin *time.Time
		var failCount int
		var oldestFail *time.Time
		if err := rows.Scan(&u.ID, &u.Username, &u.DisplayName, &u.Role, &u.Disabled, &u.CreatedAt,
			&lastLogin, &u.ActiveSessions, &failCount, &oldestFail); err != nil {
			return nil, err
		}
		u.LastLoginAt = lastLogin
		if failCount >= ThrottleMax && oldestFail != nil {
			until := oldestFail.Add(ThrottleWindow)
			u.LockedUntil = &until
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// RevokeAllSessions beendet alle aktiven Sitzungen eines Kontos (Verwaltung, nicht an eine aufrufende
// Sitzung gebunden wie RevokeSession). Gibt zurück, wie viele Sitzungen beendet wurden.
func (s *Service) RevokeAllSessions(ctx context.Context, userID int64) (int64, error) {
	tag, err := s.db.Pool.Exec(ctx, "UPDATE sessions SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL", userID)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// VerifyPassword prüft nur das aktuelle Passwort (ohne es zu ändern) — für Bestätigungen wie
// "Konto zurücksetzen" (M2 S6, Vertrag docs/entwicklung/m2-s6-vertrag.md Abschnitt 7), die kein
// neues Passwort brauchen. Dieselbe Sperre wie ChangePassword (Prüfbericht B2: Fehlversuche zählen,
// gleiche Dauer bei unbekanntem Konto wie bei falschem Passwort).
func (s *Service) VerifyPassword(ctx context.Context, userID int64, pw string) error {
	var username, hash string
	if err := s.db.Pool.QueryRow(ctx, "SELECT username, password_hash FROM users WHERE id = $1", userID).Scan(&username, &hash); err != nil {
		return err
	}
	slot, err := s.throttleReserve(ctx, "password", username, fmt.Sprintf("konto-%d", userID))
	if err != nil {
		return err
	}
	ok, err := s.verify(ctx, pw, hash)
	if err != nil {
		s.throttleRelease(slot)
		return err
	}
	if !ok {
		return ErrInput{"password", "Das Passwort ist falsch."}
	}
	s.throttleRelease(slot)
	return nil
}

// ---- Agenten (Vertrag docs/entwicklung/agenten-s1-vertrag.md, Abschnitt A1/A2) ----

// Key ist ein Schlüssel eines Agenten (ohne Klartext — der steht nur in der Rückgabe von
// CreateAgentKey, einmal, direkt nach dem Anlegen).
type Key struct {
	ID         int64
	AgentID    int64
	Label      string
	CreatedAt  time.Time
	LastUsedAt *time.Time
	ExpiresAt  *time.Time
	RevokedAt  *time.Time
}

// CreateAgent legt einen neuen Agenten für ownerID an. name ist nur der Agent-Teil des
// Benutzernamens (2-16 Zeichen a-z/0-9/-, am Anfang ein Buchstabe, kein _ und kein .); der
// gespeicherte, vollständige Benutzername ist "<name>_von_<besitzer>". Der Agent bekommt role =
// 'member' und einen festen, nie passenden Passwort-Hash (leere Zeichenkette) — Login lehnt
// kind = 'agent' ohnehin ausdrücklich ab.
func (s *Service) CreateAgent(ctx context.Context, ownerID int64, name, displayName string) (User, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	if !agentNameRE.MatchString(name) {
		return User{}, ErrInput{"name", "Der Agentenname muss 2 bis 16 Zeichen lang sein und darf nur a–z, 0–9 und Bindestrich enthalten (am Anfang ein Buchstabe)."}
	}
	displayName, err := ValidateDisplayName(displayName)
	if err != nil {
		return User{}, err
	}
	tx, err := s.db.Pool.Begin(ctx)
	if err != nil {
		return User{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var ownerUsername string
	if err := tx.QueryRow(ctx, "SELECT username FROM users WHERE id = $1 AND kind = 'human' FOR UPDATE", ownerID).Scan(&ownerUsername); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return User{}, ErrNotFound
		}
		return User{}, err
	}
	full := name + "_von_" + ownerUsername
	if len(full) > 32 {
		return User{}, ErrInput{"name", "Der Agentenname ist mit dem Kontonamen zusammen zu lang (höchstens 32 Zeichen insgesamt)."}
	}
	var count int
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM users WHERE kind = 'agent' AND owner_id = $1", ownerID).Scan(&count); err != nil {
		return User{}, err
	}
	if count >= MaxAgentsPerOwner {
		return User{}, ErrTooManyAgents
	}
	var u User
	err = tx.QueryRow(ctx, `
		INSERT INTO users (username, display_name, password_hash, role, kind, owner_id)
		VALUES ($1, $2, '', 'member', 'agent', $3)
		RETURNING id, username, display_name, role, created_at, kind, owner_id`,
		full, displayName, ownerID).Scan(&u.ID, &u.Username, &u.DisplayName, &u.Role, &u.CreatedAt, &u.Kind, &u.OwnerID)
	if err != nil {
		if db.IsUniqueViolation(err) {
			return User{}, ErrNameTaken
		}
		return User{}, err
	}
	return u, tx.Commit(ctx)
}

// ListAgents liefert die eigenen Agenten eines Menschen (kind = 'agent', owner_id = ownerID).
func (s *Service) ListAgents(ctx context.Context, ownerID int64) ([]User, error) {
	rows, err := s.db.Pool.Query(ctx, `
		SELECT id, username, display_name, role, created_at, kind, owner_id
		FROM users WHERE kind = 'agent' AND owner_id = $1 ORDER BY id`, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.ID, &u.Username, &u.DisplayName, &u.Role, &u.CreatedAt, &u.Kind, &u.OwnerID); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// DeleteAgent löscht einen Agenten (Konto und, per ON DELETE CASCADE, seine Schlüssel). Ein
// fremder oder unbekannter Agent liefert ErrNotFound (nicht verraten, dass es ihn gibt).
func (s *Service) DeleteAgent(ctx context.Context, ownerID, agentID int64) error {
	tag, err := s.db.Pool.Exec(ctx, "DELETE FROM users WHERE id = $1 AND owner_id = $2 AND kind = 'agent'", agentID, ownerID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// CreateAgentKey legt einen neuen Schlüssel für einen eigenen Agenten an. expiresInDays <= 0
// bedeutet: läuft nicht ab. Der Klartext (secret) steht nur in dieser Rückgabe, gespeichert wird
// ausschließlich sein Hash (HashToken).
func (s *Service) CreateAgentKey(ctx context.Context, ownerID, agentID int64, label string, expiresInDays int) (Key, string, error) {
	label = strings.TrimSpace(label)
	n := utf8.RuneCountInString(label)
	if n < 1 || n > 64 {
		return Key{}, "", ErrInput{"label", "Die Bezeichnung muss 1 bis 64 Zeichen lang sein."}
	}
	tx, err := s.db.Pool.Begin(ctx)
	if err != nil {
		return Key{}, "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var agentID2 int64
	err = tx.QueryRow(ctx, "SELECT id FROM users WHERE id = $1 AND owner_id = $2 AND kind = 'agent' FOR UPDATE", agentID, ownerID).Scan(&agentID2)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Key{}, "", ErrNotFound
		}
		return Key{}, "", err
	}
	var count int
	if err := tx.QueryRow(ctx, `
		SELECT count(*) FROM agent_keys
		WHERE agent_id = $1 AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at > now())`, agentID).Scan(&count); err != nil {
		return Key{}, "", err
	}
	if count >= MaxActiveKeysPerAgent {
		return Key{}, "", ErrTooManyKeys
	}
	token, _, err := NewToken()
	if err != nil {
		return Key{}, "", err
	}
	secret := "ose_" + token
	hash := HashToken(secret)
	var days *int
	if expiresInDays > 0 {
		days = &expiresInDays
	}
	var k Key
	err = tx.QueryRow(ctx, `
		INSERT INTO agent_keys (agent_id, label, key_hash, expires_at)
		VALUES ($1, $2, $3, CASE WHEN $4::int IS NOT NULL THEN now() + make_interval(days => $4) ELSE NULL END)
		RETURNING id, agent_id, label, created_at, last_used_at, expires_at, revoked_at`,
		agentID, label, hash, days).Scan(&k.ID, &k.AgentID, &k.Label, &k.CreatedAt, &k.LastUsedAt, &k.ExpiresAt, &k.RevokedAt)
	if err != nil {
		return Key{}, "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return Key{}, "", err
	}
	return k, secret, nil
}

// RevokeAgentKey widerruft einen Schlüssel eines eigenen Agenten sofort (offene Verbindungen prüfen
// den Schlüssel bei der nächsten Gelegenheit neu, wie eine abgemeldete Sitzung). Fremd/unbekannt/
// schon widerrufen → ErrNotFound.
func (s *Service) RevokeAgentKey(ctx context.Context, ownerID, agentID, keyID int64) error {
	tag, err := s.db.Pool.Exec(ctx, `
		UPDATE agent_keys SET revoked_at = now()
		WHERE id = $1 AND revoked_at IS NULL
		  AND agent_id IN (SELECT id FROM users WHERE id = $2 AND owner_id = $3 AND kind = 'agent')`,
		keyID, agentID, ownerID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// AuthenticateKey findet zu einem Agenten-Schlüssel (Klartext mit Vorsilbe "ose_") den Agenten und
// den Schlüssel. Lehnt ab (ErrNotFound, wie ein unbekanntes Sitzungstoken): unbekannter/falscher
// Schlüssel, widerrufen, abgelaufen, Agent gesperrt, oder sein Mensch gesperrt — all das ist
// absichtlich nicht unterschieden (Vertrag A2: "401 unauthenticated ... nicht unterscheiden").
// "Zuletzt benutzt" wird höchstens alle fünf Minuten aktualisiert, wie bei Sitzungen.
func (s *Service) AuthenticateKey(ctx context.Context, secret string) (User, Key, error) {
	if !strings.HasPrefix(secret, "ose_") || len(secret) > 128 {
		return User{}, Key{}, ErrNotFound
	}
	var u User
	var k Key
	var ownerDisabled bool
	err := s.db.Pool.QueryRow(ctx, `
		SELECT u.id, u.username, u.display_name, u.role, u.created_at, u.kind, u.owner_id,
		       k.id, k.agent_id, k.label, k.created_at, k.last_used_at, k.expires_at, k.revoked_at,
		       o.disabled_at IS NOT NULL
		FROM agent_keys k
		JOIN users u ON u.id = k.agent_id
		JOIN users o ON o.id = u.owner_id
		WHERE k.key_hash = $1
		  AND k.revoked_at IS NULL AND (k.expires_at IS NULL OR k.expires_at > now())
		  AND u.disabled_at IS NULL`,
		HashToken(secret)).Scan(&u.ID, &u.Username, &u.DisplayName, &u.Role, &u.CreatedAt, &u.Kind, &u.OwnerID,
		&k.ID, &k.AgentID, &k.Label, &k.CreatedAt, &k.LastUsedAt, &k.ExpiresAt, &k.RevokedAt, &ownerDisabled)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return User{}, Key{}, ErrNotFound
		}
		return User{}, Key{}, err
	}
	if ownerDisabled {
		return User{}, Key{}, ErrNotFound
	}
	_, _ = s.db.Pool.Exec(ctx, "UPDATE agent_keys SET last_used_at = now() WHERE id = $1 AND (last_used_at IS NULL OR last_used_at < now() - interval '5 minutes')", k.ID)
	return u, k, nil
}

// KeyAliveByID prüft erneut, ob ein Agenten-Schlüssel noch gilt — wie AuthenticateKey, aber über
// die ID statt den Klartext (für offene WebSocket-Verbindungen, die den Klartext nicht dauerhaft im
// Speicher halten sollen, Vertrag A2: "requireSessionAlive/sessionAlive prüfen bei Bearer den
// Schlüssel neu statt der Sitzung"). Aktualisiert last_used_at NICHT noch einmal (das geschieht nur
// bei der eigentlichen Anmeldung). Ein Datenbankfehler gilt als "noch gültig" (wie sessionAlive):
// eine offene Verbindung soll nicht ohne Grund gekappt werden, nur weil ein Weckruf die Datenbank
// gerade nicht erreicht.
func (s *Service) KeyAliveByID(ctx context.Context, agentID, keyID int64) bool {
	var ok bool
	err := s.db.Pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM agent_keys k
			JOIN users u ON u.id = k.agent_id
			JOIN users o ON o.id = u.owner_id
			WHERE k.id = $1 AND k.agent_id = $2
			  AND k.revoked_at IS NULL AND (k.expires_at IS NULL OR k.expires_at > now())
			  AND u.disabled_at IS NULL AND o.disabled_at IS NULL
		)`, keyID, agentID).Scan(&ok)
	if err != nil {
		return ctx.Err() == nil
	}
	return ok
}

// CountUsers liefert die Zahl der Konten (für GET /api/v1/admin/status).
func (s *Service) CountUsers(ctx context.Context) (int64, error) {
	var n int64
	err := s.db.Pool.QueryRow(ctx, "SELECT count(*) FROM users").Scan(&n)
	return n, err
}

// Ping prüft die Datenbankverbindung (für GET /api/v1/admin/status).
func (s *Service) Ping(ctx context.Context) error {
	return s.db.Pool.Ping(ctx)
}

// ListAgentKeys liefert die aktiven (nicht widerrufenen) Schlüssel eines eigenen Agenten, ohne Klartext.
// Ein fremder oder unbekannter Agent liefert eine leere Liste.
func (s *Service) ListAgentKeys(ctx context.Context, ownerID, agentID int64) ([]Key, error) {
	rows, err := s.db.Pool.Query(ctx, `
		SELECT k.id, k.agent_id, k.label, k.created_at, k.last_used_at, k.expires_at, k.revoked_at
		FROM agent_keys k JOIN users u ON u.id = k.agent_id
		WHERE k.agent_id = $1 AND u.owner_id = $2 AND k.revoked_at IS NULL ORDER BY k.id`, agentID, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Key
	for rows.Next() {
		var k Key
		if err := rows.Scan(&k.ID, &k.AgentID, &k.Label, &k.CreatedAt, &k.LastUsedAt, &k.ExpiresAt, &k.RevokedAt); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// AdminAgent ist ein Agent in der Sicht des Besitzers (GET /api/v1/admin/agents).
type AdminAgent struct {
	ID          int64
	Username    string
	DisplayName string
	Owner       string
	Disabled    bool
	CreatedAt   time.Time
}

// ListAllAgents liefert alle Agenten des Servers mit ihrem Menschen (nur für Besitzer).
func (s *Service) ListAllAgents(ctx context.Context) ([]AdminAgent, error) {
	rows, err := s.db.Pool.Query(ctx, `
		SELECT u.id, u.username, u.display_name, o.username, u.disabled_at IS NOT NULL, u.created_at
		FROM users u JOIN users o ON o.id = u.owner_id WHERE u.kind = 'agent' ORDER BY u.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AdminAgent
	for rows.Next() {
		var a AdminAgent
		if err := rows.Scan(&a.ID, &a.Username, &a.DisplayName, &a.Owner, &a.Disabled, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// SetAgentDisabled sperrt oder entsperrt einen Agenten (Besitzer). Kein Agent → ErrNotFound.
func (s *Service) SetAgentDisabled(ctx context.Context, agentID int64, disabled bool) error {
	q := "UPDATE users SET disabled_at = now() WHERE id = $1 AND kind = 'agent'"
	if !disabled {
		q = "UPDATE users SET disabled_at = NULL WHERE id = $1 AND kind = 'agent'"
	}
	tag, err := s.db.Pool.Exec(ctx, q, agentID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
