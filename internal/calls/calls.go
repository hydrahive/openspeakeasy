// Package calls verwaltet private 1:1-Sprachgespräche (Scheibe 6, Plan Abschnitt 5.1, N5/N6).
//
// Wie internal/presence ist alles hier flüchtig: Ein Anruf lebt nur im Arbeitsspeicher des
// Prozesses, nichts wird gespeichert. Nach dem Ende eines Anrufs ist er vergessen (Current meldet
// dann nichts mehr). Die Uhr und die Fristen kommen über Env, damit Tests eine steuerbare Uhr
// einsetzen können (gleiches Vorbild wie presence.Registry.now).
//
// In M1 gibt es nur das private Gespräch zu zweit: kein Halten, keine Weiterleitung, keine
// Anrufliste, keine Konferenz (Plan Abschnitt 5.1, ausdrücklich nicht erweitert).
package calls

import "time"

// State ist der Zustand eines Anrufs.
type State string

const (
	StateRinging State = "ringing" // es klingelt, niemand hat angenommen
	StateActive  State = "active"  // angenommen, Medien-Sitzung läuft
	StateEnded   State = "ended"   // beendet; wird nur noch für das letzte Ereignis verwendet, danach vergessen
)

// Reason sagt, warum ein Anruf endet (oder, bei answered_elsewhere, warum ein Hinweis kommt, ohne
// dass der Anruf endet).
type Reason string

const (
	ReasonHangup   Reason = "hangup"   // ein Teilnehmer legt im aktiven Gespräch auf
	ReasonDeclined Reason = "declined" // der Angerufene lehnt ab (oder legt während es klingelt auf)
	ReasonTimeout  Reason = "timeout"  // niemand nimmt innerhalb der Klingelfrist ab
	// ReasonBusy wird NIE als Event-Reason verschickt (es gibt dafür keinen Anruf, an dem Ereignisse
	// hängen könnten). Sie ist hier nur dokumentarisch, weil der Auftrag sie als Reason-Wert nennt;
	// tatsächlich meldet Start() stattdessen den Fehler ErrBusy.
	ReasonBusy Reason = "busy"
	// ReasonGone: ein Teilnehmer ist im aktiven Gespräch verschwunden (Verbindung oder Medien-Sitzung
	// weg) und die Gone-Frist ist abgelaufen, ohne dass er zurückkam.
	ReasonGone Reason = "gone"
	// ReasonCancelled: der Anrufer legt auf, während es noch klingelt (der Angerufene hat nie
	// angenommen).
	ReasonCancelled Reason = "cancelled"
	// ReasonAnsweredElsewhere ist KEIN Ende-Grund: Er geht nur an die anderen Tabs des Angerufenen,
	// wenn eine andere Verbindung angenommen hat. Der Anruf selbst bleibt aktiv (Auftrag T11).
	ReasonAnsweredElsewhere Reason = "answered_elsewhere"
)

// Kind der ausgelieferten Ereignisse.
const (
	KindRing  = "ring"  // es klingelt (an alle Verbindungen des Angerufenen)
	KindState = "state" // der Anruf hat sich geändert (angenommen, beendet, stumm, answered_elsewhere …)
)

// Call ist der Schnappschuss eines Anrufs, wie er nach außen gegeben wird. Muted ist bei jeder
// Ausgabe eine eigene Kopie (siehe callState.snapshot): Niemand außerhalb des Pakets darf die
// Landkarte verändern, die der Manager selbst noch benutzt (sonst Datenrennen mit -race).
type Call struct {
	ID        string
	Caller    string
	Callee    string
	State     State
	Muted     map[string]bool // Benutzername → stumm
	SessionID string          // Kennung der Medien-Sitzung; in M1 gleich der Anruf-ID (ein Medienraum je Anruf)
	Started   time.Time       // Zeitpunkt, zu dem der Anruf angelegt wurde (Start, nicht erst Annahme)
}

// Event wird an alle offenen Verbindungen des Benutzers To geliefert, außer an Except (0 = niemand
// ausgenommen). Der Aufrufer (httpapi/ws.go) kennt die Verbindungen; dieses Paket weiß nur, WER
// benachrichtigt wird.
type Event struct {
	To     string
	Kind   string // KindRing oder KindState
	Call   Call
	Reason Reason
	Except uint64
}

// Env sind die Außenwelt-Abhängigkeiten, die der Aufrufer bereitstellt (in Tests eine Attrappe mit
// steuerbarer Uhr, im Server an ws.go, presence.Registry und rights.Can angebunden).
type Env interface {
	Now() time.Time
	AfterFunc(d time.Duration, f func()) (stop func() bool)
	Deliver(e Event)
	Online(username string) bool
	CloseMedia(sessionID string)
	Allowed(user string, action string) bool
}

// Config steuert die Fristen.
type Config struct {
	RingTimeout time.Duration
	GoneTimeout time.Duration
}

const (
	// DefaultRingTimeout: 30 Sekunden sind lang genug, um ein Telefon/Tab zu bemerken und anzunehmen
	// (TeamSpeak/Discord liegen in dieser Größenordnung), aber kurz genug, dass ein nicht erreichbares
	// Gegenüber den Anrufer nicht unnötig lange warten lässt.
	DefaultRingTimeout = 30 * time.Second
	// DefaultGoneTimeout: 10 Sekunden decken einen kurzen Netzwerkhänger oder einen Tab-Wechsel ohne
	// sauberes Schließen ab (z. B. Laptop kurz zugeklappt), ohne ein aufgelegtes Gespräch lange als
	// aktiv zu zeigen, während niemand mehr zuhört.
	DefaultGoneTimeout = 10 * time.Second
)
