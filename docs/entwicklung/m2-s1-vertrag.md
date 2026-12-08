---
titel: "Vertrag M2, Scheibe 1: Geräte- und Kontoschlüssel, KeyPackages, Geräteliste"
zielgruppe: Entwickler
stand: entwurf
seit: M2
---

# Vertrag M2, Scheibe 1: Geräte- und Kontoschlüssel

> **Status: Entwurf** – Vertrag vor dem Bau; noch nichts davon ist implementiert.

Grundlage: [ADR 0016](../adr/0016-gruppenverschluesselung-mls.md) (MLS mit `ts-mls` 2.0.0, Ciphersuite 0x0001) und
Plan 6.2. Diese Seite ist die Bauanleitung für Backend (`internal/`) und Frontend (`clients/web/src/e2e/`). Beide
bauen parallel gegen diesen Text. Abweichungen nur nach einer Änderung dieser Seite.

## Begriffe und Kodierung

- **Gerät:** ein Browserprofil bzw. ein Client mit eigenem **Ed25519-Signaturschlüssel** (`device_key`). Dieser
  Schlüssel signiert alle KeyPackages des Geräts (`generateKeyPackageWithKey`) und ist der `signature_key` im MLS-Blatt.
- **Kontoschlüssel:** Ed25519 (`account_key`), erzeugt auf dem ersten Gerät. Er beglaubigt die Geräte über die signierte
  **Geräteliste**. In Scheibe 1 hat nur das erzeugende Gerät den privaten Kontoschlüssel; die Weitergabe an andere
  Geräte kommt in S5/S6.
- **Gerätekennung `device_id`:** 16 Zufallsbytes, die der Client erzeugt, in JSON als base64url ohne Auffüllung (22 Zeichen).
- **Binärfelder in JSON:** immer base64url ohne Auffüllung (RFC 4648 §5). Zeiten: RFC 3339 in UTC.
- **Kontokennung** `user_id`: wie bisher `@name:servername`.
- **Fehlerform:** wie überall `{"error":{"code":"…","message":"…","field":"…"}}`. `field` ist optional.

## HTTP-Endpunkte

Alle verlangen eine **Sitzung**, ein deaktiviertes Konto bekommt `403 forbidden` wie bisher. „Eigen“ heißt: Das Gerät
gehört zum Konto der Sitzung. Allgemeine Fehler wie bisher: `401 unauthorized`, `400 invalid_input` (mit `field`),
`413 too_large`.

### 1. Gerät registrieren: `POST /api/v1/e2e/devices`
Anfrage:
```json
{"device_id":"…","device_key":"<32 Byte Ed25519 öffentlich>","display_name":"Firefox am Laptop",
 "account_key":"<32 Byte, nur beim allerersten Gerät des Kontos>"}
```
Antwort `201`: `{"device_id":"…","created_at":"…"}`.

- Der Server **speichert die Sitzung → Gerät**. Weitere Aufrufe dieser Sitzung handeln für dieses Gerät.
- Ist schon ein Kontoschlüssel gesetzt und `account_key` mitgegeben, muss er gleich sein. Wechseln geht in S1 nicht.

Fehler:
- `409 device_exists`: `device_id` gibt es schon.
- `409 account_key_mismatch`: `account_key` weicht vom gespeicherten ab.
- `409 session_has_device`: Die Sitzung hat schon ein anderes Gerät.
- `400 invalid_input`: Länge der Schlüssel, `display_name` über 64 Zeichen.
- `409 too_many_devices`: mehr als 20 aktive Geräte.

### 1b. Gerät an eine neue Sitzung binden: `GET`/`POST /api/v1/e2e/devices/{device_id}/session`
Nachtrag 2026-12-08. Ein Gerät hängt immer an genau **einer** Sitzung. Nach dem Abmelden, einer abgelaufenen
Sitzung oder einem Neustart des Clients mit neuer Anmeldung kennt der Server das Gerät für die neue Sitzung nicht
mehr, alles mit Gerät antwortet `403 device_required`. **Jeder Client** (Web, Desktop, Mobil) ruft deshalb bei
jedem Start mit einem schon vorhandenen Gerät zuerst diesen Ablauf auf, bevor er etwas Verschlüsseltes tut.

