---
titel: Abnahmematrix Meilenstein M1 (T1 bis T18)
zielgruppe: Entwickler
stand: entwurf
seit: M1
---

# Abnahmematrix Meilenstein M1

> **Status: Entwurf** – M1 ist **nicht abgenommen**. Der unabhängige Review und zwei Tests aus echten Umgebungen (T10, T13) stehen aus, siehe „Offene Punkte".

Quelle der Anforderungen ist der Plan, Abschnitt 8.5 (`docs/plan/entwicklungsplan.md`). Diese Seite ordnet **jedem** Abnahmetest T1 bis T18 die Tests zu, die ihn belegen, und nennt offen, was **nicht** belegt ist. Eine Zeile steht nur auf „belegt", wenn der Test im Lauf vom 2026-12-06 bestanden hat und ich ihn dafür gelesen habe.

**Stand der Seite: Entwurf.** Sie wird erst `aktuell`, wenn der unabhängige Review (Plan 8.5, letzter Absatz: `code-review` und `security-audit`) stattgefunden hat und die offenen Punkte unten entschieden sind. Ohne den Review ist M1 **nicht abgenommen**.

## Wie die Belege entstanden sind

- Go-Tests: `go test` gegen eine echte PostgreSQL-Datenbank (`SPEAKEASY_TEST_DATABASE_URL`). Die Tests T13, T17 und T18 bauen die **echte Programmdatei** und starten sie als eigenen Prozess.
- Browser-Tests: `npm exec -- playwright test`, **49 Tests bestanden** (1,5 Minuten), echter Chromium gegen den echten Server und die echte Datenbank.
- Gesamtlauf: `make check` (Format, Vet, Go-Tests, Web-Tests, Browser-Tests, Adressregel samt Client-Build, Abhängigkeiten, erzeugte Dokumentation, Handbuch).
- Die Wirksamkeit der Tests ist durch **Gegenproben** belegt: Wo „Mutation" steht, wurde der Code absichtlich verändert und der Test scheiterte, danach wurde die Änderung zurückgenommen.

## Übersicht

| Nr. | Thema | Stand | Wichtigste Einschränkung |
|---|---|---|---|
| T1 | Registrierung nur mit Einladung | belegt | |
| T2 | Anmeldung und Sitzungen | belegt | |
| T3 | Rechte | belegt | |
| T4 | Nachrichten zwischen zwei Browsern | belegt | |
| T5 | Bearbeiten und Löschen | belegt | |
| T6 | Threads | belegt | |
| T7 | Codeblock und Diff | belegt | |
| T8 | Anhang | belegt, Grenze weicht vom Wortlaut ab | 25 MiB statt 25 MB, siehe unten |
| T9 | Anwesenheit | belegt | |
| T10 | Direktanruf aus getrennten Netzen | **nur teilweise** | Kein Test aus zwei getrennten Netzen |
| T11 | Klingeln auf mehreren Tabs | belegt | |
| T12 | Idempotenz | belegt | |
| T13 | Betrieb | **nur teilweise** | Kein Test am VPS, keine fremde Datenbankversion |
| T14 | Hinweis | belegt | |
| T15 | Abhängigkeiten | belegt | |
| T16 | Keine festen Adressen | belegt | Nur Text, kein Laufzeitnachweis |
| T17 | Zwei Server, ein Build | belegt | Gleiche Bytes nur auf diesem Rechner belegt |
| T18 | Pflichtwerte | belegt | |

## Einzelnachweise

### T1 Registrierung nur mit Einladung

Plan: Ohne Token 403, abgelaufen 410, verbraucht 410, gültig 201, Zähler sinkt.

- `TestT1_RegistrationOnlyWithInvite` (`internal/httpapi/auth_test.go`): leer und unbekannt 403, gültig 201 mit Zähler 0 → 1, verbraucht 410, abgelaufen 410, zurückgezogen 410, Zähler steigt bei Abweisung nicht.
- `TestInviteRules`, `TestInviteCannotBeUsedTwiceConcurrently` (`internal/accounts`): Regeln und gleichzeitige Nutzung derselben Einladung.
- Browser: „dieselbe Einladung lässt sich kein zweites Mal verwenden", „Benutzername ist schon vergeben: Fehler am Feld, Einladung bleibt gültig".
- Mutation: Statuscode zurück auf 400 und 410 → 403 lässt `TestT1_…` scheitern.
- **Hinweis zum Wortlaut:** „Zähler sinkt" heißt hier: Der Zähler der **Verwendungen** steigt von 0 auf 1, die **Restzahl** sinkt. Der Test prüft `uses` in der Datenbank.
- **Abweichung vom Anfangsstand, behoben:** Der Server antwortete bei unbekanntem Token zuerst mit 400. Auf Entscheidung des Auftraggebers jetzt 403 wie im Plan.

