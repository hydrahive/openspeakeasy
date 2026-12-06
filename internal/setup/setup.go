// Package setup ist der Server-Teil des Einrichtungsassistenten (ADR 0011, Scheibe 2; nur Server,
// die Oberfläche folgt in einem späteren Paket). Ohne gültige Konfiguration startet speakeasyd NUR
// auf einer Loopback-Adresse (cmd/speakeasyd prüft das) und liefert ausschließlich die hier
// beschriebenen Routen aus, bis die Einrichtung mit finish abgeschlossen ist.
//
// Sicherheitsmodell:
//   - Der Einmalcode schützt vor jedem, der die Loopback-Adresse zufällig erreicht (z. B. über eine
//     SSH-Tunnel-Weiterleitung eines anderen Nutzers auf demselben Rechner); er wird mit
//     subtle.ConstantTimeCompare verglichen (keine Zeitangriffe) und ist nach maxFails falschen
//     Versuchen für lockFor gesperrt (siehe code.go).
//   - Die Origin-Prüfung lässt nur die Loopback-Adresse zu, auf der der Modus selbst lauscht: Eine
//     fremde Webseite, die im selben Browser offen ist, kann die Schnittstelle nicht ansprechen.
//   - Nach finish ist der Modus endgültig beendet: jede weitere Anfrage an eine Setup-Route liefert 404.
package setup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"openspeakeasy/internal/accounts"
	"openspeakeasy/internal/config"
	"openspeakeasy/internal/dbopen"
	"openspeakeasy/internal/password"
	"openspeakeasy/internal/servername"
)

// HeaderCode ist der Kopfzeilenname, in dem alle Routen außer check-code den Einmalcode erwarten.
const HeaderCode = "X-Setup-Code"

// Result ist das Ergebnis einer erfolgreichen Einrichtung (finish): der Pfad der geschriebenen
// Konfigurationsdatei. cmd/speakeasyd liest diese Datei danach mit config.Load neu ein.
type Result struct {
	ConfigPath string
}

// Service ist der Einrichtungsassistent. Eine Instanz gilt für genau einen Lauf des
// Einrichtungsmodus; nach Done() liefert jede Route 404.
type Service struct {
	code               string
	listen             string // SPEAKEASY_SETUP_LISTEN (für die Origin-Prüfung)
	dataDir            string
	configPath         string // Ziel: SPEAKEASY_CONFIG_FILE, falls gesetzt, sonst DefaultConfigPath
	configPathExplicit bool   // true: SPEAKEASY_CONFIG_FILE war in der Umgebung gesetzt (andere Fehlermeldung)
	log                *slog.Logger
	now                func() time.Time
	th                 *throttle
	done               atomic.Bool
	mu                 sync.Mutex // schützt result/finishing gegen gleichzeitige finish-Aufrufe
	finishing          bool
	result             *Result
	onFinished         func(Result) // cmd/speakeasyd hängt hier den Wechsel in den Normalbetrieb ein
}

// Options steuert den Dienst.
type Options struct {
	Code       string // leer: wird erzeugt (siehe GenerateCode)
	Listen     string // SPEAKEASY_SETUP_LISTEN, für die Origin-Prüfung
	DataDir    string
	ConfigPath string // SPEAKEASY_CONFIG_FILE, falls gesetzt; leer = Standardziel DefaultConfigPath
	Log        *slog.Logger
	Now        func() time.Time // für Tests; nil = time.Now
	OnFinished func(Result)     // wird nach erfolgreichem finish aufgerufen (Server-Wechsel)
}

// DefaultConfigPath ist das Standardziel der Konfigurationsdatei, wenn SPEAKEASY_CONFIG_FILE nicht
// gesetzt ist. Variable (nicht Konstante), damit Tests sie überschreiben können, ohne echte Dateien
// unter /etc anzulegen (wie config.DefaultConfigFileSearch).
var DefaultConfigPath = "/etc/speakeasy/speakeasy.env"

// New erzeugt den Dienst. Ist o.Code leer, wird ein neuer Code erzeugt (Normalfall); der tatsächlich
// gültige Code steht danach in Service.Code().
func New(o Options) (*Service, error) {
	code := o.Code
	if code == "" {
		var err error
		code, err = GenerateCode()
		if err != nil {
			return nil, err
		}
	}
	log := o.Log
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	cfgPath := o.ConfigPath
	explicit := cfgPath != ""
	if !explicit {
		cfgPath = DefaultConfigPath
	}
	return &Service{
		code:               code,
		listen:             o.Listen,
		dataDir:            o.DataDir,
		configPath:         cfgPath,
		configPathExplicit: explicit,
		log:                log,
		now:                o.Now,
		th:                 newThrottle(o.Now),
		onFinished:         o.OnFinished,
	}, nil
}

