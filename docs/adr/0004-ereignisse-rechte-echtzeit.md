---
titel: ADR 0004: Ereignis-Hülle, Rechtefunktion und Echtzeit-Kanal
zielgruppe: Entwickler
stand: aktuell
geprüft: 2026-12-05
seit: M1
---

# ADR 0004: Ereignis-Hülle, Rechtefunktion und Echtzeit-Kanal

Datum: 2026-12-05 · Status: gilt (gebaut und geprüft)

> **Teilweise ersetzt durch [ADR 0005](0005-loeschen-bearbeiten-threads.md):** Die `event_id` wird nicht mehr über `content`, sondern über `content_hash` gebildet, und Ereignisse sind nicht mehr unveränderlich (Löschen schwärzt den Inhalt). Alles Übrige gilt weiter.

Diese Entscheidung legt die Nahtstellen N2, N3 und N4 des [Entwicklungsplans](../plan/entwicklungsplan.md) (Abschnitt 5.7) so fest, wie sie in M1 gebaut werden. Die Felder der Hülle sind genau die des Plans; es kommen keine hinzu.

## Entscheidungen

### 1. Hülle (N2)

Felder: `event_id`, `room_id`, `seq`, `sender`, `device_id`, `type`, `content`, `enc`, `ts`, `prev_hash`, `sig`.

- **`event_id`** = `$` + Base64url (ohne Füllzeichen) des SHA-256 über die **kanonische Form** der Hülle ohne `event_id` und `sig`.
- **Kanonische Form:** JSON mit nach Bytes sortierten Schlüsseln, ohne Leerraum. Erlaubt sind Zeichenketten, **ganze Zahlen** (Betrag höchstens 2^53−1), Wahrheitswerte, `null`, Listen und Objekte. **Kommazahlen sind verboten**, ebenso das Zeichen U+0000 und ungültiges UTF-8. Zeichenketten werden nur mit `\"`, `\\`, `\b`, `\f`, `\n`, `\r`, `\t` und `\u00XX` für übrige Steuerzeichen maskiert; alles andere steht unmaskiert als UTF-8. Grund: Die Form muss in jeder Sprache gleich entstehen (auch im Browser, später bei fremden Servern), und PostgreSQL kann weder U+0000 noch Zahlen in beliebiger Schreibweise unverändert halten.
- **`seq`** zählt je Raum ab 1, **lückenlos**. Der Server vergibt sie in derselben Datenbank-Transaktion, die das Ereignis speichert, unter einer Zeilensperre des Raums. Ein abgebrochener Schreibvorgang verbraucht keine Nummer.
- **`prev_hash`** ist die `event_id` des Ereignisses mit `seq − 1`, beim ersten Ereignis die leere Zeichenkette. Wer ein Ereignis ändert, löscht oder umordnet, bricht die Kette.
- **`enc`** ist in M1 immer `clear`. Der Server liest `content` nur für Typen, die er kennt (Typprüfung).
- **`sig`** ist in M1 die Ed25519-Signatur **des Servers** über die `event_id`. Die Signatur des **Absenders** (Geräteschlüssel) kommt mit M2; dann bekommt `sig` seine endgültige Bedeutung. Die Signatur des Servers beweist: dieser Server hat das Ereignis in dieser Reihenfolge angenommen. Sie schützt **nicht** davor, dass der Betreiber selbst Ereignisse erfindet.
- **`device_id`** ist in M1 aus der Sitzung abgeleitet (`D` + 16 Hexzeichen eines Hashes). Sie verrät keine laufende Nummer.
- **`ts`** sind Millisekunden seit 1970 nach der **Datenbankuhr**.
- Der **Signaturschlüssel** wird beim ersten Start erzeugt und in der **Datenbank** abgelegt (Tabelle `server_keys`), nicht im Datenverzeichnis. Dadurch gehören Schlüssel und Ereigniskette immer zusammen. Folge: **Ein Datenbankabzug enthält den privaten Signaturschlüssel** und muss wie ein Geheimnis behandelt werden. Der öffentliche Schlüssel steht in `/.well-known/openspeakeasy/server`.

### 2. Rechte (N3)

Eine einzige Funktion `rights.Can(Benutzer, Aktion, Ressource)`. Sie ist **rein**: Sie bekommt fertig geladene Tatsachen (Rolle, Sichtbarkeit des Raums, Mitgliedschaft) und fragt nichts selbst ab. Unbekannte Aktionen werden **verweigert**. Aktionen in M1: `room.create`, `room.manage`, `room.read`, `room.send`.