### T2 Anmeldung und Sitzungen

Plan: Falsches Passwort scheitert; nach 10 Fehlversuchen in 10 Minuten Sperre pro Konto **und** IP; Widerruf eines Geräts macht dessen Token sofort ungültig.

- `TestLoginThrottleAndUnknownUserSameTreatment` (`internal/accounts`): 10 Fehlversuche sperren die Adresse, auch mit richtigem Passwort; eine andere Adresse darf hinein; 10 Fehlversuche von 10 Adressen sperren den Namen; nach Ablauf des Fensters ist die Sperre weg.
- `TestLoginThrottleReturns429WithRetryAfter` (`internal/httpapi`): 429 mit `Retry-After`.
- `TestSessionRevokeExpiryAndOwnership`, `TestSessionsOwnershipOverHTTP`: Widerruf, Ablauf, Fremdzugriff.
- Browser: „Geräte: ein zweites Gerät abmelden wirkt sofort", „falsches Passwort zeigt dieselbe Meldung wie unbekannter Benutzer; nach 10 Fehlversuchen Sperre", „Passwort ändern: … andere Geräte werden abgemeldet", „Server-Befehl reset-password meldet alle Geräte ab".
- Nicht gesondert belegt: die Zeitgrenze „10 Minuten" gegen die **echte Uhr**. Der Test verschiebt die Zeitstempel in der Datenbank um 11 Minuten.

### T3 Rechte

Plan: Jeder Endpunkt muss in der Testliste stehen, sonst bricht der Test.

- `TestAuthRequiredAndRolesEverywhere` (`internal/httpapi`): Jede Route der Dokumentationstabelle muss als „geschützt" oder „öffentlich" eingeordnet sein, sonst scheitert der Test. Geschützte Routen: ohne Anmeldung 401, nur-Besitzer-Routen als Mitglied 403.
- `TestRoomRoutesDenyNonMembersEverywhere`: Jede Route mit `{room}` muss in der Liste stehen; Nicht-Mitglied eines privaten Raums bekommt 403.
- `TestRoutesAreDocumented`: Jede Route hat Zusammenfassung, Rechte und Meilenstein.
- Browser: „Private Räume: unsichtbar für Nicht-Mitglieder", „DM: Der Besitzer und Dritte kommen nicht heran", „Wer nicht im privaten Raum ist, bekommt weder Link noch Datei".
- Grenze: Die Vollständigkeit prüft die Tabelle der **dokumentierten** Routen. Eine Route, die am Router vorbei registriert würde, sähe der Test nicht.

### T4 Nachrichten zwischen zwei Browsern

Plan: A sendet, B sieht innerhalb von 1 s; Neuladen zeigt den Verlauf; `seq` lückenlos.

- Browser „T4: A schreibt, B sieht es binnen einer Sekunde; Neuladen zeigt den Verlauf …": Wartegrenze 1000 ms, Gesamtdauer unter 1500 ms.
- Go: `TestSendProducesGaplessSignedChain`, `TestConcurrentSendsAreGapless`, `TestWSManySendersManyListenersSeeSameGaplessSequence`, `TestWSMessageReachesSecondUserAndResumeIsGapless`, `TestDatabaseRejectsDuplicateSeqAndEventID`, `TestAbortedAppendLeavesNoGapAndNoTrace`.
- Grenze: Die Sekunde ist am **selben Rechner** gemessen (Server und beide Browser lokal). Über ein echtes Netz ist sie nicht belegt.

### T5 Bearbeiten und Löschen

Plan: Fremde Nachrichten sind nicht änderbar (403); Löschung verschwindet bei beiden.

- Browser: „T5: Nur die Verfasserin sieht Bearbeiten und Löschen …", „T5: Fremde Nachrichten sind auch über die Schnittstelle nicht änderbar (403), auch nicht für den Besitzer", „T5: Löschen verschwindet bei beiden, auch nach Neuladen; vorher gibt es eine Rückfrage".
- Go: `internal/httpapi/edit_test.go`, `internal/rooms/edit_test.go`, `TestIdempotencyOfEditDeleteAndAfterDeletion`.

### T6 Threads