// Code liefert den gültigen Einmalcode (zum Protokollieren beim Start).
func (s *Service) Code() string { return s.code }

// Done sagt, ob die Einrichtung abgeschlossen ist (finish war erfolgreich): Danach liefert jede
// Route 404.
func (s *Service) Done() bool { return s.done.Load() }

// ---- HTTP ----

// Handler baut den Router für /api/v1/setup/… und darüber hinaus nichts: Der eingebettete
// Web-Client wird von cmd/speakeasyd selbst dazugehängt (dieses Paket kennt webui nicht, um keine
// Zyklen zu riskieren).
func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/setup/check-code", s.wrap(false, s.handleCheckCode))
	mux.HandleFunc("POST /api/v1/setup/check-servername", s.wrap(true, s.handleCheckServername))
	mux.HandleFunc("POST /api/v1/setup/test-database", s.wrap(true, s.handleTestDatabase))
	mux.HandleFunc("POST /api/v1/setup/finish", s.wrap(true, s.handleFinish))
	return mux
}

// wrap kapselt eine Setup-Route: Ist die Einrichtung schon fertig, liefert JEDE Route 404 (auch
// check-code). Danach Origin-Prüfung, danach (falls requireCode) der Einmalcode aus HeaderCode.
func (s *Service) wrap(requireCode bool, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.Done() {
			writeErr(w, http.StatusNotFound, "not_found", "Die Einrichtung ist abgeschlossen; dieser Endpunkt existiert nicht mehr.")
			return
		}
		if !s.sameOrigin(r) {
			writeErr(w, http.StatusForbidden, "bad_origin", "Anfrage von einer fremden Herkunft abgelehnt.")
			return
		}
		if requireCode {
			code := r.Header.Get(HeaderCode)
			if err := s.th.check(code, s.code); err != nil {
				var th ErrThrottled
				if errors.As(err, &th) {
					w.Header().Set("Retry-After", fmt.Sprint(int(th.RetryAfter.Seconds())+1))
					writeErr(w, http.StatusTooManyRequests, "throttled", "Zu viele falsche Codes. Bitte kurz warten.")
					return
				}
				writeErr(w, http.StatusForbidden, "wrong_code", "Der Einrichtungscode ist falsch.")
				return
			}
		}
		h(w, r)
	}
}

// sameOrigin lässt nur die Loopback-Adresse zu, auf der der Einrichtungsmodus selbst lauscht (wie
// httpapi.sameOrigin, aber ohne Host-Modus: Der Einrichtungsmodus hat immer eine feste Adresse).
// Anfragen ohne Origin (curl, Programme — kein Browser im Spiel) sind erlaubt: Ohne Cookie-basierte
// Anmeldung (der Code steht in einem Header, keinem Cookie) ist ein Angriff über eine fremde
// Webseite (CSRF) ohnehin nur über den Browser möglich, und der sendet bei POST immer Origin.
func (s *Service) sameOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return true
	}
	want := "http://" + s.listen
	return o == want
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": msg}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", "Die Anfrage ist kein gültiges JSON in der erwarteten Form.")
		return false
	}
	return true
}

// ---- check-code ----

