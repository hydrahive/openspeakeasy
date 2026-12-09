# Entwicklungsplan: eigener Community-Messenger für eine Coding-Community

Projektname: **OpenSpeakeasy** (entschieden vom Auftraggeber am 2026-12-06; vorher Arbeitstitel `shipit-connect`).
Stand: 2026-12-06. Das ist ein Planungsdokument ohne Implementierung.

## Änderungsnotiz 2026-12-06

Entscheidung des Auftraggebers (Freigabe 2026-12-06, 14:58): **Keine Föderation.** Server reden nicht miteinander,
es gibt keine gemeinsamen Räume und keine Sprache über Servergrenzen. Der Client verbindet sich weiterhin mit
mehreren Servern, mit je einem eigenen Konto (M7 bleibt). Daraus folgt:

- **M8** heißt jetzt **Serververzeichnis (Telefonbuch)**. Die Art des Verzeichnisses ist **noch offen**; ein
  Vorschlag nach eMule-Vorbild (Selbstzeugnis, abonnierbare Serverlisten) steht in Abschnitt 3.8 und 7.2, als
  **[VORSCHLAG]** gekennzeichnet.
- **M9** heißt jetzt **„eigene Daten exportieren" und „Sicherung/Wiederherstellung des eigenen Servers"**
  (Sicherung gibt es schon, siehe T13) statt „Kontoumzug, Ausfallsicherung".
- **Direktnachrichten** bleiben auf einem Server zwischen zwei Konten dieses Servers. Neu: Der Client zeigt einen
  **gemeinsamen Posteingang** mit Direktnachrichten, Zählern und Erwähnungen aller Server, auf denen man ein Konto
  hat (Teil von M7). Der Servername bleibt dabei immer sichtbar (`@anna:a` ≠ `@anna:b`).
- **Kontakte über alle Server (Entscheidung 15:35):** Der Client führt eine **Kontaktliste über alle Server**, auf
  denen man ein Konto hat, und wählt für eine Direktnachricht automatisch einen gemeinsamen Server (Teil von M7).
  Haben zwei Menschen **keinen** gemeinsamen Server, tritt einer dem Server des anderen bei (wie bei Discord).
  **Zustellung von Direktnachrichten zwischen Servern** (eine eng begrenzte Ausnahme nur für DMs) wird **eingeplant**
  als eigener späterer Schritt **M10** (Abschnitt 3.8); Räume, Sprache und alles andere bleiben getrennt.
- Der Test **E4** (Abgleich zweier Server) entfällt ersatzlos, weil es keinen Server-zu-Server-Abgleich mehr gibt.
- Neuer Abschnitt **„Erweiterungsmodule"** (Abschnitt 3.9): Communitys bauen eigene Erweiterungen ohne Änderung am
  Core. Eingeordnet nach M4 (Webhooks, Agenten-API), Größe **offen**.
- Die Idee „virtuelle Welt" ist **nicht** Teil dieses Plans; der Auftraggeber sammelt dafür noch Material.
- **Name:** Das Projekt heißt **OpenSpeakeasy** (vorher Arbeitstitel `shipit-connect`). Server-Programm `speakeasyd`,
  Einstellungen `SPEAKEASY_…`, Repository `hydrahive/openspeakeasy` (Entscheidung 16:30/16:54).

Grundlage: die Entscheidungen des Auftraggebers vom 2026-12-06, 03:37, 14:38, 14:52 und 14:58 ([ADR 0013](../adr/0013-keine-foederation.md), [ADR 0014](../adr/0014-erweiterungsmodule.md)).
Betroffen sind laut Stellenliste rund 25 Stellen in diesem Dokument sowie die ADRs 0003, 0004, 0005, 0012 (neu:
0013, 0014) und zwei Handbuchstellen (Kennungen, Adressregel).

## 0. Kennzeichnung und Belegqualität

- **[ENTSCHIEDEN]** steht für Vorgaben aus deinem Auftrag.
- **[VORSCHLAG]** steht für meine Empfehlung. Sie lässt sich ändern.
- **[OFFEN]** steht für eine Entscheidung, die du treffen musst. Jeweils mit Voreinstellung.
- **[QUELLE]** bedeutet: in diesem Lauf im Quellcode gelesen. Repo, Commit und Pfad stehen in Abschnitt 4.
- **[DOKU]** bedeutet: aus Standardtext oder Dokumentation gelesen.
- **[WISSEN]** bedeutet: mein Hintergrundwissen, in diesem Lauf nicht geprüft. Vor einer Entscheidung nachprüfen.

Grenzen dieses Laufs:

- Das Projekt (damals `shipit-connect`) war leer: ein Git-Repo ohne Commits, keine Dateien, keine Mitglieder, kein Memory-Eintrag. Es gibt **keine belegten Rahmenbedingungen**. Alles zu VPS, Nutzerzahl und Budget sind benannte Annahmen (Abschnitt 1.2).
- Die 13 Referenz-Repositories habe ich flach geklont (`_work/refs/`, `--depth 1`). Die Befunde stehen auf dem jeweils genannten Commit.
- Das Herunterladen von Dateien per `curl -o` ist für mich gesperrt. Ich habe die Sperre nicht umgangen und die Standards über `fetch_url` gelesen:
  - **Gelesen:** RFC 9605 (SFrame) nur bis zum Inhaltsverzeichnis und zur Einleitung (Ausgabe auf 12.000 Zeichen gekürzt). Screen Capture als Editor's Draft (`w3c.github.io/mediacapture-screen-share`, gekürzt).
  - **Nicht gelesen:** W3C-Fassung von Screen Capture (HTTP 403), WebRTC-Spezifikation, Matrix-Server-Server-Spezifikation und RFC 9420. Zu diesen Quellen sind meine Aussagen **[WISSEN]**.
- RustDesk lässt sich nur eingeschränkt lesen: Das Submodul `libs/hbb_common` mit den Protokolldefinitionen fehlt im flachen Klon. Aussagen zur Verschlüsselung zwischen den Peers sind deshalb nicht aus dem Code belegt.
- Die Fluxer-Befunde sind oberflächlich. Ich habe Verzeichnisstruktur, Tabellennamen und die Voice-Anbindung gelesen, nicht die Rechteberechnung.
- Es wurde nichts installiert und nichts gebaut. Die Klone liegen nur in `_work/refs/` (839 MB) und können gelöscht werden.

## 1. Empfehlung für den ersten VPS-Release

### 1.1 Kurzfassung

**[VORSCHLAG]** Version 1 ist ein kleiner, vollständiger Weg im Desktopbrowser: Einladungslink, Konto, Community mit Text-Kanälen, Threads mit lesbaren Codeblöcken, Direktnachrichten, Anwesenheitsanzeige und ein **privates 1:1-Sprachgespräch** aus getrennten Netzen. Nicht in Version 1 sind Ende-zu-Ende-Verschlüsselung, Gruppenanrufe, Kamera, Screenshare, gemeinsamer Editor, Desktop-Helfer und Föderation. Für jeden dieser Punkte gibt es eine feste Nahtstelle (Abschnitt 5.7) und einen eigenen Meilenstein.

Auf dem VPS laufen fünf Prozesse:

1. **Caddy** als Reverse-Proxy mit automatischem TLS.
2. **Der eigene App-Server** für Konten, Nachrichten, Rechte und Signalisierung.
3. **PostgreSQL** für alle Daten.
4. **LiveKit** als Medienserver (SFU) mit eingebautem TURN-Relay.
5. **Dateiablage** auf der lokalen Platte für Anhänge. Sie ist von Anfang an hinter einer Schnittstelle gekapselt, damit später S3-Speicher möglich ist.

Begründung für LiveKit schon in Version 1:

- Es gibt nur **einen** Medienpfad für 1:1-Gespräche und spätere Konferenzen.
- STUN/TURN und der Rückfall hinter Firewalls sind enthalten.
- Der Server ist Apache-2.0-lizenziert **[QUELLE: `livekit/LICENSE`]**.
- Der Preis: Auch ein 1:1-Gespräch läuft über den VPS, nicht direkt zwischen den Teilnehmern.

### 1.2 Annahmen (ersetzen sich bei Gegenangaben)

| Nr. | Annahme | Auswirkung, wenn falsch |
|---|---|---|
| A1 | VPS mit 4 vCPU, 8 GB RAM, 80 GB SSD, 1 Gbit/s geteilt, Traffic mindestens 10 TB/Monat, eine Domain und öffentliche IPv4 **des Betreibers, nur in dessen Konfiguration, nie im Code** | Bei weniger Traffic oder Gbit-Drosselung sind Konferenzen und Videorechnung (5.3) die Grenze. |
| A2 | 50 bis 200 registrierte Nutzer, höchstens 15 gleichzeitig im Sprachkanal, höchstens 8 in einer Konferenz | Darüber sind mehr Bandbreite oder ein zweiter Medienserver nötig. |
| A3 | Die Community ist teilweise öffentlich (Fremde kommen für Support), teilweise privat | Entscheidet über die Verschlüsselungsvoreinstellung (6.1). |
| A4 | Du entwickelst allein oder mit sehr kleinem Team, Schwerpunkt Web/TypeScript, bereit für Go | Bei Rust-Erfahrung wäre Rust für Server und Helfer attraktiver. |
| A5 | Budget nur VPS und Domain, keine Zahlungen an Dritte außer Apple-Entwicklerkonto später **[WISSEN]** | Fallen Apple-Gebühren weg, entfällt iOS. |

### 1.3 Vorgeschlagener technischer Rahmen

| Thema | Voreinstellung | Alternative | Grund |
|---|---|---|---|
| Server-Sprache | **Go** | Rust, TypeScript (Node) | Eine statische Datei, einfache Nebenläufigkeit, LiveKit-Server-SDK in Go, auf dieser Maschine vorhanden (Go, Rust, Node). Rust bremst den Einstieg, Node mischt Sprachen kaum. |
| Datenbank | **PostgreSQL** | SQLite | Volltextsuche (`tsvector`), sauberes Mehrbenutzer-Locking, Replikation später. Lizenz: PostgreSQL-Lizenz **[WISSEN]**. SQLite bleibt für Clients (lokaler Cache). |
| Web-Client | **TypeScript + React + Vite** | Svelte, Solid | Größtes Ökosystem für LiveKit-Komponenten und Editoren. |
| Desktop-Clients | **Electron** (mit Chromium) | Tauri | WebRTC und Bildschirmaufnahme verhalten sich in allen Betriebssystemen gleich. Tauri nutzt das System-Webview, das unter Linux bei WebRTC schwächer ist **[WISSEN]**. Ein eintägiger Test könnte das ändern. |
| Mobil | **PWA, dann Capacitor-Hülle** | Flutter | Eine Oberfläche für alles. Flutter hieße zweite Oberfläche und das AGPL-lizenzierte Matrix-Dart-SDK entfällt ohnehin. |
| Lizenz eigener Code | **AGPL-3.0-or-later** für Server und Apps, **Apache-2.0** für Protokollschemata und Bot-SDK | MIT für alles | AGPL verhindert geschlossene SaaS-Forks. Offenes Schema und SDK erleichtern fremde Clients und Bots. |

## 2. Projektentscheidungen und Vorschläge im Überblick

**Bereits entschieden [ENTSCHIEDEN]:**

- Erster Betrieb auf eigenem VPS, zuerst Web-App im Desktopbrowser, danach Clients für Linux, Windows und macOS, mobil erwünscht.
- Sichere, selbst gehostete Text-, Sprach- und Videokommunikation mit Coding-Funktionen. Eigenes Bedienkonzept. TeamSpeak, Skype und Discord sind funktionale Vorbilder.
- Langfristig dezentrales Netz unabhängiger Server, ein Client für mehrere Communities.
- **Multiserver-fähig und betreiberneutral (Ergänzung vom 2026-12-05):** Der Code landet am Ende in Git. Darum gibt es im Repository **keine festen IP-Adressen oder Domains**. Alle Adressen sind Konfiguration (Abschnitt 5.8).
- Open-Source-Projekte sind Lesematerial. Kein Quelltext wird übernommen. Abhängigkeiten werden einzeln mit Zweck und Lizenz benannt.
- **Entschieden am 2026-12-05:** Go, PostgreSQL, AGPL-3.0-or-later (Schemata und Bot-SDK Apache-2.0), VPS-Planungsannahme wie in 1.2, Adressregel mit Ausnahmen wie in 5.8, Arbeitstitel `shipit-connect` (seit 2026-12-06: Name **OpenSpeakeasy**).
- Offen bleiben Nutzerzahl, Budget und die Punkte in Abschnitt 9.

**Wichtigste Vorschläge, die dieses Dokument begründet:**

1. **Eigenes Protokoll mit Matrix-Ideen statt Matrix selbst.** Einen Matrix-Server einzusetzen wäre der schnellste Weg zu Verschlüsselung und Server-übergreifendem Verkehr gewesen. Du willst aber die Technik verstehen und selbst entwickeln, und es gibt **keine Föderation** (ADR 0013): Server reden nicht miteinander. Außerdem sind Synapse (AGPL oder kommerziell), Element Call und das Dart-SDK AGPL-lizenziert. Der Preis ist hoch: Synapse umfasst rund 257.000 Zeilen Python im Paket `synapse/synapse`, ohne das Testverzeichnis **[QUELLE: eigene Zählung]**.
2. **Ein Raum lebt auf genau einem Server.** Das ist einfacher als das gleichberechtigte Verfahren von Matrix und genügt für Communities mit klaren Betreibern; es gibt ohne Föderation ohnehin keinen zweiten Server, der einen Raum kennt.
3. **Verschlüsselungsmodus pro Raum.** Support-Foren sind transportverschlüsselt und durchsuchbar. Direktnachrichten und private Räume sind Ende-zu-Ende-verschlüsselt (ab Meilenstein M2).
4. **Fernsteuerung nie über den VPS.** Bild und Eingaben laufen zwischen den beiden Geräten (Direktverbindung oder TURN), nicht über den Medienserver.
5. **Der gemeinsame Editor funktioniert ohne Desktopfreigabe.** Er ist eine eigene Funktion auf Basis von Yjs.
6. **Keine festen Adressen im Code.** Jede Instanz ist reine Konfiguration, ein Build läuft bei jedem Betreiber, ein Client hat keinen eingebauten Server (Abschnitt 5.8).

## 2a. Leseführung

| Abschnitt | Inhalt |
|---|---|
| 3 | Funktionsmatrix |
| 4 | Referenzerkenntnisse mit Quellen |
| 5 | Architektur und Datenflüsse, wandernde Stände, Nahtstellen, Betreiberneutralität (5.8) |
| 6 | Verschlüsselung, Berechtigungen, Fernhilfesitzung |
| 7 | Roadmap und die vier Ende-zu-Ende-Prüfungen |
| 8 | Arbeitsauftrag für Meilenstein M1 |
| 9 | Offene Entscheidungen |
## 3. Funktionsmatrix

### 3.1 Meilensteine (Stufen)

| Stufe | Inhalt | Läuft auf |
|---|---|---|
| **M1** | Einladung, Konto, Text-Kanäle, Threads, Codeblöcke, DMs, Anwesenheit, privates 1:1-Gespräch | Web (Desktopbrowser) |
| **M2** | Ende-zu-Ende-Verschlüsselung für DMs und private Räume, Geräteverifizierung, Schlüsselsicherung | Web |
| **M3** | Dauerhafte Sprachkanäle, Push-to-Talk (im Tab), Konferenz, Kamera, Gruppenanrufe | Web |
| **M4** | Bildschirmfreigabe, Markierungen, Thread-zu-Sprachraum, „gelöst", Git-Verweise, Suche, Moderation, Bots | Web |
| **M5** | Gemeinsamer Editor (Yjs) mit Cursorn | Web |
| **M6** | Desktop-Client (Electron) und Fernhilfe-Helfer | Windows, Linux, macOS |
| **M7** | Mehrere Serverkonten in einem Client, gemeinsamer Posteingang, Kontaktliste über alle Server | Web und Desktop |
| **M8** | Serververzeichnis (Telefonbuch): Server entdecken und auswählen | Server |
| **M9** | Eigene Daten exportieren, Sicherung/Wiederherstellung des eigenen Servers, mobile Clients | alle |
| **M10** | Direktnachrichten zwischen Servern (nur DMs, eng begrenzt, ADR 0013 Ausnahme) **[EINGEPLANT, Umfang offen]** | Server |

Der Stand bedeutet: **K** = Kernziel (aus deinem Auftrag), **A** = Vorschlag für den Ausbau, **O** = offene Entscheidung.

### 3.2 TeamSpeak als Vorbild

| Funktion | Nutzen | Stand | Abhängigkeiten | Stufe | Abnahmetest |
|---|---|---|---|---|---|
| Dauerhafte Sprachkanäle | Man „sitzt" in einem Raum und andere kommen dazu, ohne zu klingeln | K | LiveKit, Raumrechte, Anwesenheit | M3 | Drei Browser betreten Kanal „Hilfe". Jeder hört die anderen beiden. Ein Neuer sieht nach Betreten sofort alle Anwesenden. |
| Sichtbar anwesende Mitglieder | Schnell erkennen, wo wer ist und wer spricht | K | Anwesenheits-Kanal (flüchtig) | M1 für Online-Status, M3 für Kanal | Ein Mitglied betritt einen Kanal: Bei allen anderen erscheint es innerhalb von 2 s in der Kanalliste. Es verschwindet innerhalb von 15 s nach hartem Schließen des Tabs. |
| Sprechanzeige | Man sieht, wer gerade spricht | K | Aktivitätsdaten der SFU | M3 | Ein Mitglied spricht: Seine Markierung leuchtet bei allen innerhalb von 1 s auf. |
| Spontane Raumwechsel | Ein Klick wechselt den Raum, ohne Anruf | K | Raumrechte „betreten" | M3 | Wechsel von Raum A nach B dauert im Test unter 2 s, die Verbindung zu A ist danach getrennt. |
| Push-to-Talk (im Browser-Tab) | Kein Hintergrundrauschen, Tastendruck zum Sprechen | K | Tastaturereignis im Fokus | M3 | Taste gedrückt: Ton fließt. Taste los: Stille innerhalb von 300 ms. |
| Globale Hotkeys | PTT auch während man im Spiel oder in der IDE ist | A | Desktop-Client, Plattformrechte | M6 | Im Desktop-Client: PTT-Taste gedrückt, während die IDE fokussiert ist: Ton fließt. **Im Browser nicht möglich** (Abschnitt 3.7). |
| Sprachaktivierung | Komfort ohne Taste | K | Pegelschwelle im Client | M3 | Sprechen über der Schwelle sendet. Stille für 500 ms stoppt das Senden. |
| Individuelle Lautstärke | Laute Mitglieder leiser stellen | K | Lokale Verstärkung pro Teilnehmer | M3 | Ein Teilnehmer wird auf 50 % gestellt: Pegel am Ausgang halbiert sich im Messtest. Die Einstellung bleibt nach Neuladen. |
| Flüstern | Einzelne Personen im Kanal ansprechen | A | Gezielte Abonnements der SFU | M4 | A flüstert B: Nur B hört A, C hört nichts. |
| Rollen pro Kanal | „Gäste dürfen zuhören, Mitglieder sprechen" | K | Rechtemodell (6.4) | M3 | Ein Gast betritt den Kanal: Er hört, sein Mikrofon bleibt gesperrt. Der Server verweigert sein Senden. |
| Mehrere Server im Client | Mehrere Communities ohne Abmelden | K | Konto je Server; **keine eingebaute Serveradresse**, Liste vom Nutzer (5.8) | M7 | Ein Browser ist bei zwei Servern angemeldet. Eine Nachricht von Server 2 erscheint, während Server 1 aktiv ist. |

### 3.3 Skype als Vorbild

