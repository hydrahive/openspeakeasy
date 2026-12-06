package tlsself

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// Echter TLS-Handshake: ein Listener mit GetCertificate aus der Stelle, ein Client, der NUR die
// Stelle (ca.crt) als Wurzel vertraut (kein InsecureSkipVerify) - per Name (SNI) und per IP ohne SNI.
func TestHandshakePerNameUndIP(t *testing.T) {
	dir := t.TempDir()
	ca, err := Load(dir, "chat.example.org")
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	tlsLn := tls.NewListener(ln, &tls.Config{GetCertificate: ca.GetCertificate, MinVersion: tls.VersionTLS12})
	go serveOneTLSConn(tlsLn)

	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(ca.certPEM) {
		t.Fatal("ca.crt nicht ins Pool übernommen")
	}

	port := ln.Addr().(*net.TCPAddr).Port

	// Per Name (SNI): ein Dial auf die IP, aber ServerName gesetzt (wie ein Browser, der einen Namen auflöst).
	connName, err := tls.Dial("tcp", "127.0.0.1:"+portStr(port), &tls.Config{RootCAs: pool, ServerName: "chat.example.org"})
	if err != nil {
		t.Fatalf("Handshake per Name fehlgeschlagen: %v", err)
	}
	connName.Close()

	go serveOneTLSConn(tlsLn)
	// Per IP ohne SNI: ServerName leer lassen und stattdessen die Prüfung über die konkrete IP erzwingen.
	connIP, err := tls.Dial("tcp", "127.0.0.1:"+portStr(port), &tls.Config{RootCAs: pool, ServerName: "", InsecureSkipVerify: false})
	if err == nil {
		// Go verlangt bei leerem ServerName eine IP-Verifikation über VerifyConnection, weil das
		// Standard-Verify (VerifyHostname) ohne ServerName nichts zu vergleichen hat. Wir prüfen das
		// Leaf-Zertifikat hier explizit auf die angefragte IP.
		cs := connIP.ConnectionState()
		if len(cs.PeerCertificates) == 0 {
			t.Fatal("kein Peer-Zertifikat erhalten")
		}
		if err := cs.PeerCertificates[0].VerifyHostname("127.0.0.1"); err != nil {
			t.Errorf("Zertifikat passt nicht zur IP 127.0.0.1: %v", err)
		}
		connIP.Close()
	} else {
		t.Fatalf("Handshake per IP fehlgeschlagen: %v", err)
	}
}

func portStr(p int) string {
	return strconv.Itoa(p)
}

func serveOneTLSConn(ln net.Listener) {
	conn, err := ln.Accept()
	if err != nil {
		return
	}
	defer conn.Close()
	tconn, ok := conn.(*tls.Conn)
	if !ok {
		return
	}
	_ = tconn.Handshake()
}

// GEGENPROBE (im Testkommentar dokumentiert, siehe Bericht): Ersetzt man ca.key durch einen falschen
// Schlüssel (eine zweite, unabhängige Stelle), muss derselbe x509.CertPool den Handshake verweigern.
func TestHandshakeScheitertMitFremderStelle(t *testing.T) {
	dir := t.TempDir()
	ca, err := Load(dir, "chat.example.org")
	if err != nil {
		t.Fatal(err)
	}
	fremdeDir := t.TempDir()
	fremd, err := Load(fremdeDir, "fremd.example.org")
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	tlsLn := tls.NewListener(ln, &tls.Config{GetCertificate: ca.GetCertificate, MinVersion: tls.VersionTLS12})
	go serveOneTLSConn(tlsLn)

	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(fremd.certPEM) {
		t.Fatal("ca.crt nicht ins Pool übernommen")
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_, err = tls.Dial("tcp", "127.0.0.1:"+portStr(port), &tls.Config{RootCAs: pool, ServerName: "chat.example.org"})
	if err == nil {
		t.Fatal("Handshake mit der FALSCHEN Stelle hätte scheitern müssen")
	}
}

// Zweiter Start mit demselben Datenverzeichnis: dieselbe Stelle (Fingerabdruck gleich).
func TestZweiterStartNutztDieselbeStelle(t *testing.T) {
	dir := t.TempDir()
	ca1, err := Load(dir, "chat.example.org")
	if err != nil {
		t.Fatal(err)
	}
	ca2, err := Load(dir, "chat.example.org")
	if err != nil {
		t.Fatal(err)
	}
	if ca1.Fingerprint() != ca2.Fingerprint() {
		t.Errorf("zweiter Start hat eine neue Stelle erzeugt: %s != %s", ca1.Fingerprint(), ca2.Fingerprint())
	}
}

// GEGENPROBE: Löscht man die vorhandene ca.crt zwischen den zwei Load()-Aufrufen, entsteht eine NEUE
// Stelle mit anderem Fingerabdruck - das belegt, dass der Test oben wirklich die Wiederverwendung prüft
// und nicht zufällig immer gleiche Werte liefert.
func TestGegenprobeNeueStelleOhneVorhandeneDatei(t *testing.T) {
	dir := t.TempDir()
	ca1, err := Load(dir, "chat.example.org")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, caDirName, caCertFile)); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, caDirName, caKeyFile)); err != nil {
		t.Fatal(err)
	}
	ca2, err := Load(dir, "chat.example.org")
	if err != nil {
		t.Fatal(err)
	}
	if ca1.Fingerprint() == ca2.Fingerprint() {
		t.Error("nach Löschen der Dateien hätte eine neue Stelle entstehen müssen")
	}
}

