// Package tlsself stellt eine eigene, lokale Zertifizierungsstelle bereit, mit der speakeasyd sich
// selbst ein TLS-Zertifikat ausstellen kann (ADR 0011, Scheibe 3, Teil A; SPEAKEASY_TLS=self). Gedacht
// für das Heimnetz ohne eigene Domain: Ein öffentliches Zertifikat (ACME) ist dort nicht möglich, weil
// es keine von außen erreichbare Adresse zum Nachweis gibt.
//
// Aufbau:
//   - Eine Stelle (CA, ECDSA P-256, 10 Jahre gültig) wird beim ersten Start angelegt und danach
//     wiederverwendet (<SPEAKEASY_DATA_DIR>/tls/ca.crt, ca.key). Der Name enthält bewusst KEINE Adresse
//     (Adressregel, tools/check-addresses), nur den Servernamen als Unterscheidungsmerkmal.
//   - Blattzertifikate (kurzlebig, 90 Tage) werden bei Bedarf in GetCertificate ausgestellt: eine
//     Verbindung mit SNI bekommt ein Zertifikat auf den SNI-Namen, eine Verbindung ohne SNI (reine
//     IP-Adresse, z. B. Zugriff über die lokale IP ohne Servername) eines auf die lokale IP der
//     Verbindung. Zertifikate werden im Speicher zwischengespeichert und vor Ablauf erneuert.
//   - Nur Namen, die hostnameRE (siehe SetHostValidator) oder eine gültige IP sind, werden ausgestellt;
//     keine Wildcards. Das verhindert, dass ein beliebiger SNI-Wert (z. B. mit Schadzeichen) zu einem
//     ausgestellten Zertifikat führt.
package tlsself

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// LeafValidity ist die Gültigkeitsdauer eines ausgestellten Blattzertifikats. Kurz gehalten (anders als
// die CA), damit ein kompromittierter oder fehlerhaft ausgestellter Schlüssel nicht lange gültig bleibt;
// die automatische Erneuerung vor Ablauf macht das für den Betreiber unsichtbar.
const LeafValidity = 90 * 24 * time.Hour

// CAValidity ist die Gültigkeitsdauer der selbst erzeugten Stelle.
const CAValidity = 10 * 365 * 24 * time.Hour

// renewBefore: ein zwischengespeichertes Blattzertifikat wird erneuert, wenn weniger als diese Spanne
// bis zum Ablauf bleibt.
const renewBefore = 30 * 24 * time.Hour

// maxCached begrenzt den Zwischenspeicher ausgestellter Zertifikate. Jeder zulässige SNI-Name bekommt ein eigenes
// Zertifikat; ohne Grenze könnte ein Angreifer mit vielen erfundenen Namen den Speicher füllen. Ist die Grenze
// erreicht, wird der Speicher geleert (die Namen echter Nutzer werden beim nächsten Handshake neu ausgestellt).
const maxCached = 512

// caDirName, caCertFile, caKeyFile sind Ort und Namen der Stelle im Datenverzeichnis.
const caDirName = "tls"
const caCertFile = "ca.crt"
const caKeyFile = "ca.key"

// CA ist die lokale Zertifizierungsstelle samt Zwischenspeicher für ausgestellte Blattzertifikate.
type CA struct {
	cert     *x509.Certificate
	certPEM  []byte
	key      *ecdsa.PrivateKey
	certPath string

	validHost func(string) bool // zusätzliche Prüfung für SNI-Namen (siehe SetHostValidator); nil = nur IsValidHostname

	mu    sync.Mutex
	cache map[string]*tls.Certificate
}

// CertPath liefert den Pfad von ca.crt (fürs Protokoll und für Tests).
func (c *CA) CertPath() string { return c.certPath }

// Fingerprint liefert den SHA-256-Fingerabdruck des DER-kodierten CA-Zertifikats, hexadezimal mit
// Doppelpunkten getrennt (wie Browser und openssl ihn üblicherweise anzeigen).
func (c *CA) Fingerprint() string {
	sum := sha256.Sum256(c.cert.Raw)
	parts := make([]string, len(sum))
	for i, b := range sum {
		parts[i] = fmt.Sprintf("%02X", b)
	}
	return strings.Join(parts, ":")
}

