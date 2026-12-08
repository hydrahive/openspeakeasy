---
titel: "Vertrag M2, Scheibe 6 (Kern): Mehrere Geräte je Konto"
zielgruppe: Entwickler
stand: entwurf
seit: M2
---

# Vertrag M2, Scheibe 6 (Kern): Mehrere Geräte je Konto

> **Status: Entwurf** – Vertrag vor dem Bau. Vorgezogen am 2026-12-08 auf Tills Wunsch („mehrere Geräte
> werden gebraucht“): PC zu Hause, Handy unterwegs, später die Desktop-App. Sicherheitsnummern/Verifizierung
> und die Sicherung (S5) folgen danach, sie sind **nicht** Teil dieses Kerns.

Grundlage: [ADR 0016](../adr/0016-gruppenverschluesselung-mls.md), [S1](m2-s1-vertrag.md) (Geräte, Geräteliste,
KeyPackages, Umbinden 1b), [S2](m2-s2-vertrag.md) (DMs, Abschnitt 6 „Neues Gerät nach Gruppenstart“ als Vorlage),
[S3](m2-s3-vertrag.md) (Räume, Heilen). Kein neues ADR: Das MLS-Modell bleibt, jedes Gerät ist schon heute ein
eigenes Blatt (`identity = "<user_id>/<device_id>"`). Es fehlt nur, dass ein Konto **mehr als ein** Gerät haben kann.

**Gilt für jeden Client.** Alle Abläufe hier sind Server-Endpunkte plus feste, Byte-genau beschriebene Formate mit
Prüfwerten. Web, Desktop und Mobil bauen dasselbe; nichts davon hängt am Browser.

## 0. Das Problem heute (Ist-Stand)

- Der **private Kontoschlüssel** liegt nur auf dem ersten Gerät. Nur er darf die Geräteliste unterschreiben.
- Ein zweites Gerät erzeugt beim Start einen eigenen Kontoschlüssel → `409 account_key_mismatch`, keine Verschlüsselung.
- Folge: Wer im Browser zu Hause verschlüsselt, kann am Handy/zweiten Rechner keine verschlüsselten DMs/Räume nutzen.

## 1. Ablauf „Neues Gerät koppeln“ (für Nutzer)

1. **Neues Gerät** (N): Anmelden mit Benutzername und Passwort wie immer. N merkt, dass das Konto schon einen
   Kontoschlüssel hat, und zeigt: „Dieses Gerät ist noch nicht gekoppelt. Öffne auf einem gekoppelten Gerät
   *Meine Geräte → Gerät koppeln* und gib dort diesen Code ein:“ plus einen **Kopplungscode** (Abschnitt 3).
   Bis zur Kopplung geht auf N alles außer Verschlüsseltem (Klartext-Räume, Anrufe usw.).
2. **Altes Gerät** (A, hat den Kontoschlüssel): Nutzer tippt den Code ein. A zeigt den **Gerätenamen** von N
   und „Koppeln?“. Nach Bestätigung beglaubigt A das Gerät (neue Geräteliste) und schickt N verschlüsselt den
   Kontoschlüssel.
3. N meldet „Gekoppelt“. Ab jetzt holt jedes Gerät, das mit diesem Konto eine verschlüsselte Gruppe teilt,
   N automatisch hinein (Abschnitt 5). **Alter Verlauf** von vor der Kopplung bleibt auf N unlesbar
   (MLS-Eigenschaft; das löst erst S5). Die Oberfläche sagt das ausdrücklich.

Gibt es **kein** gekoppeltes Gerät mehr (alle Browserdaten weg): Ausweg in Abschnitt 7 („Konto zurücksetzen“).

## 2. Neue Endpunkte

Alle mit Sitzung, Fehlerform wie überall. `{device_id}` base64url.