- Browser: „T6: Antwort erscheint nur im Faden, der Zähler am Ursprung stimmt bei beiden Browsern", „… gelöschte Antwort zählt nicht mehr …", „… Ursprungsnachricht gelöscht …".

### T7 Codeblock und Diff

- Browser: „T7: Codeblock mit Sprache wird hervorgehoben, Kopieren liefert exakt den Quelltext (Zeilenumbrüche, Tabs, Leerzeichen am Zeilenende)" (liest die echte Zwischenablage), „T7: Diff färbt Hinzugefügtes und Entferntes", dreimal „T7 (XSS)" (`<script>`, `<img onerror>`, `javascript:`-Links, HTML in Code, Namen und Bearbeitungen bleiben Text).

### T8 Anhang

Plan: „25 MB lädt, 26 MB wird abgelehnt; Link nach 5 Minuten ungültig; Nicht-Mitglied erhält 403."

- `TestAttachmentLimitsAndInput`: **genau 25 MiB (26 214 400 Bytes) → 201, eine Byte mehr → 413**, leere Datei 400.
- `TestAttachmentLinkExpires`: frisch 200; **nach `LinkTTL` (5 Minuten) + 1 s → 410**; 30 s vor Ablauf noch 200.
- `TestAttachmentRightsAndLinks`: Nicht-Mitglied bekommt weder Link noch Datei.
- `TestAttachmentTooLargeWithoutContentLength`, `TestAttachmentDeclaredLengthTooLargeIsRefusedUpFront`: Grenze gilt auch ohne Längenangabe und wird vorab abgewiesen.
- Browser: „Bild und Datei", „Zu große Datei wird vor dem Hochladen abgelehnt", „Löschen der Nachricht entfernt die Datei für alle", „Dateiname mit HTML bleibt Text …".
- **Abweichung vom Wortlaut:** Die Grenze ist **25 MiB**, nicht 25 MB (dezimal 25 000 000). Der Plantext meint offenbar dasselbe, schreibt aber „MB". Der Server und `protokoll.md`/`betrieb.md` nennen „25 MiB (26 214 400 Bytes)". Der Client rechnet wie ein Dateimanager zu Basis 1024 und schreibt dafür „25 MB" (Anzeige `formatSize`), ebenso `web.md` und `schnittstellen.md`. **Es ist also dieselbe Grenze mit zwei Schreibweisen.** Offen bleibt nur, ob der Plan „25 MB" so stehen bleibt (dann gilt „MB" als 1024er-Angabe) oder überall „MiB" geschrieben wird.
- Der Ablauf der 5 Minuten ist mit **verstellter Uhr** (`SetClock`) belegt, nicht durch Abwarten.

### T9 Anwesenheit

Plan: Hartes Schließen des Tabs: Status „offline" bei anderen nach höchstens 15 s.

- Browser „T9: A sieht B online, B schließt den Tab hart, A sieht B nach höchstens 15 s offline; B kommt zurück" (Wartegrenze 15 s), „Ein zweiter Tab desselben Kontos hält es online".
- Go: `internal/presence/presence_test.go`, `internal/httpapi/presence_test.go`.

### T10 Direktanruf aus getrennten Netzen

Plan: E2-Schritte 1 bis 6 aus 7.2. Voraussetzung dort ausdrücklich: **zwei echte, getrennte Netze**, nicht zwei Browser im selben LAN.

**Nicht erfüllt.** Es gibt keinen Test aus zwei getrennten Netzen. Belegt ist, was auf **einem Rechner** möglich ist:

- Browser „A ruft B an, B nimmt an: beide Seiten empfangen Audio über den Medienserver; Auflegen beendet alles": Aufbau „Verbunden" **0,14 s** nach „Annehmen" (Plan: unter 3 s), beide Seiten empfangen wachsende Audiobytes, die Anrufleiste zeigt die Route („direkt (UDP)"), Auflegen räumt Mikrofon und Audioelemente für beide ab. Der Hinweis „nicht Ende-zu-Ende verschlüsselt" steht währenddessen auf beiden Seiten.
- Go: `internal/calls` (43 Tests Zustandsmaschine), `internal/media` (Medienserver, Tokens, Sitzungsrechte), `TestServerParticipantCloseIsIdempotentAndEmptiesSession` (Schritt 6, Raum nach dem Auflegen leer).

Nicht belegt:

| E2-Schritt | Stand |
|---|---|
| 1 Anmelden, anrufen, annehmen (zwei Netze) | auf einem Rechner belegt, nicht aus zwei Netzen |
| 2 Hören, **Laufzeit Mund zu Ohr unter 400 ms** | Aufbauzeit gemessen (0,14 s); **Mund-zu-Ohr nicht gemessen** |
| 3 Route aus Statistik; Nachweis im Server-Log | Anzeige der Route belegt (direkt); **Nachweis im Server-Log nicht geprüft**, Relay-Routen nicht erlebt |
| 4 UDP blockiert, Anruf über TCP | **nicht getestet** (der Medienserver bietet TCP an, ein Test mit gesperrtem UDP fehlt) |
| 5 Netzwechsel während des Anrufs (10 s) | **nicht getestet** |
| 6 Auflegen, Raum leer | auf einem Rechner belegt |

Dieser Test braucht den Testserver im Container `shipitconnect` oder einen VPS und zwei Netze. **Das kann nur mit dem Auftraggeber gemeinsam geschehen** (zweites Netz, Hotspot).

### T11 Klingeln auf mehreren Tabs

Plan: B hat zwei Tabs; beide klingeln; Annehmen in einem beendet das Klingeln im anderen innerhalb von 1 s.

- Browser „T11: B hat zwei Tabs, A ruft an, beide Tabs klingeln; Annehmen in Tab 1 lässt Tab 2 sofort aufhören; Ablehnen; …": Wartegrenze **1000 ms** für das Verschwinden im zweiten Tab, die Dauer wird gemessen.
- Weiter: „Ablehnen", „besetzt", „nicht online".

### T12 Idempotenz

Plan: Dieselbe Nachricht (gleiche `txn_id`) fünfmal gesendet erzeugt genau ein Ereignis; Abbruch der Verbindung während des Sendens führt nach Wiederverbindung zu genau einer Nachricht.

- `TestIdempotencySequentialAndConcurrent` (`internal/rooms`): **fünfmal** hintereinander dieselbe `txn_id` → dasselbe Ereignis, nur die erste Sendung ist kein Duplikat; danach 20 gleichzeitige Sendungen → genau ein Ereignis.
- `TestWSIdempotentSendAcrossReconnect` (`internal/httpapi`): Verbindung bricht ab, vier Wiederholungen über neue Verbindungen → alle `duplicate: true`, gleiche `seq`, gleiche `event_id`, im Raum genau zwei Ereignisse (Raum angelegt + eine Nachricht).
- Browser „Verbindungsabbruch: … nichts geht verloren, nichts kommt doppelt".
- Grenze: „Abbruch **während** des Sendens" ist im Test als Abbruch **nach** dem Senden ohne bekannte Bestätigung nachgestellt (der Client weiß nicht, ob es ankam). Ein Abbruch mitten im Schreibvorgang der Datenbank ist durch `TestAbortedAppendLeavesNoGapAndNoTrace` abgedeckt.

### T13 Betrieb

Plan: „Datenbankwiederherstellung aus Sicherung auf frischer Instanz liefert denselben Verlauf; Neustart aller Dienste ohne Datenverlust." Dazu Plan 8.6: Tests T10 und T13 „am VPS".