// Unzulässiger SNI-Name bekommt kein Zertifikat.
func TestUnzulaessigerNameBekommtKeinZertifikat(t *testing.T) {
	dir := t.TempDir()
	ca, err := Load(dir, "chat.example.org")
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"chat_example.org", "*.example.org", "-chat.example.org", "chat..org"} {
		if _, err := ca.GetCertificate(&tls.ClientHelloInfo{ServerName: bad}); err == nil {
			t.Errorf("%q hätte abgelehnt werden müssen", bad)
		}
	}
}

// GEGENPROBE: ein gültiger Name bekommt dagegen ein Zertifikat (belegt, dass obiger Test nicht einfach
// alles ablehnt, zum Beispiel wegen eines Fehlers in GetCertificate ohne echte Verbindung).
func TestGegenprobeGueltigerNameBekommtZertifikat(t *testing.T) {
	dir := t.TempDir()
	ca, err := Load(dir, "chat.example.org")
	if err != nil {
		t.Fatal(err)
	}
	cert, err := ca.GetCertificate(&tls.ClientHelloInfo{ServerName: "chat.example.org"})
	if err != nil {
		t.Fatalf("gültiger Name hätte ein Zertifikat bekommen müssen: %v", err)
	}
	if cert == nil || cert.Leaf == nil {
		t.Fatal("kein Leaf-Zertifikat erhalten")
	}
	if cert.Leaf.Subject.CommonName != "chat.example.org" {
		t.Errorf("CommonName falsch: %q", cert.Leaf.Subject.CommonName)
	}
}

// Rechte von ca.key 0600 und tls-Ordner 0700.
func TestRechte(t *testing.T) {
	dir := t.TempDir()
	if _, err := Load(dir, "chat.example.org"); err != nil {
		t.Fatal(err)
	}
	tlsDir := filepath.Join(dir, caDirName)
	fi, err := os.Stat(tlsDir)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o700 {
		t.Errorf("tls-Ordner: erwartet 0700, war %o", fi.Mode().Perm())
	}
	keyFi, err := os.Stat(filepath.Join(tlsDir, caKeyFile))
	if err != nil {
		t.Fatal(err)
	}
	if keyFi.Mode().Perm() != 0o600 {
		t.Errorf("ca.key: erwartet 0600, war %o", keyFi.Mode().Perm())
	}
}

// GEGENPROBE: eine versehentlich zu offene Datei (z. B. durch einen fremden umask) wird von Load NICHT
// stillschweigend verschärft - das ist eine bewusste Entscheidung (siehe Bericht): Load vertraut
// vorhandenen Dateien und ändert ihre Rechte nicht, nur das Anlegen setzt 0600/0700. Dieser Test belegt
// das Verhalten (kein automatisches Nachschärfen bestehender Dateien), damit es nicht unbemerkt
// verändert wird.
func TestGegenprobeVorhandeneRechteWerdenNichtVeraendert(t *testing.T) {
	dir := t.TempDir()
	if _, err := Load(dir, "chat.example.org"); err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(dir, caDirName, caKeyFile)
	if err := os.Chmod(keyPath, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir, "chat.example.org"); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o644 {
		t.Errorf("Load hat die Rechte einer vorhandenen Datei verändert: %o", fi.Mode().Perm())
	}
}

// Erneuerung vor Ablauf: ein künstlich kurz gültiges Zertifikat im Zwischenspeicher wird NICHT erneut
// ausgestellt, solange renewBefore noch nicht erreicht ist, aber erneuert, wenn die Restlaufzeit
// darunterliegt.
func TestErneuerungVorAblauf(t *testing.T) {
	dir := t.TempDir()
	ca, err := Load(dir, "chat.example.org")
	if err != nil {
		t.Fatal(err)
	}
	first, err := ca.certFor("chat.example.org")
	if err != nil {
		t.Fatal(err)
	}
	// Restlaufzeit künstlich unter renewBefore drücken, ohne das Erzeugen neu zu implementieren.
	ca.mu.Lock()
	first.Leaf.NotAfter = time.Now().Add(1 * time.Hour)
	ca.cache["chat.example.org"] = first
	ca.mu.Unlock()

	second, err := ca.certFor("chat.example.org")
	if err != nil {
		t.Fatal(err)
	}
	if second.Leaf.SerialNumber.Cmp(first.Leaf.SerialNumber) == 0 {
		t.Error("Zertifikat mit kurzer Restlaufzeit hätte erneuert werden müssen")
	}
}

// Viele erfundene SNI-Namen dürfen den Zwischenspeicher nicht unbegrenzt wachsen lassen.
func TestZwischenspeicherBegrenzt(t *testing.T) {
	ca, err := Load(t.TempDir(), "chat.example.org")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < maxCached+50; i++ {
		if _, err := ca.GetCertificate(&tls.ClientHelloInfo{ServerName: fmt.Sprintf("n%d.example.org", i)}); err != nil {
			t.Fatal(err)
		}
	}
	ca.mu.Lock()
	n := len(ca.cache)
	ca.mu.Unlock()
	if n > maxCached {
		t.Fatalf("Zwischenspeicher hat %d Einträge, Grenze %d", n, maxCached)
	}
}