1. `GET …/session` liefert `{"challenge":"<base64url, 32 Byte>"}`. Die Challenge gilt nur für diese Sitzung und
   dieses Gerät und etwa 5 bis 10 Minuten (zustandslos, HMAC auf dem Server).
2. Der Client signiert mit dem **privaten Geräteschlüssel** (Ed25519, derselbe wie `device_key`):

   ```
   signierte Bytes = "openspeakeasy-device-bind-v1" ‖ 0x00 ‖ device_id (16 Byte, roh) ‖ challenge (32 Byte, roh)
   ```
3. `POST …/session` mit `{"challenge":"<wie erhalten>","signature":"<base64url, 64 Byte>"}` → `200 {"device_id"}`.
   Hing das Gerät an einer alten Sitzung, verliert diese es. Schon gebunden: ebenfalls `200` (wiederholbar).

Fehler: `404 device_not_found` (gibt es nicht, fremdes Konto oder widerrufen, absichtlich nicht unterschieden),
`400 bad_signature` (Signatur falsch, Challenge zu alt oder für eine andere Sitzung/ein anderes Gerät),
`409 session_has_device` (diese Sitzung hat schon ein anderes Gerät).

**Prüfwert** (base64url ohne Auffüllung; geprüft in `internal/e2e/bind_vector_test.go` und
`clients/web/src/e2e/bind.test.ts`):

| Wert | Inhalt |
|---|---|
| Seed des Geräteschlüssels | Bytes `00 01 02 … 1f` |
| `device_key` | `A6EHv_POEL4dcN0Y50vAmWfk1jCbpQ1fHdyGZBJVMbg` |
| `device_id` | Bytes `d0 d1 … df` = `0NHS09TV1tfY2drb3N3e3w` |
| `challenge` | 32 × `c0` |
| signierte Bytes (hex) | `6f70656e737065616b656173792d6465766963652d62696e642d763100` `d0d1…df` `c0…c0` |
| `signature` | `pXm1mJi8TSSIe7sXts-CVh9WHJf0RNKrayjeyzHTtiCLtZULjGAAn8GrIGV4h8ZrcOe-oolPx-pp1nNh5shVAw` |

Ed25519 ist deterministisch: Ein fremder Client muss mit diesem Seed genau diese Signatur erzeugen.

### 2. KeyPackages hochladen: `POST /api/v1/e2e/devices/{device_id}/key-packages`
Recht: eigenes Gerät **und** das Gerät der Sitzung.

Anfrage:
```json
{"key_packages":["<MLSMessage mls_key_package, TLS-kodiert>", …], "last_resort":"<optional, eines>"}
```
Antwort `200`: `{"stored":10,"available":25}`.

Der Server prüft **nur Form und Bindung**, keine MLS-Logik, die bleibt im Client:
- Bytes lassen sich als `MLSMessage` mit `wire_format = mls_key_package` lesen.
- `cipher_suite = 0x0001`.
- Der `signature_key` im Blatt ist gleich `device_key`.
- Der Server berechnet `ref = KeyPackageRef` (RFC 9420 §5.2, mit SHA-256).

Ein neues `last_resort` ersetzt das alte. Höchstens 100 nicht abgeholte Pakete je Gerät, je Paket höchstens 4 KiB.

Fehler:
- `403 not_your_device`.
- `400 invalid_key_package` mit `field` = Index.
- `400 wrong_ciphersuite`.
- `400 key_mismatch`: `signature_key` ≠ `device_key`.
- `409 duplicate_key_package`: `ref` gibt es schon.
- `409 too_many_key_packages`.

### 3. Je Gerät eines Kontos ein KeyPackage abholen: `POST /api/v1/e2e/users/{user_id}/key-packages/claim`
Recht: Sitzung **mit registriertem Gerät**; `user_id` ist ein beliebiges **anderes** aktives Konto dieses Servers.

Anfrage: `{}`.