- `TestT13_SicherungUndWiederherstellung` (`cmd/speakeasyd/backup_test.go`): echte Programmdatei, echte Datenbank, echtes Skript. Wiederherstellung auf einer frischen, leeren Instanz: gleiche Anmeldung, Verlauf Zeile für Zeile gleich, Anhang Byte für Byte, `identity.json` gleich; Neustart des Servers verliert nichts.
- `TestT13_WiederherstellungSchuetztVorUeberschreiben`, `TestT13_AufbewahrungUndFehlendeEinstellung`, `TestT13_GleichzeitigeSicherungenKommenSichNichtInDieQuere`.
- Mutationen am Skript (zwölf Stück: Verzeichnis nicht gesichert, Prüfsummen nicht geprüft, Schutz vor nicht leerem Ziel, halbe Sicherung, Sperre, Passwort in der Adresse, Prüfung nur im Standardschema, Aufbewahrung löscht Fremdes, Rest nach hartem Abbruch, `SIGTERM` ohne Abbruch, Vergleichsstand ohne Prüfsumme, `tar` ohne Wiederholung) lassen jeweils den zuständigen Test scheitern.
- **Nachgebessert nach dem unabhängigen Code-Review (Befunde 1 bis 5, 7 bis 9):** Passwort steht nicht mehr in den Argumenten von `pg_dump`/`psql`; Wiederherstellung prüft alle Schemata und läuft in einer Transaktion; Aufbewahrung rührt nur eigene Sicherungen an; Reste nach hartem Abbruch räumt der nächste Lauf weg; `SIGTERM` beendet das Skript; Vergleichsstand steht in den Prüfsummen und wird beim Wiederherstellen verglichen; `tar` wiederholt bei geänderter Datei; die Sperre hat ein Zeitlimit.
- **Vorher falsch im Handbuch und im Skriptkommentar:** „Passwörter erscheinen so nicht in der Prozessliste", „überschreibt nie etwas" und „behält die neuesten KEEP Sicherungen". Alle drei Aussagen stimmten nicht und sind korrigiert.
- **Nicht belegt:** Wiederherstellung auf einem **anderen Rechner** oder mit **anderer PostgreSQL-Hauptversion**; große Datenmengen; Schreiben während der Sicherung; ein echter nächtlicher Lauf unter systemd (`systemd-analyze` akzeptiert die Dateien, mehr nicht). Details: `docs/manual/server/betrieb.md`.
- **„Neustart aller Dienste":** Es gibt nur **einen** Dienst (`speakeasyd`), PostgreSQL gehört dem Betreiber. Getestet ist der Neustart von `speakeasyd`. Ein Neustart der Datenbank wurde nicht getestet.
- **Compose:** Der Plan nennt Betrieb mit „Compose (oder Systemd-Dateien)". Gebaut sind **systemd-Dateien** (Alternative im Plan). Eine Compose-Datei gibt es nicht; Docker ist auf dem Entwicklungsrechner nicht verfügbar. Bei Bedarf eigener Auftrag.

### T14 Hinweis

- Browser: Hinweis im Raum (`T4`), in der Fußzeile jeder Seite (`konten.spec.ts`) und **während des Anrufs** auf beiden Seiten (`zuletzt-ton.spec.ts`). Mutation: Hinweis aus der Fußzeile entfernt → der Anruftest scheitert.
- Vitest: `App.test.tsx`.

### T15 Abhängigkeiten

- `tools/check-thirdparty` (10 Tests) prüft in `make check`, dass `THIRD_PARTY.md` jedes Go-Modul, jedes Paket und jedes npm-Paket mit Lizenz nennt; eine Abweichung lässt `make check` scheitern. Lauf: „in Ordnung".

### T16 Keine festen Adressen