### 2a. Gerät ohne Kontoschlüssel registrieren
`POST /api/v1/e2e/devices` **unverändert**, nur dass `account_key` jetzt weggelassen werden **muss**, wenn das
Konto schon einen hat (wie bisher erlaubt). Neu: Die Antwort enthält `"account_key_set": true|false`. Ein so
registriertes Gerät steht noch in **keiner** Geräteliste und bekommt deshalb von niemandem ein Welcome
(Auth-Regel S1: Gerät muss in der geprüften Liste stehen). Es lädt trotzdem schon KeyPackages hoch.

### 2b. Kopplungsanfrage stellen (auf N)
`POST /api/v1/e2e/pairing` mit `{"device_id":"…","pairing_key":"<X25519 öffentlich, 32 Byte>"}`
→ `201 {"pairing_id":"…","code":"483 921","expires_at":"…"}` (`pairing_id` braucht N für 2e; Nachtrag beim Bau).
- Recht: Sitzung mit Gerät N (Gerät der Sitzung), N gehört dem Konto, N steht noch in keiner Liste.
- Der Server erzeugt den **Kopplungscode**: 6 Ziffern, zufällig, je Konto eindeutig unter den offenen Anfragen,
  gültig **10 Minuten**, höchstens **3 offene** Anfragen je Konto (ältere verfallen).
- Gespeichert: Code-Hash (SHA-256), `user_id`, `device_id`, `pairing_key`, Ablauf, Status.

### 2c. Kopplungsanfrage nachschlagen (auf A)
`POST /api/v1/e2e/pairing/lookup` mit `{"code":"483921"}` (Leerzeichen egal)
→ `200 {"pairing_id":"…","device_id":"…","device_key":"…","display_name":"…","pairing_key":"…","created_at":"…"}`.
- Recht: Sitzung mit Gerät, **gleiches Konto** wie die Anfrage. Fremdes Konto oder falscher Code: `404 pairing_not_found`.
- **Rateschutz:** höchstens 5 Fehlversuche je Konto in 10 Minuten, danach `429 rate_limited`. Ein 6-stelliger
  Code ist damit nicht zu erraten (5 von 1 000 000).

### 2d. Kopplung abschließen (auf A)
`POST /api/v1/e2e/pairing/{pairing_id}/complete` mit
`{"device_list":{"version":…,"list":"…","signature":"…"},"sealed_account_key":"<base64url>"}` → `200`.
- In **einer** Transaktion: Geräteliste schreiben (Prüfungen wie S1 Endpunkt 5, die neue Liste muss N enthalten),
  versiegelten Kontoschlüssel an der Anfrage speichern, Status `completed`.
- Danach WebSocket `e2e.device_list_changed` (wie bisher) und an Ns Sitzung `e2e.pairing_completed {pairing_id}`.
- Abgelaufen/schon erledigt: `409 pairing_closed`.

### 2e. Kontoschlüssel abholen (auf N)
`GET /api/v1/e2e/pairing/{pairing_id}` → `200 {"status":"pending"|"completed"|"expired","sealed_account_key":"…"}`.
- Recht: nur Ns Sitzung (Gerät der Sitzung = `device_id` der Anfrage). `sealed_account_key` nur bei `completed`.
- Nach dem **ersten** Abruf mit `completed` löscht der Server `sealed_account_key` (einmalige Zustellung).
- N fragt nach dem WS-Weckruf ab; ohne Weckruf alle 3 Sekunden, solange die Kopplungsanzeige offen ist.

### 2f. Gerät entfernen (Widerruf)
`DELETE /api/v1/e2e/devices/{device_id}` mit
`{"device_list":{"version":…,"list":"…","signature":"…"}}` → `200`.
- Recht: Sitzung mit Gerät desselben Kontos, das den Kontoschlüssel hat (praktisch: jedes gekoppelte Gerät).
- In einer Transaktion: `revoked_at` setzen, Bindung an Sitzung lösen, offene KeyPackages löschen, neue Liste
  (ohne das Gerät) schreiben. Eigenes Gerät entfernen ist erlaubt (Abmelden mit „Gerät vergessen“).
- Danach `e2e.device_list_changed`; Gruppen entfernen das Gerät per Remove-Commit (Abschnitt 5).