Antwort `200`:
```json
{"device_list_version":7,
 "key_packages":[{"device_id":"…","key_package":"…","last_resort":false}, …],
 "missing":["<device_id ohne Paket>"]}
```

- **Genau einmal:** In einer Transaktion je Gerät der aktuellen Geräteliste wird das älteste nicht abgeholte,
  normale Paket genommen (`FOR UPDATE SKIP LOCKED`) und `claimed_at`/`claimed_by_device` gesetzt. Dasselbe Paket geht nie
  ein zweites Mal hinaus.
- **Leerer Vorrat:** Dann kommt das `last_resort`-Paket. Es bleibt liegen, `last_resort: true` (RFC 9420 §16.8).
- Fehlt auch das, steht das Gerät in `missing`. Der Client fügt dieses Gerät später hinzu, das ist **kein** Fehler.
- **Nachfüllen:** Der Server meldet per WebSocket `e2e.key_packages_low` an das Gerät, sobald weniger als 10 normale
  Pakete übrig sind. Das Gerät lädt nach.

Fehler:
- `404 user_not_found`.
- `409 no_device_list`: Das Konto hat noch keine Geräteliste.
- `403 device_required`.
- `400 self_claim`: das eigene Konto, dafür gibt es in S1 keinen Bedarf.
- `429 rate_limited`: mehr als 30 Abrufe je Minute und Sitzung.

### 4. Geräteliste lesen: `GET /api/v1/e2e/users/{user_id}/devices`
Recht: Sitzung (jedes Konto darf jede Liste lesen; Plan 6.2: „öffentlich abrufbar“).

Antwort `200`:
```json
{"user_id":"@anna:example.org","account_key":"…","version":7,
 "list":"<kanonische Bytes, siehe Signaturformat>","signature":"<64 Byte>",
 "updated_at":"…"}
```
Die Bytes werden **wörtlich** geliefert, der Client prüft die Signatur über genau diese Bytes und liest daraus die
Geräte. Fehler: `404 user_not_found`, `404 no_device_list`.

### 5. Geräteliste schreiben: `PUT /api/v1/e2e/users/me/devices`
Recht: eigenes Konto, Sitzung mit registriertem Gerät.

Anfrage: `{"version":8,"list":"…","signature":"…"}`. Antwort `200`: `{"version":8}`.

Der Server prüft:
- Die Signatur mit dem gespeicherten `account_key`.
- `user_id` in den Bytes ist das Konto der Sitzung.
- `version` in den Bytes ist gleich `version` im JSON und **genau gespeicherte + 1** (erste Liste: 1).
- Jedes Gerät in der Liste ist für dieses Konto registriert und nicht widerrufen.

Fehler:
- `400 bad_signature`.
- `409 version_conflict`: Die Antwort enthält die aktuelle `version`, der Client liest neu und versucht es noch einmal.
- `400 unknown_device`.
- `400 user_mismatch`.
- `403 device_required`.

Nach dem Erfolg: Ereignis `e2e.device_list_changed {user_id, version}` an alle Sitzungen, die mit dem Konto einen Raum
teilen (S1: an alle Sitzungen des Servers. Die Menge ist klein, eine Verfeinerung folgt in S2).

## Signaturformat der Geräteliste

**Kanonische Bytes** = UTF-8 eines JSON-Objekts nach **RFC 8785 (JCS)**: Schlüssel sortiert, keine Leerzeichen, Zahlen
als Ganzzahlen. Die Geräte sind aufsteigend nach `device_id` sortiert. Inhalt, genau diese Felder:
```json
{"account_key":"…","devices":[{"added_at":"2026-12-07T19:00:00Z","device_id":"…","device_key":"…","display_name":"…"}],
 "type":"openspeakeasy.device_list.v1","user_id":"@anna:example.org","version":8}
```

- **Signatur:** `Ed25519(account_key_privat, "openspeakeasy device list v1\x00" || kanonische_bytes)`, 64 Byte. Der
  Kontext-Präfix trennt diese Signatur von allen anderen.