// Load richtet die Stelle im Datenverzeichnis ein (falls sie noch nicht existiert) und lädt sie sonst.
// serverName fließt nur in den Anzeigenamen der Stelle ein (keine Adresse, siehe Paketkommentar).
func Load(dataDir, serverName string) (*CA, error) {
	dir := filepath.Join(dataDir, caDirName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("tls-Ordner %s: %w", dir, err)
	}
	// Ordner könnte schon vorhanden gewesen sein (z. B. aus einem älteren Lauf): Rechte durchsetzen,
	// nicht nur beim Anlegen.
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, fmt.Errorf("tls-Ordner %s: Rechte setzen: %w", dir, err)
	}
	certPath := filepath.Join(dir, caCertFile)
	keyPath := filepath.Join(dir, caKeyFile)

	certPEM, err := os.ReadFile(certPath)
	switch {
	case err == nil:
		keyPEM, err := os.ReadFile(keyPath)
		if err != nil {
			return nil, fmt.Errorf("vorhandenes %s ohne lesbares %s: %w", certPath, keyPath, err)
		}
		cert, key, err := parseCA(certPEM, keyPEM)
		if err != nil {
			return nil, fmt.Errorf("vorhandene Stelle in %s beschädigt: %w", dir, err)
		}
		return &CA{cert: cert, certPEM: certPEM, key: key, certPath: certPath, cache: map[string]*tls.Certificate{}}, nil
	case errors.Is(err, os.ErrNotExist):
		return createCA(dir, certPath, keyPath, serverName)
	default:
		return nil, fmt.Errorf("%s: %w", certPath, err)
	}
}

// SetHostValidator setzt eine zusätzliche Prüfung für SNI-Namen (z. B. die Hostnamen-Regel der
// HTTP-Schicht, internal/httpapi.hostRE ohne Port). Ohne Aufruf gilt nur IsValidHostname.
func (c *CA) SetHostValidator(f func(string) bool) { c.validHost = f }

func createCA(dir, certPath, keyPath, serverName string) (*CA, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("Schlüssel der Stelle erzeugen: %w", err)
	}
	serial, err := randomSerial()
	if err != nil {
		return nil, err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: caName(serverName), Organization: []string{"OpenSpeakeasy lokale Stelle"}},
		NotBefore:             now.Add(-5 * time.Minute),
		NotAfter:              now.Add(CAValidity),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature,
		IsCA:                  true,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, fmt.Errorf("Stelle erzeugen: %w", err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, fmt.Errorf("erzeugte Stelle unlesbar: %w", err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, fmt.Errorf("Schlüssel der Stelle kodieren: %w", err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	// Schlüssel zuerst mit engen Rechten anlegen (0600), dann das Zertifikat (öffentlich lesbar wäre
	// unschädlich, aber dieselbe Grenze ist einfacher zu begründen und zu prüfen: der ganze Ordner ist
	// 0700, beide Dateien 0600).
	if err := writeFileAtomic(keyPath, keyPEM, 0o600); err != nil {
		return nil, fmt.Errorf("%s schreiben: %w", keyPath, err)
	}
	if err := writeFileAtomic(certPath, certPEM, 0o600); err != nil {
		return nil, fmt.Errorf("%s schreiben: %w", certPath, err)
	}
	_ = dir
	return &CA{cert: cert, certPEM: certPEM, key: key, certPath: certPath, cache: map[string]*tls.Certificate{}}, nil
}

// caName baut den Anzeigenamen der Stelle. Bewusst ohne Adresse (Paketkommentar, Vorgabe 1): ein
// Servername ist eine logische Kennung, keine Netzwerkadresse, und darf hier stehen.
func caName(serverName string) string {
	if serverName == "" {
		return "OpenSpeakeasy lokale Stelle"
	}
	return "OpenSpeakeasy lokale Stelle " + serverName
}

func parseCA(certPEM, keyPEM []byte) (*x509.Certificate, *ecdsa.PrivateKey, error) {
	certBlock, _ := pem.Decode(certPEM)
	if certBlock == nil {
		return nil, nil, errors.New("ca.crt: kein PEM-Zertifikat")
	}
	cert, err := x509.ParseCertificate(certBlock.Bytes)
	if err != nil {
		return nil, nil, fmt.Errorf("ca.crt: %w", err)
	}
	keyBlock, _ := pem.Decode(keyPEM)
	if keyBlock == nil {
		return nil, nil, errors.New("ca.key: kein PEM-Schlüssel")
	}
	key, err := x509.ParseECPrivateKey(keyBlock.Bytes)
	if err != nil {
		return nil, nil, fmt.Errorf("ca.key: %w", err)
	}
	return cert, key, nil
}

func randomSerial() (*big.Int, error) {
	limit := new(big.Int).Lsh(big.NewInt(1), 128)
	return rand.Int(rand.Reader, limit)
}

// writeFileAtomic schreibt über eine temporäre Datei im selben Ordner, damit nie eine halb geschriebene
// Datei liegen bleibt (z. B. bei einem Absturz mitten im Schreiben).
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, perm); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// GetCertificate ist der Lieferant für tls.Config.GetCertificate: Er stellt (oder liefert aus dem
// Zwischenspeicher) ein Blattzertifikat für den angefragten Namen aus. Mit SNI (hi.ServerName) gilt
// dieser Name; ohne SNI (z. B. ein Client, der direkt die IP ansteuert) die lokale IP der Verbindung
// (Vorgabe 1). Ein nicht zulässiger Name (siehe validName) liefert einen klaren Fehler statt eines
// Zertifikats - der Handshake scheitert dann, wie es sein soll.
func (c *CA) GetCertificate(hi *tls.ClientHelloInfo) (*tls.Certificate, error) {
	name := hi.ServerName
	if name == "" {
		host, err := localHost(hi)
		if err != nil {
			return nil, fmt.Errorf("kein SNI und keine lokale Adresse ermittelbar: %w", err)
		}
		name = host
	}
	if !c.validName(name) {
		return nil, fmt.Errorf("tlsself: %q ist kein zulässiger Name für ein ausgestelltes Zertifikat (keine Wildcards, nur Hostnamen oder IP-Adressen)", name)
	}
	return c.certFor(name)
}

// localHost liefert die lokale Adresse der Verbindung ohne Port (für eine Anfrage ohne SNI).
func localHost(hi *tls.ClientHelloInfo) (string, error) {
	if hi.Conn == nil {
		return "", errors.New("keine Verbindung im ClientHelloInfo (nur in Tests möglich)")
	}
	addr := hi.Conn.LocalAddr()
	host, _, err := net.SplitHostPort(addr.String())
	if err != nil {
		// kein Port im String (ungewöhnlich, aber kein Grund abzubrechen): addr.String() direkt als Host versuchen.
		host = addr.String()
	}
	return host, nil
}

// validName sagt, ob für diesen Namen ein Zertifikat ausgestellt werden darf: eine gültige IP-Adresse,
// oder ein Hostname, der die zusätzliche Prüfung (SetHostValidator) und IsValidHostname erfüllt. Keine
// Wildcards (ein "*" ist weder eine gültige IP noch ein gültiger Hostname nach dieser Prüfung).
func (c *CA) validName(name string) bool {
	if ip := net.ParseIP(name); ip != nil {
		return true
	}
	if strings.Contains(name, "*") {
		return false
	}
	if c.validHost != nil && !c.validHost(name) {
		return false
	}
	return isValidHostname(name)
}

// hostLabelRE: ein einzelner Namensteil (zwischen den Punkten): Buchstaben, Ziffern, Bindestrich, aber
// nicht am Anfang oder Ende (RFC 1123). Keine Unterstriche, kein "*".
var hostLabelRE = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)