- `tools/check-addresses` (`make addresses`) durchsucht alle versionierten Dateien **und den gebauten Web-Client**. Gegenproben: eingeschleuste IP, Domain, URL im Quelltext und im Build werden gefunden, ähnlich klingende Domains werden nicht freigestellt (`scan_test.go`). Mutation am Client-Quelltext: `make addresses` scheitert.
- Der Build hat vier begründete Werte (sechs Einträge: React-Kennungen und -Fehlertext je mit und ohne Schema, zwei Fehlalarme), eigene Liste.
- **Nachgebessert nach dem unabhängigen Code-Review (Befunde 11 bis 14):** Eine Zeile über 16 MB ließ den Prüfer früher still aufhören (alles dahinter ungeprüft, Ausgang „in Ordnung"); jetzt wird jede Zeile geprüft. Im Build gilt eine Ausnahme nur für den **genau eingetragenen Wert** (früher stellte ein Fehlalarm, der wie eine Domain aussah, jede URL auf diesen Namen frei). Im Build stellt ein Dateiname mit `.dev.`/`.test.` nichts mehr frei, und eine Datei mit NUL-Byte oder eine Binärdatei ist ein Verstoß statt übersprungen. Vier Gegenproben am Prüfer.
- **Weiterhin nicht erkannt:** der Pfad hinter einem erlaubten Host, seltene Endungen, zusammengesetzte Adressen (`adressregel.md`).
- Grenze: geprüft ist der **Text**. Ein Aufruf einer fremden Adresse zur Laufzeit wäre nicht sichtbar, ebenso zusammengesetzte Adressen.

### T17 Zwei Server, ein Build

- `TestT17_ZweiServerEinBuild`: dieselbe Programmdatei als zwei Prozesse, zwei Namen, zwei Datenbankschemata, zwei Ports; jede liefert ihre eigene Identität und `identity.json`; die Startseite und beide Dateien des Web-Clients sind Byte für Byte gleich und enthalten keinen Servernamen. Mutation: Servername im Build → Test scheitert.
- Grenze: Gleiche Prüfsumme des **Builds auf einem anderen Rechner** ist nicht belegt (zwei Bauten hintereinander auf diesem Rechner ergaben gleiche Dateien). Das ist im Handbuch so vermerkt.

### T18 Pflichtwerte

Plan: Start ohne `server_name` oder `public_base_url` bricht ab; Änderung von `server_name` wird verweigert; der Client-Build enthält keine Serveradresse.

- `TestT18_Pflichtwerte`: ohne `SPEAKEASY_SERVER_NAME`, `SPEAKEASY_DATA_DIR` oder `SPEAKEASY_DATABASE_URL` Exit-Code 2 mit dem Namen in der Meldung; Tippfehler in einem Namen wird gemeldet; zweiter Start mit anderem Servernamen wird mit Code 2 verweigert.
- **Abweichung, vom Auftraggeber entschieden (ADR 0007):** `SPEAKEASY_PUBLIC_BASE_URL` ist **kein Pflichtwert** mehr. Ohne ihn läuft der Server im Host-Modus. Ein gesetzter, aber falscher Wert bricht weiter ab. Der Plantext verlangt noch „oder `public_base_url`".
- Client-Build ohne Serveradresse: durch T16 und T17 belegt (siehe dort).

## Offene Punkte vor der Abnahme

| Nr. | Punkt | Wer entscheidet oder handelt |
|---|---|---|
| 0 | **Review in Teilen:** Sicherheitsprüfung Teil 1 (Konten, Sitzungen, Rechte) und Code-Review Teil 1 (Sicherung, `check-addresses`) sind durch, ihre Befunde behoben oder entschieden. **Es fehlen** Sicherheit Teil 2 (Anhänge, Medienserver, Signalisierung, Eingaben) und Code-Review für den Rest. | Agent beauftragt |
| 0b | **Sicherheitsprüfung Teil 2 (Anhänge, Eingaben, WebSocket) ist durch.** Behoben: A1 (Grenze für ungesendete Uploads bei Parallelität), A3 (unfertige Dateien nach hartem Abbruch), A4 (Lese-Frist für Anfragerümpfe), W1 (abgemeldete Sitzung bekommt Ereignisse bis zum Takt). **Nicht geändert, Entscheidung offen:** A2 (Kontingent je Konto, Höhe und Zeitraum). **Nicht belegt:** Prüfpunkt 4 (Abhängigkeiten auf bekannte Lücken): `govulncheck` und `npm audit` sind nicht installiert, es gibt kein Netz. Ein Lauf in der CI oder auf einem Rechner mit Netz steht aus. | Auftraggeber (A2), CI (Abhängigkeiten) |
| 0a | **B3 (Aussperren über die Sperre je Name)** aus der Sicherheitsprüfung ist **nicht geändert**, Entwurfsfrage. **B4 (gefälschte Proxy-Kopfzeile) ist behoben** (Entscheidung des Auftraggebers): Kopfzeilen gelten nur von vertrauenswürdigen Proxys, Standard Loopback, `SPEAKEASY_TRUSTED_PROXIES` | Auftraggeber (B3) |
| 1 | **T10 aus zwei getrennten Netzen** (Schritte 1 bis 6, Laufzeit, Log, UDP gesperrt, Netzwechsel) fehlt | Auftraggeber (zweites Netz) gemeinsam mit dem Agenten |
| 2 | **T13 am VPS** und mit anderem Rechner oder anderer Datenbankversion fehlt | Auftraggeber, sobald ein VPS freigegeben ist |
| 3 | **Unabhängiger Review vollständig** (siehe Zeile 0) | Agent beauftragt Prüfer |
| 4 | **T8 Wortlaut** „25 MB" gegen 25 MiB | Auftraggeber: Plan angleichen oder Meldung ändern |
| 5 | **T18 Wortlaut** („oder `public_base_url`") ist durch ADR 0007 überholt | Plantext nachführen, auf Anweisung |
| 6 | **Compose-Datei** fehlt (systemd-Dateien gebaut) | Auftraggeber: Bedarf klären |
| 7 | **Sendebegrenzung** je Konto fehlt (im Handbuch als Lücke vor öffentlichem Betrieb genannt) | eigener Auftrag |

## Was diese Seite nicht aussagt

Sie sagt nicht, dass M1 fertig ist. Sie sagt, welche Abnahmetests im Lauf bestanden haben, welche nur auf einem Rechner und welche gar nicht belegt sind. Fertig ist M1 erst, wenn die Punkte 1 bis 3 erledigt und die übrigen entschieden sind.