- **Gegen Rollback:**
  - `version` steigt streng um 1, der Server lehnt alles andere ab.
  - **Jeder Client merkt sich je Konto die höchste gesehene `version`** in IndexedDB und lehnt eine kleinere Version ab
    („Geräteliste zurückgesetzt“, kein stilles Weiterarbeiten). Das gilt auch gegen einen bösartigen Server.
- **Kontoschlüssel gewechselt:** Weicht der `account_key` von dem ab, den der Client sich gemerkt hat, gilt „Schlüssel
  hat sich geändert“. Die Anzeige dazu kommt in S6; in S1 lehnt der Client ab und protokolliert.

## Datenbank: Migration im Entwurf (`0007_e2e_geraete.sql`)

```sql
-- M2 Scheibe 1: Geräte, Kontoschlüssel, KeyPackages, signierte Geräteliste (ADR 0016).
CREATE TABLE e2e_account_keys (
    user_id     bigint      PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    account_key bytea       NOT NULL CHECK (length(account_key) = 32),
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE e2e_devices (
    device_id    bytea       PRIMARY KEY CHECK (length(device_id) = 16),
    user_id      bigint      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    session_id   bigint      UNIQUE REFERENCES sessions (id) ON DELETE SET NULL,
    device_key   bytea       NOT NULL UNIQUE CHECK (length(device_key) = 32),
    display_name text        NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    revoked_at   timestamptz
);
CREATE INDEX e2e_devices_user_idx ON e2e_devices (user_id) WHERE revoked_at IS NULL;

CREATE TABLE e2e_key_packages (
    id                bigserial   PRIMARY KEY,
    device_id         bytea       NOT NULL REFERENCES e2e_devices (device_id) ON DELETE CASCADE,
    ref               bytea       NOT NULL UNIQUE,
    key_package       bytea       NOT NULL CHECK (length(key_package) <= 4096),
    last_resort       boolean     NOT NULL DEFAULT false,
    created_at        timestamptz NOT NULL DEFAULT now(),
    claimed_at        timestamptz,
    claimed_by_device bytea       REFERENCES e2e_devices (device_id) ON DELETE SET NULL
);
-- Abholen: ältestes freies normales Paket je Gerät.
CREATE INDEX e2e_key_packages_free_idx ON e2e_key_packages (device_id, id)
    WHERE claimed_at IS NULL AND NOT last_resort;
-- Höchstens ein Last-Resort-Paket je Gerät.
CREATE UNIQUE INDEX e2e_key_packages_last_resort_key ON e2e_key_packages (device_id) WHERE last_resort;

CREATE TABLE e2e_device_lists (
    user_id    bigint      PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    version    bigint      NOT NULL CHECK (version >= 1),
    list       bytea       NOT NULL,
    signature  bytea       NOT NULL CHECK (length(signature) = 64),
    updated_at timestamptz NOT NULL DEFAULT now()
);
```

Abgeholte Pakete löscht ein Aufräumlauf nach 7 Tagen. Private Schlüssel kommen **nie** in die Datenbank.

## Client-Schnittstelle `clients/web/src/e2e/`

Nur diese Schicht importiert `ts-mls` (exakt `2.0.0`, dazu `@hpke/core`, `@noble/hashes` und `@noble/ciphers`, ebenfalls
exakt gepinnt). Der übrige Client nutzt nur:

```ts
export type DeviceId = string            // base64url, 16 Byte
export interface DeviceInfo { deviceId: DeviceId; deviceKey: Uint8Array; displayName: string; addedAt: string }
export interface VerifiedDeviceList { userId: string; accountKey: Uint8Array; version: number; devices: DeviceInfo[] }

export interface E2E {
  /** Öffnet bzw. legt den Gerätespeicher an. Beim ersten Mal: Geräte-, ggf. Kontoschlüssel, Registrierung (1),
   *  erste Geräteliste (5), 25 KeyPackages + 1 Last-Resort (2). Idempotent. */
  init(opts: { userId: string; displayName: string }): Promise<{ deviceId: DeviceId; isNewDevice: boolean }>
  /** Lädt nach, wenn weniger als 10 Pakete übrig sind (auf e2e.key_packages_low). */
  replenishKeyPackages(): Promise<number>
  /** Holt und prüft die Geräteliste (Signatur, Rollback, Kontoschlüssel gemerkt). Wirft E2EError. */
  fetchDeviceList(userId: string): Promise<VerifiedDeviceList>
  /** Holt je Gerät eines Kontos ein KeyPackage (3); prüft jedes gegen die Geräteliste. Für S2. */
  claimKeyPackages(userId: string): Promise<{ deviceId: DeviceId; keyPackage: Uint8Array; lastResort: boolean }[]>
  /** Löscht den lokalen Gerätespeicher (Abmelden mit „Gerät vergessen“). */
  wipe(): Promise<void>
}
export class E2EError extends Error {
  code: "bad_signature" | "rollback" | "account_key_changed" | "unknown_device" | "key_mismatch" | "storage" | "server"
}
export function createE2E(api: { fetch: typeof fetch }): E2E
```