### 2g. Gezieltes Abholen für einzelne Geräte
`POST /api/v1/e2e/users/{user_id}/key-packages/claim` bekommt optional `{"device_ids":["…", …]}`. Mit Liste:
nur diese Geräte (unbekannte/widerrufene stehen in `missing`). Ohne: wie bisher alle. **Neu erlaubt:** das
**eigene** Konto (bisher `400 self_claim`), dann aber nur mit `device_ids` und ohne das Gerät der Sitzung —
nötig, damit ein Gerät die **anderen eigenen** Geräte in eine Gruppe holen kann.

## 3. Kopplungscode und Versiegelung (Byte-genau)

**Kopplungsschlüssel:** N erzeugt ein X25519-Schlüsselpaar nur für diese Kopplung (`pairing_key` = öffentlich,
32 Byte) und hält den privaten Teil nur im Speicher bis zur Abholung.

**Versiegeln (auf A):** HPKE nach RFC 9180, Modus `base`, Suite **DHKEM(X25519, HKDF-SHA256) / HKDF-SHA256 /
AES-128-GCM** (KEM 0x0020, KDF 0x0001, AEAD 0x0001 — dieselbe wie Ciphersuite 0x0001 von MLS).
- `info` = `"openspeakeasy-pairing-v1" ‖ 0x00 ‖ device_id(N, 16 Byte) ‖ user_id (UTF-8)`
- `aad` = leer
- Klartext = privater Kontoschlüssel als **32-Byte-Ed25519-Seed** (RFC 8032), nicht die 64-Byte-Form.
- `sealed_account_key` = `enc (32 Byte) ‖ Chiffrat (32 + 16 Byte)` = 80 Byte, base64url.

**Prüfen (auf N):** Öffnen mit dem privaten Kopplungsschlüssel und demselben `info`. Dann: Der aus dem Seed
abgeleitete öffentliche Schlüssel **muss** gleich dem `account_key` des Kontos sein (S1 Endpunkt 4); sonst
verwerfen und Fehler anzeigen. N speichert den Seed wie das erste Gerät (verschlüsselter Gerätespeicher).

**Warum der Code genügt:** Der Code verbindet N mit der richtigen Anfrage. A zeigt vor dem Bestätigen Ns
Gerätenamen. Der Server sieht nur `pairing_key` und das Chiffrat; ohne Ns privaten Kopplungsschlüssel kann er
den Kontoschlüssel nicht lesen. **Bekannte Grenze (bewusst):** Ein bösartiger Server könnte bei 2c einen eigenen
`pairing_key` unterschieben. Das schließt erst die Verifizierung (Sicherheitsnummer/QR, S6 Teil 2). Für den
Kern steht das im Handbuch unter „Bekannte Grenzen“.

**Prüfwert:** `internal/e2e/testdata/pairing-vector.json` (liegt schon im Repo, erzeugt mit Go `crypto/hpke`,
gegengeprüft mit `@hpke/core` im Web-Client: Öffnen liefert den Seed). Enthält Seed und öffentlichen Kontoschlüssel,
privaten und öffentlichen Kopplungsschlüssel, `device_id`, `user_id`, `info` (hex) und `sealed_account_key`.
HPKE ist zufällig (`enc`); der Prüfwert prüft deshalb **Öffnen**, nicht Versiegeln. Dazu ein Rundlauf-Test je
Seite. Bibliotheken: Go-Standardbibliothek `crypto/hpke` (Go ≥ 1.26), Web `@hpke/core` (schon Abhängigkeit).
Andere Clients: jede RFC-9180-Bibliothek mit dieser Suite.

## 4. Geräteliste mit mehreren Geräten

Format unverändert (S1 „Signaturformat“), `devices` enthält einfach mehrere Einträge, sortiert nach `device_id`.
Jede neue Liste hat `version` = alte + 1. Konflikt (zwei Geräte schreiben gleichzeitig): `409 version_conflict`,
neu lesen, neu bauen, einmal wiederholen.

## 5. Gruppen: alle Geräte eines Kontos