| Funktion | Nutzen | Stand | Abhängigkeiten | Stufe | Abnahmetest |
|---|---|---|---|---|---|
| Einzelanruf | Direkter Kontakt | K | LiveKit, Klingel-Ereignis | M1 | A ruft B an, B nimmt an, beide hören sich aus getrennten Netzen. |
| Gruppenanruf | Mehrere Personen anklingeln | K | wie Einzelanruf, Raumerzeugung | M3 | A ruft B und C an. Beide nehmen an. Alle hören alle. |
| Klingeln und Annehmen auf mehreren Geräten | Nicht den Anruf verpassen | K | Geräteverwaltung, Web Push | M1 (Browser-Tabs), M9 (Mobil) | B hat zwei Geräte. Beide klingeln. Nimmt eines an, hören die anderen sofort auf zu klingeln. |
| Wechsel Sprache/Kamera | Kamera zuschalten ohne Neuanruf | K | Medienspuren in derselben Sitzung | M3 | Kamera an: Bei allen erscheint Video. Ton bleibt ohne Unterbrechung länger als 1 s. |
| Bildschirmfreigabe | Probleme zeigen | K | `getDisplayMedia` | M4 | A teilt ein Fenster, B sieht es mit unter 1,5 s Verzögerung. |
| Untertitel | Barrierefreiheit | A | Spracherkennung (lokal oder Dienst) | nach M9 | Offen. Lokale Erkennung sendet keine Audiodaten an Dritte. |
| Übersetzung | Internationale Communities | A | wie Untertitel | nach M9 | Offen. Konflikt mit Ende-zu-Ende-Verschlüsselung, wenn ein Server-Dienst mithört. |
| Gäste | Support für Außenstehende | A | Gast-Token mit Ablauf, Raumrechte | M4 | Ein Gastlink öffnet nur den einen Thread und Sprachraum. Nach Ablauf (z. B. 24 h) ist der Zugang weg. |
| Aufzeichnung | Workshops festhalten | A | Medienpfad ohne E2EE oder Egress-Bot | nach M4, **O** | Mit Aufzeichnung sieht jeder im Raum eine dauerhafte Anzeige. Ohne Zustimmung aller kein Start. |
| Übergabe der Präsentationssteuerung | Freigeber reicht die Steuerung an andere | A (Referenz Skype for Business) | Rollenmodell „Präsentator" | M4 | Der Präsentator reicht die Rolle weiter. Dann kann nur der neue Präsentator freigeben. **Das ist keine Desktopsteuerung.** |

### 3.4 Discord als Vorbild

| Funktion | Nutzen | Stand | Abhängigkeiten | Stufe | Abnahmetest |
|---|---|---|---|---|---|
| Projektbereiche (Communities mit Kategorien) | Ordnung | K | Datenmodell | M1 | Admin legt Bereich „Projekt X" mit zwei Kanälen an. Mitglieder sehen genau diese Struktur. |
| Persistente Textkanäle | Dauerhafte Kommunikation | K | Nachrichtenablage | M1 | Nach Neustart von Server und Client ist der Verlauf vollständig. |
| Direktnachrichten | Privat | K | Konten | M1 | A schreibt B. Nur A und B sehen es, ein Dritter bekommt vom Server HTTP 403. |
| Threads | Support ohne Kanalflut | K | Eltern-Nachricht, eigener Verlauf | M1 | Antwort im Thread erscheint nicht im Hauptkanal, nur ein Zähler. |
| Foren und Tags | Gelöste Fragen auffindbar | K | Thread-Typ „Forum", Tags | M4 | Forum „Hilfe" mit Tag „Docker". Filter nach Tag zeigt nur passende Threads. |
| Erwähnungen | Gezielt rufen | K | Parser, Benachrichtigung | M1 | `@name` löst eine Benachrichtigung bei der Person aus. Nicht bei anderen. |
| Suche | Lösungen wiederfinden | K | Volltext in der Datenbank | M4 | Suche nach Fehlertext findet den gelösten Thread unter den ersten 3 Treffern. **Nur bei nicht ende-zu-ende-verschlüsselten Räumen serverseitig** (6.3). |
| Rollen | Rechte bündeln | K | Rechtemodell | M1 (einfach), M3 (Kanal-Overrides) | Rolle „Helfer" darf in „Hilfe" Threads schließen, anderswo nicht. |
| Moderation | Schutz der Community | K | Löschen, Timeout, Sperren, Protokoll | M4 | Moderator löscht Nachricht: sie verschwindet bei allen. Ein Protokolleintrag entsteht. |
| Workshops (Bühnenräume) | Wenige sprechen, viele hören | A | Rollen „Sprecher/Publikum" in LiveKit | nach M4 | Publikum kann hören und sehen. Das Senden verweigert der Server. |
| Bots | Automatisierung | A | Bot-Konten, Token, Ereignisschnittstelle | M4 | Ein Bot antwortet auf `/hilfe`. Ein entzogener Token kann nicht mehr senden. |
| Git-Webhooks | Commits und PRs im Kanal | A | Webhook-Empfang mit Signaturprüfung | M4 | Ein Push auf GitHub erzeugt im Kanal eine Karte. Ein falsch signierter Aufruf wird abgewiesen. |

**Gelöste Frage wiederfinden:** Der Thread trägt Status „gelöst", die Lösungsnachricht ist markiert, Tags und ggf. ein Verweis auf Commit oder PR sind gesetzt. Beim Schließen entsteht ein kurzer „Lösungstext" (Pflichtfeld, 1 bis 3 Sätze). Die Suche bevorzugt gelöste Threads, und der Forumsfilter zeigt sie getrennt. Der Abnahmetest steht in 3.5.

### 3.5 Coding-Funktionen

| Funktion | Nutzen | Stand | Abhängigkeiten | Stufe | Abnahmetest |
|---|---|---|---|---|---|
| Lesbare Codeblöcke und Diffs | Fehler und Patches lesen | K | Syntax-Hervorhebung, Diff-Ansicht | M1 | Dreifacher Backtick mit Sprache erzeugt hervorgehobenen Block mit Zeilennummern, „Kopieren" funktioniert. Ein Diff zeigt + und − farbig. |
| Thread als gelöst markieren | Wissen sichern | K | Thread-Status, Rechte | M4 | Thread-Ersteller oder Helfer markiert „gelöst" und wählt die Lösungsnachricht. Der Forumsfilter „gelöst" zeigt ihn. Die Suche findet ihn über den Lösungstext. |
| Verweis auf Commit oder PR | Lösung belegen | K | Link-Auflösung (GitHub/Gitea), Anzeigekarte | M4 | Commit-URL im Thread zeigt Karte mit Titel und Status. Bei nicht erreichbarer Quelle bleibt der Link. |
| Gemeinsamer Editor mit Cursorn | Zusammen Code ändern | K | Yjs, Raumrechte, Speicher | M5 | Zwei Browser tippen gleichzeitig in dieselbe Zeile. Beide Fenster zeigen nach 2 s den gleichen Text, fremde Cursor sind farbig sichtbar. |
| Zeiger oder Markierung auf einer Freigabe | Auf die Stelle zeigen | K | Datenkanal zwischen Teilnehmern | M4 | A markiert einen Bereich der Freigabe. B sieht die Markierung bei gleicher Position nach unter 500 ms. Sie verschwindet nach 5 s. |
| „Gemeinsam debuggen" aus dem Thread | Support in einem Zug | A | Thread-Sprachraum, Editor, Freigabe | M5 | Siehe Support-Fluss (unten). Aufwand siehe Bewertung. |

**Bewertung „Gemeinsam debuggen" [VORSCHLAG]:**

- **Nutzen:** hoch. Es ist dein Ausgangsfall und das Alleinstellungsmerkmal gegenüber Discord.
- **Aufwand:** mittel, **wenn** es aus bereits vorhandenen Bausteinen entsteht: Thread (M1), Sprachraum (M3), Screenshare mit Markierung (M4), Editor (M5). Ein einziger Schalter „Hilfe starten" im Thread erzeugt einen Sprachraum, der an den Thread gebunden ist, und verlinkt ihn im Thread.
- **Nicht** enthalten: Debugger-Anbindung an eine IDE (z. B. Debug Adapter Protocol). Das wäre ein eigenes Großprojekt. „Gemeinsam debuggen" heißt hier: gemeinsam auf Code und Ausgabe schauen und ihn gemeinsam bearbeiten.

**Support-Fluss (Ende-zu-Ende-Abnahme des Ausgangsfalls):**

1. A postet im Forum „Hilfe" einen Fehler mit Codeblock.
2. B klickt im Thread „Hilfe starten" und landet im Thread-Sprachraum. A bekommt eine Einladung.
3. A teilt das IDE-Fenster. B markiert eine Zeile, A sieht die Markierung.
4. Beide öffnen den gemeinsamen Editor mit A's Code und bearbeiten ihn.
5. Später gibt A über den Desktop-Helfer ausdrücklich die Steuerung frei (Abschnitt 6.5).
6. A markiert den Thread als gelöst, wählt die Lösungsnachricht und trägt den Commit-Link ein.
7. Drei Wochen später findet C per Suche nach dem Fehlertext den Thread, sieht Lösungstext und Commit.

### 3.6 Desktop-Fernhilfe (einzeln dargestellt)

| Funktion | Browser genügt? | Nativer Helfer nötig? | Stand | Stufe | Abnahmetest |
|---|---|---|---|---|---|
| Bildschirmübertragung | **Ja**, auf beiden Seiten (Freigebender und Zuschauer) auf Desktopbrowsern | Nein | K | M4 | Chrome-Nutzer teilt Fenster, Firefox-Nutzer sieht es. |
| Markierungen | Ja, rein Zuschauerseite plus Datenkanal | Nein | K | M4 | Siehe 3.5 „Zeiger". |
| Gemeinsames Editieren | Ja | Nein | K | M5 | Siehe 3.5. Funktioniert, ohne dass A ihren Bildschirm teilt. |
| Echte Fernsteuerung (Maus/Tastatur) | **Nein.** Ein Browser darf keine Eingaben in andere Programme senden. | **Ja** auf dem Gerät des Freigebenden | K | M6 | Siehe 6.5. Der Zuschauer klickt, auf dem Rechner des Freigebenden bewegt sich der Mauszeiger. Widerruf stoppt es in unter 1 s. |
| Zwischenablage | Browser kann nur im Fokus und nach Erlaubnis lesen/schreiben | Helfer für Synchronisierung im Hintergrund | A | M6 | Eigene Fähigkeit mit eigener Freigabe. Ohne Freigabe kein Austausch. |
| Dateitransfer | Browser kann Dateien über Datenkanal senden | Helfer nur für Zugriff auf das Dateisystem des Gastgebers | A | M6 | Eigene Fähigkeit. Nur Dateien, die der Freigebende bewusst auswählt, solange kein Dateisystemzugriff freigegeben ist. |

### 3.7 Plattformmatrix Fernhilfe

