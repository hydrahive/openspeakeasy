package httpapi

// Die Adresse, unter der der Server erreichbar ist (ADR 0007).
//
// Mit gesetztem SPEAKEASY_PUBLIC_BASE_URL gilt genau diese Adresse (öffentlicher Server mit fester Domain).
// Ist sie leer, gilt je Anfrage die Adresse, unter der der Browser den Server aufgerufen hat: Schema aus der
// Verbindung, Host aus der Kopfzeile Host. So läuft derselbe Build in jedem Netz, ohne dass der Betreiber eine
// Adresse eintragen muss (Heimnetz, IP-Adresse, mehrere Namen).

import (
	"net/http"
	"regexp"
	"strings"
)

// hostRE lässt nur zu, was in einem Host stehen darf (Name, IPv4, IPv6 in Klammern, optional Port).
var hostRE = regexp.MustCompile(`^(\[[0-9a-fA-F:.]+\]|[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?)(:[0-9]{1,5})?$`)

// ValidHost sagt, ob s als Host-Kopfzeile zulässig wäre (dieselbe Regel wie transportOK). Exportiert für
// internal/tlsself (SPEAKEASY_TLS=self, ADR 0011 Scheibe 3 Teil A): Ein ausgestelltes Zertifikat soll nur
// für einen Namen gelten, den der Server als Host auch tatsächlich annehmen würde - dieselbe Regel an
// beiden Stellen statt einer zweiten, womöglich abweichenden Kopie.
func ValidHost(s string) bool { return hostRE.MatchString(s) }

// hostMode ist wahr, wenn keine feste Adresse konfiguriert ist.
func (s *Server) hostMode() bool { return s.cfg.PublicBaseURL == "" }

// scheme liefert https oder http. Im Host-Modus: https, wenn die Verbindung TLS trägt oder der vertrauenswürdige
// Proxy (SPEAKEASY_TRUSTED_PROXY_HEADER gesetzt) X-Forwarded-Proto: https meldet. Der letzte Eintrag zählt, denn nur
// er stammt vom eigenen Proxy.
func (s *Server) scheme(r *http.Request) string {
	if !s.hostMode() {
		if strings.HasPrefix(s.cfg.PublicBaseURL, "https://") {
			return "https"
		}
		return "http"
	}
	if r.TLS != nil {
		return "https"
	}
	if s.cfg.ProxyHeader != "" && s.fromTrustedProxy(r) {
		if v := r.Header.Get("X-Forwarded-Proto"); v != "" {
			parts := strings.Split(v, ",")
			if strings.EqualFold(strings.TrimSpace(parts[len(parts)-1]), "https") {
				return "https"
			}
		}
	}
	return "http"
}

// baseURL ist die Adresse, die für diese Anfrage gilt (ohne abschließenden Schrägstrich).
func (s *Server) baseURL(r *http.Request) string {
	if !s.hostMode() {
		return s.cfg.PublicBaseURL
	}
	return s.scheme(r) + "://" + r.Host
}

// secure sagt, ob für diese Anfrage https gilt (Cookie „Secure“, Strict-Transport-Security).
func (s *Server) secure(r *http.Request) bool { return s.scheme(r) == "https" }

// transportOK prüft, ob die Anfrage unter einer zulässigen Adresse eingeht. Im Host-Modus muss der Host
// wohlgeformt sein, und ohne SPEAKEASY_ALLOW_INSECURE_HTTP ist nur https erlaubt: Das Sitzungs-Cookie trägt
// `Secure`, ein Browser würde es über http verwerfen, und die Anmeldung scheiterte unbemerkt.
func (s *Server) transportOK(r *http.Request) (ok bool, code, msg string) {
	if !s.hostMode() {
		return true, "", ""
	}
	if !hostRE.MatchString(r.Host) {
		return false, "bad_host", "Die aufgerufene Adresse ist ungültig."
	}
	if !s.secure(r) && !s.cfg.AllowInsecureHTTP {
		return false, "insecure_transport", "Dieser Server ist nur über https erreichbar. Rufe ihn über https auf (hinter einem Proxy: den Proxy so einstellen, dass er X-Forwarded-Proto meldet und SPEAKEASY_TRUSTED_PROXY_HEADER gesetzt ist)."
	}
	return true, "", ""
}
