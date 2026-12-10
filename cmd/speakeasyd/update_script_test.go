package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Prüft deploy/update.sh ohne echten Netzzugriff und ohne root: ein Fake-curl liefert eine echte,
// gebaute speakeasyd-Programmdatei und eine passende SHA256SUMS aus einem lokalen Ordner statt aus
// GitHub, ein Fake-systemctl protokolliert nur seine Aufrufe. Geprüft wird der Probelauf (-n): Laden,
// Prüfsumme und Versionsausgabe laufen dabei wirklich (siehe Kommentar in update.sh), nur der Tausch,
// der Neustart und der Dienst selbst werden nur angezeigt. Ein echter Lauf als root gegen einen
// echten systemd-Dienst ist hier wie bei deploy/install.sh nicht geprüft (kein root in dieser Umgebung).

func skriptPfadUpdate(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs("../../deploy/update.sh")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("deploy/update.sh fehlt: %v", err)
	}
	return p
}

// fakeBinDir legt ein Verzeichnis mit Fake-curl und Fake-systemctl an, die vor die echten Programme
// in PATH gestellt werden. quelle ist der Ordner, aus dem Fake-curl die beiden "Release-Dateien"
// bedient, egal welche Adresse update.sh anfragt; systemctl-Aufrufe landen in systemctl.log.
func fakeBinDir(t *testing.T, quelle string) string {
	t.Helper()
	dir := t.TempDir()
	curl := `#!/bin/sh
# Fake-curl für den Test: ignoriert die echte Adresse, bedient nur die Formen, die update.sh braucht.
ziel=""
url=""
while [ $# -gt 0 ]; do
	case "$1" in
	-o) ziel=$2; shift 2 ;;
	-fsSL|-fsS) shift ;;
	-m) shift 2 ;;
	*) url=$1; shift ;;
	esac
done
case "$url" in
*/speakeasyd-linux-amd64) cp "` + quelle + `/speakeasyd-linux-amd64" "$ziel" ;;
*/SHA256SUMS) cp "` + quelle + `/SHA256SUMS" "$ziel" ;;
*/speakeasyd-linux-amd64.sigstore.json) echo '{}' > "$ziel" ;;
*/healthz) exit 0 ;;
*) echo "fake-curl: unbekannte Adresse $url" >&2; exit 22 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "curl"), []byte(curl), 0o755); err != nil {
		t.Fatal(err)
	}
	// Fake-gh: „gh attestation verify“ gilt als bestanden, außer FAKE_GH_ABLEHNEN=1. Schreibt jeden
	// Aufruf ins Protokoll, damit der Test die Argumente (Bündel, Workflow, main) prüfen kann.
	gh := `#!/bin/sh
echo "$*" >> "${FAKE_GH_LOG:-/dev/null}"
[ "${FAKE_GH_ABLEHNEN:-0}" = 1 ] && { echo "verification failed" >&2; exit 1; }
exit 0
`
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(gh), 0o755); err != nil {
		t.Fatal(err)
	}
	systemctl := `#!/bin/sh
echo "$*" >> "$FAKE_SYSTEMCTL_LOG"
exit 0
`
	if err := os.WriteFile(filepath.Join(dir, "systemctl"), []byte(systemctl), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// releaseOrdner legt speakeasyd-linux-amd64 (Kopie der echten Programmdatei) und eine passende oder
// (kaputt=true) absichtlich falsche SHA256SUMS an.
func releaseOrdner(t *testing.T, bin string, kaputt bool) string {
	t.Helper()
	dir := t.TempDir()
	raw, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}
	ziel := filepath.Join(dir, "speakeasyd-linux-amd64")
	if err := os.WriteFile(ziel, raw, 0o755); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	hexsum := hex.EncodeToString(sum[:])
	if kaputt {
		hexsum = "0000000000000000000000000000000000000000000000000000000000000000"[:len(hexsum)]
	}
	sums := fmt.Sprintf("%s  speakeasyd-linux-amd64\n", hexsum)
	if err := os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(sums), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func runUpdateScript(t *testing.T, extraEnv []string) (string, error) {
	t.Helper()
	cmd := exec.Command("bash", skriptPfadUpdate(t), "-n")
	cmd.Env = append(os.Environ(), extraEnv...)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	return out.String(), err
}

func TestUpdateScriptProbelaufLaedtUndPrueftSumme(t *testing.T) {
	bin := bauen(t)
	fakeDir := fakeBinDir(t, releaseOrdner(t, bin, false))
	sysLog := filepath.Join(t.TempDir(), "systemctl.log")

	out, err := runUpdateScript(t, []string{
		"PATH=" + fakeDir + ":" + os.Getenv("PATH"),
		"FAKE_SYSTEMCTL_LOG=" + sysLog,
		"ZIEL=" + bin, // "installierte" Version: dieselbe Datei, nur zum Lesen von -version
		"SICHERUNG=/nicht/vorhanden",
		"GESUNDHEIT=http://127.0.0.1/healthz",
	})
	if err != nil {
		t.Fatalf("Probelauf fehlgeschlagen: %v\n%s", err, out)
	}
	if !bytes.Contains([]byte(out), []byte("geladen und geprüft")) {
		t.Errorf("erwarte Bestätigung der Prüfsumme, bekommen:\n%s", out)
	}
	if !bytes.Contains([]byte(out), []byte("Probelauf beendet, nichts verändert.")) {
		t.Errorf("erwarte Abschlusszeile des Probelaufs, bekommen:\n%s", out)
	}
	if _, err := os.Stat(sysLog); err == nil {
		t.Errorf("Probelauf darf systemctl nicht wirklich aufrufen, aber %s wurde angelegt", sysLog)
	}
}

func TestUpdateScriptLehntFalscheSummeAb(t *testing.T) {
	bin := bauen(t)
	fakeDir := fakeBinDir(t, releaseOrdner(t, bin, true))

	out, err := runUpdateScript(t, []string{
		"PATH=" + fakeDir + ":" + os.Getenv("PATH"),
		"FAKE_SYSTEMCTL_LOG=" + filepath.Join(t.TempDir(), "systemctl.log"),
		"ZIEL=" + bin,
		"SICHERUNG=/nicht/vorhanden",
	})
	if err == nil {
		t.Fatalf("erwarte Fehler bei falscher Prüfsumme, bekommen:\n%s", out)
	}
	if !bytes.Contains([]byte(out), []byte("Prüfsumme stimmt nicht")) {
		t.Errorf("erwarte Hinweis auf falsche Prüfsumme, bekommen:\n%s", out)
	}
}

// Sicherheitsreview 2026-12-10, Befund 1: Ein Release ohne gültigen Herkunftsnachweis wird abgelehnt,
// BEVOR die geladene Datei ausgeführt wird (auch im Probelauf). Beleg: die Datei ist hier ein Skript,
// das bei Ausführung eine Markerdatei anlegt; nach der Ablehnung darf es sie nicht geben.
func TestUpdateScriptLehntFehlendeHerkunftVorDerAusfuehrungAb(t *testing.T) {
	quelle := t.TempDir()
	marker := filepath.Join(t.TempDir(), "ausgefuehrt")
	falsch := "#!/bin/sh\ntouch " + marker + "\necho 'speakeasyd test (deadbee)'\n"
	if err := os.WriteFile(filepath.Join(quelle, "speakeasyd-linux-amd64"), []byte(falsch), 0o755); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(falsch))
	if err := os.WriteFile(filepath.Join(quelle, "SHA256SUMS"), []byte(hex.EncodeToString(sum[:])+"  speakeasyd-linux-amd64\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fakeDir := fakeBinDir(t, quelle)
	ghLog := filepath.Join(t.TempDir(), "gh.log")
	out, err := runUpdateScript(t, []string{
		"PATH=" + fakeDir + ":" + os.Getenv("PATH"),
		"FAKE_SYSTEMCTL_LOG=" + filepath.Join(t.TempDir(), "systemctl.log"),
		"FAKE_GH_ABLEHNEN=1",
		"FAKE_GH_LOG=" + ghLog,
		"ZIEL=/nicht/vorhanden",
		"SICHERUNG=/nicht/vorhanden",
	})
	if err == nil {
		t.Fatalf("erwarte Ablehnung ohne gültigen Herkunftsnachweis, bekommen:\n%s", out)
	}
	if !bytes.Contains([]byte(out), []byte("Herkunftsnachweis fehlt oder passt nicht")) {
		t.Errorf("erwarte Hinweis auf den Herkunftsnachweis, bekommen:\n%s", out)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatalf("die geladene Datei wurde trotz abgelehnter Herkunft ausgeführt")
	}
	raw, _ := os.ReadFile(ghLog)
	for _, want := range []string{"attestation verify", "--bundle", "release-nightly.yml", "refs/heads/main"} {
		if !bytes.Contains(raw, []byte(want)) {
			t.Errorf("gh-Aufruf ohne %q: %s", want, raw)
		}
	}
}