// isValidHostname ist eine konservative Grundprüfung (Zeichen, Länge, Punkt-getrennte Teile), unabhängig
// von einer evtl. gesetzten SetHostValidator-Funktion. Bewusst strenger als nötig (keine Unterstriche,
// keine führenden/folgenden Bindestriche): Ein zu knapper SNI-Name bekommt dann einfach kein Zertifikat
// und der Handshake scheitert, statt dass ein fragwürdiger Name in einem Zertifikat landet.
func isValidHostname(name string) bool {
	if name == "" || len(name) > 253 {
		return false
	}
	labels := strings.Split(name, ".")
	for _, l := range labels {
		if !hostLabelRE.MatchString(l) {
			return false
		}
	}
	return true
}

// certFor liefert ein Blattzertifikat für name aus dem Zwischenspeicher oder stellt ein neues aus, wenn
// keines vorhanden oder das vorhandene zu kurz vor dem Ablauf steht (renewBefore).
func (c *CA) certFor(name string) (*tls.Certificate, error) {
	c.mu.Lock()
	if cert, ok := c.cache[name]; ok {
		leaf := cert.Leaf
		if leaf != nil && time.Until(leaf.NotAfter) > renewBefore {
			c.mu.Unlock()
			return cert, nil
		}
	}
	c.mu.Unlock()

	cert, err := c.issue(name)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	if len(c.cache) >= maxCached {
		c.cache = map[string]*tls.Certificate{}
	}
	c.cache[name] = cert
	c.mu.Unlock()
	return cert, nil
}

// issue stellt ein neues Blattzertifikat für name aus, signiert mit der Stelle.
func (c *CA) issue(name string) (*tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("Schlüssel für %q erzeugen: %w", name, err)
	}
	serial, err := randomSerial()
	if err != nil {
		return nil, err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: name},
		NotBefore:    now.Add(-5 * time.Minute),
		NotAfter:     now.Add(LeafValidity),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	if ip := net.ParseIP(name); ip != nil {
		tmpl.IPAddresses = []net.IP{ip}
	} else {
		tmpl.DNSNames = []string{name}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, c.cert, &key.PublicKey, c.key)
	if err != nil {
		return nil, fmt.Errorf("Zertifikat für %q ausstellen: %w", name, err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, fmt.Errorf("ausgestelltes Zertifikat für %q unlesbar: %w", name, err)
	}
	return &tls.Certificate{
		Certificate: [][]byte{der, c.cert.Raw},
		PrivateKey:  key,
		Leaf:        leaf,
	}, nil
}