Grundlage ist mein Hintergrundwissen **[WISSEN]**, nicht in diesem Lauf geprüft. Vor Meilenstein M4 und M6 jeweils mit aktuellen Browser- und Betriebssystemversionen testen. Die Screen-Capture-Spezifikation (Editor's Draft) bestätigt: Der Nutzer wählt die Fläche jedes Mal selbst, die Berechtigung wird nicht dauerhaft gespeichert, und ein Tonspur ist optional und darf fehlen **[DOKU]**.

**Freigebender (Gerät, das teilt):**

| Plattform | Bild teilen | Systemton teilen | Fernsteuerung empfangen |
|---|---|---|---|
| Windows, Chrome/Edge | Ja (Monitor, Fenster, Tab) | Ja bei Monitor oder Tab, eingeschränkt bei Fenster | Nur mit nativem Helfer |
| Windows, Firefox | Ja | Nein **[WISSEN]** | Nur mit Helfer |
| macOS, Chrome/Edge/Safari | Ja. Systemrecht „Bildschirmaufnahme" nötig | Tab-Ton in Chrome, Systemton meist nein | Helfer braucht Recht „Bedienungshilfen" |
| macOS, Firefox | Ja | Nein | wie oben |
| Linux, X11 | Ja | Eingeschränkt | Helfer möglich (X-Eingabeerweiterung) |
| Linux, Wayland | Ja, über Portal mit Nutzerdialog | Eingeschränkt | Helfer nur über Portal-Schnittstelle für Eingaben, je nach Desktopumgebung unterschiedlich. **Höchstes Risiko.** |
| Android, Browser | **Nein** (kein `getDisplayMedia`) **[WISSEN]** | – | – |
| iOS, Safari | **Nein** **[WISSEN]** | – | – |

**Zuschauer:**

| Plattform | Bild ansehen | Markieren | Steuern (Eingaben senden) |
|---|---|---|---|
| Alle Desktopbrowser | Ja | Ja | Ja, über Datenkanal an den Helfer des Freigebenden |
| Android/iOS Browser | Ja | Ja | Eingeschränkt, Touch statt Maus |

Folgen:

- **Nativer Freigabe-Helfer ist nur auf der Seite des Freigebenden nötig, und nur für Fernsteuerung, Zwischenablage-Hintergrundsync und Dateizugriff.** Zuschauer bleiben im Browser.
- Mobilgeräte können in Version 1 weder Bildschirm teilen noch ferngesteuert werden. Sie bleiben Zuschauer.
- Der Helfer-Entwurf: ein kleines Programm (Rust oder Go), das mit dem Desktop-Client über eine lokale Schnittstelle spricht. Die Alternative **[OFFEN]** ist die Anbindung eines bestehenden Remotedesktop-Dienstes (RustDesk, Abschnitt 4.8). Der Vergleich steht dort.

### 3.8 Mehrere Server und Serververzeichnis **[ENTSCHIEDEN: keine Föderation, ADR 0013]**

Server reden nicht miteinander. Es gibt keine gemeinsamen Räume, keine Nachrichten und keine Sprache über
Servergrenzen. Der Client verbindet sich mit mehreren Servern, auf jedem mit einem eigenen Konto.

| Fähigkeit | Nutzen | Stand | Abhängigkeiten | Stufe | Abnahmetest |
|---|---|---|---|---|---|
| Mehrere Serverkonten im Client | Zwei Communities, ein Fenster | K | Pro Server ein Konto und eine Sitzung; Serverliste ist Nutzerdaten, kein Build-Inhalt (5.8) | M7 | Siehe 3.2. Server 1 fällt aus, Server 2 arbeitet weiter. |
| Kontaktliste über alle Server | Freunde einmal sehen, mit Status, egal auf welchem Server; nicht suchen müssen, wo jemand ist | K | Mehrere Serverkonten (M7). Der Client führt die Kontakte zusammen, die auf mehreren eigenen Servern vorkommen, nur auf ausdrücklichen Wunsch des Nutzers (gleicher Name heißt nicht gleicher Mensch). „Nachricht senden“ wählt automatisch einen gemeinsamen Server | M7 | Konten auf Server 1 und 8, Freund Max nur auf Server 8. Die Ansicht von Server 1 ist offen. Max erscheint in der Kontaktliste mit Status; eine Nachricht an ihn geht ohne Serverwechsel über Server 8 und kommt an. |
| Gemeinsamer Posteingang für Direktnachrichten | Alle DMs, Zähler und Erwähnungen aller eigenen Konten an einer Stelle sehen | K | Mehrere Serverkonten (M7); Servername bleibt je Eintrag sichtbar, da `@anna:a` ≠ `@anna:b` | M7 | Konten auf Server A und B, je eine ungelesene DM. Der Posteingang zeigt beide mit Servername und Gesamtzähler. |
| Serververzeichnis (Telefonbuch) | Server zum Beitreten finden und auswählen, wie bei Discord „Server entdecken" | K, Variante **[OFFEN]** | Signiertes Selbstzeugnis je Server, abonnierbare Serverlisten (siehe Vorschlag unten) | M8 | Siehe Abschnitt 7.2, neues Abnahmekriterium für M8. |
| Eigene Daten exportieren | Nutzer nimmt seine Daten mit | O | Exportformat (Abschnitt 9, O7) | M9 | Export enthält eigene Nachrichten, Konto- und Profildaten als Datei. Ein neuer Server übernimmt nichts automatisch. |
| Sicherung und Wiederherstellung des eigenen Servers | Weiterarbeiten nach einem Ausfall des eigenen Servers | K, schon gebaut | siehe T13 | M9 (Betrieb) | Siehe T13: Sicherung einspielen, Server läuft mit alten Daten weiter. |

**Was das bedeutet (Beispiel zweier Communitys, Alpha: `alpha.example`, Beta: `beta.example`):**

| Fähigkeit | Identität | Daten | Rechte |
|---|---|---|---|
| Mehrere Serverkonten | Je Server ein eigenes Konto. Es gibt **keine** Verbindung zwischen ihnen. | Jeder Server hält nur seine Daten. Der Client hält mehrere Sitzungen. | Rechte gelten nur auf dem jeweiligen Server. |
| Gemeinsamer Posteingang | Zeigt Konten `@anna:alpha.example` und `@anna:beta.example` nebeneinander, Servername immer sichtbar. | Reine Client-Ansicht; jeder Server liefert nur seine eigenen DMs, es findet kein Datenaustausch zwischen Alpha und Beta statt. | Keine neuen Rechte; jede DM bleibt unter den Regeln ihres Servers. |
| Direktnachricht | Nur zwischen zwei Konten **desselben** Servers. Eine Direktnachricht an ein Konto, das nur auf dem anderen Server existiert, gibt es **nicht** (das wäre Föderation). | — | — |
| Eigene Daten exportieren | Eine portable Mitnahme der eigenen Daten (Abschnitt 9, O7), keine Serveridentität. | Export ist eine Datei, kein Datenaustausch zwischen Servern. | Rollen auf einem neuen Server müssen neu vergeben werden, sie wandern nicht automatisch. |

## Vorschlag: M8 „Serververzeichnis" wie eMule **[VORSCHLAG, Variante noch nicht entschieden]**

- **Selbstzeugnis:** Jeder Server kann freiwillig ein **signiertes** Kurzprofil veröffentlichen: Name, Adresse,
  Beschreibung, Beitrittsart (nur Einladung / offen / auf Anfrage), Version, öffentlicher Schlüssel. **Nie**
  Nutzer- oder Raumlisten. Voreinstellung: **nicht** veröffentlicht, der Betreiber schaltet es ein.
- **Serverlisten statt eingebautem Verzeichnis:** Eine Serverliste ist eine einfache Datei unter einer Adresse,
  die jeder hosten kann (wie `server.met` bei eMule). Der Client kann **mehrere Listen abonnieren**. Es gibt
  **keine** Liste im Programm (Adressregel, 5.8): Der Nutzer trägt die Adresse einer Liste selbst ein.
- **Optional, später:** Server geben beim Verbinden bekannte Server weiter (wie eMule beim Verbinden mit einem
  Server). Ein verteiltes Netz wie Kad (DHT) gilt als unnötig groß für diesen Zweck.
- **Abnahme (Vorschlag):** Server A veröffentlicht sein Profil, Server B nicht. Im Client erscheint nur A, mit
  gültiger Signatur, sobald eine Liste mit A abonniert ist. A ändert seine Beschreibung → binnen 1 h in der
  abonnierten Liste sichtbar. A schaltet ab → binnen 1 h aus der Liste verschwunden. Ein gefälschtes Profil
  (falsche Signatur) wird abgewiesen. Beitritt zu A aus dem Verzeichnis führt zum normalen Einladungs- oder
  Registrierungsweg von A; zwischen A und der Liste fließen keine Nutzerdaten.
- **Größe:** klein bis mittel, genaue Schätzung erst nach Klärung der Variante.

## Eingeplant: M10 „Direktnachrichten zwischen Servern“ **[EINGEPLANT, Umfang und Zeitpunkt offen]**

Entscheidung des Auftraggebers (2026-12-06, 15:35): „zu start reicht a, aber b auf jeden fall in die planung mit
einbeziehen“. Zum Start gilt: Ohne gemeinsamen Server tritt einer dem Server des anderen bei. Später soll eine
Direktnachricht auch dann ankommen, wenn beide **keinen** gemeinsamen Server haben.

- **Eng begrenzt:** Nur Direktnachrichten zwischen zwei Menschen (später ggf. Anwesenheit des Gegenübers). **Keine**
  gemeinsamen Räume, **keine** Sprache, **keine** Kopien von Räumen zwischen Servern. ADR 0013 gilt sonst weiter.
- **Wie (Vorschlag, nicht entschieden):** Server 8 stellt die Nachricht direkt bei Server 1 zu. Die Server weisen
  sich mit ihrem Serverschlüssel aus (signierte Anfragen, Schlüssel über `/.well-known/openspeakeasy/server`). Der Server
  des Empfängers speichert die Unterhaltung; Antworten gehen den umgekehrten Weg.
- **Schutz:** Der Betreiber schaltet es ein oder aus und kann Server sperren. Der Empfänger entscheidet, ob er
  Nachrichten von Fremden anderer Server annimmt (Voreinstellung: nur von Kontakten oder als „Anfrage“). Drosselung
  je fremdem Server. Ohne Zustimmung des Empfängers fließen keine Daten.
- **Vorarbeit, die schon da ist oder nichts kostet:** Kennungen enthalten den Servernamen (N1), Ereignisse sind
  signiert (ADR 0004), jeder Server hat einen eigenen Schlüssel. Neue Funktionen bauen wir so, dass eine
  Direktnachricht eine eigene Einheit bleibt (Grundlage dafür, sie später zuzustellen).
- **Abnahme (Vorschlag):** Konto A nur auf Server 1, Konto B nur auf Server 8, beide Server haben die Funktion
  eingeschaltet. B schreibt A; A erhält eine Anfrage, nimmt an, antwortet; beide sehen die Unterhaltung. Server 1
  sperrt Server 8: weitere Nachrichten werden abgewiesen. Ein gefälschter Absender (falsche Signatur) wird
  abgewiesen. Räume von Server 8 bleiben für A unsichtbar.
- **Größe:** offen; kleiner als die frühere Föderation, aber mit eigenem Aufwand (Serverschlüssel, Zustellung,
  Wiederholung bei Ausfall, Spamschutz).

### 3.9 Erweiterungsmodule **[ENTSCHIEDEN: Weg A zuerst, Stufe 3 nie; Details siehe [ADR 0014](../adr/0014-erweiterungsmodule.md)]**

Communitys bauen eigene Erweiterungen, die ohne Änderungen am Core auskommen. Zum Beispiel bauen Gaming-Communitys
andere Module als Coder-Communitys, jeweils für den eigenen Server nachinstalliert.

| Weg | Wie | Stand |
|---|---|---|
| **A: eigenes Programm** | Ein Modul ist ein eigenes Programm, das über API, Ereignisse und Webhooks mit `speakeasyd` spricht, wie ein Agent (ADR 0012). Rechte vergibt der Betreiber über `rights.Can` (N3). | **K, zuerst** |
| B: WASM-Sandbox | Modul als `.wasm`, vom Server in einer Sandbox ausgeführt. | **A, später möglich** |
| C: Go-Plugins im Prozess | Go-`plugin`-Paket. | **ungeeignet**: nur Linux, exakt gleiche Go-Version nötig, keine Abschottung, ein Absturz reißt den ganzen Server mit |

**Oberfläche, ohne Clients zu patchen:**

| Stufe | Wie | Stand |
|---|---|---|
| 1: Karten aus festen Bausteinen | Modul schickt eine Beschreibung (Text, Bild, Knopf, Liste, Fortschritt, Formularfeld), der Client kennt die Bausteine und zeichnet sie. | **K, zusammen mit Weg A** |
| 2: eigene Ansicht im abgeschotteten Rahmen | Modul liefert eine eigene Webseite, der Client zeigt sie in einem iframe mit `sandbox` als Panel oder Kanal; Austausch nur über eine kleine Nachrichten-Schnittstelle. | **A, danach** |
| 3: Code im Client | Modul liefert JavaScript, das im Client läuft. | **kommt nie**: kein Client wird je Modul gepatcht |

Desktop und Mobil sind dieselbe Weboberfläche in einer Hülle (Abschnitt 7.1, Zeile 924): Was der Web-Client für
Stufe 1 und 2 kann, können alle Clients ohne eigene Arbeit.

**Einordnung in die Roadmap:** nach M4 (Webhooks, Agenten-API, ADR 0012), weil Erweiterungsmodule denselben Weg
(API, Ereignisse, Rechtefunktion) wie Agenten nutzen. **Größe: offen.**

## 4. Referenzerkenntnisse

**Vorgehen:** Gelesen wurde auf dem Stand des flachen Klons vom 2026-12-05 (Commit = Kopf des Standardzweigs, kein Release-Tag, wo nicht anders genannt). Alle Befunde sind in eigenen Worten formuliert. Es wurde kein Code übernommen. Die Spalte „Lizenz" nennt die Lizenzdatei im Repository.

### 4.1 Überblick: Repository, Stand, Lizenz

| Projekt | Repository | Stand (Commit, Datum) | Lizenzquelle | Lizenz | Folge für uns |
|---|---|---|---|---|---|
| Synapse | element-hq/synapse | `770d7a04bc49`, 2026-12-03 | `LICENSE-AGPL-3.0`, `LICENSE-COMMERCIAL` | AGPL-3.0 oder kommerziell (Doppellizenz) | nur Lesematerial |
| Matrix JS SDK | matrix-org/matrix-js-sdk | `6642a605d932`, v45.2.0 | `LICENSE` | Apache-2.0 | als Abhängigkeit zulässig, aber nicht gewählt (4.3) |
| Matrix Dart SDK | famedly/matrix-dart-sdk | `2f930b92d960`, v19.0.0 | `LICENSE`, `LICENSES/AGPL-3.0-or-later.txt` | AGPL-3.0 | Abhängigkeit würde unseren Client unter AGPL stellen |
| Mumble | mumble-voip/mumble | `ca092bfa4b4c`, 2026-12-04 | `LICENSE` | BSD-3-Klausel-Text | nur Lesematerial |
| Stoat | stoatchat/stoatchat | `7d6ee0f8e096`, 2026-12-03 | `LICENSE`, `crates/core/permissions/Cargo.toml` | AGPL-3.0 insgesamt, Crate `revolt-permissions` laut Cargo.toml **MIT** | nur Lesematerial |
| Fluxer | fluxerapp/fluxer | `0afe653edb0f`, Tag `fluxer-api@2026.1204.224933` | `LICENSE` | AGPL-3.0 | nur Lesematerial |
| Element Call | element-hq/element-call | `29efa0af64ed`, 2026-12-04 | `LICENSE-AGPL-3.0`, `LICENSE-COMMERCIAL` | AGPL-3.0 oder kommerziell (Quelldateien: „AGPL-3.0-only OR LicenseRef-Element-Commercial") | nur Lesematerial |
| LiveKit (Server) | livekit/livekit | `5436276b7218`, 2026-12-04 | `LICENSE` | Apache-2.0 | **Abhängigkeit zulässig und vorgeschlagen** |
| LiveKit Flutter SDK | livekit/client-sdk-flutter | `2312fd8b9f36`, v2.15.0 | `LICENSE` | Apache-2.0 | nur wichtig, falls später Flutter gewählt wird |
| Yjs | yjs/yjs | `15b0a622be25`, 2026-11-23 | `LICENSE` | MIT | **Abhängigkeit zulässig und vorgeschlagen** |
| RustDesk | rustdesk/rustdesk | `57d312404eb3`, 2026-12-05 | `LICENCE` | AGPL-3.0 | nur Lesematerial; Submodul `hbb_common` fehlt im Klon |
| Guacamole Server | apache/guacamole-server | `8904f720b4d6`, 2026-11-30 | `LICENSE`, `NOTICE` | Apache-2.0 | als Gateway denkbar, nicht vorgeschlagen |
| Guacamole Client | apache/guacamole-client | `b49032f74db6`, 2026-11-28 | `LICENSE` | Apache-2.0 | Lesematerial |

Unsicher: Die Lizenz der Bibliothek `@matrix-org/matrix-sdk-crypto-wasm` (Version 19.1.0 laut `matrix-js-sdk/package.json`) habe ich nicht geprüft. Ebenso nicht die Lizenzen der Abhängigkeiten von Yjs (`lib0`) und LiveKit (Go-Module).

### 4.2 Matrix-Spezifikation und Synapse (Beitritt zu entferntem Raum, Wiederabgleich)

**Quellen:** `synapse/synapse/handlers/federation.py`, `federation_event.py`, `federation/federation_server.py`, `federation/sender/per_destination_queue.py`. Die Server-Server-Spezifikation selbst konnte ich nicht laden (Abschnitt 0). Alles zum Standard ist daher **[WISSEN]**.

**Beitritt zu einem entfernten Raum (aus dem Code):**

1. `do_invite_join` (`federation.py:638`) fragt einen Zielserver nach einem Entwurf des Beitrittsereignisses (`make_join`), ergänzt und signiert es, und schickt es zurück (`send_join`). Die Antwort enthält den **Raumzustand an diesem Ereignis** plus die Kette der Berechtigungsereignisse.
2. Währenddessen werden eingehende Ereignisse dieses Raums in einer Warteschlange gehalten (`room_queues`), bis der Beitritt verarbeitet ist.
3. `process_remote_join` (`federation_event.py:508`) prüft die Signaturen und die Berechtigungskette und übernimmt den Zustand.
4. Es gibt einen **Schnellbeitritt mit Teilzustand** (`partial_state`, `_sync_partial_state_room` in `federation.py:2469`): Mitgliederlisten werden zunächst weggelassen und später nachgeladen.

**Wiederabgleich nach Unterbrechung (aus dem Code):**

- Der Sendeweg pro Zielserver (`per_destination_queue.py`) wechselt bei langem Ausfall in einen **Aufholmodus** (`_catch_up_transmission_loop`, Zeile 586). Er merkt sich die letzte erfolgreich zugestellte Position in der Reihenfolge des Absenders (`_last_successful_stream_ordering`) und sendet ab dort erneut.
- Der Empfänger bemerkt Lücken, wenn ein Ereignis auf unbekannte Vorgänger (`prev_events`) verweist. Dann holt `_get_missing_events_for_pdu` (`federation_event.py:805`) die fehlenden Ereignisse zwischen bekannten und neuem Ereignis nach. Der Kommentar dort beschreibt ein bekanntes Zielkonflikt: Ein kurzes Zeitlimit (10 s) schützt vor blockierten Warteschlangen, erhöht aber die Wahrscheinlichkeit, dass ein Ereignis verworfen oder der Zustand neu geholt wird.
- Divergierende Zweige werden durch **Zustandsauflösung** (`resolve_events_with_store`) zusammengeführt. Dieses Verfahren ist der aufwendigste Teil.
- Eingehende Pakete (`on_incoming_transaction`, `federation_server.py:317`) werden **pro Raum nacheinander** verarbeitet. Das schützt vor Verdopplung und Reihenfolgefehlern.

**Eigene Erkenntnis:**

- Matrix löst das Problem „kein Server ist maßgeblich" durch einen Graphen von Ereignissen mit Vorgängerverweisen und ein deterministisches Verfahren für Zustandskonflikte. Das ist stark, aber teuer: Synapse umfasst rund 257.000 Zeilen Python (eigene Zählung im Paket `synapse/synapse`, ohne Testverzeichnis).
- Fehlermodi, die wir kennen müssen: Lücken in der Vorgängerkette, verschiedene Zustände nach Netztrennung, Warteschlangenstau bei langsamen Gegenstellen, Teilzustand mit unvollständiger Mitgliederliste.
- **Standard gegen Aufwand [VORSCHLAG]:** Wir übernehmen die Idee (Ereignisse mit eindeutiger Kennung, signiert vom Server, Vorgängerverweis, Nachholen über Position), aber **nicht** den gleichberechtigten Mehrheitsmechanismus. Pro Raum gibt es genau einen Server (Abschnitt 5.5). Das spart die Zustandsauflösung; eine Ausfallsicherheit über Servergrenzen gibt es ohne Föderation nicht, nur Sicherung/Wiederherstellung des eigenen Servers (siehe Änderungsnotiz, T13).
- Synapse enthält `handlers/matrixrtc_livekit.py` (AGPL, Dateikopf 2026): Dort wird ein LiveKit-Token ausgestellt und über den Heimserver weitergereicht, auch für entfernte Server. Das bestätigt unser Muster „App-Server autorisiert, LiveKit leitet weiter" (4.6).

### 4.3 Matrix JS SDK und Dart SDK (Client-Sicht)

**Quellen:** `matrix-js-sdk/src/sync.ts`, `src/rust-crypto/*.ts`, `src/crypto-api/`, `package.json`; `matrix-dart-sdk/lib/src/client.dart`, `lib/src/database/`.

- **Synchronisierung:** Der Client fragt mit einem „Weiter-ab"-Token (`since`) und bekommt Änderungen plus das nächste Token (`next_batch`). Das Token wird im lokalen Speicher abgelegt. Es gibt einen Zustand „Aufholen" (`catchingUp`) mit anderen Parametern, und einen Fehlerzustand mit Wiederholung (`sync.ts` um Zeilen 143–170, 589, 863–990).
- **Gerätezustand:** Verschlüsselung ist in eine Rust-Bibliothek ausgelagert, die als WebAssembly geladen wird (`@matrix-org/matrix-sdk-crypto-wasm` 19.1.0). Das JS-SDK enthält darum nur Steuerlogik: `CrossSigningIdentity.ts`, `backup.ts`, `secret-storage.ts`, `DehydratedDeviceManager.ts`.
- **Schlüsselwiederherstellung:** Ein Wiederherstellungsschlüssel wird erzeugt (`createRecoveryKeyFromPassphrase`, `rust-crypto.ts:1108`), ein geheimer Speicher eingerichtet (`bootstrapSecretStorage:957`), und eine Sicherung der Raumschlüssel angelegt und geprüft (`checkKeyBackupAndEnable:1419`, `restoreKeyBackup:1513`). Ein „dehydriertes Gerät" nimmt Nachrichten entgegen, solange kein echtes Gerät online ist.
- **Dart-SDK:** speichert `prev_batch`, hat eine eigene verschlüsselte lokale Datenbank (`sqflite_encryption_helper`) und einen Ordner `voip`. Lizenz AGPL-3.0: Eine Abhängigkeit ist für unseren Client **nur** möglich, wenn der Client selbst unter AGPL steht (was unser Vorschlag ohnehin ist, aber es schließt andere Lizenzwege aus).

**Eigene Erkenntnis:**

- Ein Client braucht fünf getrennte lokale Zustände: Sync-Position, Nachrichtenspeicher, Geräteschlüssel, Schlüsselsicherung und Verifizierungsstatus. Wer das nicht früh trennt, kann Schlüsselverlust nicht beheben.
- **Entscheidung [VORSCHLAG]:** Für M1 **kein** Matrix-SDK, weil wir ein eigenes Protokoll haben. Für M2 prüfen wir stattdessen eine **geprüfte Bibliothek für Gruppenverschlüsselung** (Abschnitt 6.1). Die Wahl der Kryptografie fällt anhand etablierter Verfahren und gepflegter Implementierungen, nicht nach Bequemlichkeit.

### 4.4 Mumble (Kanalwechsel, Sprechstatus, Sprachrechte)

**Quellen:** `mumble/src/Mumble.proto`, `src/ACL.h`, `src/murmur/Messages.cpp`, `src/mumble/ClientUser.h`, `src/mumble/Settings.h`.

- **Zustandsnachricht pro Benutzer** (`UserState`): Sitzung, Kanal, Stummschaltung durch Moderator (`mute`, `deaf`), Unterdrückung (`suppress`, wenn die Rechte zum Sprechen fehlen), Selbst-Stummschaltung (`self_mute`, `self_deaf`), Vorrangsprecher, Aufnahmemarke, abgehörte Kanäle.
- **Rechte** (`ACL.h`): Bit-Maske mit u. a. `Traverse`, `Enter`, `Speak`, `Whisper`, `Listen`, `Move`, `MuteDeafen`, `TextMessage`. Rechte werden pro Kanal vererbt und überschrieben.
- **Kanalwechsel** (`Messages.cpp::msgUserState`, um Zeilen 848–873): Der Server prüft *beim Wechsel* das Recht `Enter` für den Zielkanal. Ein anderer Benutzer darf nur verschoben werden, wenn der Verschieber `Move` hat oder der Verschobene `Enter` hat. `Listen` wird getrennt geprüft.
- **Sprechstatus im Client:** Der Client unterscheidet `Passive`, `Talking`, `Whispering`, `Shouting` und `MutedTalking` (`Settings.h:198`) und merkt sich den Zeitpunkt der letzten Änderung.
- **Client-seitige Berechtigungsanzeige:** Der Server sendet zu jedem Kanal ein `can_enter` mit (`Messages.cpp:195, 443`). Die Oberfläche muss also nicht raten.

**Eigene Erkenntnis: Zustände, die die Oberfläche sofort braucht:**
1. Mitgliederliste je Kanal (Kanal-ID je Benutzer).
2. Sprechstatus je Benutzer (fünf Werte, siehe oben, **lokal berechnet aus Audioaktivität**, nicht vom Server gespeichert).
3. Stumm/Taub, getrennt nach „selbst", „durch Moderator" und „unterdrückt wegen fehlendem Sprechrecht".
4. Pro Kanal: darf ich betreten, darf ich sprechen.
5. Aufnahme läuft (muss für alle sichtbar sein).

**Zielkonflikt:** Mumble stellt Rechte als Maske pro Kanal dar. Das ist schnell, aber unübersichtlich. Für uns **[VORSCHLAG]**: Rollen mit Kanal-Overrides (4.5, Modell in 6.4), Server berechnet die Wirkung und schickt dem Client die fertige Antwort („darf sprechen: ja/nein") statt der Regeln.

### 4.5 Stoat und Fluxer (Community, Kanal, Mitgliedschaft, Berechtigung)

**Quellen:** `stoatchat/crates/core/permissions/src/{impl.rs,models/channel.rs}`, `crates/core/models/src/v0/{servers.rs,channels.rs,server_members.rs}`, `crates/core/database/src/voice/mod.rs`; `fluxer/fluxer_api/src/api/Tables.ts`, `api/voice/VoiceService.ts`, `api/infrastructure/LiveKitService.ts`.

**Stoat:**

- **Grenzen:** *Server* (= Community) enthält Kanäle und Rollen. *Mitglied* ist ein eigener Datensatz mit Zusammengesetztem Schlüssel (Server + Benutzer), Beitrittszeit, Spitzname und **Liste von Rollen-IDs** (`server_members.rs`). Kanäle haben Typ: Direktnachricht, Gruppe, Notizen, Serverkanal.
- **Rechte:** 64-Bit-Maske, getrennt nach Server-, Mitglieder-, Kanal- und Sprachrechten (`channel.rs`): `ViewChannel`, `ReadMessageHistory`, `SendMessage`, `Connect`, `Speak`, `Video`, `MuteMembers`, `MoveMembers`, `Listen`, …
- **Berechnung** (`impl.rs::calculate_channel_permissions`, Zeile 75): Privilegierte Konten erhalten alles (außer das, was „unsicher" ist). Direktnachricht: abhängig von der Beziehung der beiden Personen. Gruppe: Besitzer alles, Mitglied Grundrecht plus Gruppen-Standard. **Serverkanal:** Besitzer alles; Mitglied: Standard des Servers, dann Standard-Override des Kanals, dann die Overrides aller eigenen Rollen **in Rollenrangfolge**.
- **Sprache:** `Speak` und `Listen` werden direkt in LiveKit-Rechte `can_publish`/`can_subscribe` übersetzt (`voice/mod.rs:535–537`). Ein eigener Dienst (`daemons/voice-ingress`) nimmt LiveKit-Ereignisse entgegen.

**Fluxer:**

- Heißt Community „Guild". Mitgliedschaft in Tabellen `guild_members` (Schlüssel Guild + Benutzer) und `guild_members_by_user_id` (Gegenindex „in welchen Communities bin ich?", `Tables.ts:565–595`).
- Sprache über LiveKit: `LiveKitService.ts` setzt pro Teilnehmer `canPublish` und `canPublishSources` abhängig von „Publikum" und „taub". Es gibt einen eigenen Bühnen-Relay (`fluxer_stage_relay`, Go).
- Nicht im Detail gelesen: Rechteberechnung von Fluxer. **[UNSICHER]**

**Privater Projektraum, Vergleich:**

| Aspekt | Stoat | Fluxer (soweit gelesen) | Unser Vorschlag |
|---|---|---|---|
| Community | Server | Guild | Community |
| Mitgliedschaft | eigener Datensatz mit Rollenliste | eigener Datensatz, Gegenindex nach Benutzer | wie Stoat plus Gegenindex |
| Privater Kanal | Standardrecht des Kanals verbietet `ViewChannel`, Rolle erlaubt es | nicht gelesen | **Privater Raum = eigene Mitgliederliste**, keine Standardsicht |
| Rechte | 64-Bit-Maske, Overrides pro Rolle | nicht gelesen | gleiches Prinzip |
| Sprache | Rechte → LiveKit-Rechte | Rechte → LiveKit-Rechte | gleiches Muster |

**Eigene Erkenntnis und Zielkonflikt:**

- Rollen mit Rangfolge und Overrides pro Kanal sind in der Praxis bewährt, aber **leicht falsch zu konfigurieren**. Wir brauchen eine Testfunktion „Was darf diese Person hier?" (Abschnitt 6.4).
- Für private Projekträume empfehle ich eine **Mitgliedschaft auf Raumebene** (explizite Liste) zusätzlich zu Rollen. Dann bricht ein falsch gesetztes Rollenrecht nicht die Privatsphäre.
- Gelesen für Rechte: `revolt-permissions` ist laut `Cargo.toml` MIT-lizenziert. Auch dann gilt: nur lesen. Wir schreiben eigene Logik in Go.

### 4.6 Element Call und LiveKit (Konferenzbeitritt)

**Quellen:** `livekit/pkg/service/auth.go`, `rtcservice.go`, `pkg/rtc/room.go`, `participant.go`, `mediatrackreceiver.go`; `element-call/src/e2ee/*`, `room/KnockLobbyView.tsx`, `room/CallView.tsx`; `synapse/handlers/matrixrtc_livekit.py`.

**Ablauf eines Beitritts (aus dem Code):**

1. Der App-Server prüft Konto und Raumrecht und stellt ein **signiertes Token** aus. LiveKit selbst kennt keine Konten.
2. Das Token enthält Raumname und Freigaben. `EnsureJoinPermission` (`auth.go`, ca. Zeile 207) verlangt `RoomJoin` und liest den Raumnamen **aus dem Token**, nicht aus der Anfrage. Weitere Freigaben (`can_publish`, `can_subscribe`, Admin) stehen ebenfalls im Token. Admin-Aktionen verlangen `RoomAdmin` für genau diesen Raum (`EnsureAdminPermission`, ca. Zeile 222).
3. Der Client öffnet die Signalisierungsverbindung (`rtcservice.go:317 serve`). `Room.Join` (`room.go:444`) legt den Teilnehmer an. Medien laufen als Auf- und Abwärtsspuren durch die SFU.
4. Die SFU **leitet Pakete weiter und wählt Qualitätsstufen**. Sie kann Medien nicht ohne Weiteres entschlüsseln, wenn Ende-zu-Ende verschlüsselt wurde.

**Element Call:**

- Verschlüsselungsmodi `NONE`, `PER_PARTICIPANT` und gemeinsamer Schlüssel (`E2eeType`, aus `@element-hq/matrixrtc-sdk`). Schlüssel für gemeinsamen Raumschlüssel wird als Passwort aus der URL gelesen und **im lokalen Speicher des Browsers** abgelegt (`sharedKeyManagement.ts`). Pro-Teilnehmer-Schlüssel kommen über den Matrix-Raum.
- Ein Browser ohne Unterstützung für verschlüsselte Medien wird abgewiesen, wenn der Anruf verschlüsselt ist (`CallView.tsx:607`).

**Wer sieht was (Verschlüsselungsmodus, **[WISSEN]** ergänzt um Code-Befunde):**

| Modus | Betreiber (VPS) sieht Medien | Betreiber sieht Metadaten | Teilnehmer |
|---|---|---|---|
| Nur Transport (DTLS-SRTP bis SFU) | **Ja**, die SFU entschlüsselt | Wer, wann, wie lange, Spuren, Bitraten | alle |
| Ende-zu-Ende (SFrame, 6.2) | **Nein**, nur verschlüsselte Rahmen | wie oben, plus Rahmengrößen und Paketzeiten | alle mit Schlüssel |
| Gemeinsamer Raumschlüssel per URL | **Nein**, wenn der Schlüssel nie zum Server kommt | wie oben | alle, die den Link haben |

**Eigene Erkenntnis:**
- Die Trennung **„Wer darf rein" (Token, Server) / „Wer darf lesen" (Schlüssel, Endgeräte)** ist der Kern. Sie zeigt: Wir können Autorisierung beim VPS lassen und trotzdem Inhalte vor dem VPS verbergen.
- Der Preis der Verschlüsselung: keine serverseitige Aufzeichnung, keine Server-Untertitel, Browser-Einschränkung (Safari braucht andere Schnittstelle **[WISSEN]**).
- **Abhängigkeiten [VORSCHLAG]:** LiveKit-Server (Apache-2.0, Zweck: SFU und TURN), `livekit-client` (Web-SDK, Zweck: Verbindung und Spuren; Lizenz **[WISSEN]** Apache-2.0, nicht geprüft), `livekit/server-sdk-go` (Zweck: Token ausstellen, Raumverwaltung; Lizenz **[WISSEN]** Apache-2.0, nicht geprüft).

### 4.7 Yjs (gemeinsamer Text)

**Quellen:** `yjs/src/structs/Item.js` (Methode `integrate`, Zeilen 196–245), `src/utils/encoding.js` (`encodeStateVector` 610, `encodeStateAsUpdate` 433, `applyUpdate` 370).

**Zwei gleichzeitige Änderungen:** A und B sehen beide „Hallo" und fügen gleichzeitig hinter dem „o" etwas ein: A „!", B "?".

1. Jedes eingefügte Zeichen ist ein **Element** mit eindeutiger Kennung (Teilnehmernummer + Zähler) und merkt sich seinen linken Nachbarn zum Einfügezeitpunkt (`origin`) und den rechten (`rightOrigin`).
2. Kommt ein fremdes Element an, sucht `integrate` die Stelle zwischen seinen Nachbarn. Stehen dort mehrere gleichzeitig eingefügte Elemente mit demselben linken Nachbarn, **entscheidet die Teilnehmernummer die Reihenfolge**: kleinere Nummer zuerst. Das Verfahren prüft zusätzlich verschachtelte Fälle (Schleife mit `conflictingItems` und `itemsBeforeOrigin`), damit alle Teilnehmer **unabhängig von der Ankunftsreihenfolge** dieselbe Reihenfolge erhalten.
3. Ergebnis: beide Browser zeigen „Hallo!?" oder beide „Hallo?!". Nie unterschiedlich, nie verlorene Zeichen.
4. **Löschen** markiert ein Element nur als gelöscht (Grabstein). Nachrichten in beliebiger Reihenfolge und Wiederholung bleiben unschädlich, weil eine Anwendung eines Updates zweimal denselben Zustand ergibt.
5. **Abgleich:** Ein Teilnehmer sendet seinen „Zustandsvektor" (wie viel er von jedem kennt), der andere antwortet mit genau dem Fehlenden (`encodeStateAsUpdate`).

**Dauerhaft versus flüchtig:** Der Text mit Grabsteinen ist **dauerhaftes** Dokument (wir speichern es verschlüsselt oder unverschlüsselt je Raum). Cursorpositionen und Namen sind **flüchtiger „Awareness"-Zustand**. Dieser liegt im separaten Paket `y-protocols` (nicht in diesem Repo, `package.json` führt nur `lib0`) **[WISSEN]**; wir senden sie als kurzlebige Nachrichten mit Ablauf nach etwa 30 s ohne Aktualisierung und speichern sie nie.

**Eigene Erkenntnis:** Yjs löst das Zusammenführen, nicht die **Berechtigung**: Wer schreiben darf, entscheidet unser Server. Außerdem wächst das Dokument durch Grabsteine, deshalb braucht es Ablage von Momentaufnahmen.
**Abhängigkeiten [VORSCHLAG]:** `yjs` (MIT, Zweck: Zusammenführung), `y-protocols` (Awareness; Lizenz **[WISSEN]** MIT, nicht geprüft), `y-codemirror.next` oder Monaco-Anbindung (Editor; Lizenzen nicht geprüft).

### 4.8 RustDesk (Rollen, Genehmigung, Ende)

**Quellen:** `rustdesk/src/server/connection.rs` (Zeilen 380–386, 2441, 2779, 5451), `src/rendezvous_mediator.rs` (Zeilen 55–79, 586–593, 708–800), `src/server/connection/`. Das Submodul `hbb_common` (Protokolldefinitionen) fehlt im Klon: **Protokollfelder sind nicht verifiziert**.

**Rollen:**
- **Freigebender Rechner** läuft als Dienst, meldet sich beim **Vermittlungsserver** (Rendezvous) an (`rendezvous_mediator.rs`) und wartet.
- **Zuschauer** fragt den Vermittlungsserver nach dem Ziel. Der Vermittler hilft beim Direktaufbau (Lochstanzen, `PunchHole`) oder fordert **Relay** an (`RequestRelay`, `handle_request_relay:708`).
- **Relay** leitet bei fehlender Direktverbindung den (Ende-zu-Ende-gesicherten, laut Dokumentation **[WISSEN]**) Datenstrom. Der Freigebende merkt sich gemeldete Relay-Adressen mit Zeitlimit (`remember_reported_relay`, `is_reported_relay`) und lehnt Relay-Anfragen zu unbekannten Zielen ab.

**Genehmigung (aus dem Code):**
- Jede Verbindung trägt **einzelne Freigabeschalter**: `keyboard`, `clipboard`, `audio`, `file`, `restart`, `recording`, `block_input` (`connection.rs:380–386`). Sie stammen aus lokalen Optionen.
- Die Verbindung wird dem lokalen **Verbindungsmanager** (eine Oberfläche auf dem freigebenden Rechner) gemeldet (`try_start_cm`, Zeile 2441, Feld `authorized`). Es gibt Modi **Klick**, **Passwort** und **beides** (`ApproveMode`, Zeilen 38 und 3109): bei „Klick" muss jemand vor Ort bestätigen.
- Ende: `on_close` (Zeile 5451) schließt die Verbindung, benachrichtigt den Verbindungsmanager und kann **den Bildschirm sperren**, wenn Tastatur freigegeben war und es keine Wiederverbindung gibt.

**Eigene Erkenntnis:**
- Das Muster **„Fähigkeiten einzeln, lokale Bestätigung, lokale Beendigung"** ist genau das, was wir in 6.5 fordern.
- RustDesk-Verbindungen sind von der Dauerfreigabe geprägt (Passwort, Gerätekennung). Unser Ziel ist das Gegenteil: **jede Sitzung neu bestätigt** und **ohne Dauerfreigabe**.
- **Bestehender Dienst oder eigener Helfer? [OFFEN]** RustDesk (AGPL, eigener Betrieb von Vermittlungs- und Relay-Server möglich) als eingebundene Anwendung würde Monate sparen. Aber: andere Oberfläche, andere Identität, eigener Server **neben** unserem, und unsere Rechte (Rollen, Zustimmung pro Sitzung) wären nicht durchsetzbar. **Voreinstellung:** eigener schlanker Helfer, der nur das Notwendige kann (6.5), weil Berechtigungsmodell und Konto bei uns liegen müssen.

### 4.9 Apache Guacamole (Browser → Gateway → Zielrechner)

**Quellen:** `guacamole-server/src/guacd/connection.c` (Zeilen 294–310), `src/protocols/rdp/{settings.c,user.c}` (Zeilen 127–154, 89–93); `guacamole-client/.../tunnel/TunnelRequestService.java`, `guacamole-common/.../websocket/GuacamoleWebSocketTunnelEndpoint.java`, `guacamole-common-js/.../Keyboard.js`.

**Weg:**
1. Browser (JavaScript-Client) öffnet eine **WebSocket-Verbindung** zur Java-Webanwendung (Tunnel).
2. Die Webanwendung prüft Anmeldung und Berechtigung und verbindet sich mit `guacd` (Gateway-Dienst in C).
3. `guacd` erwartet als erste Anweisung `select` (Protokollwahl), lädt das passende Protokoll-Plugin (RDP, VNC, SSH, …) und spricht mit dem **Zielrechner**.
4. **Bild und Eingaben werden im Gateway verarbeitet**: Das Gateway dekodiert das Remote-Protokoll, setzt es in eine eigene Textanweisungs-Sprache um und schickt Bild-Anweisungen zum Browser. Tastatur- und Mausereignisse laufen umgekehrt.
5. **Nur-Ansicht** gibt es als Einstellung: bei `read-only` werden die Maus- und Tastaturbehandler gar nicht gesetzt (`rdp/user.c:89–93`). Zwischenablage lässt sich getrennt sperren (`disable-copy`, `disable-paste`, `settings.c:144–145`).

**Vertrauensgrenzen im Vergleich:**

| | Guacamole | RustDesk | Unser Ansatz |
|---|---|---|---|
| Wer sieht Bild und Eingaben im Klartext? | **Gateway** (Betreiber des Servers) | nur die beiden Endgeräte (Relay sieht laut Doku nur Chiffrat **[WISSEN]**) | nur die beiden Endgeräte; VPS und TURN sehen Chiffrat |
| Wo läuft der Freigebende? | Zielrechner muss RDP/VNC/SSH anbieten | eigener Dienst auf dem Zielrechner | Browser plus kleiner Helfer |
| Zustimmung | Konto-Rechte am Gateway, **nicht lokal am Zielrechner** | lokal (Klick oder Passwort) | lokal, jedes Mal |

**Schlussfolgerung [VORSCHLAG]:** Das Gateway-Modell ist für Administratoren in Firmennetzen gebaut. Für private Hilfe zwischen zwei Personen ist es **ungeeignet**, weil der Betreiber mitsieht und der Besitzer des Zielrechners nicht lokal zustimmen muss. Wir übernehmen daraus nur das Prinzip der **Nur-Ansicht ohne Eingabebehandler**.

### 4.10 WebRTC und Screen Capture (was Browser tatsächlich erlauben)

**Quellen:** Screen-Capture-Editor's-Draft (`w3c.github.io/mediacapture-screen-share`, gelesen, gekürzt) **[DOKU]**. WebRTC-Spezifikation und Browser-Kompatibilität: nicht geladen, **[WISSEN]**.

**Aus dem Text belegt:**
- `getDisplayMedia` verlangt eine Nutzeraktion (transiente Aktivierung). Der Nutzer wählt die Fläche **jedes Mal selbst**. Eine Einschränkung durch Anwendungen ist nicht erlaubt.
- Die Berechtigung **darf nicht dauerhaft gespeichert** werden.
- Es gibt genau **eine** Videospur und höchstens **eine** Tonspur. Tonanforderung darf ohne Ton beantwortet werden. Reine Tonanfrage wird abgelehnt.
- Der Text empfiehlt, vor dem Teilen ganzer Monitore oder Browser-Fenster zu warnen. Das Dokument bezeichnet sich als nicht vollständig und warnt vor Änderungen.

**Aus meinem Wissen, vor Verwendung zu prüfen:**

| Fähigkeit | Chrome/Edge (Desktop) | Firefox (Desktop) | Safari (macOS) | Android-Browser | iOS-Safari |
|---|---|---|---|---|---|
| Kamera und Mikrofon | ja | ja | ja | ja | ja |
| Bildschirm teilen | ja | ja | ja | nein | nein |
| Systemton | Monitor/Tab ja | nein | nein | – | – |
| Globale Tastenkürzel | nein | nein | nein | – | – |
| Eingaben in fremde Programme senden | **nein, nirgends** | nein | nein | nein | nein |
| Hintergrund-Audio bei geschlossenem Tab | nein | nein | nein | stark eingeschränkt | stark eingeschränkt |
| Datenkanal (RTCDataChannel) | ja | ja | ja | ja | ja |
| Verschlüsselte Medienrahmen (Insertable Streams) | ja | ja (neuere Versionen) | eingeschränkt | ja | eingeschränkt |

**Folge:** Alles, was „Eingaben in andere Programme" oder „Tastenkürzel außerhalb des Fensters" heißt, geht nur mit Desktop-Client (M6). Das ist **kein Mangel der Planung**, sondern eine Browser-Grenze.

### 4.11 MLS (RFC 9420) und SFrame (RFC 9605)

**Quellen:** RFC 9605 (gelesen bis Inhaltsverzeichnis, Ziele und Einleitung) **[DOKU]**. RFC 9420 nicht geladen, **[WISSEN]**.

**SFrame (belegt):**
- Zwei Schichten: **Hop-by-hop** (zwischen Endpunkt und SFU) und **Ende-zu-Ende** (zwischen den Endpunkten). SFrame ist die zweite Schicht. Die SFU soll Metadaten sehen, die sie zum Weiterleiten braucht, aber **nicht die Medien**.
- SFrame ist **von der Schlüsselverwaltung entkoppelt** („Decouple media encryption from key management", Ziel 2). Der RFC lässt die Schlüsselverteilung ausdrücklich offen (Abschnitte 5 „Key Management", 9.2).
- Im Inhaltsverzeichnis stehen ausdrücklich: „No Header Confidentiality" und „No Per-Sender Authentication" (7.1, 7.2). Das bedeutet: Der Kopfteil ist lesbar, und innerhalb der Gruppe ist ein Sender von einem anderen mit gleichem Schlüssel nicht unterscheidbar. Darüber hinaus: Replay-Schutz ist Aufgabe der Anwendung (9.3).

**MLS (aus Wissen):**
- Ein Protokoll für Gruppenschlüssel: Mitglieder werden einzeln aufgenommen und entfernt, bei jeder Änderung wird ein neuer Gruppenschlüssel abgeleitet (Vorwärts- und Rückwärtsgeheimnis nach Entfernen).
- Es braucht einen **Authentifizierungsdienst** (wer ist diese Identität?) und einen **Zustellungsdienst** (Reihenfolge der Änderungen, Ablage von Schlüsselpaketen für Offline-Teilnehmer).

**Getrennte Aufgaben:**

| Aufgabe | Frage | Lösung |
|---|---|---|
| Gruppenschlüssel | Wer gehört zur Gruppe, welcher Schlüssel gilt gerade? | MLS (oder Alternative, 6.1) |
| Medienverschlüsselung | Wie werden Rahmen verschlüsselt? | SFrame, Schlüssel aus MLS-Export abgeleitet |
| Identitätsprüfung | Ist „Anna" wirklich Anna? | Geräteverifizierung, Sicherheitsnummer, Zertifikate (6.2) |
| Schlüsselverteilung | Wo liegen Schlüsselpakete für Geräte, die offline sind? | eigener Dienst im App-Server |
| Geräteverwaltung | Welche Geräte gehören zu einem Konto? | signierte Geräteliste (6.2) |

**Eigene Erkenntnis:** MLS **und** SFrame zusammen lösen nur zwei der fünf Aufgaben. Die anderen drei sind Produktarbeit und der eigentliche Aufwand der Ende-zu-Ende-Verschlüsselung.

### 4.12 Auswertung: Entscheidungsrelevante Erkenntnisse

| Befund | Entscheidung |
|---|---|
| Matrix-Server sind AGPL/kommerziell, rund 257.000 Zeilen | Kein Synapse. Eigenes Protokoll, jeder Raum lebt auf genau einem Server, keine Föderation (ADR 0013). |
| Rechte-Maske plus Overrides (Mumble, Stoat) | Eigenes Modell, Server liefert dem Client fertige Antwort. |
| LiveKit-Token trennt „darf rein" von Inhalten | LiveKit einsetzen, Token vom App-Server. |
| Browser kann keine fremden Eingaben senden | Fernsteuerung nur über Helfer (M6). |
| RustDesk: einzelne Fähigkeiten, lokale Bestätigung | Muster übernehmen, Dauerfreigabe nicht. |
| Guacamole: Gateway sieht alles | Nicht verwenden. |
| SFrame lässt Schlüsselverteilung offen | Schlüsselverwaltung ist eigenes Teilprojekt (M2). |
## 5. Architektur und Datenflüsse

### 5.1 Systemübersicht des ersten VPS

```
 Browser (Web-Client, TypeScript)
   │  HTTPS (REST)         │  WSS (Echtzeit-Kanal)        │  WebRTC (UDP, Rückfall TCP/TLS)
   ▼                       ▼                              ▼
 ┌─────────────────────────────── VPS ──────────────────────────────────────┐
 │  Caddy (TLS, Reverse-Proxy, liefert den Web-Client als statische Dateien)  │
 │     │                │                                                     │
 │     ▼                ▼                                                     │
 │  App-Server (Go) ────────────► PostgreSQL                                  │
 │   · Konten, Sitzungen, Einladungen        · Nutzer, Geräte, Rechte         │
 │   · Raumrechte (eine Stelle)              · Nachrichten, Threads, Tags     │
 │   · Nachrichten + Echtzeit-Verteilung     · Volltextindex                  │
 │   · Signalisierung: stellt LiveKit-Token  │                                │
 │   · Anhänge (Schnittstelle "Blob-Store") ─► Dateisystem /data/blobs        │
 │     │ Token + Raumverwaltung (HTTP)                                        │
 │     ▼                                                                      │
 │  LiveKit (SFU + eingebautes TURN)  ◄──── Medien (Audio, später Video)      │
 └────────────────────────────────────────────────────────────────────────────┘
```

Zuordnung der Begriffe aus dem Auftrag:

| Begriff | Baustein | Bemerkung |
|---|---|---|
| Browser | Web-Client | Wird vom VPS geladen (Vertrauensfrage in 6.2) |
| Authentifizierung | App-Server | Passwort mit Argon2id (**[WISSEN]**, etabliertes Verfahren), Sitzungstoken, später Passkeys (WebAuthn) |
| Nachrichtenablage | PostgreSQL | Eine Tabelle für alle Ereignisse (5.5) |
| Anhänge | Blob-Store auf Platte | Speicherung unter Hash-Namen, Zugriff nur mit kurzlebigem Link |
| Signalisierung Chat | WebSocket am App-Server | Ereignisse mit Fortsetzungsposition |
| Signalisierung Medien | LiveKit-Signalisierung | Zugang nur mit Token vom App-Server |
| Medienpfad | LiveKit SFU/TURN | Siehe 5.2 |

**Fluss „Anruf":**
1. A klickt „Anrufen". App-Server prüft, ob A mit B sprechen darf, erzeugt eine Raumkennung und ein **Anruf-Ereignis** (Klingeln) an alle Geräte von B.
2. B nimmt auf einem Gerät an. Der Server sendet „angenommen" an B's andere Geräte (sie hören auf zu klingeln).
3. Beide holen sich beim App-Server je ein **kurzlebiges LiveKit-Token** (gültig wenige Minuten, nur für diesen Raum, mit Rechten „senden Audio / empfangen").
4. Beide Browser verbinden sich mit LiveKit. Medien laufen über die SFU.
5. Beim Auflegen oder Ausbleiben des Herzschlags beendet der Server den Anruf und löscht den LiveKit-Raum.

### 5.2 Medienpfade im Vergleich

| Kriterium | Peer-to-Peer (direkt) | TURN-Relay | SFU |
|---|---|---|---|
| Weg der Medien | Browser ↔ Browser | Browser ↔ Relay ↔ Browser | Browser ↔ SFU ↔ Browser(s) |
| Last am VPS | keine (nur Signalisierung) | gesamte Medienmenge in beide Richtungen (Eingang = Ausgang) | Eingang je Sender, Ausgang je Empfänger |
| Latenz | niedrigste | etwas höher | etwas höher |
| IP-Adressen sichtbar für Gegenüber | **ja** | nein | nein |
| Funktioniert hinter strengen Firewalls | oft nicht (Schätzung: Mehrheit gelingt, Rest scheitert) **[WISSEN]** | ja (auch TCP/TLS auf Port 443) | ja, mit TURN-Rückfall |
| Direktanruf 1:1 | gut | Rückfall | geht, aber unnötige Last |
| Konferenz mit N Personen | jeder sendet N−1 Mal: ab etwa 4–5 Personen für Heimanschlüsse zu viel | nicht sinnvoll | jeder sendet 1 Mal (mit Qualitätsstufen), SFU verteilt |
| Aufzeichnung | nur lokal | nicht möglich ohne Entschlüsselung | serverseitig möglich (nur ohne Ende-zu-Ende) |
| Ende-zu-Ende-Verschlüsselung | ja, Standard (DTLS-SRTP zwischen den Enden) | ja, Relay sieht nur Chiffrat | nur mit zusätzlicher Schicht (SFrame, 6.1) |

**Entscheidung [VORSCHLAG] für M1:** **Auch 1:1-Gespräche laufen über die SFU.**
Gründe: ein einziger Medienpfad zu bauen und zu testen, keine IP-Preisgabe an Fremde (Support-Fall mit Unbekannten!), die TURN-Funktion ist in LiveKit enthalten, und das Hochschalten auf Gruppenanruf, Kamera und Screenshare ändert nichts am Aufbau.
Preis: Auch 1:1-Verkehr belastet den VPS (Rechnung in 5.3: bei Audio vernachlässigbar). Ein Direktpfad (P2P) bleibt als **späterer Optimierungsschritt** möglich, wenn Videoanrufe zu viel Egress erzeugen.

### 5.3 Beispielrechnung für den Video-Egress

**Annahmen (offengelegt, alle änderbar):**

| Größe | Wert | Quelle |
|---|---|---|
| Audio (Opus, Sprache) inkl. Paketkopf | 40 kbit/s | Annahme **[WISSEN]** |
| Kamera 360p als Kachel bei vielen Teilnehmern | 600 kbit/s | Annahme |
| Kamera 720p bei wenigen Teilnehmern | 1,5 Mbit/s | Annahme |
| Bildschirmfreigabe 1080p, Text/IDE, 15 Bilder/s | 2,5 Mbit/s | Annahme (Text komprimiert gut, schwankt stark) |
| Jeder Zuschauer sieht jeden anderen als Kachel | ja (schlechtester Fall der Rasteransicht) | Annahme |
| SFU sendet pro Empfänger nur **einen** Strom je Quelle (Qualitätsstufe nach Kachelgröße) | ja | Eigenschaft von SFU **[WISSEN]** |

**Rechnung 1: Konferenz mit 8 Personen, alle mit Kamera und Ton**
- Ein Empfänger bekommt 7 Quellen × (0,6 + 0,04) Mbit/s = **4,48 Mbit/s**.
- Egress gesamt: 8 × 4,48 = **35,8 Mbit/s**.
- Pro Stunde: 35,8 Mbit/s × 3600 s ÷ 8 = **16,1 GB**.
- Ingress (Sender mit drei Qualitätsstufen gleichzeitig, Annahme 1,5 + 0,6 + 0,2 = 2,3 Mbit/s): 8 × 2,3 = 18,4 Mbit/s.

**Rechnung 2: dazu eine Bildschirmfreigabe für 7 Zuschauer**
- 7 × 2,5 = **17,5 Mbit/s** zusätzlich, also **53,3 Mbit/s** gesamt, etwa 24 GB pro Stunde.

**Rechnung 3: Support-Gespräch (häufigster Fall): 2 Personen, Ton + Freigabe**
- Egress: 2 × 0,04 + 1 × 2,5 = **2,6 Mbit/s**, etwa 1,2 GB pro Stunde.

**Rechnung 4: Monatsvolumen**
- Annahme: 20 Konferenzstunden pro Woche mit 8 Personen und Kamera, also etwa 87 Stunden im Monat: 87 × 16,1 GB ≈ **1,4 TB**.
- Bei 10 TB Monatstraffic (Annahme A1) wäre die Grenze etwa **620 Konferenzstunden** dieser Art im Monat.

**Rechnung 5: Gleichzeitigkeit**
- Drei parallele 8er-Konferenzen mit Kamera: 3 × 35,8 = **107 Mbit/s** Egress. Das passt zu 1 Gbit/s, falls der Anbieter die Leitung wirklich bereitstellt (**vor Vertragsabschluss klären**).

**Nicht berechenbar ohne Messung:** CPU-Bedarf auf 4 vCPU. Die SFU leitet Pakete weiter und kodiert nicht um, was vergleichsweise günstig ist, aber bei vielen Teilnehmern entsteht Paketlast. **Messung** mit einem Lasttest im Meilenstein M3 (Abnahmekriterium: 8 simulierte Teilnehmer, 10 Minuten, CPU-Last unter 60 %).

**Folgerung:** Reine Sprache und Support-Freigaben sind auf einem kleinen VPS unkritisch. Der Videoanteil bestimmt die Hardware- und Trafficwahl. Daher M1 ohne Video.

### 5.4 Was im ersten Meilenstein tatsächlich läuft

| Baustein | M1 | Spätere Stufe |
|---|---|---|
| Caddy | ja | – |
| App-Server (Konten, Chat, Rechte, Signalisierung) | ja | – |
| PostgreSQL | ja | Datenbank-Sicherung/-Replikation für den eigenen Server M9 (optional, keine Server-zu-Server-Replikation) |
| Blob-Store auf Platte | ja (Anhänge, Größenlimit) | S3-kompatibel M5 |
| LiveKit mit TURN | ja (nur Audio, 1:1) | Video M3, Freigabe M4 |
| Ende-zu-Ende-Schicht | **nein** (Server liest Klartext) | M2 |
| Yjs-Server | nein | M5 |
| Serververzeichnis | nein, aber **Kennungen vorbereitet** (5.7) | M8 |
| Web Push | nein (Klingeln nur bei geöffnetem Tab) | M3 |

**Wichtig für die Ehrlichkeit gegenüber Nutzern:** In M1 gibt es **keine** Ende-zu-Ende-Verschlüsselung. Chat ist nur auf dem Transportweg geschützt (TLS), Medien nur bis zur SFU. Das muss in der Oberfläche sichtbar stehen („nicht Ende-zu-Ende verschlüsselt"). Die Anwendung darf in M1 nicht als „Ende-zu-Ende" beworben werden.

### 5.5 Welche „Stände" dürfen wandern?

**Grundregel [ENTSCHIEDEN, ADR 0013]:** Jeder Raum lebt auf genau **einem** Server. Der Server ist **maßgeblich**
für Mitgliedschaft, Rollen und die Reihenfolge der Ereignisse; es gibt keinen zweiten Server, der eine Kopie hält
oder Ereignisse einliefert.

Jedes Ereignis hat eine Kennung `event_id = Hash(Inhalt ohne Signatur)` (**inhaltsbezogen**). Der Server vergibt
eine **fortlaufende Raumposition** `seq` (1, 2, 3, …) und signiert. Das macht eine lückenlose Fortsetzung im
Client möglich und Nachträgliches sichtbar; diese Mechanik ist schon gebaut (ADR 0003/0004) und bleibt auch ohne
Föderation sinnvoll.

| Datentyp | Wer darf schreiben | Konfliktregel | Besonderheit |
|---|---|---|---|
| **Nachricht** | Mitglied des Raums; der Server prüft das Recht | Reihenfolge = `seq` des Servers. Gleichzeitige Nachrichten bekommen eine feste Reihenfolge. Es gibt keine Konflikte. | Bearbeitung ist ein neues Ereignis „ersetzt Nachricht X", letzte `seq` gilt. |
| **Mitgliedschaft** | Der Server (Einladung, Beitritt, Austritt, Entfernung) | Der Server entscheidet allein. | Eine Einladung ohne Antwort verfällt nach 7 Tagen. |
| **Rollen und Rechte** | nur der Server, nur durch berechtigte Admins | Letzte `seq` gewinnt. Es gibt nur einen Schreiber, also keine Gabelung. | Entzug wirkt ab `seq` des Entzugs. |
| **Löschereignis** | Verfasser oder Moderator | Löschung gewinnt immer gegen Bearbeitung (monoton). | Es gibt nur einen Server; eine Löschung dort gilt endgültig. |
| **Flüchtige Anwesenheit** (online, tippt, im Sprachraum) | jeder Server für seine eigenen Nutzer | Der jüngste Zeitstempel gilt. Ablauf nach 30 s ohne Erneuerung. | Verloren bei Neustart ist erlaubt. Keine Weitergabe an andere Server. |
| **Editoränderungen** | Teilnehmer der Sitzung, Recht „Schreiben" | Sitzung läuft auf dem einen Server des Raums. | Yjs (4.7) fügt zusammen. Server prüft nur Berechtigung. Dauerhafter Text als Momentaufnahme an den Thread angehängt; Cursor flüchtig. |
| **Anruf-/Fernhilfe-Zustand** | Beteiligte Endgeräte | – | Gilt nur lokal und während der Sitzung. |

**Doppelte Zustellung:**
- Der Client erzeugt pro Absendeversuch eine `txn_id`, damit die Oberfläche die eigene Nachricht nicht doppelt
  anzeigt, falls eine Anfrage wiederholt werden muss. Das ist ein reines Client-Server-Thema, kein Abgleich
  zwischen Servern.

**Nach einem Serverausfall weiterarbeiten:**
- Ausfall heißt Stillstand. Der Client zeigt „Server nicht erreichbar", hält Entwürfe lokal, sendet nach
  Wiederkehr. Ein Raum ist nur auf dem einen Server erreichbar, es gibt keinen Server, der ihn ersatzweise
  weiterführt. Vorsorge ist Sache des Betreibers: Sicherung und Wiederherstellung des eigenen Servers (M9, T13).

**Eigene Daten exportieren:** Eigene Entscheidung (Abschnitt 9, O7). Der Nutzer nimmt seine Daten mit (Export),
ein neuer Server übernimmt nichts automatisch; es gibt keine Identität, die über Servergrenzen „umzieht".

### 5.7 Nahtstellen, die früh feststehen müssen

Nur diese sechs Schnittstellen müssen vor M1 festgelegt werden. Alles andere darf sich ändern.

| Nr. | Nahtstelle | Festlegung |
|---|---|---|
| N1 | **Kennungen** | Benutzer `@name:domain`, Raum `!zufall:domain`, Gerät `device_id`, Ereignis `event_id = Hash`. Die Domain ist der **konfigurierte `server_name`** des Servers, nie ein eingebauter Wert (5.8). **Auch in M1 verwenden**: Der Servername unterscheidet im Client gleichnamige Konten verschiedener Server (`@anna:a` ≠ `@anna:b`), auch ohne Föderation (ADR 0013). |
| N2 | **Ereignis-Hülle** | Felder: `event_id`, `room_id`, `seq`, `sender`, `device_id`, `type`, `content`, `enc` (Klartext oder verschlüsselt), `ts`, `prev_hash`, `sig`. Typ und Inhalt sind **versioniert** (`type: "chat.message.v1"`). Der Server **interpretiert `content` nicht**, wenn `enc` gesetzt ist. Das macht M2 möglich. |
| N3 | **Rechte-Schnittstelle** | Eine einzige Funktion `can(benutzer, aktion, ressource)` im Server. Aktionen wie `room.read`, `room.send`, `voice.connect`, `voice.speak`, `assist.view`. Alle anderen Komponenten (Medien, Editor, Webhook) fragen **dort**. Die Antwort wird dem Client fertig geliefert (4.4). |
| N4 | **Echtzeit-Kanal** | Ein WebSocket mit Nachrichtentypen, Versionsnummer, **Fortsetzungsposition** (wie `since` im Matrix-Client, 4.3) und Bestätigungen. Die gleiche Schnittstelle für Browser, Desktop und Bots/Agenten. |
| N5 | **Fähigkeits-Token** | Kurzlebige, signierte Token für genau eine Aufgabe: `media.join(room_id, rechte)`, `editor.join(doc_id, rechte)`, `assist.signal(session_id)`. Server der Aufgabe prüft nur das Token und kennt keine Konten (so wie LiveKit, 4.6). |
| N6 | **Medien-Sitzung** | Eine Sitzung hat `session_id`, gehört zu einem Raum oder Thread und hat Teilnehmer. Anruf, Konferenz, Sprachkanal und Thread-Sprachraum sind **derselbe Typ** mit unterschiedlichen Regeln. |

**Warum genau diese:** Jede spätere Funktion hängt an genau einer Naht.
- Verschlüsselung (M2) braucht nur `enc` in N2.
- Video, Freigabe, Gruppe (M3, M4) brauchen nur N5 und N6.
- Editor (M5) braucht N5 mit anderer Fähigkeit.
- Desktop-Client und Helfer (M6) benutzen N4 und N5 unverändert.
- Mehrere Server (M7) brauchen N1 (Kennung enthält Server), auch für den gemeinsamen Posteingang.
- Serververzeichnis (M8) braucht nur N1 (Servername) für das Selbstzeugnis, keine Server-zu-Server-Schnittstelle.

### 5.8 Betreiberneutralität: keine festen Adressen oder Domains im Code **[ENTSCHIEDEN]**

**Vorgabe:** Das Projekt wird am Ende öffentlich in Git liegen und muss von beliebigen Betreibern auf beliebigen Servern betrieben werden können. Im Repository steht **keine** feste IP-Adresse und **keine** feste Domain eines Betreibers. Das gilt für Server, Web-Client, Desktop-Clients, Helfer, Betriebsdateien und Tests. Der Plan folgt dem: Alle Domains in diesem Dokument (`alpha`, `beta`) sind Platzhalter.

**Was daraus folgt [VORSCHLAG]:**

| Thema | Regel |
|---|---|
| **Konfiguration** | Alle Adressen kommen zur Laufzeit aus einer Konfigurationsdatei und Umgebungsvariablen. Im Repository liegt nur `config.example.*` mit reservierten Platzhaltern (`example.org`, `*.invalid`, Dokumentationsadressen nach RFC 2606/5737 **[WISSEN]**). |
| **Pflichtwerte ohne Standard** | `server_name`, `public_base_url`, Datenbankanschluss, Schlüssel und LiveKit-Zugang haben **keinen** Standardwert im Code. Fehlt einer, bricht der Start mit einer klaren Fehlermeldung ab. Standardwerte gibt es nur für Grenzen und Zeiten (Größenlimits, Ablaufzeiten). |
| **Zwei getrennte Namen** | `server_name` ist die **logische Identität** (steckt in Kennungen, N1 in 5.7). `public_base_url` ist die **erreichbare Adresse**. Beides wird getrennt konfiguriert, damit sich eine Adresse ändern kann, ohne alle Kennungen zu ändern. Der `server_name` wird beim ersten Start in der Datenbank gespeichert und **nie mehr geändert**. Weicht die Konfiguration später ab, verweigert der Server den Start. |
| **Web-Client** | Läuft immer von derselben Herkunft wie der Server und verwendet **relative** Adressen. Die Medienadresse (LiveKit), STUN/TURN und weitere Werte holt er beim Start vom Server (`GET /config`), nicht aus dem Build. Ein Build ist für alle Betreiber identisch. |
| **Desktop- und mobile Clients** | Haben **keinen** Standardserver. Beim ersten Start gibt der Nutzer eine Serveradresse ein **oder** öffnet einen Einladungslink, der die Adresse enthält. Die Serverliste ist Nutzerdaten (lokal gespeichert), nicht Build-Inhalt. Das ist zugleich die Grundlage für „mehrere Serverkonten" (M7). |
| **Einladungslinks** | Werden aus `public_base_url` erzeugt, nie aus einer eingebauten Adresse. |
| **Serververzeichnis (M8)** | Server werden über Serverlisten gefunden, die jeder hosten kann (wie `server.met` bei eMule, Abschnitt 3.8, **[VORSCHLAG]**). Es gibt **keine** eingebaute Serverliste und keinen bevorzugten Server oder ein bevorzugtes Verzeichnis im Code. Welche Liste(n) der Nutzer abonniert, bestimmt er selbst. |
| **Medien (LiveKit, TURN)** | Schlüssel, Adressen und die öffentliche IP kommen aus der Konfiguration oder werden zur Laufzeit ermittelt (LiveKit kann seine öffentliche Adresse selbst ermitteln **[WISSEN]**, vor Verwendung prüfen). Kein Port- oder IP-Wert im Code. |
| **Browser-Sicherheitswerte** | Erlaubte Herkünfte (CORS, WebSocket), Cookie-Domain und Content-Security-Policy werden aus `public_base_url` abgeleitet, nicht als Liste eingebaut. |
| **Reverse-Proxy** | Die Caddy-Konfiguration verwendet Umgebungsvariablen oder eine erzeugte Datei. Kein Domainname im Repository. |
| **Betriebsdateien** | Compose-Datei liest `.env`. Im Repository liegt nur `.env.example`. `.env`, Schlüssel und Datenverzeichnisse stehen in `.gitignore`. Geheimnisse (Token-Schlüssel, Serverschlüssel, LiveKit-Zugang) werden beim ersten Start erzeugt oder vom Betreiber gesetzt, **nie** committet. |
| **Eingebaute Adressen von Dritten** | Auch Adressen von Diensten wie GitHub für Link-Vorschauen sind **Konfiguration** mit Liste erlaubter Anbieter, kein fester Wert im Code. |

**Ausnahmen (Vorschlag, bitte bestätigen):**
- **Tests und Dokumentation** dürfen reservierte Beispielnamen (`example.org`, `*.invalid`) und Dokumentationsadressen verwenden.
- **Loopback** (`localhost`, `127.0.0.1`) nur in Testcode und in der mitgelieferten Entwicklungskonfiguration, **nicht** im Anwendungscode.
- Technische Konstanten aus Standards (z. B. Protokollnamen) sind keine Adressen.
- Alles andere ist ein Fehler.

**Durchsetzung statt Vorsatz:** Ein automatischer Prüfschritt (Test T16 in 8.5) durchsucht das Repository bei jedem Lauf nach IP-Adressen, Domainnamen und URLs mit Host. Treffer außerhalb einer **kleinen, eigens geprüften Ausnahmeliste** lassen den Lauf scheitern. Zusätzlich beweist Test T17, dass dieselbe Programmversion mit zwei verschiedenen Konfigurationen als zwei getrennte Server nebeneinander läuft.

**Auswirkung auf den Plan:**
- N1 (5.7) bleibt gültig: Der `domain`-Teil einer Kennung ist der konfigurierte `server_name`.
- Das Thema „eigene Daten exportieren" (O7) wird leichter, weil Identität und Adresse ohnehin getrennt sind.
- Die offene Entscheidung O12 schrumpft: Eine Domain ist keine Projektentscheidung mehr, sondern Sache jedes Betreibers (Abschnitt 9).
## 6. Verschlüsselungs-, Berechtigungs- und Fernhilfemodell

### 6.1 Was Ende-zu-Ende-Verschlüsselung für jede Funktion heißt

**Begriffe:** *Endpunkt* ist ein Gerät eines Nutzers (nicht der Server). *Schlüsselinhaber* sind die Geräte, die entschlüsseln können. *Sichtbare Metadaten* sind Informationen, die der Betreiber des VPS trotz Verschlüsselung sieht.

| Funktion | Endpunkte | Schlüsselinhaber | Verfahren (Vorschlag) | Für den VPS-Betreiber sichtbar |
|---|---|---|---|---|
| **Chat** (DM, private Räume) | Geräte der Raummitglieder | Geräte der Mitglieder; ein Gerät, das später hinzukommt, liest nur ab seinem Beitritt, es sei denn, ein anderes Gerät reicht Schlüssel weiter | Gruppenschlüssel pro Raum (MLS nach RFC 9420 oder Megolm-artige Absendeketten) | Absender, Raum, Zeit, Größe, Zahl der Mitglieder, Typ „verschlüsselte Nachricht" |
| **Anhänge** | Absender- und Empfängergeräte | wie Chat; der Dateischlüssel steht **in der verschlüsselten Nachricht** | Zufälliger Dateischlüssel, AES-256-GCM oder ChaCha20-Poly1305 im Client, Chiffrat im Blob-Store | Dateigröße, Zeit, Hash des Chiffrats; **kein** Name und Typ |
| **Sprach-/Videostream** | Geräte der Teilnehmer | Teilnehmergeräte | SFrame (RFC 9605) über LiveKit; Schlüssel aus dem Raum-Gruppenschlüssel abgeleitet und bei Mitgliederwechsel erneuert | Wer, wann, wie lange, Paketgrößen und -takt (verrät grob „spricht gerade"), Bitrate, Teilnehmer-IP |
| **Bildschirm** | Freigebender und Zuschauer | wie Videostream | wie Videostream (gleiche Medienschicht) | wie Videostream; Bitrate verrät grob, ob sich der Bildschirm bewegt |
| **Fernsteuerung** | Gerät des Freigebenden und Gerät des Helfers | nur diese zwei | **Eigener Kanal** (Datenkanal, DTLS), zusätzlich mit sitzungsbezogenem Schlüssel aus einem Handshake gesichert, der bei der lokalen Bestätigung entsteht. **Kein** Gruppenschlüssel. | dass eine Sitzung existiert, Dauer, Datenmenge; **bei Relay** auch die IP-Adressen |

**Wichtig:**
- Der Server darf die *Hülle* (N2, Abschnitt 5.7) lesen, aber nicht den Inhalt.
- **SFrame ersetzt keine Schlüsselverwaltung** (4.11). Das ist der Grund, warum M2 vor M3 kommt: Erst Schlüssel für Chat, dann dieselben Schlüssel für Medien.
- **Keine Eigenerfindung.** Wir implementieren keine Kryptografie selbst, sondern verwenden gepflegte Implementierungen. Kandidaten (alle **nicht geprüft**, Lizenz vor Entscheidung prüfen):
  - OpenMLS (Rust, MLS) **[WISSEN]** oder libsignal-ähnliche Bibliotheken, Zweck Gruppenschlüssel.
  - Web Crypto API im Browser (Teil der Plattform), Zweck AES-GCM, ECDH, Signaturen.
  - libsodium (JS und Go), Zweck Ed25519, X25519, ChaCha20-Poly1305.
  - Matrix-Crypto-Bibliothek (`matrix-sdk-crypto-wasm`) als **Alternative zu MLS**: ausgereift, aber an Matrix-Datenformate gebunden. Lizenz nicht geprüft.
- **Entscheidung der Verfahren [OFFEN]**, Voreinstellung: MLS über eine gepflegte Bibliothek, SFrame über die in LiveKit-Client vorhandene Funktion für verschlüsselte Rahmen (Insertable Streams) **[WISSEN]**. Vor M2 ein zweiwöchiger Machbarkeitstest mit zwei Browsern und einem iOS-Safari-Test (Safari ist der kritische Fall, 4.10).

**Voreinstellung pro Raumart [VORSCHLAG]:**

| Raumart | Modus | Begründung |
|---|---|---|
| Support-Forum, öffentliche Kanäle | **Nur Transport (TLS)**, serverseitig durchsuchbar | Inhalte sind ohnehin öffentlich, Suche ist das Kernziel (Lösungen wiederfinden) |
| Private Projekträume | **Wählbar bei Erstellung**, Voreinstellung Ende-zu-Ende | Entscheidung des Raumbesitzers; Suche und Bots werden dann clientseitig |
| Direktnachrichten | Ende-zu-Ende | Erwartung der Nutzer |
| Sprache/Video in Ende-zu-Ende-Raum | Ende-zu-Ende (SFrame) | konsistent |
| Sprache/Video in öffentlichem Raum | Transport, Aufzeichnung möglich | Moderation und Aufzeichnung sind erwünscht |
| Fernhilfe | **immer** Ende-zu-Ende zwischen den zwei Geräten | Es geht um fremde Bildschirme |

Der Modus ist ein **Raumattribut und ändert sich nicht rückwirkend**. Wer von „Transport" auf „Ende-zu-Ende" wechselt, beginnt eine neue Verschlüsselungsepoche. Alte Nachrichten bleiben lesbar für den Server. Die Oberfläche sagt das deutlich.

### 6.2 Geräte, Verlust, Wiederherstellung, Entzug

**Geräteverifizierung:**
1. Jedes Gerät erzeugt beim ersten Start ein **Schlüsselpaar** (privat verlässt das Gerät nie, speichern als nicht exportierbarer Web-Crypto-Schlüssel in IndexedDB bzw. Schlüsselbund im Desktop-Client).
2. Jedes Konto hat zusätzlich einen **Kontoschlüssel** (vergleichbar mit Matrix „cross-signing", 4.3), der **Geräteschlüssel beglaubigt**. Eine Liste beglaubigter Geräte ist öffentlich abrufbar.
3. **Neues Gerät hinzufügen:** QR-Code oder kurze Zahlenfolge auf dem schon verifizierten Gerät. Das alte Gerät beglaubigt das neue und reicht Raumschlüssel weiter. Ohne altes Gerät: Wiederherstellungsschlüssel.
4. **Andere Personen prüfen:** Sicherheitsnummer oder QR-Vergleich je Konto (einmalig). Die Oberfläche zeigt „verifiziert", „nicht verifiziert", oder **„Schlüssel hat sich geändert"** deutlich. Ein stilles Weiterschreiben nach Schlüsselwechsel ist verboten (Warnung, Bestätigung).

**Geräteverlust:**
- Nutzer meldet sich von einem anderen Gerät an und **widerruft** das verlorene Gerät. Der Kontoschlüssel streicht es aus der beglaubigten Liste. Alle Räume führen einen **neuen Gruppenschlüssel ohne dieses Gerät** ein (bei MLS: Entfernen-Operation, danach neue Epoche).
- Das verlorene Gerät behält Nachrichten, die es schon entschlüsselt hat, und alle Schlüssel **bis zum Widerruf**. Das ist **nicht rückholbar**. Deshalb: Gerätespeicher mit Anmeldung oder Gerätesperre schützen (Desktop: Schlüsselbund des Betriebssystems).

**Wiederherstellung (alle Geräte weg):**
- Der Nutzer erhält **bei Kontoerstellung** einen **Wiederherstellungsschlüssel** (Zeichenfolge oder 24 Wörter), den er selbst aufbewahrt. Er entschlüsselt eine **verschlüsselte Sicherung** der Raumschlüssel, die auf dem Server liegt (Muster wie die Schlüsselsicherung im Matrix-SDK, 4.3).
- Ohne Wiederherstellungsschlüssel und ohne Gerät: **Zugriff auf alte Ende-zu-Ende-Nachrichten ist verloren**. Das muss vor der ersten privaten Nachricht erklärt werden. Kein Hintertürchen für den Betreiber.
- **Zielkonflikt:** Bequemlichkeit (Passwort-abgeleitete Sicherung) gegen Sicherheit (zufälliger Schlüssel). Voreinstellung: zufälliger Schlüssel, Passphrase als Option.
- **[ENTSCHIEDEN 2026-12-09, Vertrag [M2 S5](../entwicklung/m2-s5-vertrag.md)]:** Voreinstellung umgedreht. Gesichert werden die **Inhalte** (nicht die Raumschlüssel), der Sicherungsschlüssel ist mit dem **Passwort** eingepackt, ein zufälliger Wiederherstellungsschlüssel ist die empfohlene Option. Begründung und ehrliche Grenze dort in Abschnitt 10.

**Entzug künftigen Zugriffs:**
- Mitglied wird entfernt oder Gerät widerrufen: neue Epoche mit neuem Schlüssel für alle Verbleibenden. **Künftige** Nachrichten und Medien sind für das entfernte Gerät nicht lesbar. **Frühere** bleiben lesbar, wenn es sie hat (Grenze jeder Verschlüsselung, offen sagen).
- Bei **Medien**: Schlüsselwechsel beim Verlassen eines Teilnehmers während des Anrufs. Der Verbliebene erneuert den Schlüssel innerhalb von 2 s. Abnahmetest siehe Abschnitt 7.2, E2 Schritt 7.

**Vertrauensannahme beim Laden des Webclients vom VPS:**
- Der Web-Client wird **vom VPS ausgeliefert**. Ein bösartiger oder kompromittierter Betreiber könnte also **manipulierten Code** ausliefern, der Schlüssel ausliest. Verschlüsselung im Browser schützt daher **gegen Dritte und gegen Datenbankdiebstahl, nicht gegen einen aktiv böswilligen Betreiber**.
- **Abmilderung [VORSCHLAG]:**
  1. Strikte Content-Security-Policy, keine Fremdskripte, Subresource Integrity.
  2. **Reproduzierbare Builds** und veröffentlichte Prüfsummen jeder Version; Desktop-Clients (M6) als signierte Programme, die den Code lokal mitbringen und **nicht** vom Server laden.
  3. Optional später: Browser-Erweiterung, die Hashes der Auslieferung prüft.
- **Ehrliche Aussage in der Oberfläche und im Handbuch:** „Im Browser vertraust du dem Betreiber, dass er ehrlichen Code ausliefert. Für höchste Anforderung nutze den Desktop-Client."
- Bei deinem **eigenen** VPS und deiner **eigenen** Community ist der Betreiber meist **du**. Die Annahme ist dann klein. Bei einem Konto auf dem Server **eines anderen Betreibers** (M7, mehrere Serverkonten) ist sie relevant: Dein Client lädt für jedes Konto nur den Code **des jeweiligen** Servers.

### 6.3 Suche, Moderation, Bots und Aufzeichnung bei Ende-zu-Ende

| Funktion | Ohne Ende-zu-Ende (Transportmodus) | Mit Ende-zu-Ende | Vorschlag |
|---|---|---|---|
| **Suche** | PostgreSQL-Volltext über den Server | Server sieht nur Chiffrat, also **keine Serversuche**. Suche **lokal im Client** über entschlüsselten Verlauf, den das Gerät geladen hat (lokaler Index in IndexedDB) | Zweigleisig. Öffentliche Support-Räume serverseitig. Private Räume nur lokal; sage das deutlich. Lösungstext eines „gelösten" Threads (3.4) kann bewusst **als Klartext-Zusammenfassung** veröffentlicht werden, wenn der Thread aus einem privaten Raum in ein öffentliches Forum gehoben wird. |
| **Moderation** | Server sieht alles, löscht, sperrt, protokolliert | Server kann **entfernen** (Ereignis aus Verlauf verbergen), Mitglieder sperren und Rechte entziehen, **aber Inhalte nicht prüfen**. Moderator sieht nur, was er selbst entschlüsseln kann | Meldefunktion: Der Melder schickt die gemeldete Nachricht **entschlüsselt mit Beleg** an Moderatoren. Moderationsrechte funktionieren auf Ebene von Konto und Raum, unabhängig vom Inhalt. |
| **Bots** | Server liefert Ereignisse an Bots | Bot ist **ein Konto mit eigenem Geräteschlüssel**; ein Raum muss ihn als Mitglied aufnehmen. Er sieht dann **alles im Raum**, ab Aufnahme | Bots in Ende-zu-Ende-Räumen sind sichtbare Mitglieder (Oberfläche zeigt „Bot kann mitlesen"). **Webhooks** (Git) schreiben nur in **öffentliche** oder ausdrücklich dafür freigegebene Räume im Transportmodus, weil sie keine Schlüssel haben. |
| **Aufzeichnung** | SFU-seitiger Aufzeichnungsdienst (LiveKit Egress) möglich | **Nicht serverseitig möglich.** Zwei Wege: (a) ein Teilnehmer nimmt lokal auf, (b) ein **Aufzeichnungs-Bot** tritt als sichtbarer Teilnehmer bei und bekommt Schlüssel | Aufzeichnung ist **immer sichtbar** (Aufnahmeanzeige für alle) und braucht **Zustimmung aller** (Mumble zeigt dafür das Merkmal `recording` im Benutzerzustand, 4.4). Aufnahme-Bot erst nach M4, **O**. |
| **Link-Vorschau, Commit-Karten** | Server holt Seite | Server kann nicht lesen, **Client** erzeugt die Vorschau (verrät dem Zielserver die IP des Nutzers) | Vorschau im Client, **abschaltbar**, Voreinstellung aus in Ende-zu-Ende-Räumen. |

### 6.4 Berechtigungsmodell

**Bausteine [VORSCHLAG, angelehnt an Mumble und Stoat, 4.4/4.5]:**

| Baustein | Inhalt |
|---|---|
| Community | Gehört zu einem Server; hat Besitzer, Mitglieder, Rollen, Kategorien, Räume |
| Raum | Typ: Text, Forum, Sprache, Thread (Unterraum); Modus: öffentlich in Community / privat mit eigener Mitgliederliste |
| Mitgliedschaft | Datensatz (Community, Benutzer, Rollenliste); Gegenindex „in welchen Communities bin ich" |
| Rolle | Name, Rangzahl, Rechte-Maske |
| Override | Pro Raum und Rolle (und pro Benutzer): erlauben / verbieten / erben |
| Raummitgliedschaft | **Nur bei privaten Räumen**: explizite Liste, geht **vor** Rollen |

**Rechte (Auswahl, jeweils eigenes Bit):** `view`, `read_history`, `send`, `attach`, `mention_all`, `manage_messages`, `create_thread`, `close_thread`, `connect_voice`, `speak`, `video`, `screenshare`, `whisper`, `move_members`, `mute_members`, `edit_doc`, `record`, `start_assist_request`, `manage_roles`, `kick`, `ban`, `view_audit`.

**Berechnung (Reihenfolge):**
1. Besitzer: alles (außer das, was **nie** ohne Nutzerzustimmung geht, siehe unten).
2. Privater Raum und nicht in Raumliste: **nichts**.
3. Community-Standardrecht, dann Raum-Standard-Override, dann Overrides der Rollen des Mitglieds **in Rangfolge**, dann Override für den Benutzer.
4. Gastkonten: nur Rechte aus dem Einladungstoken, mit Ablauf.

**Rechte, die kein Rolle und kein Besitzer erteilen kann (harte Grenze):**
- Fernsteuerung eines Desktops, Zugriff auf Zwischenablage, Dateizugriff: **nur** durch lokale Bestätigung des Gerätebesitzers (6.5). `start_assist_request` erlaubt nur, *eine Anfrage zu stellen*.
- Lesen von Ende-zu-Ende-Inhalten: nur mit Schlüssel.

**Umsetzung:**
- Eine Funktion `can()` (N3, 5.7), der Server berechnet das Ergebnis und **liefert dem Client fertige Antworten** („darfst du hier sprechen?").
- **Medien-Rechte werden in LiveKit-Token übersetzt** (`can_publish`, `can_subscribe`), genau wie in Stoat (4.5). Ändert sich ein Recht während des Anrufs, ruft der App-Server die Teilnehmerverwaltung von LiveKit auf und aktualisiert die Rechte sofort; das Token alleine genügt nicht, weil es für Minuten gültig bleibt.
- **Testwerkzeug:** Seite „Was darf diese Person hier?" für Admins, mit Erklärung, welche Regel gewirkt hat. Rechtefehler sind die häufigste Fehlerquelle bei Rollenmodellen.

Rollen gelten **nur auf dem Server, auf dem sie vergeben wurden** (5.5). Ein Konto, das auf mehreren Servern existiert (M7), hat auf jedem Server eigene, unabhängig vergebene Rollen. Rollen **wandern nicht** zwischen Servern; es gibt ja keine Verbindung zwischen ihnen.

### 6.5 Wie funktioniert eine private Fernhilfesitzung?

**Beteiligte:** *Gastgeber* (teilt den Desktop, Gerät mit Helfer), *Helfer* (sieht und steuert), *App-Server* (Vermittler für Signalisierung), *TURN* (Relay, sieht nur Chiffrat).

**Ablauf mit Zuständen:**

```
 [Anfrage] ──► [wartet auf lokale Bestätigung] ──► [aktiv: nur Ansicht] ──► [aktiv: +Steuerung] ──► [beendet, sichtbar]
     │                    │ Ablehnung/Zeitablauf            │ Widerruf             │ Widerruf/Verbindungsverlust/Ablauf
     ▼                    ▼                                 ▼                      ▼
  abgelehnt           abgelehnt                       beendet (sichtbar)      beendet (sichtbar)
```

1. **Anfrage.** Helfer klickt im Thread oder Sprachraum „Fernhilfe anfragen" (Recht `start_assist_request`). Der Server zeigt dem Gastgeber eine Karte: *Wer fragt an, welche Fähigkeiten, wie lange.* Das ist **nur eine Nachricht**, keine Verbindung.
2. **Lokale Bestätigung.** Die Bestätigung erfolgt **im Helferprogramm auf dem Gastgeber-Gerät**, nicht im Browser und nicht auf dem Server. Der Dialog erscheint auf einem geschützten Bildschirmbereich und zeigt: Name des Helfers, Server, Fähigkeiten einzeln zum Ankreuzen, Dauer (Voreinstellung 30 Minuten, höchstens 2 Stunden). Eine Remote-Aktion kann diesen Dialog **nicht** bestätigen. Dieses Prinzip entspricht dem Klick-Modus der Freigabe bei RustDesk (4.8), aber **ohne Dauerfreigabe**.
3. **Fähigkeiten einzeln.** Jede ist ein eigener Schalter und ein eigener Kanal:
   - *Ansicht* (Bild; Voreinstellung an).
   - *Maus und Tastatur* (Voreinstellung **aus**).
   - *Zwischenablage* (Voreinstellung aus; Richtung wählbar: nur Gastgeber → Helfer, nur Helfer → Gastgeber).
   - *Dateitransfer* (Voreinstellung aus; je Datei eine Bestätigung).
   Der Helfer kann Fähigkeiten **nachfordern**. Jede Nachforderung braucht einen **neuen** lokalen Klick.
4. **Verbindungsaufbau.** Der Helfer erhält ein **Fähigkeits-Token** (N5) nur für diese Sitzung, mit den bestätigten Fähigkeiten. Die beiden Geräte tauschen über den Server Signalisierung aus und handeln einen **sitzungsbezogenen Schlüssel** aus. Die Verbindung läuft direkt oder über TURN. **Der Medienserver sieht kein Bild** (kein SFU-Weg, 5.3).
5. **Laufende Sitzung.** Der Helfer-Prozess zeigt **dauerhaft** einen Rahmen um den Bildschirm und ein Symbol in der Taskleiste: „Fernhilfe aktiv mit Name, Steuerung: ja/nein". Der Gastgeber sieht den Mauszeiger des Helfers.
6. **Sofortiger lokaler Widerruf.** Eine feste Taste (Voreinstellung `Strg+Alt+Esc` o. ä., konfigurierbar) und ein Schalter im Tray beenden **alles**; die Prüfung geschieht im Helfer des Gastgebers: Eingabeinjektion stoppt, **bevor** irgendetwas über das Netz gesendet wird. Zielwert: unter 1 s. Zusätzlich kann der Gastgeber nur *Steuerung* entziehen und die Ansicht behalten.
7. **Ablauf und Abbruch.** Die Sitzung endet automatisch
   - nach der bestätigten Dauer,
   - bei **Verbindungsverlust länger als 10 s** (Herzschlag fällt aus; Steuerung stoppt sofort, nicht erst nach Zeitüberschreitung),
   - wenn der Gastgeber den Rechner sperrt oder abmeldet (Windows-Sitzungswechsel),
   - wenn der Helfer die Anwendung schließt.
   Bei Verbindungsverlust gibt es **kein automatisches Wiederverbinden mit gleicher Zustimmung** (anders als RustDesk bei Wiederverbindung, 4.8).
8. **Sichtbares Sitzungsende.** Beide Seiten sehen „Fernhilfe beendet: Grund, Dauer, welche Fähigkeiten genutzt wurden". In den **Thread** wird eine Systemnachricht geschrieben („Fernhilfe 14:02–14:19, Ansicht und Steuerung"), **ohne Inhalte**.
9. **Jede neue Sitzung braucht eine neue Zustimmung.** Das Fähigkeits-Token ist einmalig (an `session_id` gebunden) und nach Ende ungültig. Es gibt **keine** „Vertrauenswürdige Helfer"-Liste in Version 1.

**Rollen und Fernhilfe:**
- Rollen (auch Admin, Besitzer, Moderator) geben **nur** das Recht zu *fragen*. Die Bestätigung ist immer lokal. Es gibt **keinen** Befehl auf dem Server, der eine Sitzung ohne den Dialog startet.
- Der Helfer-Prozess **verwirft** Sitzungsanfragen, deren Token nicht vom *eigenen* Server des Gastgeber-Kontos signiert sind.
- **Begründung:** Wer Admin eines Servers ist, soll nicht automatisch auf den Rechnern der Mitglieder mitlesen können.

**Gemeinsamer Codeeditor ohne Desktopzugriff:**
- Der Editor (M5, Yjs, 4.7) läuft rein im Browser über unseren Server (und das Editor-Token, N5). Er braucht weder Helfer noch Bildschirmfreigabe. Er ist **die empfohlene erste Hilfe** und der Normalfall.
- Fernhilfe kommt erst, wenn es um **etwas geht, das im Editor nicht abbildbar ist** (IDE-Einstellungen, Terminal, Debugger).

**Technische Missbrauchsfälle, die der Entwurf beachten muss (Prüfpunkte für M6):**
- **Eingabeverfälschung durch Gastgeber** gegen den Helfer: nicht relevant (der Helfer kann nur senden).
- **Bildschirminhalt bei Passworteingabe:** Der Helfer soll Fenster von Passwortmanagern und Anmeldedialogen nach Möglichkeit **ausblenden** (Plattformfunktionen; **[OFFEN]**, Windows UAC-Dialoge sind aus Sicherheitsgründen für Fernhilfe oft nicht sichtbar).
- **Wayland:** Eingaben nur über Portal mit eigener Bestätigung des Desktops (3.7). Auf Systemen ohne Unterstützung: **Fernsteuerung nicht anbieten** statt unsicher nachzubauen.
- **Clickjacking:** Der Bestätigungsdialog muss vom Betriebssystem als Dialog des Helfer-Prozesses erkennbar sein (signierte Binärdatei) und darf nicht von der Fernsteuerung verdeckt oder bedient werden.
## 7. Roadmap mit Abnahmekriterien

Jeder Meilenstein ist einzeln abnehmbar und lieferbar. Zeitangaben sind grobe Schätzungen für **eine Person in Teilzeit-Vollzeit-Mischung** (Annahme A4) und sind **nicht belegt**. Sie dienen nur dem Größenvergleich.

| M | Ergebnis | Schätzung | Abnahme (Kurzfassung) |
|---|---|---|---|
| M1 | Einladung → Text → privates 1:1-Gespräch im Browser | 8–10 Wochen | Tests T1–T18 in Abschnitt 8.5 |
| M2 | Ende-zu-Ende für DMs/private Räume, Geräteverifizierung, Wiederherstellung | 8–12 Wochen | **E1** (unten) plus Verifizierungs- und Wiederherstellungstest |
| M3 | Sprachkanäle, Gruppenanruf, Kamera, Push-to-Talk im Tab, Web Push, SFrame | 6–8 Wochen | **E2** (unten), Lasttest 8 Teilnehmer |
| M4 | Bildschirmfreigabe, Markierung, Thread→Sprachraum, „gelöst", Git-Verweise, Suche, Moderation, Bots, Webhooks | 8–10 Wochen | Support-Fluss Schritte 1–4 und 6–7 aus 3.5 |
| M5 | Gemeinsamer Editor (Yjs) mit Cursorn, Momentaufnahmen | 4–6 Wochen | Test 3.5 „Editor" plus Zugriffstest ohne Recht |
| M6 | Desktop-Client (Electron) und Fernhilfe-Helfer, globale Hotkeys | 10–14 Wochen | **E3** (unten) plus Wayland-/macOS-Rechtetests |
| M7 | Mehrere Serverkonten im Client, gemeinsamer Posteingang, Kontaktliste über alle Server | 4–5 Wochen | Test 3.2 „mehrere Server" plus Ausfall eines Servers, Posteingangs- und Kontakttest (3.8) |
| M8 | Serververzeichnis (Telefonbuch), Variante **[OFFEN]** | Schätzung offen, abhängig von der Variante | **Abnahme M8 (Vorschlag, unten)** |
| M9 | Eigene Daten exportieren, Sicherung/Wiederherstellung des eigenen Servers, Mobil (PWA, dann Capacitor) | 6–10 Wochen (ohne Kontoumzug/Server-Ausfallsicherung, die entfallen) | Exporttest, T13 (Sicherung/Wiederherstellung), Mobil-Anruftest |
| M10 | Direktnachrichten zwischen Servern (nur DMs) **[EINGEPLANT]** | offen | Abnahme M10 (Vorschlag, 3.8) |
| **Erweiterungsmodule** | Eigenes Programm je Modul (Weg A), Karten (Stufe 1), danach iframe-Panels (Stufe 2) | Größe **offen** | nach M4, siehe 3.9 |

Reihenfolge begründet: M2 (Schlüssel) steht vor M3 (Medien), weil SFrame keine eigene Schlüsselverwaltung hat (4.11). M5 (Editor) steht vor M6 (Helfer), weil der Editor den größten Teil der Hilfefälle ohne Desktopzugriff löst. M7 steht vor M8, weil der Mehrkonten-Client die Voraussetzung ist, um im Client überhaupt mehrere Server anzuzeigen und auszuwählen.

**Abnahme M8 (Vorschlag, da Variante offen):** Server A veröffentlicht sein signiertes Selbstzeugnis, Server B
nicht. Eine im Client abonnierte Serverliste zeigt A mit gültiger Signatur, B nicht. A ändert seine Beschreibung
→ binnen 1 h in der Liste sichtbar. A schaltet die Veröffentlichung ab → binnen 1 h aus der Liste verschwunden.
Ein gefälschtes Profil (falsche Signatur) wird abgewiesen. Beitritt aus dem Verzeichnis führt zum normalen
Einladungs- oder Registrierungsweg von A, ohne dass Nutzerdaten zwischen A und der Liste fließen.

### 7.1 Reihenfolge der Clients **[VORSCHLAG]**

| Reihenfolge | Client | Begründung |
|---|---|---|
| 1 | **Web (Desktopbrowser)** | **[ENTSCHIEDEN]**. Keine Installation, ein Code-Stand für alle Betriebssysteme. |
| 2 | **Windows** (Electron) | Größte Nutzergruppe unter Gaming-/Coding-Communities; Helfer für Eingaben ist hier am besten machbar (stabile Eingabeschnittstellen). |
| 3 | **Linux** (Electron, AppImage/Flatpak) | Ein großer Teil der Coding-Community nutzt Linux. Wayland-Fernsteuerung ist das größte technische Risiko (3.7), daher **nach** Windows, aber vor macOS, weil die Zielgruppe es verlangt. |
| 4 | **macOS** (Electron) | Zusätzliche Systemrechte (Bildschirmaufnahme, Bedienungshilfen) und die Notwendigkeit eines Apple-Entwicklerkontos **[WISSEN]** für signierte Programme. |
| 5 | **Android** (PWA, dann Capacitor-Hülle) | Push und Anrufklingeln im Hintergrund erfordern native Hülle. Kein Bildschirm-Teilen im Browser (3.7). Android erlaubt Dienste im Hintergrund eher als iOS. |
| 6 | **iPhone** (PWA, dann Capacitor-Hülle) | Strengste Einschränkungen bei Hintergrundbetrieb und Medienschlüsseln, Apple-Entwicklerkonto nötig. Klingeln bei eingehenden Anrufen verlangt auf iOS die Anbindung an die Anruf-Oberfläche des Systems (CallKit) **[WISSEN]**. |

Alternative, falls die Zielgruppe überwiegend mobil ist **[OFFEN]**: Android vor Linux ziehen.

Die Desktop-Clients sind **dieselbe Weboberfläche in einer Hülle** (Electron) plus nativer Zusatz (Hotkeys, Helfer, Schlüsselbund). Dadurch ist Aufwand **pro Plattform** klein, es bleiben Signierung, Aktualisierung und Test.

### 7.2 Die drei Ende-zu-Ende-Prüfungen

#### E1 · Zwei Browser tauschen verschlüsselte Nachrichten aus (M2)

*Voraussetzung:* M2 fertig; zwei Konten, zwei Browserprofile (A, B), Testserver mit Datenbankzugriff für den Prüfer.

1. A und B verifizieren sich gegenseitig (Sicherheitsnummer vergleichen).
2. A erstellt einen privaten Raum im Modus Ende-zu-Ende, lädt B ein, B tritt bei.
3. A sendet „geheimer Text 4711". B sieht ihn innerhalb von 2 s.
4. **Datenbankprüfung:** In der Tabelle der Ereignisse steht für diese Nachricht `enc` gesetzt, der Text „geheimer Text 4711" **kommt in keiner Spalte, keinem Log und keinem Blob** vor (Suche über Dump).
5. A hängt eine Datei mit dem Inhalt „GEHEIMDATEI" an. B lädt sie herunter und öffnet sie. Der Blob-Store enthält die Zeichenfolge nicht.
6. A fügt ein drittes Gerät A2 hinzu (QR). A2 liest Nachrichten ab Beitritt. B sieht „neues Gerät von A" und wird zur Bestätigung aufgefordert.
7. A widerruft A2. A sendet eine weitere Nachricht. A2 kann sie **nicht** entschlüsseln.
8. Negativtests: Ein Dritter (C), Mitglied der Community, aber nicht des Raums, bekommt HTTP 403. Ein manipuliertes Ereignis (Byte im Chiffrat verändert) wird von B abgelehnt und markiert.
9. Wiederherstellung: A löscht alle Geräte-Daten, meldet sich neu an, gibt den Wiederherstellungsschlüssel ein und sieht den Verlauf wieder. Ohne Schlüssel sieht sie ihn nicht.

*Fertig, wenn:* alle neun Schritte bestehen und die Datenbankprüfung automatisiert im Testlauf steckt.

#### E2 · Zwei Teilnehmer sprechen aus getrennten Netzen (M1 für 1:1 Basistest, M3 für Kanäle und Verschlüsselung)

*Voraussetzung:* Server mit öffentlicher IP **aus der Konfiguration des Betreibers**, LiveKit mit TURN auf UDP und TCP/443; zwei **echte, getrennte Netze** (z. B. Heimnetz und Mobilfunk-Hotspot), nicht zwei Browser im selben LAN.

1. A (Heimnetz) und B (Mobilfunk) melden sich an. A ruft B an. B nimmt an.
2. Beide hören sich. Messung: Anrufaufbau unter 3 s nach „Annehmen", Laufzeit Mund zu Ohr unter 400 ms (Schätzwert über Pegeltest mit Klick-Signal; Grenze **[WISSEN]**: unter 400 ms gilt als gut verständlich).
3. **Verbindungsart prüfen:** Die Anwendung zeigt die gewählte Route (direkt, UDP-Relay, TCP-Relay) aus den WebRTC-Statistiken. Nachweis, dass der Verkehr über die SFU lief, im Server-Log.
4. **Firewall-Test:** B im Netz, das UDP blockiert (Testregel `iptables`/Router): Anruf klappt über TCP/443. Zeitrahmen unter 8 s Aufbau.
5. **Wechsel des Netzes** während des Anrufs (B wechselt WLAN → Mobilfunk): Gespräch setzt innerhalb von 10 s fort, ohne manuelles Eingreifen.
6. Auflegen: Server beendet den LiveKit-Raum, kein Teilnehmer bleibt hängen (Prüfung `list rooms` leer).
7. In M3 zusätzlich mit Ende-zu-Ende (SFrame): Ein Mitschnitt des Netzverkehrs **am Server** enthält keine entschlüsselbaren Audiodaten (Test: SFU-Pufferausgabe → Mustervergleich mit bekanntem Testton; Erwartung: nicht erkennbar). Verlässt ein dritter Teilnehmer den Raum, wechselt der Schlüssel innerhalb von 2 s.

*Fertig, wenn:* Schritte 1–6 für M1 und 1–7 für M3 bestehen, getestet an **zwei verschiedenen** Tageszeiten und Netzen.

#### E3 · Ein Widerruf beendet die Fernsteuerung sofort (M6)

*Voraussetzung:* Desktop-Client mit Helfer auf Gastgeber-Rechner G (je Windows, Linux X11, macOS), Browser oder Client auf Helfer-Rechner H, **getrennte Netze**.

1. H fragt Fernhilfe an. Auf G erscheint der lokale Dialog. **Test:** Ohne Klick auf G passiert nichts, auch nicht nach 5 Minuten (Zeitablauf der Anfrage nach 2 Minuten → „abgelehnt").
2. G bestätigt nur „Ansicht". H sieht den Bildschirm. Mausbewegung von H bewirkt **nichts** auf G.
3. H fordert „Steuerung" nach. Ohne neuen Klick auf G: nichts.
4. G bestätigt Steuerung. H bewegt die Maus und tippt „Hallo" in ein Textfeld auf G; es erscheint.
5. G löst die Notfalltaste aus. **Messung:** Zeit von Tastendruck bis zur letzten ausgeführten Eingabe unter 1 s; danach bleibt der Zeiger von H wirkungslos. Prüfung mit Skript auf H, das 50 Mal pro Sekunde klickt: **Anzahl Klicks nach Widerruf = 0** (gemessen auf G durch Eingabe-Protokoll).
6. Beide Seiten zeigen „Fernhilfe beendet: Grund lokal beendet". Im Thread steht die Systemnachricht.
7. **Verbindungsverlust:** Steuerung wieder bestätigen, dann Netzwerk von H trennen. Steuerung endet innerhalb von 10 s, **ohne** dass die Verbindung zurückkommt; nach Wiederkehr ist die Sitzung **nicht** automatisch wieder aktiv (neue Zustimmung nötig).
8. **Ablauf:** Dauer auf 2 Minuten gesetzt: Nach Ablauf endet alles ohne Eingriff.
9. **Rolle verleiht nichts:** H ist Besitzer der Community und Admin. Test wiederholt ohne Klick auf G: **keine** Verbindung. Ein Token, das nicht vom eigenen Server des Gastgeber-Kontos signiert ist: Anfrage wird vom Helfer verworfen (falsche Signatur).
10. **Neue Sitzung, neue Zustimmung:** Nach Schritt 6 kann H dieselbe Sitzungskennung nicht wiederverwenden.
11. **Zwischenablage und Dateien** sind getrennt: Bei bestätigter Steuerung ohne Zwischenablage ändert Kopieren auf H nichts auf G.

*Fertig, wenn:* alle Schritte auf Windows und Linux-X11 bestehen; macOS und Wayland dokumentiert bestanden **oder** Fernsteuerung dort dokumentiert nicht angeboten (3.7).

Der frühere Test E4 (Abgleich zweier Server nach Unterbrechung) **entfällt**: Es gibt keine Föderation und
damit keinen Server-zu-Server-Abgleich mehr (ADR 0013). Das Abnahmekriterium für M8 steht stattdessen in
Abschnitt 7.1 bei der Roadmap-Tabelle.

### 7.3 Frühe Wege zur Absicherung der Risiken

| Risiko | Wann klären | Wie |
|---|---|---|
| Browser-Verschlüsselung der Medienrahmen auf Safari | vor M2 | Zwei-Wochen-Machbarkeitstest (6.1) |
| Wayland-Eingaben | vor M6 | Eintägiger Test auf KDE und GNOME |
| Egress und CPU | M3 | Lasttest 8 Teilnehmer (5.3) |
| Tauri statt Electron | vor M6 | Eintägiger WebRTC-Test auf Linux |
| Feste Adressen im Code | **ab dem ersten Commit** | Prüfskript T16 in der Automatisierung (5.8) |
| Lizenz der Bibliotheken | **vor jeder Aufnahme** | Lizenzliste im Repository (`THIRD_PARTY.md`), geprüft in der Abnahme jedes Meilensteins |
## 8. Arbeitsauftrag für den ersten Entwicklungsmeilenstein (M1)

**Titel:** M1 „Erste Hilfe": Einladung → Textnachricht → privates Sprachgespräch im Desktopbrowser.

### 8.1 Umfang

**Enthalten:**
1. **Einladung und Konto:** Der Admin erzeugt einen Einladungslink (einmalig oder mit Zähler, Ablauf einstellbar). Registrierung nur mit gültiger Einladung. Anmeldung mit Benutzername und Passwort (Argon2id). Sitzungen mit widerrufbaren Token, Geräteliste.
2. **Community-Struktur:** Eine Community, Kategorien, Textkanäle, Rollen „Besitzer / Mitglied" (mehr Rollen erst später, aber die Tabelle für Rollen und Overrides ist angelegt), eine zentrale Funktion `can()` (N3).
3. **Nachrichten:** Senden, Verlauf mit Nachladen, Bearbeiten, Löschen (eigene), Erwähnungen, ungelesen-Zähler, Threads (Antworten in einem Thread, Zähler am Elternbeitrag), Codeblöcke mit Syntaxhervorhebung und Kopieren, einfache Diff-Darstellung.
4. **Direktnachrichten** zwischen zwei Mitgliedern.
5. **Anhänge:** Upload bis 25 MB, Auslieferung über kurzlebige Links, Blob-Store hinter Schnittstelle.
6. **Anwesenheit:** Online/Offline, flüchtig, nicht gespeichert.
7. **Privates 1:1-Gespräch** aus DM oder Mitgliederliste: Klingeln auf allen offenen Tabs des Angerufenen, Annehmen/Ablehnen, Stumm, Auflegen, Mikrofonauswahl. Medien über LiveKit mit TURN.
8. **Betrieb:** Docker-Compose-Aufbau (oder Systemd-Dateien) für Caddy, App-Server, PostgreSQL, LiveKit; Sicherung der Datenbank (täglich, Wiederherstellung getestet); Konfiguration **ausschließlich** über Konfigurationsdatei und Umgebungsvariablen (`config.example.*`, `.env.example`), siehe 5.8.
8a. **Betreiberneutralität (Pflicht, Abschnitt 5.8):** keine festen IP-Adressen oder Domains im Repository; `server_name` und `public_base_url` getrennt konfiguriert; Web-Client mit relativen Adressen und `GET /config`; Einladungslinks aus der Konfiguration; Startabbruch bei fehlenden Pflichtwerten; Geheimnisse nie im Repository.
9. **Sichtbarer Hinweis** „nicht Ende-zu-Ende verschlüsselt" in jedem Raum und im Anruf.

**Ausdrücklich nicht enthalten:** Ende-zu-Ende-Verschlüsselung, Kamera, Bildschirmfreigabe, Gruppenanrufe, dauerhafte Sprachkanäle, Push-to-Talk, Suche, Foren/Tags, „gelöst", Bots, Webhooks, Editor, Desktop-Client, Föderation, Mobil.

### 8.2 Festgelegte Schnittstellen (aus 5.7, unverändert zu implementieren)

- **N1 Kennungen:** `@name:domain`, `!zufall:domain`, `device_id`, `event_id = Hash` (`domain` ist der konfigurierte `server_name`, nie ein eingebauter Wert; Abschnitt 5.8).
- **N2 Ereignis-Hülle** mit allen Feldern aus 5.7 (`enc` ist in M1 immer „klar", `sig` und `prev_hash` werden bereits geschrieben, `seq` pro Raum lückenlos).
- **N3 `can()`** als einzige Rechtefunktion; Medien-Token entstehen nur über sie.
- **N4 Echtzeit-Kanal:** ein WebSocket mit versionierten Nachrichtentypen, Fortsetzungsposition, Bestätigungen.
- **N5 Fähigkeits-Token** für `media.join` (Gültigkeit 5 Minuten, ein Raum, Rechte Senden/Empfangen Audio).
- **N6 Medien-Sitzung** als eigener Typ mit `session_id`, auch wenn M1 nur den Typ „Direktanruf" kennt.
- Schnittstellenbeschreibung als **offenes Schema** (JSON-Schema oder OpenAPI) im Repository, versioniert.

### 8.3 Voraussetzungen (vor Beginn zu klären oder anzunehmen)

| Nr. | Voraussetzung | Voreinstellung bei Schweigen |
|---|---|---|
| V1 | VPS bereitgestellt: mindestens 2 vCPU, 4 GB RAM, öffentliche IPv4, Ports 80/443 TCP, 443 UDP/TCP und 7881 für LiveKit sowie ein UDP-Bereich für Medien offen | 4 vCPU / 8 GB (A1) |
| V2 | **Für die Entwicklung keine echte Domain nötig.** Tests laufen mit reservierten Namen (`*.example.org`, `*.invalid`) und lokalen Testinstanzen. Eine echte Domain mit DNS-Einträgen braucht nur der Betreiber beim späteren Betrieb, und sie steht nur in dessen `.env`. | keine Domain im Repository |
| V3 | Sprache und Datenbank bestätigt | Go und PostgreSQL (1.3) |
| V4 | Lizenz für eigenen Code festgelegt | AGPL-3.0-or-later |
| V5 | Projektname festgelegt (nur Bezeichner, keine Adresse) | Arbeitstitel `shipit-connect` (seit 2026-12-06: Name **OpenSpeakeasy**) |
| V6 | Zwei getrennte Netze für den Sprachtest | Heimnetz und Mobilfunk-Hotspot |
| V7 | E-Mail-Versand | **nicht** nötig in M1 (Einladung per Link, Passwortzurücksetzen durch Admin) |

### 8.4 Erwartetes Ergebnis

- Git-Repository mit Server, Web-Client, Betriebsdateien, Schema und `THIRD_PARTY.md` (jede Abhängigkeit mit Zweck und Lizenz), **frei von festen Adressen** (T16) und `.gitignore` für `.env`, Schlüssel und Daten.
- Eine laufende Instanz auf dem VPS (nur nach deiner ausdrücklichen Freigabe in einem eigenen Folgeauftrag, **nicht** Teil des Planungslaufs). Ihre Adresse steht nur in der `.env` auf dem VPS.
- Kurzes Handbuch: Einrichtung, Sicherung/Wiederherstellung, Einladungen, bekannte Grenzen.
- Testbericht mit den Ergebnissen aus 8.5.

### 8.5 Tests, aus denen sich „fertig" ergibt

| Nr. | Test | Bestanden, wenn |
|---|---|---|
| T1 | Registrierung nur mit Einladung | Ohne Token HTTP 403, mit abgelaufenem 410, mit verbrauchtem 410, mit gültigem 201; Zähler sinkt |
| T2 | Anmeldung und Sitzungen | Falsches Passwort scheitert, nach 10 Fehlversuchen in 10 Minuten Sperre pro Konto und IP; Widerruf eines Geräts macht dessen Token sofort ungültig |
| T3 | Rechte | Ein Nicht-Mitglied erhält für jeden Endpunkt HTTP 403 (automatisierte Liste aller Endpunkte, **jeder** Endpunkt muss in der Testliste stehen, sonst bricht der Test) |
| T4 | Nachrichten zwischen zwei Browsern | A sendet, B sieht innerhalb von 1 s; Neuladen zeigt den Verlauf; `seq` lückenlos |
| T5 | Bearbeiten und Löschen | Fremde Nachrichten sind nicht änderbar (403); Löschung verschwindet bei beiden |
| T6 | Threads | Antwort erscheint nur im Thread, Zähler am Elternbeitrag stimmt bei zwei Browsern |
| T7 | Codeblock und Diff | Block mit Sprache hervorgehoben, Kopieren liefert exakt den Quelltext (Zeilenumbrüche, Tabs); Diff färbt `+` und `−`; Script-Einschleusung im Text (`<script>`) wird als Text gezeigt (XSS-Test) |
| T8 | Anhang | 25 MB lädt, 26 MB wird abgelehnt; Link nach 5 Minuten ungültig; Nicht-Mitglied erhält 403 |
| T9 | Anwesenheit | Hartes Schließen des Tabs: Status „offline" bei anderen nach höchstens 15 s |
| T10 | Direktanruf aus getrennten Netzen | E2-Schritte 1–6 aus 7.2 bestehen |
| T11 | Klingeln auf mehreren Tabs | B hat zwei Tabs offen; beide klingeln; Annehmen in einem beendet das Klingeln im anderen innerhalb von 1 s |
| T12 | Idempotenz | Dieselbe Nachricht (gleiche `txn_id`) fünfmal gesendet erzeugt genau ein Ereignis; Abbruch der Verbindung während des Sendens führt nach Wiederverbindung zu genau einer Nachricht |
| T13 | Betrieb | Datenbankwiederherstellung aus Sicherung auf frischer Instanz liefert denselben Verlauf; Neustart aller Dienste ohne Datenverlust |
| T14 | Hinweis | „nicht Ende-zu-Ende verschlüsselt" ist in Raum und Anruf sichtbar (Oberflächentest) |
| T15 | Abhängigkeiten | `THIRD_PARTY.md` enthält jede Abhängigkeit aus Lockdateien mit Lizenz; Werkzeug prüft Abweichungen |
| T16 | **Keine festen Adressen** | Ein Prüfskript durchsucht alle versionierten Dateien (Quellcode, Betriebsdateien, Client-Build) nach IPv4-/IPv6-Adressen, Domainnamen und URLs mit Host. Treffer nur in Tests und Dokumentation und nur für reservierte Namen (`example.org`, `*.invalid`, Dokumentationsadressen) oder in einer kleinen, einzeln begründeten Ausnahmeliste. Jeder andere Treffer lässt den Lauf scheitern. Das Skript läuft in der Automatisierung bei jedem Commit. Gegenprobe: Ein absichtlich eingefügtes `http://203.0.113.5` im Quellcode wird gefunden. |
| T17 | **Zwei Server, ein Build** | Dieselbe Programmversion (gleiche Prüfsumme des Builds) läuft als zwei getrennte Instanzen mit zwei Konfigurationen (`server_name` A und B, eigene Datenbank, eigene Ports) nebeneinander. Beide liefern ihre eigenen Kennungen und Einladungslinks, ohne dass der Code geändert oder neu gebaut wird. Instanz A kennt keine Daten von B. |
| T18 | **Pflichtwerte** | Start ohne `server_name` oder `public_base_url` bricht mit klarer Fehlermeldung ab. Änderung des `server_name` nach dem ersten Start wird verweigert. Der Client-Build enthält keine Serveradresse (Prüfung per Textsuche im Build). |

Zusätzlich bei jeder Abnahme: Test- und Sicherheitsprüfung durch einen zweiten, unabhängigen Prüfer (Review nach Skill `code-review` und `security-audit`).

### 8.6 Vorgeschlagene Arbeitsteilung

1. Schema und Kennungen (N1, N2, N4) festschreiben, reviewen. Konfigurationsmodell (5.8) und Prüfskript T16 **zuerst** anlegen, damit nie eine feste Adresse hineinkommt.
2. Server-Kern: Konten, Einladungen, `can()`, Ereignisablage mit `seq`, Echtzeit-Kanal.
3. Web-Client: Anmeldung, Kanäle, Verlauf, Threads, Codeblöcke.
4. Anhänge und Anwesenheit.
5. LiveKit-Anbindung: Token, Klingeln, Anruf-Oberfläche.
6. Betrieb: Compose, Sicherung, Tests T10 und T13 am VPS.
7. Abnahme T1–T18, Fehlerbehebung, Handbuch.
## 9. Verbleibende offene Entscheidungen

Nur Fragen, deren Antwort den Plan ändert. Jede mit Voreinstellung und Grund.

| Nr. | Frage | Voreinstellung | Was sich bei anderer Antwort ändert |
|---|---|---|---|
| O1 | **VPS-Leistung und Traffic:** Wie viele vCPU, RAM, Bandbreite, Trafficgrenze? | 4 vCPU / 8 GB / 1 Gbit/s / 10 TB (A1) | Unter 1 TB Traffic: Video und Konferenz einschränken (5.3). Unter 2 vCPU: LiveKit auf eigenen Server. |
| O2 | **Erwartete Nutzerzahl und Videoanteil** | 50–200 Nutzer, 15 gleichzeitig im Sprachraum | Über 500 Nutzer: früher mehrere Medienserver und ein größerer Server (Datenbank-Replikation für den eigenen Server, keine Server-zu-Server-Replikation); ändert die Reihenfolge M3 vs. M8. |
| O3 | **Server-Sprache** | Go | Rust: länger bis M1, dafür ein Werkzeug für Server und Helfer. TypeScript: schnellerer Start, dafür zwei Sprachwelten für Helfer. |
| O4 | **Lizenz des eigenen Codes** | AGPL-3.0-or-later (Server, Apps), Apache-2.0 (Schemata, Bot-SDK) | MIT/Apache für alles: erlaubt geschlossene Forks, erleichtert Unternehmen. Eine AGPL-Abhängigkeit (z. B. Matrix-Dart-SDK) wäre dann ausgeschlossen. |
| O5 | **Standard für Gruppenverschlüsselung** | MLS (RFC 9420) über gepflegte Bibliothek | Megolm-artig über Matrix-Crypto-Bibliothek: schneller fertig, aber an Matrix-Formate gebunden. Entscheidung nach dem Machbarkeitstest vor M2. **Entschieden 07.12.2026, [ADR 0016](../adr/0016-gruppenverschluesselung-mls.md)** (MLS mit `ts-mls` 2.0.0; externes Audit ist Bedingung, bevor fremde Betreiber E2E produktiv nutzen). |
| O6 | **Fernhilfe: eigener Helfer oder bestehender Dienst (RustDesk)** | eigener schlanker Helfer (4.8) | RustDesk-Anbindung: weniger Aufwand in M6, aber Rechte und Zustimmung pro Sitzung nicht durch uns steuerbar. |
| O7 | **Eigene Daten exportieren:** welches Format? | Zurückgestellt auf M9; Export als Datei (eigene Nachrichten, Konto- und Profildaten), Voreinstellung: kein automatisches Übernehmen durch einen neuen Server | Format früh festlegen: ändert N2 (Ereignis-Hülle) nicht, nur das Exportwerkzeug. |
| O8 | **Aufzeichnung** | Nur im Transportmodus, sichtbar und mit Zustimmung aller; nach M4 | Mit Ende-zu-Ende: Aufzeichnungs-Bot als sichtbarer Teilnehmer (zusätzlicher Aufwand). |
| O9 | **Gäste ohne Konto** | Nur für einzelne Threads, mit Ablauf 24 h, ab M4 | Wenn Support für Fremde zentral: schon in M1 (verändert das Konto-Modell). |
| O10 | **Desktop-Hülle Electron oder Tauri** | Electron | Tauri: kleinere Programme, aber WebRTC-Verhalten auf Linux vorab testen. |
| O11 | **Zielgruppe mobil?** | Android nach Linux, iPhone zuletzt | Überwiegend mobil: PWA mit Push früher, Reihenfolge der Clients ändert sich. |
| O12 | **Projektname** (die Domain entfällt als Projektentscheidung, siehe 5.8) | Arbeitstitel `shipit-connect` (seit 2026-12-06: Name **OpenSpeakeasy**) | Nur Bezeichner. Jeder Betreiber wählt seine eigene Domain beim Betrieb; sie steht nur in seiner Konfiguration. Wichtig für den Betreiber: Der `server_name` ist nach dem ersten Start fest. |
| O13 | **Ausnahmen von der Adressregel** (5.8): Reservierte Testnamen und Loopback in Tests, Loopback in der Entwicklungskonfiguration | wie in 5.8 beschrieben | Strenger (auch Tests ohne Loopback): aufwendigere Testumgebung. Lockerer: erhöht das Risiko, dass feste Werte in den Anwendungscode wandern. |
| O14 | **Serververzeichnis (M8):** welche Variante? | **[OFFEN]**, Vorschlag: abonnierbare Serverlisten wie eMule (Abschnitt 3.8), kein eingebautes Verzeichnis | Server-weitergibt-Server (optional, später) oder ein zentraler Verzeichnisdienst wären Alternativen; Letzteres ein Sonderserver, der der Adressregel widerspricht. |

**Entschieden am 2026-12-05 (Voreinstellungen bestätigt):**

| Nr. | Entscheidung |
|---|---|
| O1 | Annahme VPS 4 vCPU / 8 GB / 1 Gbit/s / 10 TB gilt als Planungsgrundlage. Das ist eine Annahme, kein Messwert; sie wird vor dem ersten Betrieb mit den echten Werten des Betreibers abgeglichen. |
| O3 | Server in **Go**, Datenbank **PostgreSQL**. |
| O4 | Eigener Code unter **AGPL-3.0-or-later**; Schemata und Bot-SDK unter **Apache-2.0**. |
| O13 | Ausnahmen von der Adressregel wie in Abschnitt 5.8: reservierte Testnamen und Loopback nur in Tests und Entwicklungskonfiguration. |

O12 (Projektname) ist entschieden: **OpenSpeakeasy** (2026-12-06; vorher Arbeitstitel `shipit-connect`). Alle übrigen Punkte behalten ihre Voreinstellung und werden an der genannten Stelle der Roadmap erneut geprüft.

## 10. Anhang

- Referenzklone und Lesepfade: `_work/refs/` (flach, nur lesen, löschbar).
- Nicht gelesen / nicht geprüft (siehe Abschnitt 0): Matrix-Server-Server-Spezifikation, WebRTC-Spezifikation, RFC 9420, W3C-Fassung von Screen Capture, RustDesk-Protokollfelder (`hbb_common`), Fluxer-Rechteberechnung, Lizenzen einzelner Bibliotheken (`livekit-client`, `server-sdk-go`, `y-protocols`, Editor-Anbindungen, `matrix-sdk-crypto-wasm`).
- Zeitschätzungen in Abschnitt 7 sind Größenordnungen ohne Messgrundlage.