// handleCheckCode prüft NUR den Code (schon durch wrap(true, ...) erledigt, siehe Handler) — diese
// Route selbst braucht also keinen eigenen Code-Vergleich mehr. Sie ist bewusst getrennt von den
// anderen, damit der Client den Code prüfen kann, bevor er weitere Daten erhebt.
//
// Achtung Auftrag: "Alle Handler außer check-code verlangen den Code im Header". check-code selbst
// prüft den Code aus dem JSON-Rumpf (nicht dem Header, den es ja gerade erst herausfinden will).
func (s *Service) handleCheckCode(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string `json:"code"`
	}
	if !decode(w, r, &in) {
		return
	}
	if err := s.th.check(in.Code, s.code); err != nil {
		var th ErrThrottled
		if errors.As(err, &th) {
			w.Header().Set("Retry-After", fmt.Sprint(int(th.RetryAfter.Seconds())+1))
			writeErr(w, http.StatusTooManyRequests, "throttled", "Zu viele falsche Codes. Bitte kurz warten.")
			return
		}
		writeErr(w, http.StatusForbidden, "wrong_code", "Der Einrichtungscode ist falsch.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---- check-servername ----

func (s *Service) handleCheckServername(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ServerName string `json:"server_name"`
	}
	if !decode(w, r, &in) {
		return
	}
	if err := servername.Validate(in.ServerName); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---- test-database ----

func (s *Service) handleTestDatabase(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DatabaseURL string `json:"database_url"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.DatabaseURL == "" {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "Adresse ist leer."})
		return
	}
	if u, err := url.Parse(in.DatabaseURL); err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "muss mit postgres:// oder postgresql:// beginnen"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, in.DatabaseURL)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "Adresse ungültig: " + err.Error()})
		return
	}
	defer pool.Close()
	if err := pool.Ping(ctx); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "nicht erreichbar: " + err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---- finish ----

// finishInput sind alle Werte, die der Assistent zum Abschluss der Einrichtung braucht.
type finishInput struct {
	ServerName    string `json:"server_name"`
	PublicBaseURL string `json:"public_base_url"` // leer erlaubt (Host-Modus)
	TLS           string `json:"tls"`             // off|proxy|self|acme
	DataDir       string `json:"data_dir"`
	ManagedDB     bool   `json:"managed_db"` // true: eigene PostgreSQL-Instanz (DatabaseURL bleibt leer)
	DatabaseURL   string `json:"database_url"`
	OwnerUsername string `json:"owner_username"`
	OwnerDisplay  string `json:"owner_display_name"`
	OwnerPassword string `json:"owner_password"`
}

// handleFinish prüft alle Werte, schreibt die Konfigurationsdatei atomar (0600), öffnet/migriert die
// Datenbank, legt den Besitzer an und beendet danach den Einrichtungsmodus endgültig (Done() wird
// wahr; jede weitere Anfrage an eine Setup-Route liefert 404, siehe wrap).
func (s *Service) handleFinish(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	if s.finishing || s.done.Load() {
		s.mu.Unlock()
		writeErr(w, http.StatusNotFound, "not_found", "Die Einrichtung ist abgeschlossen; dieser Endpunkt existiert nicht mehr.")
		return
	}
	s.finishing = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.finishing = false
		s.mu.Unlock()
	}()

	var in finishInput
	if !decode(w, r, &in) {
		return
	}

	// ---- Prüfen ----
	if err := servername.Validate(in.ServerName); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", "Servername: "+err.Error())
		return
	}
	if in.PublicBaseURL != "" {
		norm, err := config.NormalizeBaseURL(in.PublicBaseURL, false)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "invalid_input", "Öffentliche Adresse: "+err.Error())
			return
		}
		in.PublicBaseURL = norm
	}
	switch in.TLS {
	case "off", "proxy", "self", "acme":
	default:
		writeErr(w, http.StatusBadRequest, "invalid_input", "TLS-Wahl unbekannt (erwartet off, proxy, self oder acme).")
		return
	}
	if strings.TrimSpace(in.DataDir) == "" {
		writeErr(w, http.StatusBadRequest, "invalid_input", "Datenverzeichnis fehlt.")
		return
	}
	if !in.ManagedDB {
		if u, err := url.Parse(in.DatabaseURL); in.DatabaseURL == "" || err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
			writeErr(w, http.StatusBadRequest, "invalid_input", "Datenbankadresse muss mit postgres:// oder postgresql:// beginnen.")
			return
		}
	}
	username := accounts.NormalizeUsername(in.OwnerUsername)
	if err := accounts.ValidateUsername(username); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", err.Error())
		return
	}
	displayName, err := accounts.ValidateDisplayName(in.OwnerDisplay)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", err.Error())
		return
	}
	// Dasselbe Passwort-Regelwerk wie bei der normalen Registrierung (internal/password), wie im
	// Auftrag verlangt — nicht erst Register() es scheitern lassen, sondern hier vorab klar melden.
	if err := password.Check(in.OwnerPassword, username); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", err.Error())
		return
	}

	// ---- Beschreibbarkeit der Konfigurationsdatei VORAB prüfen, bevor Datenbank oder Besitzer
	// angelegt werden. Es gibt keinen Rückfallpfad mehr (früher <data_dir>/speakeasy.env): Ein
	// Rückfall, den SPEAKEASY_CONFIG_FILE nicht nennt, landet bei Suchpfad-Ermittlung des nächsten
	// Starts (config.DefaultConfigFileSearch: nur /etc/speakeasy/speakeasy.env und ./speakeasy.env)
	// nie wieder — der Server ginge dann erneut in den Einrichtungsmodus, obwohl schon ein Besitzer
	// existiert. Lieber hier klar abbrechen und nichts anlegen.
	if err := checkWritable(s.configPath); err != nil {
		s.log.Error("Konfigurationsdatei: Zielverzeichnis nicht beschreibbar", "pfad", s.configPath, "fehler", err)
		if s.configPathExplicit {
			writeErr(w, http.StatusInternalServerError, "internal",
				fmt.Sprintf("Die Konfigurationsdatei kann nicht nach %s geschrieben werden (%s). SPEAKEASY_CONFIG_FILE muss auf einen Pfad zeigen, dessen Verzeichnis dieser Prozess beschreiben darf.", s.configPath, err))
		} else {
			writeErr(w, http.StatusInternalServerError, "internal",
				fmt.Sprintf("Die Konfigurationsdatei kann nicht nach %s geschrieben werden (%s). Setze SPEAKEASY_CONFIG_FILE auf einen beschreibbaren Pfad (zum Beispiel im Datenverzeichnis) und starte den Dienst neu.", s.configPath, err))
		}
		return
	}

	// ---- Datenbank öffnen, migrieren, Besitzer anlegen ----
	databaseURL := in.DatabaseURL
	if in.ManagedDB {
		databaseURL = ""
	}
	d, pgInst, err := dbopen.Open(r.Context(), databaseURL, in.DataDir, "", s.log)
	if err != nil {
		s.log.Error("Datenbank öffnen", "fehler", err)
		writeErr(w, http.StatusInternalServerError, "internal", "Datenbank konnte nicht geöffnet werden: "+err.Error())
		return
	}
	// Eine hier gestartete eigene Instanz wird am Ende des Aufrufs IMMER wieder gestoppt (defer läuft nach den
	// d.Close()-Aufrufen vor jedem return): Scheitert finish, bleibt kein verwaistes PostgreSQL zurück; gelingt es,
	// startet cmd/speakeasyd die Instanz im Normalbetrieb selbst neu und überwacht sie (Watch). http.Server.Shutdown
	// wartet auf laufende Handler, der Stopp ist also abgeschlossen, bevor der Normalbetrieb die Datenbank öffnet.
	if pgInst != nil {
		defer func() {
			if err := pgInst.Stop(context.Background()); err != nil {
				s.log.Error("PostgreSQL nach der Einrichtung stoppen", "fehler", err)
			}
		}()
	}

	if err := d.Migrate(r.Context()); err != nil {
		d.Close()
		s.log.Error("Migration", "fehler", err)
		writeErr(w, http.StatusInternalServerError, "internal", "Datenbank-Migration fehlgeschlagen: "+err.Error())
		return
	}
	if _, err := d.PinServerName(r.Context(), in.ServerName); err != nil {
		d.Close()
		s.log.Error("Servername in der Datenbank", "fehler", err)
		writeErr(w, http.StatusInternalServerError, "internal", "Servername konnte nicht festgeschrieben werden: "+err.Error())
		return
	}
	if _, err := servername.Pin(in.DataDir, in.ServerName); err != nil {
		d.Close()
		s.log.Error("Servername festschreiben", "fehler", err)
		writeErr(w, http.StatusInternalServerError, "internal", "Servername konnte nicht festgeschrieben werden: "+err.Error())
		return
	}

	acc, err := accounts.New(d, accounts.Options{})
	if err != nil {
		d.Close()
		s.log.Error("Konten-Dienst", "fehler", err)
		writeErr(w, http.StatusInternalServerError, "internal", "Konten-Dienst konnte nicht gestartet werden: "+err.Error())
		return
	}
	// Besitzer anlegen: eine Owner-Einladung erzeugen und sofort einlösen (derselbe Weg wie
	// `speakeasyd invite -role owner` + Registrierung, nur ohne den Zwischenschritt über den Link).
	_, token, err := acc.CreateInvite(r.Context(), nil, accounts.RoleOwner, 1, time.Hour, "Erster Besitzer (Einrichtungsassistent)")
	if err != nil {
		d.Close()
		s.log.Error("Besitzer-Einladung", "fehler", err)
		writeErr(w, http.StatusInternalServerError, "internal", "Besitzer-Einladung konnte nicht erzeugt werden: "+err.Error())
		return
	}
	if _, _, err := acc.Register(r.Context(), token, username, displayName, in.OwnerPassword, "Einrichtungsassistent", r.UserAgent(), clientIP(r)); err != nil {
		d.Close()
		s.log.Error("Besitzer anlegen", "fehler", err)
		writeErr(w, http.StatusInternalServerError, "internal", "Besitzer konnte nicht angelegt werden: "+err.Error())
		return
	}
	d.Close() // cmd/speakeasyd öffnet die Datenbank beim Wechsel in den Normalbetrieb neu (eigener Pool)

	// ---- Konfigurationsdatei ERST JETZT schreiben (nicht vorher!): Die Datei ist das Signal für den
	// nächsten Start, dass die Einrichtung abgeschlossen ist. Schriebe finish sie schon vor der
	// Datenbank und schlüge danach ein Datenbankschritt fehl, bliebe eine Konfigurationsdatei
	// zurück, die den nächsten Start in einen halb eingerichteten Normalbetrieb schickt (Besitzer
	// fehlt oder Migration ist nicht vollständig) — das war der ursprüngliche Fehler. Die
	// Schreibbarkeit wurde oben schon geprüft (checkWritable), ein Scheitern HIER ist nur noch ein
	// seltener Wettlauf (Verzeichnis wurde zwischen Prüfung und Schreiben entfernt); dieser Fall wird
	// unten als eigener, klar benannter Sonderfall behandelt (Besitzer existiert dann schon).
	if err := tryWriteAtomic(s.configPath, renderConfigFile(in)); err != nil {
		s.log.Error("Konfigurationsdatei schreiben (nach erfolgreicher Einrichtung)", "pfad", s.configPath, "fehler", err)
		writeErr(w, http.StatusInternalServerError, "internal",
			fmt.Sprintf("Datenbank und Besitzer wurden angelegt, aber die Konfigurationsdatei %s konnte danach nicht mehr geschrieben werden (%s). Setze SPEAKEASY_CONFIG_FILE auf einen beschreibbaren Pfad und starte den Dienst erneut; der schon angelegte Besitzer bleibt bestehen.", s.configPath, err))
		return
	}

	s.done.Store(true)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "config_path": s.configPath})

	if s.onFinished != nil {
		s.onFinished(Result{ConfigPath: s.configPath})
	}
}

// clientIP liefert die Adresse für die Fehlversuch-Zählung der Registrierung (nur im Einrichtungsmodus
// relevant: hier IMMER Loopback, siehe Paket-Kommentar).
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// checkWritable prüft VORAB, ob path tatsächlich geschrieben werden könnte: Eine leere Testdatei
// anlegen und sofort wieder löschen (nicht nur os.Stat auf das Verzeichnis — das sagt nichts über
// Schreibrechte, z. B. systemd ProtectSystem=strict macht ein Verzeichnis für den Prozess lesbar,
// aber nicht beschreibbar, ein reines Stat sieht das nicht). KEIN Rückfall auf einen anderen Pfad
// mehr (ADR 0011, Scheibe 2, Nachbesserung): Ein Rückfall, den SPEAKEASY_CONFIG_FILE nicht nennt,
// findet der nächste Start nicht wieder (config.DefaultConfigFileSearch kennt ihn nicht).
func checkWritable(path string) error {
	dir := filepath.Dir(path)
	if _, err := os.Stat(dir); err != nil {
		return err
	}
	probe := path + ".write-check"
	if err := os.WriteFile(probe, nil, 0o600); err != nil {
		return err
	}
	return os.Remove(probe)
}

// tryWriteAtomic schreibt body atomar (temp im selben Verzeichnis + rename) mit Rechten 0600. Das
// Zielverzeichnis muss existieren (für /etc/speakeasy legt niemand hier automatisch ein
// Systemverzeichnis an; das ist Sache der Installation).
func tryWriteAtomic(path string, body []byte) error {
	dir := filepath.Dir(path)
	if _, err := os.Stat(dir); err != nil {
		return err // os.ErrNotExist: Verzeichnis fehlt, Aufrufer weicht aus
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, body, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// renderConfigFile baut den Inhalt der Konfigurationsdatei (Zeilen SCHLÜSSEL=Wert).
func renderConfigFile(in finishInput) []byte {
	var b strings.Builder
	b.WriteString("# Von speakeasyd erzeugt (Einrichtungsassistent). Enthält Geheimnisse: nicht in Git, Rechte 0600.\n")
	fmt.Fprintf(&b, "SPEAKEASY_SERVER_NAME=%s\n", in.ServerName)
	if in.PublicBaseURL != "" {
		fmt.Fprintf(&b, "SPEAKEASY_PUBLIC_BASE_URL=%s\n", in.PublicBaseURL)
	}
	fmt.Fprintf(&b, "SPEAKEASY_DATA_DIR=%s\n", in.DataDir)
	if !in.ManagedDB {
		fmt.Fprintf(&b, "SPEAKEASY_DATABASE_URL=%s\n", in.DatabaseURL)
	}
	fmt.Fprintf(&b, "SPEAKEASY_TLS=%s\n", in.TLS)
	return []byte(b.String())
}
