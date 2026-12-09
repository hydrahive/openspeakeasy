---
titel: Loslegen – Server, Apps und Updates
zielgruppe: alle
stand: aktuell
geprüft: 2026-12-09
seit: M3
---

# Loslegen – Server, Apps und Updates

Diese Seite ist der Einstieg: Woher du was bekommst, wie du es installierst und wie es aktuell bleibt. Details stehen
jeweils auf der verlinkten Seite.

**Alle Downloads** liegen auf GitHub unter **Releases** des Projekts
(<https://github.com/hydrahive/openspeakeasy/releases>):

| Release | Inhalt | Für wen |
|---|---|---|
| `nightly` | Server-Programm `speakeasyd-linux-amd64` mit Prüfsumme `SHA256SUMS` | Betreiber |
| `desktop-nightly` | Desktop-App: `OpenSpeakeasy.Setup.<version>.exe` (Windows), `OpenSpeakeasy-<version>.AppImage` und `openspeakeasy-desktop_<version>_amd64.deb` (Linux) | Nutzer |

Beide werden automatisch aus dem neuesten Stand gebaut und bei jeder Änderung überschrieben. Es sind **Vorabversionen
für die Entwicklung**, noch keine fertigen Versionen mit Versionsnummer.

## 1. Ich will mitmachen (Nutzer)

Du brauchst nur einen **Einladungslink** vom Besitzer des Servers (`https://<server>/#/einladung/…`).

**Im Browser (Windows, Linux, macOS):** Den Einladungslink öffnen, Konto anlegen, fertig. Danach meldest du dich unter
der Adresse des Servers an. Geprüft ist bisher nur Chromium (Chrome, Edge, Brave …).
→ [Web-Client](../clients/web.md)

**Als Desktop-App (Windows, Linux):** Die App ist ein eigenes Fenster für denselben Client, mit Mikrofon und
Systembenachrichtigungen. Aus dem Release `desktop-nightly`:

- **Windows:** `OpenSpeakeasy.Setup.<version>.exe` herunterladen und starten. Windows SmartScreen warnt („Unbekannter
  Herausgeber“), weil die App noch **nicht signiert** ist: **Weitere Informationen → Trotzdem ausführen**. Zielordner
  wählen, installieren.
- **Ubuntu/Debian:** die `.deb` herunterladen und im Download-Ordner installieren:
  ```sh
  sudo apt install ./openspeakeasy-desktop_*_amd64.deb
  ```
  Danach steht „OpenSpeakeasy“ im Startmenü.
- **Andere Linux-Systeme:** die `.AppImage` herunterladen, ausführbar machen und starten:
  ```sh
  chmod +x OpenSpeakeasy-*.AppImage
  ./OpenSpeakeasy-*.AppImage
  ```
  AppImages brauchen FUSE 2. Fehlt es, meldet der Start einen Fehler mit „FUSE“; unter Ubuntu 24.04 hilft
  `sudo apt install libfuse2t64`, unter 22.04 `sudo apt install libfuse2`. Unter Ubuntu nimm am besten gleich die
  `.deb`.

Das **Konto** legst du einmal über den Einladungslink **im Browser** an (die App hat keine Adresszeile für den
Link). Beim ersten Start fragt die App nach der **Serveradresse**, z. B. `https://chat.example.org` (ohne
`#/einladung/…`); danach meldest du dich mit Benutzername und Passwort an. Server wechseln: Menü **Datei → Server
wechseln…**
→ [Desktop-Client](../clients/desktop.md)

**Auf dem Handy:** Eine eigene App gibt es noch nicht (geplant, [Mobile Clients](../clients/mobil.md)). Die Adresse
des Servers im Handy-Browser öffnen geht; die Oberfläche passt sich schmalen Bildschirmen an. Systematisch geprüft ist
das auf Handys **nicht**.

**Die App aktualisieren:** Die Desktop-App lädt die Oberfläche bei jedem Start vom Server. Neue Funktionen des
Servers hast du deshalb sofort, ohne die App neu zu installieren. Eine neue App-Version (aus `desktop-nightly`) brauchst
du nur, wenn sich die App selbst ändert; dann einfach drüber installieren.

## 2. Ich will einen Server betreiben

Kurzfassung für einen Linux-Server mit Ubuntu oder Debian (als Benutzer mit `sudo`):

```sh
git clone https://github.com/hydrahive/openspeakeasy.git
cd openspeakeasy
curl -fLO https://github.com/hydrahive/openspeakeasy/releases/download/nightly/speakeasyd-linux-amd64
curl -fLO https://github.com/hydrahive/openspeakeasy/releases/download/nightly/SHA256SUMS
sha256sum -c SHA256SUMS
chmod +x speakeasyd-linux-amd64
sudo deploy/install.sh ./speakeasyd-linux-amd64
```

`deploy/install.sh` installiert PostgreSQL (falls nötig), legt Benutzer, Datenverzeichnis und den Dienst
`speakeasyd` an und startet ihn. Danach zeigt es Adresse und **Einrichtungscode** des Einrichtungsassistenten. Der
lauscht nur auf dem Server selbst; von deinem Rechner aus öffnest du einen Tunnel und dann den Assistenten im eigenen
Browser:

```sh
ssh -L 8080:127.0.0.1:8080 benutzer@chat.example.org
# im Browser: http://127.0.0.1:8080/#/einrichtung
```

Der Assistent fragt Servername, HTTPS-Art und den ersten Besitzer ab. Danach läuft der Server normal, und du erstellst
im Menü unter **Einladungen** die Links für deine Leute.

Wer selbst bauen will (Go und Node.js nötig): statt der beiden `curl`-Zeilen `make web && make build` und dann
`sudo deploy/install.sh`.

→ [Server installieren](../server/installation.md) (alle Wege, HTTPS mit eigener Domain oder im Heimnetz) ·
[Server betreiben](../server/betrieb.md) (Einladungen, Sicherung, Protokolle)

**Ehrlicher Stand:** Das Installationsskript ist im Probelauf geprüft; ein echter Lauf auf einem frischen Server ist
noch nicht als Test belegt. Hakt etwas, bitte als Issue melden.

## 3. Den Server aktualisieren

Im Ordner des geklonten Projekts:

```sh
git pull
sudo deploy/update.sh
```

Das Skript lädt die neueste Programmdatei aus `nightly`, prüft die Prüfsumme, macht eine Sicherung, tauscht das
Programm und startet den Dienst neu. Startet er nicht sauber, geht es selbst auf die alte Version zurück.
`deploy/update.sh -n` ist ein Probelauf, der nichts verändert.

Wichtig: Nach dem Neustart fragt das Skript `http://127.0.0.1:8080/healthz` ab. Lauscht dein Server woanders (zum
Beispiel nach der Einrichtung mit HTTPS auf einem anderen Port), gib die passende Adresse mit, sonst hält das Skript
den Start für gescheitert und geht zurück:
`sudo GESUNDHEIT=https://chat.example.org/healthz deploy/update.sh` (mit deiner Adresse). Alle Nutzer bekommen die neue Oberfläche beim nächsten
Neuladen der Seite bzw. Start der App.

→ [Aktualisieren ohne eigenen Build](../server/installation.md#aktualisieren-ohne-eigenen-build-deployupdatesh)

## Was es noch nicht gibt

macOS-App, eigene Handy-Apps, signierte Installationspakete und Push-to-Talk außerhalb des App-Fensters sind
**geplant**, aber noch nicht gebaut. Den Gesamtfahrplan zeigt der [Entwicklungsplan](../../plan/entwicklungsplan.md).
