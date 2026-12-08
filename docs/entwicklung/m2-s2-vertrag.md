---
titel: "Vertrag M2, Scheibe 2: Verschlüsselte Direktnachrichten"
zielgruppe: Entwickler
stand: aktuell
geprüft: 2026-12-08
seit: M2
---

# Vertrag M2, Scheibe 2: Verschlüsselte Direktnachrichten

> **Status: Umgesetzt** – Backend (Teil A/B), Frontend Teil 1 (Krypto-Schicht) und Teil 2 (Oberfläche) sind
> gebaut und gegen den echten Server abgenommen (Abschnitt 7, Playwright `m2-dm-verschluesselt.spec.ts`).
> Handbuch: [docs/manual/clients/web.md](../manual/clients/web.md#verschlüsselte-direktnachrichten).

Grundlage: [ADR 0016](../adr/0016-gruppenverschluesselung-mls.md) (MLS mit `ts-mls` 2.0.0, Ciphersuite 0x0001),
[Vertrag M2 Scheibe 1](m2-s1-vertrag.md) (Geräte, KeyPackages, Geräteliste), [ADR 0006](../adr/0006-direktnachrichten-ungelesen-erwaehnungen.md)
(DM = privater Raum mit zwei Mitgliedern), Plan Abschnitt 7.2 E1 Schritte 3/4/8. Diese Seite ist die Bauanleitung für
Backend (`internal/`) und Frontend (`clients/web/src/e2e/`). Ein verschlüsselter Raum bleibt in jeder Hinsicht ein
`rooms`-Datensatz (ADR 0004/0005/0006 gelten unverändert); S2 ändert nur, **was im Inhalt steht** und fügt Commits/
Welcomes als neue, raumgebundene Daten hinzu.

## 1. Gruppe: Anlage, ID, Welcome

**Entscheidung:** Die MLS-Gruppen-ID ist `room_id` selbst (vorhandene `!zufall:servername`-Kennung, eindeutig).
Keine eigene Ableitung nötig.

- **Wer anlegt:** Das Gerät, das die **erste Nachricht** in eine DM schreibt, bei der beide Konten mindestens ein
  Gerät haben (Abschnitt 4). Es ruft vorher `claimKeyPackages` für das andere Konto auf (S1, Endpunkt 3) — ein
  KeyPackage **je Gerät** des Empfängers — und erzeugt lokal die Gruppe (`createGroup`, `group_id = room_id`,
  alle geclaimten Geräte per `Add`-Proposals in **einem** Commit).
- **Entscheidung — eigene Geräte:** In S1/S2 hat jedes Konto genau **ein** nutzbares Gerät (ein zweites scheitert
  laut S1 mit `account_key_mismatch`, Mehrgeräte kommen in S5/S6). Die Gruppe besteht deshalb aus dem anlegenden
  Gerät plus allen Geräten des anderen Kontos. Endpunkt 3 claimt ohnehin nur für **andere** Konten (S1). Eigene
  Zweitgeräte kommen mit S6 hinzu.
- **Entscheidung — beide legen gleichzeitig an:** Schreiben A und B gleichzeitig die erste Nachricht, schicken beide
  einen Commit auf Epoche 0. Genau einer gewinnt (Abschnitt 2). Der Verlierer bekommt `409 epoch_conflict`, **verwirft
  seine lokale Gruppe** und tritt über sein Welcome bei (Weckruf `mls.welcome` bzw. Abholung). Seine noch nicht
  gesendete Nachricht verschlüsselt er danach in der gemeinsamen Gruppe und sendet sie erneut. Für Epoche 0 legt der
  Server die Zeile in `mls_groups` beim ersten erfolgreichen Commit an (`INSERT … ON CONFLICT DO NOTHING`, danach die
  normale Epochenprüfung).
- **Zustellung:** Der erste Commit geht zusammen mit dem Welcome für die neuen Mitglieder in **einer** Anfrage an
  den Server (Abschnitt 2); der liefert das Welcome über den Echtzeit-Kanal weiter.
- **Entscheidung — kein Gerät beim Empfänger:** Liefert `claimKeyPackages` für ein Konto **kein einziges**
  KeyPackage (`missing` enthält alle seine Geräte), bleibt die DM Klartext (Abschnitt 4); es entsteht keine
  leere Gruppe.

## 2. Commits und Welcomes: Zustellung, Ordnung, Speicherung

**Endpunkt:** `POST /api/v1/rooms/{room_id}/mls/commits`
Recht: Mitglied des Raums, Sitzung mit registriertem Gerät (wie S1 Endpunkt 3).

Anfrage:
```json
{"epoch":3, "commit":"<MLSMessage wire_format=mls_private_message, content_type=commit, TLS-kodiert>",
 "welcomes":[{"device_id":"…","welcome":"<MLSMessage wire_format=mls_welcome>"}]}
```
Antwort `200`: `{"epoch":4}` (die neue, jetzt gültige Epoche).

- **Epoche ist die Ordnung.** `epoch` in der Anfrage ist die Epoche, **auf der der Commit aufbaut** (die zuletzt
  bekannte). Der Server vergleicht sie mit der gespeicherten `current_epoch` der Gruppe:
  - Gleich: Commit wird angenommen, `current_epoch` wird in derselben Transaktion auf `epoch+1` gesetzt
    (`UPDATE … WHERE current_epoch = $epoch`, 0 betroffene Zeilen heißt „zu spät“ — keine Wettlaufmöglichkeit
    zwischen Prüfen und Schreiben).
  - Jemand anderes war schneller: `409 epoch_conflict` mit `{"current_epoch":4}`. Client holt die fehlenden
    Commits nach (Abholen, unten), wendet sie lokal an, baut seinen eigenen Commit **neu** gegen die neue Epoche
    und versucht es erneut. Kein automatischer Rückzug im Server — das bleibt Client-Logik wie bei jedem
    MLS-Client.
- **Form, keine MLS-Logik:** Ein eigenes `wire_format` für Commits gibt es in RFC 9420 nicht. Ein Commit reist als
  `MLSMessage` mit `wire_format = mls_private_message`; im unverschlüsselten Kopf stehen `group_id`, `epoch` und
  `content_type`. Der Server prüft nur: lesbar, `content_type = commit`, `group_id = room_id`, Epoche im Kopf
  gleich `epoch` der Anfrage (sonst `400 invalid_input`), und jedes `welcome` ist als `MLSMessage` mit
  `wire_format = mls_welcome` lesbar. Umgekehrt müssen Nachrichten (`chat.*`, Abschnitt 3) `content_type =
  application` haben; einen Commit im Nachrichtenweg lehnt der Server mit `400 invalid_input` ab. Er prüft **nicht**, ob der Commit kryptografisch gültig ist (das kann er
  nicht, er hat keinen privaten Schlüssel) — Fehlerbehandlung bei einem *inhaltlich* falschen Commit ist
  Client-Sache (der Empfänger lehnt beim Anwenden ab, siehe Abschnitt 5).
- **Speicherung** (Migration im Entwurf unten): Jeder angenommene Commit wird als **Ereignis** `mls.commit.v1`
  mit `enc = "mls"` in den Raum geschrieben (gleiche `events`-Tabelle, gleiche `seq`-Kette wie jede Nachricht —
  Commits und Nachrichten teilen sich eine Reihenfolge je Raum). `content` ist `{"commit":"<base64url>"}`. Jedes
  `welcome` liegt zusätzlich in `mls_welcomes`, adressiert an genau ein `device_id` (ein Welcome ist nicht an
  die Gruppe gerichtet, sondern an ein neues Mitglied).
- **Abholen beim Wiederverbinden:** Commits sind normale Ereignisse (`type = "mls.commit.v1"`) und laufen über
  dieselbe `since`-Fortsetzung wie jedes andere Ereignis (`subscribe` mit `since`, N4) — **keine** eigene
  Nachholschnittstelle nötig. Welcomes dagegen sind geräteweise und nicht Teil der Ereigniskette; sie werden
  zusätzlich geliefert: `GET /api/v1/rooms/{room_id}/mls/welcomes` (Recht: eigenes Gerät, Mitglied des Raums)
  liefert alle noch nicht abgeholten Welcomes dieses Geräts, markiert sie als abgeholt (wie ein KeyPackage-Claim,
  kein erneutes Ausliefern) und antwortet `200 {"welcomes":[{"epoch":4,"welcome":"…"}]}`.
- **Entscheidung — Abholen ohne Raumkennung:** Ein Gerät, das offline eingeladen wurde, kennt den Raum noch nicht.
  Deshalb gibt es zusätzlich `GET /api/v1/e2e/welcomes` (Recht: eigenes Gerät) mit derselben Antwort plus `room_id`
  je Eintrag. `init` ruft **nur diesen** Endpunkt auf, nicht den raumbezogenen für jeden Raum.

Fehler: `403 forbidden` (kein Mitglied), `403 device_required`, `400 invalid_input` (Form), `409 epoch_conflict`
(mit `current_epoch`), `404 room_not_found`.

**Ereignis `mls.welcome` über den Echtzeit-Kanal:** Zusätzlich zur Abholschnittstelle meldet der Server dem
betroffenen, **gerade verbundenen** Gerät sofort `{"type":"mls.welcome","room_id":"…","epoch":4}` (kein
Chiffrat in der WS-Nachricht — das Gerät holt den Welcome-Inhalt über den GET-Endpunkt, derselbe Bauplan wie
`e2e.key_packages_low`: die WS-Nachricht ist nur ein Weckruf). Ist das Gerät nicht verbunden, holt es den
Welcome beim nächsten Verbindungsaufbau automatisch ab (`init` prüft offene Welcomes für alle Räume).

## 3. Nachrichten: Hülle, Chiffrat, Bearbeiten/Löschen/Fäden/Erwähnungen

`chat.message.v1` bekommt `enc = "mls"` (Konstante `EncMLS`, ergänzt in `internal/events/envelope.go` neben dem
vorhandenen `EncClear`). Server-seitig ändert sich an der Hülle **nichts** (gleiche Felder, gleiche Signaturkette,
ADR 0004); nur der **Inhalt** der Hülle ist jetzt Chiffrat statt Klartext.

- **Im Klartext der Hülle** (für den Server lesbar, wie immer): `room_id`, `seq`, `sender`, `device_id`, `type`,
  `enc`, `ts`, `prev_hash`, `content_hash`, `thread_root`, `target`. Das ist **Metadaten**, keine Inhalte — der
  Server braucht `thread_root`/`target` weiterhin für Rechte- und Kettenprüfung (ADR 0005), ohne den Inhalt zu
  kennen.
- **Entscheidung — `content`:** `content` ist `{"ciphertext":"<base64url, MLSMessage wire_format=mls_private_message>"}`.
  Das ist das **einzige** Feld; der Server validiert nur Form (gültiges base64url, lesbar als `MLSMessage`,
  `wire_format = mls_private_message`, passt zur Gruppe), nicht den Inhalt.
- **Entscheidung — Epoche auch bei Nachrichten:** Die `epoch` steht im unverschlüsselten Kopf jeder
  `PrivateMessage` (RFC 9420). Der Server liest sie und nimmt eine Nachricht nur an, wenn sie **gleich**
  `current_epoch` ist, sonst `409 epoch_conflict` mit `current_epoch`. Der Client holt die fehlenden Commits nach,
  verschlüsselt neu und sendet erneut (dieselbe `txn_id`, also kein Duplikat). So gibt es nie eine gespeicherte
  Nachricht aus einer schon abgelösten Epoche, und die Clients brauchen keine alten Epochenschlüssel aufzuheben.
- **Bearbeiten/Löschen:** `chat.edit.v1` und `chat.delete.v1` bekommen ebenfalls `enc = "mls"` und dasselbe
  `{"ciphertext":"…"}`-Feld. `target` bleibt **im Klartext der Hülle** (Ereigniskennung, keine Inhaltsinformation) —
  der Server kann also weiterhin prüfen, dass `target` existiert und zu diesem Raum gehört (ADR 0005), ohne je zu
  wissen, *was* bearbeitet/gelöscht wurde. **Löschen** funktioniert identisch zu heute: Der Server schwärzt
  `content` auf `{}` (ADR 0005); das verschlüsselte Chiffrat ist danach ebenso weg wie heute der Klartext.
- **Fäden:** `thread_root` bleibt im Klartext der Hülle (wie heute) — Fadenstruktur ist keine vertrauliche
  Information im Rahmen dieses Vertrags (beide Teilnehmer kennen sich bereits). Serverseitige Prüfung
  (`checkThreadRoot`) läuft unverändert.
- **Erwähnungen — Entscheidung:** In einer verschlüsselten DM gibt es **keine serverseitig geprüften und
  gezählten** Erwähnungen (`content.mentions` entfällt; `event_mentions` bleibt für Klartext-Räume). Das ist ein bewusster,
  kleiner Funktionsverlust in verschlüsselten DMs. Begründung:
  Die Prüfung aus ADR 0006 §3 braucht den Klartext (ob der Name im Text vorkommt) — das widerspricht E2E. Eine
  DM hat ohnehin nur zwei Mitglieder, die „Erwähnung“ bringt dort keinen Mehrwert gegenüber der normalen
  Zustellung. Der **Ungelesen-Zähler bleibt** (zählt jede nicht gelöschte `chat.message.v1` nach der Lesemarke,
  unabhängig von `enc`, exakt wie ADR 0006 §4 — der Server muss dafür den Inhalt nicht kennen).

## 4. Umstellung: Klartext- und verschlüsselte DMs nebeneinander

**Entscheidung — pro Raum, nicht pro Nachricht, nicht rückwirkend:**

- `rooms` bekommt eine Spalte `mls_enabled boolean NOT NULL DEFAULT false`. Eine **bestehende** DM bleibt für immer
  Klartext (`mls_enabled = false`); diese Scheibe schreibt sie nicht um. Eine **neue** DM (angelegt ab S2) ist
  verschlüsselt (`mls_enabled = true`), **wenn** beim Anlegen beide Konten mindestens ein registriertes,
  nicht widerrufenes Gerät haben (geprüft über `e2e_devices`, S1); sonst bleibt sie `mls_enabled = false`
  (Klartext) — die Oberfläche zeigt sichtbar „diese Unterhaltung ist nicht verschlüsselt (ein Gerät fehlt)“.
- **Kein stilles Zurückfallen:** Ist `mls_enabled = true`, lehnt der Server `chat.message.v1`/`chat.edit.v1`/
  `chat.delete.v1` mit `enc != "mls"` in diesem Raum ab (`400 encryption_required`). Ist `mls_enabled = false`,
  lehnt er umgekehrt `enc = "mls"` ab (`400 encryption_not_enabled`) — es gibt pro Raum nur einen gültigen Zustand,
  nie eine Mischung in derselben DM.
- **Entscheidung — Gruppenräume (S3):** `mls_enabled` gilt nur für DMs in S2; private Räume bekommen ihren
  eigenen Umstellungsweg in S3 (eigener Vertrag, dort auch Entfernen/Hinzufügen bei Mitgliederwechsel).
- **Entscheidung (Buddy, nach CI-Befund):** Verschlüsselt wird eine neue DM nur, wenn der Client es mit
  `PUT /api/v1/dm/{username}?e2e=1` anfordert. Seit S1 registriert jeder Web-Client still ein Gerät; ohne diese
  Anforderung entstünden verschlüsselte DMs, in die ein Client ohne S2-Verschlüsselung nicht schreiben kann.
- `PUT /api/v1/dm/{username}` (ADR 0006) liefert zusätzlich `"mls_enabled":true|false` in der Antwort, damit der
  Client sofort weiß, ob er verschlüsseln muss, ohne eine zweite Anfrage zu brauchen.

## 5. Manipulation: sichtbar markieren, nicht verwerfen

**Entscheidung:** Der Server prüft kryptografisch nichts am Chiffrat (er hat keinen Schlüssel); „Manipulation“ ist
ausschließlich eine **Client**-Prüfung beim Entschlüsseln. Scheitert `processMessage`/die AEAD-Prüfung (falsches
Chiffrat, falsche Epoche, kein passender privater Schlüssel), **verwirft der Client das Ereignis nicht**, sondern
zeigt es mit sichtbarem Platzhalter „konnte nicht entschlüsselt werden“ an derselben Stelle im Verlauf (gleiche
`seq`, keine Lücke in der Ansicht). Die Ereignis-**Hülle** (Signatur, Kette, `content_hash`) bleibt davon
unberührt und wird weiterhin normal geprüft (ADR 0004) — ein manipuliertes *Chiffrat innerhalb* eines sonst
gültig signierten Ereignisses ist der Normalfall, den dieser Vertrag abdeckt (ein manipuliertes `content_hash`
fiele schon durch die vorhandene Hüllenprüfung).

## 6. Neues Gerät nach Gruppenstart

> **Nach Buddy-Prüfung auf S6 verschoben:** In S2 kann ein Konto kein zweites Gerät haben (S1: `account_key_mismatch`).
> Der folgende Ablauf ist deshalb **nicht Teil von S2**. Er bleibt als Vorlage für S6 stehen. Zusätzlich gilt dort:
> Endpunkt 3 claimt für **alle** Geräte eines Kontos und würde so KeyPackages fremder Geräte verbrauchen; S6 braucht
> deshalb einen gezielten Claim für ein einzelnes Gerät.

Vorlage (S6): Ein Konto registriert ein weiteres Gerät und schreibt eine neue
Geräteliste (S1, Endpunkt 5) → `e2e.device_list_changed` geht an alle Sitzungen (S1-Verhalten, unverändert).
**Jedes Gerät, das schon Mitglied einer DM-Gruppe mit diesem Konto ist** und `e2e.device_list_changed` für dieses
Konto sieht, prüft, ob das neue Gerät schon in seinen lokalen DM-Gruppen mit diesem Konto Mitglied ist; ist es
das nicht, claimt es ein KeyPackage für das neue Gerät (S1, Endpunkt 3, gezielt auf dieses eine Gerät — die
Antwort von Endpunkt 3 claimt für **alle** Geräte eines Kontos, das genügt hier) und erzeugt einen `Add`-Commit
(Abschnitt 2). **Kein Koordinationsproblem mit zwei Geräten, die gleichzeitig hinzufügen wollen:** Der zweite
Versuch bekommt `409 epoch_conflict`, sieht beim Nachholen, dass das Gerät schon drin ist, und lässt es dabei.
**Entfernen von Geräten/Widerruf** ist nicht Teil von S2 (kommt in S6, siehe `_work/m2/scheiben.md`).

## 7. Abnahme Scheibe 2

**Backend (Go-Tests gegen echtes PostgreSQL, mit Gegenprobe):**
- Zwei gleichzeitige Commits auf derselben Epoche: genau einer bekommt `200`, der andere `409 epoch_conflict`
  mit der jetzt gültigen `current_epoch` (20 gleichzeitige Versuche, Test wie S1 „KeyPackage genau einmal“).
- Ein Commit mit falscher Form (nicht lesbar, `content_type` nicht commit, fremde `group_id`, Epoche im Kopf ungleich Anfrage) wird abgelehnt, `current_epoch` bleibt unverändert.
- Welcomes werden je Gerät genau einmal über `GET …/mls/welcomes` ausgeliefert (kein zweites Mal).
- `chat.message.v1` mit `enc="mls"` in einem `mls_enabled=false`-Raum: `400 encryption_not_enabled`; umgekehrt
  `400 encryption_required`.
- Dump der Testdatenbank nach einem Testlauf mit dem Text „geheimer Text 4711“ (E1 Schritt 3/4): Die Zeichenfolge
  steht in **keiner** Spalte, keinem Log (automatisiert `pg_dump` + `grep`, wie S1 beim privaten Schlüssel).

**Frontend (Vitest + genau ein Playwright-Spec mit zwei Browserprofilen gegen den echten Server):**
- A beginnt eine neue DM mit B (beide mit mindestens einem Gerät): `mls_enabled=true`, A sendet „geheimer Text
  4711“, B sieht ihn entschlüsselt **innerhalb von 2 s** (E1 Schritt 3).
- **Manipulation:** Ein Byte im `ciphertext`-Feld wird vor dem Zustellen verändert (Testhilfe im selben Spec,
  kein Fremdserver nötig) → B zeigt „konnte nicht entschlüsselt werden“ statt eines Absturzes oder einer Lücke.
- **Gleichzeitiges Anlegen:** A und B schreiben gleichzeitig die erste Nachricht; beide Nachrichten kommen bei
  beiden entschlüsselt an, es gibt genau eine Gruppe (Abschnitt 1).
- **Veraltete Epoche:** Eine Nachricht auf einer abgelösten Epoche wird mit `409 epoch_conflict` abgelehnt, der
  Client sendet sie nach dem Nachholen erfolgreich neu (Vitest mit Fake-Server reicht).
- (Zweites eigenes Gerät: nicht in S2, siehe Abschnitt 6.)
- DB-Prüfung aus dem Backend-Teil wird im selben Playwright-Lauf nach dem Senden ausgelöst (ein Aufruf des
  Dump-Skripts, kein zweiter Testlauf).

## 8. Schnitt in Aufträge

| Teil | Umfang | Anhaltspunkt Agenten-Schritte |
|---|---|---|
| **Backend Teil A** | Migration `0008_mls_gruppen.sql` (unten), Endpunkt `POST …/mls/commits` samt `epoch`-Logik, `409`-Fall und Anlage bei Epoche 0, Ereignis `mls.commit.v1`-Speicherung in `events` | ~90 |
| **Backend Teil B** | Endpunkte `GET …/mls/welcomes` und `GET /api/v1/e2e/welcomes`, WS-Ereignis `mls.welcome`, `mls_enabled`-Spalte + Durchsetzung in `rooms.Send`/`checkContent` inkl. Epochenprüfung bei Nachrichten (Abschnitt 3/4), Erweiterung `PUT /api/v1/dm/{username}` um `mls_enabled` | ~90 |
| **Frontend** | `clients/web/src/e2e/`: Gruppenanlage (Abschnitt 1), Commit/Welcome-Zustellung ans Backend, Ver-/Entschlüsseln von `chat.message.v1`/`edit`/`delete`, `409`-Nachholen und erneutes Senden, gleichzeitiges Anlegen, Manipulations-Anzeige (Abschnitt 5), UI-Hinweis unverschlüsselt; MLS-Gruppenzustand verschlüsselt in IndexedDB (`secrets`, Name `group:<room_id>`, S1-Speicher) | ~120, ggf. in zwei Teile |

Reihenfolge: Teil A zuerst (Commits/Epochen sind Voraussetzung für alles Weitere), Teil B kann parallel zum
Frontend-Grundgerüst laufen (Welcome-Abholung/`mls_enabled`-Lesen), Frontend zuletzt gegen beide Backend-Teile.

## Datenbank: Migration im Entwurf (`0008_mls_gruppen.sql`)

```sql
-- M2 Scheibe 2: Epochen-Ordnung und Welcomes für MLS-Gruppen (ADR 0016).
ALTER TABLE rooms ADD COLUMN mls_enabled boolean NOT NULL DEFAULT false;

CREATE TABLE mls_groups (
    room_pk       bigint      PRIMARY KEY REFERENCES rooms (id) ON DELETE CASCADE,
    current_epoch bigint      NOT NULL DEFAULT 0,
    created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE mls_welcomes (
    id         bigserial   PRIMARY KEY,
    room_pk    bigint      NOT NULL REFERENCES rooms (id) ON DELETE CASCADE,
    device_id  bytea       NOT NULL REFERENCES e2e_devices (device_id) ON DELETE CASCADE,
    epoch      bigint      NOT NULL,
    welcome    bytea       NOT NULL CHECK (length(welcome) <= 65536),
    created_at timestamptz NOT NULL DEFAULT now(),
    claimed_at timestamptz
);
CREATE INDEX mls_welcomes_free_idx ON mls_welcomes (device_id, id) WHERE claimed_at IS NULL;
```

Commits selbst bekommen **keine** eigene Tabelle: Sie liegen als `events`-Zeilen mit `type = "mls.commit.v1"`
(gleiche Tabelle wie Nachrichten, siehe Abschnitt 2) — eine Gruppe braucht nur `current_epoch` für die
Sperrprüfung, der Verlauf der Commits selbst steht schon vollständig und geordnet in `events`.

## Stand der Umsetzung (nicht Teil des Vertrags selbst, Fortschrittsnotiz)

- **Backend Teil A/B:** gemergt.
- **Frontend Teil 1 (nur Krypto-Schicht, `clients/web/src/e2e/`, keine Oberfläche):** umgesetzt und per
  Vitest belegt (zwei Clients A/B gegen einen Fake-Server, der die Epochen-Ordnung des echten Servers
  nachbildet): `ensureGroup` (Anlage, gleichzeitiges Anlegen mit `409 epoch_conflict`-Auflösung über ein
  Welcome), `joinFromWelcomes`, `encrypt`/`decrypt` (Entschlüsselungsfehler als `{ok:false,reason}`, keine
  Exception), `processCommit` (Anwenden von `mls.commit.v1`-Ereignissen in `seq`-Reihenfolge, eigene schon
  angewendete Commits werden übersprungen) und `sendWithEpochRetry` (Nachholen fehlender Commits bei
  `409 epoch_conflict`, erneutes Senden mit derselben `txn_id`, vom Aufrufer gestellt). Gruppenzustand liegt
  verschlüsselt in IndexedDB (`secrets`, Name `group:<room_id>`, S1-Speicher), per Vitest-Rohdump wie beim
  S1-Test für private Schlüssel geprüft.
- **Nötige Änderung an S1** (dieser Auftrag erlaubte das ausdrücklich): Der lokale Name eines privaten
  KeyPackages in IndexedDB (`kp:<name>`) war in S1 ein Zufallswert; S2 muss beim Beitreten über ein Welcome
  genau das private KeyPackage wiederfinden, dessen öffentlicher `KeyPackageRef` im Welcome als `newMember`
  steht (RFC 9420 §16.8). Der Name ist jetzt der echte `KeyPackageRef` (base64url) statt eines Zufallswerts;
  zusätzlich liegt die öffentliche Hälfte unter `kp-pub:<ref>` (ts-mls verlangt beide Hälften getrennt als
  Argumente von `joinGroup`). Kein neuer Speicherort, keine Änderung am S1-Format der einzelnen Einträge.
- **Frontend Teil 2 (Oberfläche):** umgesetzt. Neues Modul `clients/web/src/mlsRoom.ts` bindet die
  Krypto-Schicht an die Ereigniskette/Oberfläche, ohne selbst `ts-mls` zu importieren: `createInbox`
  verarbeitet eingehende Ereignisse streng seriell (eine Promise-Kette, damit ein Live-Push nie vor einer
  noch laufenden ersten Seite verarbeitet wird), wendet `mls.commit.v1` an (nicht anzeigen) und entschlüsselt
  `chat.*` mit `enc=mls` (Fehler → `content={_e2e_failed:true}`, Vertrag Abschnitt 5: Platzhalter, keine
  Lücke); `sendEncrypted` ruft `ensureGroup` → `sendWithEpochRetry`, übersetzt einen WS-`409 epoch_conflict`
  in `EpochConflictError`. `RoomView.tsx`: Schloss-Symbol (`IconLock`/`IconLockOpen`) je `mls_enabled`,
  Senden/Bearbeiten/Löschen über `sendEncrypted`, ohne bereite E2E-Sitzung klare Ablehnung statt stillem
  Klartext-Rückfall (Abschnitt 4). `Composer.tsx`: `mentionsEnabled`-Prop schaltet die @-Autovervollständigung
  in verschlüsselten Räumen ab. `MessageView.tsx`: Platzhalter „Konnte nicht entschlüsselt werden.“ mit
  Warn-Symbol.
- **Zusammenspiel-Fehler, beim Playwright-Abnahmetest gegen den echten Server gefunden und in
  `clients/web/src/e2e/group.ts` behoben** (Vitest mit Fake-Server/Fake-E2E hatte das nicht gezeigt, weil
  beide nie zweimal denselben Ciphertext entschlüsselten): MLS-Application-Nachrichten haben **Forward
  Secrecy** — RFC 9420 löscht den Generation-Schlüssel sofort nach `processMessage`, ein zweiter
  Entschlüsselungsversuch auf demselben Ciphertext schlägt grundsätzlich fehl, und der **Sender** einer
  Nachricht kann sie über `processMessage` ohnehin nie selbst lesen (Sender-Ratchet, kein Empfängerschlüssel).
  Ohne Gegenmaßnahme zeigte ein Neuladen bei JEDER Seite (Sender wie Empfänger) nur noch „konnte nicht
  entschlüsselt werden“. Behoben mit einem Klartext-Zwischenspeicher je Ciphertext (SHA-256-Hash des
  Ciphertext-Textes als Schlüssel, Wert verschlüsselt in `secrets` wie jedes andere S1-Geheimnis, Name
  `pt:<hash>`): `encryptForGroup` cacht sofort beim Verschlüsseln (deckt den Sender-Fall ab),
  `decryptForGroup` prüft den Cache vor einem `processMessage`-Versuch und cacht bei Erfolg zusätzlich
  (deckt wiederholtes Lesen beim Empfänger ab). Mit Vitest nachgezogen (`group.test.ts`: Sender liest eigene
  Nachricht, Empfänger liest zweimal).

## Abnahme-Ergebnis (Scheibe 2, Teil ABSCHLUSS)

Playwright `clients/web/e2e/m2-dm-verschluesselt.spec.ts`, zwei echte Browserprofile gegen den echten
Server (Chromium, lokal, Muster `m2-geraete.spec.ts`):

- **(a) Senden/Empfangen:** A öffnet eine verschlüsselte DM mit B (Schloss „Ende-zu-Ende verschlüsselt“
  sichtbar), sendet „geheimer Text 4711“; B sieht ihn entschlüsselt nach **~225 ms** (verlangt < 2 s, E1
  Schritt 3), antwortet, A sieht die Antwort.
- **(b) Neuladen:** B lädt neu, beide Nachrichten bleiben lesbar (Klartext-Cache, siehe oben).
- **(c) DB-Prüfung (E1 Schritt 4):** `pg_dump` des Testschemas nach dem Senden enthält „geheimer Text
  4711“ und die Antwort NICHT; Gegenprobe im selben Testlauf (Klartext-Nachricht mit eigenem Marker in
  einem normalen Raum) steht im Dump.
- **(d) Manipulation (E1 Schritt 8):** Ein über `page.routeWebSocket` verändertes Byte im `ciphertext`
  einer eingehenden Nachricht zeigt bei B „Konnte nicht entschlüsselt werden.“ statt einer Lücke oder
  eines Absturzes; eine zweite, unveränderte Nachricht danach bleibt normal lesbar, die Seite läuft
  normal weiter.

Bestehende Klartext-Browsertests (`zaehler-dm`, `m2-geraete`, `admin-nutzerkarte`, `konten`, `raeume`)
bleiben grün; `zuletzt-ton.spec.ts` musste angepasst werden (Hinweis zur Verschlüsselung steht jetzt
unabhängig davon geprüft, ob die Test-DM zwischen den beiden Konten verschlüsselt oder Klartext ist — ein
Wettlauf, dessen Ausgang für den Anruftest nicht die Aussage ist).
