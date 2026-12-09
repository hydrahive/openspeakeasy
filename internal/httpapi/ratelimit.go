package httpapi

// Drosselung je Konto (Prüfbericht M1): Token-Bucket, nur im Arbeitsspeicher, nicht persistiert.
//
// Ohne Drosselung konnte ein Konto beliebig viele Nachrichten, Anrufe oder Uploads in kurzer Zeit
// auslösen (gemessen: 300 Nachrichten in 346 ms, alle angenommen). Ein Token-Bucket je Konto und
// Aktion lässt kurze Bursts zu (normales schnelles Tippen, mehrere Bilder einfügen), bremst aber
// Dauerspam: Die Rate füllt den Eimer nach, der Puffer ist die Burst-Größe.
//
// Bewusst NICHT persistiert (wie presence.Registry, calls.Manager): Ein Neustart setzt die Zähler
// zurück, das ist für eine Missbrauchsbremse unkritisch (kein Mehrwert, mehr Komplexität durch DB).
// Bewusst je Konto, nicht je IP: Mehrere Konten können sich eine Adresse teilen (NAT), und die
// Kontenprüfung läuft ohnehin schon für jede dieser Aktionen (Anmeldung ist Voraussetzung).

import (
	"net/http"
	"strconv"
	"sync"
	"time"
)

// rateLimiterConfig sind Rate und Burst für einen Token-Bucket.
type rateLimiterConfig struct {
	// Interval ist die Zeit, nach der genau ein Token nachwächst (z. B. 200ms für 5/s, 3s für
	// „1 alle 3 s“). Burst ist die größte Zahl an Token, die sich ansammeln kann (Startguthaben).
	Interval time.Duration
	Burst    int
}

// bucket ist ein einzelner Token-Bucket (ein Konto, eine Aktion).
type bucket struct {
	tokens   float64
	lastFill time.Time
}

// rateLimiter verwaltet die Token-Buckets vieler Konten für EINE Aktion (z. B. „Nachricht senden“).
// Ein mu für alle Konten reicht: take() ist sehr kurz (keine E/A), und die Zahl der Konten ist in
// einem Testbetrieb mit 5–30 Testern klein.
type rateLimiter struct {
	mu   sync.Mutex
	cfg  rateLimiterConfig
	now  func() time.Time
	user map[int64]*bucket
}

func newRateLimiter(cfg rateLimiterConfig, now func() time.Time) *rateLimiter {
	if now == nil {
		now = time.Now
	}
	return &rateLimiter{cfg: cfg, now: now, user: map[int64]*bucket{}}
}

// Allow verbraucht ein Token für dieses Konto, falls eines da ist, und sagt, ob die Aktion erlaubt
// ist. Bei false liefert sie zusätzlich eine Empfehlung für Retry-After (mindestens 1s, aufgerundet
// auf die nächste volle Sekunde: Clients und die HTTP-Kopfzeile Retry-After rechnen in Sekunden).
func (r *rateLimiter) Allow(userID int64) (ok bool, retryAfter time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	b := r.user[userID]
	if b == nil {
		b = &bucket{tokens: float64(r.cfg.Burst), lastFill: now}
		r.user[userID] = b
	}
	elapsed := now.Sub(b.lastFill)
	if elapsed > 0 && r.cfg.Interval > 0 {
		b.tokens += elapsed.Seconds() / r.cfg.Interval.Seconds()
		if b.tokens > float64(r.cfg.Burst) {
			b.tokens = float64(r.cfg.Burst)
		}
		b.lastFill = now
	}
	if b.tokens >= 1 {
		b.tokens--
		return true, 0
	}
	// Zeit bis zum nächsten Token, auf volle Sekunden aufgerundet (mindestens 1s).
	missing := 1 - b.tokens
	wait := time.Duration(missing*r.cfg.Interval.Seconds()*float64(time.Second)) + time.Second - 1
	if wait < time.Second {
		wait = time.Second
	}
	return false, wait.Round(time.Second)
}

// rateLimiters bündelt die Drosseln des Servers (Nachrichten, Anrufe, Uploads, KeyPackage-Claims).
type rateLimiters struct {
	messages *rateLimiter
	calls    *rateLimiter
	uploads  *rateLimiter
	// e2eClaims drosselt Endpunkt 3 (M2 S1, Vertrag: "30 Abrufe je Minute und Sitzung") - bewusst
	// über die SITZUNG, nicht das Konto: Mehrere Geräte/Sitzungen desselben Kontos sollen sich nicht
	// gegenseitig die Claims wegnehmen, anders als bei den übrigen (kontobezogenen) Drosseln.
	e2eClaims *rateLimiter
	// pairingLookup drosselt 2c (M2 S6, Vertrag: "höchstens 5 Fehlversuche je Konto in 10 Minuten") -
	// über das KONTO (wie die übrigen kontobezogenen Drosseln): A soll den Code nicht beliebig oft
	// über mehrere eigene Sitzungen/Geräte hinweg raten können.
	pairingLookup *rateLimiter
	// voiceState drosselt voice_state (M3 S1, Vertrag Abschnitt 2: "speaking höchstens 5×/s je
	// Verbindung") - über das KONTO statt je Verbindung (einfacher, der vorhandene Token-Bucket
	// zählt je Benutzername; ein Konto mit mehreren offenen Tabs in demselben Kanal ist ein
	// Randfall, den S1 nicht eigens behandelt).
	voiceState *rateLimiter
	// mcp drosselt ALLE Anfragen an POST /mcp je Konto (MCP S1, Vertrag Abschnitt 2: "zusätzlich
	// höchstens 20 MCP-Anfragen/s je Schlüssel") - zusätzlich zu messages für send_message
	// (dasselbe Muster wie voiceState: Burst = Rate, über das Konto statt je Schlüssel, einfacher
	// und für S1 ausreichend, da ein Agent in S1 höchstens einen aktiven Schlüssel gleichzeitig
	// benutzt).
	mcp *rateLimiter
}

func newRateLimiters(msg, call, upload, e2eClaims, pairingLookup, voiceState, mcp rateLimiterConfig, now func() time.Time) *rateLimiters {
	return &rateLimiters{
		messages:      newRateLimiter(msg, now),
		calls:         newRateLimiter(call, now),
		uploads:       newRateLimiter(upload, now),
		e2eClaims:     newRateLimiter(e2eClaims, now),
		pairingLookup: newRateLimiter(pairingLookup, now),
		voiceState:    newRateLimiter(voiceState, now),
		mcp:           newRateLimiter(mcp, now),
	}
}

// rateLimitedHTTP prüft die Drosselung für eine HTTP-Route. Bei Überschreitung schreibt sie die
// 429-Antwort mit Retry-After und liefert false (der Aufrufer muss dann sofort zurückkehren).
func rateLimitedHTTP(w http.ResponseWriter, rl *rateLimiter, userID int64) bool {
	ok, retryAfter := rl.Allow(userID)
	if ok {
		return false
	}
	w.Header().Set("Retry-After", strconv.Itoa(int(retryAfter.Seconds())))
	writeErr(w, http.StatusTooManyRequests, "rate_limited", "Zu viele Anfragen in kurzer Zeit. Bitte warte kurz und versuche es erneut.")
	return true
}