**Soll-Zustand je verschlüsselter Gruppe:** Jedes **nicht widerrufene** Gerät aus der geprüften Geräteliste
jedes Mitglieds ist ein Blatt. Kein Blatt gehört zu einem Gerät, das nicht (mehr) in der Liste steht.

- **Anlegen (DM, S2 `ensureGroup`; Raum, S3 `foundGroup`/`addMembers`):** KeyPackages für **alle** Geräte jedes
  Mitglieds abholen (der Endpunkt tut das schon) **und** für die **anderen eigenen** Geräte (2g). Ein Commit mit
  allen Adds, ein Welcome je neuem Gerät.
- **Heilen** (`healRoom`, S3) rechnet auf **Geräte-Ebene**: Soll = Geräte aus den Listen der Konten, die laut
  `room.member.v1` Mitglied sind (bei DMs: beide Konten). Fehlende Geräte → Add (gezieltes Abholen 2g);
  überzählige (widerrufen/nicht mehr in der Liste) → Remove. Ein Konto ohne Liste wird übersprungen wie bisher.
- **Auslöser:** `e2e.device_list_changed` für ein Konto, mit dem das Gerät eine Gruppe teilt (heute unverdrahtet,
  siehe Task f4d352ec Punkt 2) → `healRoom` für jede betroffene Gruppe. Zusätzlich vor jedem Senden (wie S3).
- **Gleichzeitig heilende Geräte:** Wie S3: der Verlierer bekommt `409 epoch_conflict`, holt nach, rechnet neu.
- **Sendesperre bei Widerruf:** wie S3 bei entfernten Konten: Ein Gerät verschlüsselt nicht, solange seine Gruppe
  ein widerrufenes Gerät enthält; es heilt zuerst.
- **Eigene Nachrichten auf dem anderen eigenen Gerät** sind normale Gruppen-Nachrichten und dort lesbar.

### 5a. Bekannte Lücke: verpasste Kopplung und Widerruf

Die Auth-Regel (S1) prüft ein Blatt gegen die **aktuelle** geprüfte Geräteliste. Wer offline war, während ein
Gerät gekoppelt **und** wieder entfernt wurde, scheitert beim Nachholen am Add-Commit dieses Geräts (es steht in
keiner Liste mehr, die er sieht). Folge: Seine Gruppe hängt bis zum Heilen. Lösung (folgt): Der Server bewahrt
alte signierte Listen auf, der Client akzeptiert ein Blatt, das in **irgendeiner** vom Kontoschlüssel
unterschriebenen Liste stand. Nachweis im Test `clients/web/src/e2e/devices.test.ts` (Kommentar „BEKANNTE LÜCKE“).

## 6. Datenbank (Migration `0011_mehrgeraet.sql`)

```sql
CREATE TABLE e2e_pairings (
    id            bigserial PRIMARY KEY,
    pairing_id    bytea       NOT NULL UNIQUE,      -- 16 Zufallsbytes, nach außen base64url
    user_id       bigint      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    device_id     bytea       NOT NULL REFERENCES e2e_devices (device_id) ON DELETE CASCADE,
    code_hash     bytea       NOT NULL,             -- SHA-256 über die 6 Ziffern + pairing_id
    pairing_key   bytea       NOT NULL CHECK (length(pairing_key) = 32),
    sealed        bytea,                            -- nach complete, nach erster Abholung wieder NULL
    status        text        NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','completed','expired')),
    created_at    timestamptz NOT NULL DEFAULT now(),
    expires_at    timestamptz NOT NULL
);
CREATE INDEX ON e2e_pairings (user_id, status);
```
Fehlversuche für den Rateschutz: vorhandene Drosselung (`internal/ratelimit` o. ä.) wiederverwenden, kein neues System.

## 7. Kein gekoppeltes Gerät mehr