- Räume sind **`community`** (jedes Konto dieses Servers darf lesen und schreiben) oder **`private`** (nur Mitglieder der eigenen Mitgliederliste).
- Der **Besitzer ist nicht automatisch Mitglied** privater Räume. Wer dort hinein will, trägt sich ein. Grund: Ein falsch gesetztes Rollenrecht darf die Privatsphäre nicht brechen (Plan 3, privater Kanal).
- Ein Nicht-Mitglied bekommt bei einem **bestehenden** privaten Raum **403**, bei einem nicht vorhandenen Raum **404** (so verlangt es Test T3). Das verrät, dass es eine Raumkennung gibt. Weil Raumkennungen 128 Bit Zufall sind, ist das hinnehmbar. Bei der Mitgliederverwaltung zählt die Rolle zuerst: Wer nicht Besitzer ist, bekommt immer 403 und erfährt nichts über die Existenz des Raums.
- Ein Test (T3) geht **alle** Routen durch. Eine neue Route, die nicht in seiner Liste steht, lässt ihn scheitern.

### 3. Echtzeit-Kanal (N4)

Ein WebSocket unter `/api/v1/ws`, Nachrichten als JSON-Textrahmen, jede mit `"v": 1`.

- **Anmeldung** über das Sitzungs-Cookie. Die Herkunft (`Origin`) muss zur öffentlichen Adresse passen, sonst wird der Aufbau abgelehnt (Schutz vor Seitenübergreifendem WebSocket-Missbrauch).
- **Fortsetzungsposition:** Der Client meldet je Raum `since` (seine letzte `seq`). Der Server liefert alles danach in Seiten zu 100 Ereignissen und danach live. Ist `since` **größer** als die letzte `seq` des Servers (z. B. nach einer Wiederherstellung aus einer Sicherung), antwortet er mit `since_ahead`; der Client muss dann neu laden.
- **Zustellung ohne Lücken:** Die Datenbank ist die einzige Quelle. Eine neue `seq` weckt nur die Verbindungen; jede Verbindung liest selbst ab ihrer letzten gesendeten `seq` nach. So kann bei keiner Verbindung eine Nummer fehlen, auch wenn Weckrufe verloren gehen.
- **Senden mit Bestätigung und Wiederholungsschutz:** `send` trägt eine `txn_id`. Dieselbe `txn_id` desselben Kontos im selben Raum erzeugt **genau ein** Ereignis; jede Wiederholung bekommt dieselbe Bestätigung mit `duplicate: true` (Test T12).
- **Sitzungsende:** Bei jedem `send` wird geprüft, ob die Sitzung noch gilt; zusätzlich alle 10 Sekunden, auch bei ruhenden Verbindungen. Eine abgemeldete Sitzung kann also sofort nicht mehr senden und wird spätestens nach 10 Sekunden getrennt.
- **Grenzen:** 64 KiB je Nachricht des Clients, höchstens 20 gleichzeitige Verbindungen je Konto, höchstens 200 Abonnements je Verbindung.

### 4. Abhängigkeiten

- `github.com/coder/websocket` (Lizenz ISC, keine eigenen Abhängigkeiten) für den WebSocket.
- `github.com/santhosh-tekuri/jsonschema/v6` (Apache-2.0) **nur in Tests**, um die Schemas unter `protocol/schemas/` gegen echte Ereignisse zu prüfen. Es gelangt nicht in das Serverprogramm (am gebauten Programm nachgeprüft).
- Die Kryptografie (Ed25519, SHA-256) kommt aus der Go-Standardbibliothek.

## Begründung

Die Hülle wird früh festgelegt, weil Verschlüsselung (M2) und alle Clients an ihr hängen. Dass der Server die Reihenfolge allein bestimmt ([ADR 0003](0003-heimserver-pro-raum.md), abgelöst durch [ADR 0013](0013-keine-foederation.md): keine Föderation), macht eine lückenlose `seq` möglich und damit eine einfache Fortsetzung. Die Datenbank als einzige Quelle der Zustellung ist langsamer als ein Zwischenspeicher im Arbeitsspeicher, aber **nicht verlierbar**; bei der erwarteten Größe (eine Community) ist das richtig.

## Folgen

- Jede spätere Funktion (Bearbeiten, Löschen, Threads, Erwähnungen) ist ein neuer **Ereignistyp**, keine neue Tabelle für Nachrichten.
- Die Beschränkung auf ganze Zahlen im Inhalt gilt für alle Ereignistypen.
- Mit M2 ändert sich die Bedeutung von `sig` und `enc`; das ist ein **Wechsel der Ereignisform** und braucht eine neue Typversion oder `api_version`.
- Ereignisse werden nie gelöscht. Löschen ist ein weiteres Ereignis (Plan, Test T5).
- Es gibt in M1 **keine Begrenzung der Sendehäufigkeit**. Das ist offen und steht auf der Liste vor einem öffentlichen Betrieb.