**Speicher in IndexedDB** (Datenbank `openspeakeasy-e2e-<serverkennung>-<user_id>`):

| Store | Schlüssel | Inhalt |
|---|---|---|
| `wrap` | `"key"` | `CryptoKey` AES-GCM 256, erzeugt mit `extractable: false`, Verwendung `encrypt`/`decrypt`. IndexedDB speichert ihn als Objekt, die Rohbytes sind nie lesbar |
| `secrets` | Name (`device`, `account`, `kp:<ref>`, später `group:<id>`) | `{ v: 1, iv: 12 Byte, ct: AES-GCM(wrap, iv, Klartext, AAD = UTF-8 des Namens) }`. Klartext: `device` = privater Geräteschlüssel; `account` = privater Kontoschlüssel; `kp:<ref>` = `privateKeyPackageEncoder` |
| `meta` | `deviceId`, `seen:<user_id>` | unverschlüsselt: eigene Geräte-ID; je Konto `{accountKey, maxVersion}` (Rollback-Schutz) |

- Für jede Verschlüsselung gibt es einen neuen Zufalls-`iv`. Entschlüsselte `Uint8Array` werden nach Gebrauch mit
  `zeroOutUint8Array` geleert.
- Geht `wrap` verloren, etwa weil der Browser die Daten gelöscht hat, ist das Gerät neu. Es meldet sich als neues Gerät an
  (Wiederherstellung kommt in S5).

**Regel für den Authentifizierungsdienst** (`AuthenticationService.validateCredentialBatch`, ersetzt
`unsafeTestingAuthenticationService`). Ein Credential gilt nur, wenn **alle** Bedingungen erfüllt sind:
1. `credentialType = basic` und `identity` = UTF-8 von `"<user_id>/<device_id>"`.
2. Die Geräteliste von `user_id` ist mit `fetchDeviceList` geprüft: Signatur, keine kleinere `version` als gesehen, gleicher `account_key`.
3. `device_id` steht in der Liste, **und** `signaturePublicKey` ist gleich dem `device_key` dort.

Sonst lautet das Ergebnis „abgelehnt“ mit dem passenden `E2EError.code`. Es gibt keinen Rückfall auf „ok“.

## Abnahme Scheibe 1

**Backend (Go-Tests gegen echtes PostgreSQL, jeweils mit Gegenprobe):**
- Alle fünf Endpunkte halten Recht und Fehlercodes dieser Seite ein.
- Ein KeyPackage wird bei 20 parallelen Abrufen **genau einmal** ausgegeben.
- Ein leerer Vorrat liefert das Last-Resort-Paket bzw. `missing`.
- Ein KeyPackage mit falscher Ciphersuite oder fremdem `signature_key` wird abgelehnt.
- Die Geräteliste wird abgelehnt bei falscher Signatur, bei `version` ungleich gespeicherte + 1 und bei unbekanntem Gerät.
- Ein Dump nach dem Testlauf enthält keine 32 Byte, die einem privaten Schlüssel aus dem Test entsprechen.

**Frontend (Vitest und Playwright, zwei Browserprofile gegen den echten Server):**
- `init` registriert beim ersten Start und ist beim zweiten Start idempotent.
- A holt die Geräteliste von B und B die von A, beide geprüft. A holt ein KeyPackage von B, das einen MLS-Beitritt
  ermöglicht, wie im Spike.
