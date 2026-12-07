---
titel: "ADR 0016: Gruppenverschlüsselung: MLS mit ts-mls"
zielgruppe: Entwickler
stand: aktuell
geprüft: 2026-12-07
seit: M2
---

# ADR 0016: Gruppenverschlüsselung: MLS mit ts-mls

Datum: 2026-12-07 · Status: gilt · Entscheidet: Plan, Abschnitt 9, O5

## Entscheidung

- Ende-zu-Ende-Verschlüsselung für DMs und private Räume nutzt **MLS (RFC 9420)** über die Bibliothek **`ts-mls`**.
  Die Version ist **exakt auf 2.0.0 gepinnt** (ohne `^`), die Ciphersuite ist **0x0001**
  (`MLS_128_DHKEMX25519_AES128GCM_SHA256_Ed25519`, die Pflicht-Suite des RFC).
- Nur `clients/web/src/e2e/` importiert `ts-mls`. Der übrige Client sieht nur die eigene Schnittstelle (Vertrag:
  [M2, Scheibe 1](../entwicklung/m2-s1-vertrag.md)).
- Den Medienschlüssel für M3 (SFrame) liefert der MLS-Exporter. Ein zweites Verfahren gibt es nicht.
- **Bedingung:** Bevor fremde Betreiber E2E produktiv nutzen, braucht es ein **externes Audit**. Es ist noch nicht beauftragt.
- Die offiziellen MLS-Testvektoren laufen ab Scheibe 1 in unserer CI.

Entschieden hat der Buddy am 2026-12-07 um 20:12, im Auftrag des Auftraggebers („mache das was am besten ist“).

## Begründung (Machbarkeitstest vom 2026-12-07)

- **Prototyp:** Drei Clients liefen im echten Browser (Chromium 153), die Zustellung als Bytes. Die Schritte: Gruppe
  anlegen, Mitglied hinzufügen, Nachricht, drittes Mitglied, Entfernen. **Das entfernte Mitglied kann neue Nachrichten
  nicht entschlüsseln** (`AEAD decrypt failed`), sowohl mit dem alten Zustand als auch nach dem Entfernen-Commit. Der
  Exporter liefert allen verbliebenen Mitgliedern denselben Schlüssel.
- **Kosten:** 35,8 KB gzip; jeder Schritt unter 7 ms.
- **Bibliothek:** MIT-Lizenz (verträglich mit AGPL). Die Tests nutzen die offiziellen MLS-WG-Testvektoren, ihre CI prüft
  das Zusammenspiel mit OpenMLS und MLS++. Es gibt keine Bindung an fremde Datenformate.
- **Post-Compromise-Security:** Jeder Commit erneuert den Gruppenschlüssel. Megolm bietet das nicht.

## Risiken und Gegenmittel

| Risiko | Gegenmittel |
|---|---|
| **Bus-Faktor 1:** praktisch ein Maintainer | Version gepinnt. Testvektoren in unserer CI. Kapselung in `e2e/`, damit ein Wechsel auf OpenMLS-WASM nur diese Schicht trifft |
| **Kein Audit** (laut README der Bibliothek) | externes Audit als Bedingung für fremde Betreiber (oben); bis dahin sagt das Handbuch es deutlich |
| **Private Schlüssel als `Uint8Array`** im JS-Speicher; nicht exportierbare Web-Crypto-Schlüssel gehen mit dieser API nicht | Zustand nur verschlüsselt in IndexedDB, mit einem nicht exportierbaren AES-GCM-Schlüssel. Nach Gebrauch `zeroOutUint8Array` |
| **Zustellung ist unsere Arbeit:** Reihenfolge der Commits, gleichzeitige Commits, Vorrat an KeyPackages | Der Server ordnet die Commits je Gruppe (S2); jedes KeyPackage wird genau einmal ausgegeben, dazu ein Last-Resort-Paket (S1) |
| **Keine Prüfung in WebKit (iOS-Engine)** hier möglich: es fehlt eine Systembibliothek | Echttest auf einem iPhone über den VPS ab Scheibe 2 |

## Alternativen

- **`matrix-sdk-crypto-wasm` (Olm/Megolm, Apache-2.0):**
  - Vorteile: reif, der Kern vodozemac ist auditiert.
  - Nachteile: Megolm hat keine Post-Compromise-Security (die Sitzung wird nur rotiert), es ist an Matrix-Ereignisse,
    To-Device-Nachrichten und Key-Backup gebunden, und das Paket ist 6,1 MB groß.
  - Verworfen.
- **OpenMLS (Rust, MIT):** Der WASM-Weg ist ein Experiment (`openmls-wasm`, nicht veröffentlicht). Bleibt die
  Ausweichlösung, falls `ts-mls` ausfällt.
- **Eigenes Verfahren:** ausgeschlossen (Plan 6.1, „Keine Eigenerfindung“).