`POST /api/v1/e2e/account/reset` (Sitzung mit Passwort-Bestätigung `{"password":"…"}`): widerruft **alle**
Geräte des Kontos, löscht Kontoschlüssel und Geräteliste. Das aktuelle Gerät startet danach wie ein erstes Gerät
(neuer Kontoschlüssel). Andere sehen „Schlüssel hat sich geändert“ (S1: `account_key_changed`) — die Anzeige dafür
ist S6 Teil 2; im Kern lehnt der Client das ab, wie heute. Die Oberfläche warnt vorher deutlich: „Alle
verschlüsselten Verläufe werden auf allen Geräten unlesbar.“

## 8. Oberfläche (Web, dient als Vorbild für Desktop/Mobil)

- **Meine Geräte:** Liste der verschlüsselten Geräte (Name, seit wann, „dieses Gerät“), Knopf **Gerät koppeln**
  (Codeeingabe → Name anzeigen → Bestätigen), Knopf **Entfernen** je Gerät.
- **Nicht gekoppelt:** dezenter Balken überall: „Dieses Gerät ist noch nicht gekoppelt – verschlüsselte
  Unterhaltungen sind hier nicht lesbar. [Koppeln]“, öffnet die Code-Anzeige. Verschlüsselte DMs/Räume zeigen
  statt des Eingabefelds denselben Hinweis (kein „Senden hat nicht geklappt“).
- Handbuch `docs/manual/clients/web.md`: Abschnitt „Mehrere Geräte“, Grenzen (alter Verlauf, Server-Vertrauen).

## 9. Abnahme

**Go (gegen PostgreSQL, mit Gegenprobe):** Code nur für eigenes Konto nachschlagbar; abgelaufen/erledigt →
`409`; Rateschutz nach 5 Fehlversuchen; `complete` schreibt Liste und Siegel atomar (falsche Signatur → nichts
gespeichert); Siegel nur einmal abholbar und nur durch Ns Sitzung; Widerruf setzt `revoked_at`, löscht Pakete,
schreibt Liste; gezieltes Abholen inklusive eigenes Konto ohne Sitzungsgerät; Prüfwert öffnen.

**Vitest:** Versiegeln/Öffnen Rundlauf und Prüfwert; falscher `account_key` nach dem Öffnen → Fehler;
`healRoom` auf Geräte-Ebene (Add für neues Gerät, Remove für widerrufenes, nichts bei Sollzustand).

**Playwright (echter Server, drei Browser-Kontexte):** A1 (Anna, erstes Gerät), A2 (Anna, zweiter Kontext =
zweites Gerät), B (Ben).
1. A1 und B haben eine verschlüsselte DM mit einer Nachricht „vorher 111“.
2. A2 meldet sich an → Balken „nicht gekoppelt“, Code sichtbar. A1 koppelt mit dem Code (Gerätename sichtbar).
3. A2 zeigt „Gekoppelt“. B schreibt „nachher 222“ → **A1 und A2 lesen es**. A2 schreibt „von A2 333“ → **A1 und B lesen es**.
4. „vorher 111“ ist auf A2 als nicht entschlüsselbar markiert (kein Absturz, keine Lücke).
5. A1 entfernt A2 unter „Meine Geräte“. B schreibt „nach Widerruf 444“ → A1 liest es, **A2 bekommt es nicht lesbar**.
6. Dump: keine der Klartexte in der Datenbank.
Läuft in CI (Chromium) und im Container unter WebKit.

## 10. Schnitt in Aufträge

| Teil | Inhalt |
|---|---|
| **Backend** | Migration 0011, Endpunkte 2a–2g und 7, WS `e2e.pairing_completed`, Prüfwert-Datei, Go-Tests, Schnittstellen-Doku (erzeugt) |
| **Frontend Krypto** | `clients/web/src/e2e/pairing.ts` (HPKE versiegeln/öffnen, Prüfwert), `init()` für Gerät ohne Kontoschlüssel, Liste mit mehreren Geräten, Geräte-Ebene in `ensureGroup`/`foundGroup`/`addMembers`/`healRoom`, Auslöser `e2e.device_list_changed` |
| **Oberfläche + Abnahme** | Meine Geräte (koppeln, entfernen), Balken „nicht gekoppelt“, Code-Anzeige, Handbuch, Playwright Abschnitt 9 |