- Die Geräteliste wird mit `E2EError` abgelehnt, wenn das Signaturbyte verändert ist (`bad_signature`), bei einer
  kleineren Version (`rollback`) und bei einem anderen Kontoschlüssel (`account_key_changed`).
- Ein Credential mit unbekanntem Gerät lehnt der Authentifizierungsdienst ab.
- `CryptoKey` in `wrap` meldet `extractable === false`.
- Der IndexedDB-Inhalt enthält keinen privaten Schlüssel im Klartext.
- **Testvektoren in der CI:** Die offiziellen MLS-WG-Vektoren (`mlswg/mls-implementations`, Ordner `test-vectors/`,
  Commit fest gepinnt, Lizenz vor Übernahme prüfen) laufen als Vitest gegen `ts-mls` 2.0.0. Mindestens für
  `crypto-basics`, `key-schedule`, `message-protection`, `welcome` und `tree-validation`, beschränkt auf Ciphersuite 1.

  **Ergebnis (geprüft 2026-12-07):** Das Quell-Repository hat keine erkennbare Lizenzdatei (siehe
  [`THIRD_PARTY.md`](../../THIRD_PARTY.md)); die Dateien liegen deshalb nicht im Repository, sondern werden von
  `tools/mls-vectors/fetch.sh` zur Laufzeit vom gepinnten Commit geladen und per SHA-256 geprüft
  (`clients/web/src/e2e/vectors/*.test.ts`). `ts-mls` 2.0.0 exportiert aus seinem öffentlichen Einstiegspunkt
  (`"ts-mls"`) keine der Low-Level-Funktionen, die die Vektoren eigentlich verlangen (z. B. `SignWithLabel`,
  `DeriveSecret`, `RefHash`, `protect`/`unprotectPrivateMessage`, `initializeEpoch`, `resolution`, `treeHash`,
  `verifyLeafNodeSignature` sind alle intern). Echt geprüft wird deshalb, was mit der öffentlichen API möglich
  ist, der Rest steht als `it.skip` mit einer Zeile Begründung:
  - `crypto-basics`: HPKE-Schlüssel aus `encrypt_with_label` import-/exportieren und damit roh ver-/entschlüsseln
    (1 geprüft, 6 übersprungen: SignWithLabel/VerifyWithLabel, DeriveSecret, DeriveTreeSecret, ExpandWithLabel,
    EncryptWithLabel/DecryptWithLabel, RefHash sind nicht öffentlich).
  - `key-schedule`: `exporter.secret` (`mlsExporter`) und `external_pub` (`HPKE.DeriveKeyPair`) für jede Epoche
    nachgerechnet (2 geprüft, 1 übersprungen: die vollständige Schlüsselplan-Kette braucht `initializeEpoch`,
    nicht öffentlich).
  - `message-protection`: alle 5 Wire-Formate (`proposal_pub/_priv`, `commit_pub/_priv`, `application_priv`)
    dekodiert und byte-genau wieder encodiert (5 geprüft, 3 übersprungen: die eigentliche Ver-/Entschlüsselung
    braucht `protect`/`unprotectPrivateMessage`, nicht öffentlich).
  - `welcome`: Welcome- und KeyPackage-Nachricht dekodiert/re-encodiert, `KeyPackageRef` passt zu einem Eintrag
    in `welcome.secrets` (3 geprüft, 1 übersprungen: das Entschlüsseln der Gruppeninfo und die
    Signatur-/Tag-Prüfung brauchen `decryptGroupSecrets`/`decryptGroupInfo`/`verifyGroupInfoSignature`, nicht
    öffentlich).
  - `tree-validation`: nur Formprüfung der geladenen Datei (gültiges Hex, passende Längen); kein öffentlicher
    Decoder für den TLS-serialisierten `RatchetTree` vorhanden, daher alle 3 eigentlichen Prüfungen
    (`resolution`, `treeHash`, `verifyParentHashes`/`verifyLeafNodeSignature`) übersprungen.
