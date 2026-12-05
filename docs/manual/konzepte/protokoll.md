---
titel: Protokoll und Schnittstellen im Überblick
zielgruppe: Entwickler
stand: aktuell
geprüft: 2026-12-05
seit: M1
---

# Protokoll und Schnittstellen im Überblick

Die Planung legt sechs Nahtstellen fest, die früh feststehen müssen, damit spätere Funktionen eigenständig hinzukommen können. Begründung und Einzelheiten stehen im [Entwicklungsplan](../../plan/entwicklungsplan.md) (Abschnitt 5.7), die Entscheidungen zu N2 bis N4 in [ADR 0004](../../adr/0004-ereignisse-rechte-echtzeit.md).

| Nr. | Nahtstelle | Stand |
|---|---|---|
| N1 | Kennungen (`@name:servername`, `!zufall:servername`) | **gebaut**, siehe [Kennungen und Begriffe](kennungen.md) |
| N2 | Ereignis-Hülle | **gebaut** (unten) |
| N3 | Eine zentrale Rechtefunktion `can(benutzer, aktion, ressource)` | **gebaut** in der Form `rights.Can` (unten) |
| N4 | Ein Echtzeit-Kanal (WebSocket) mit Fortsetzungsposition | **gebaut** (unten) |
| N5 | Kurzlebige Fähigkeits-Token (Medien, Editor, Fernhilfe) | geplant (M1, später) |
| N6 | Medien-Sitzung als einheitlicher Typ | geplant (M1, später) |

Die Version der Client-Server-Schnittstelle (`api_version`) steht in `GET /config`. Sie ändert sich nur bei inkompatiblen Änderungen. Alle Endpunkte stehen in [Schnittstellen](../server/schnittstellen.md).

Die maschinenlesbaren Schemas liegen im Repository unter `protocol/schemas/` (JSON Schema, Entwurf 2020-12). Ein Test prüft sie gegen den echten Nachrichtenverkehr des Servers **und** gegen absichtlich falsche Nachrichten.

| Datei | Beschreibt |
|---|---|
| `event.v1.schema.json` | die Ereignis-Hülle |
| `content-chat-message.v1.schema.json` | Inhalt von `chat.message.v1` |
| `content-room-created.v1.schema.json` | Inhalt von `room.created.v1` |
| `ws.client.v1.schema.json` | Nachrichten des Clients im Echtzeit-Kanal |
| `ws.server.v1.schema.json` | Nachrichten des Servers im Echtzeit-Kanal |

## N2: Ereignis-Hülle

Jede Nachricht und jede Änderung in einem Raum ist ein **Ereignis**. Beispiel, so liefert es der Server:

```json
{
  "event_id": "$sc49KCEqCWvjQNiKOfw9H1LpNTyOuQDVgfsDMNzSfSA",
  "room_id": "!a4o5i434zt7bs3wv7zyh7zbnm4:chat.example.org",
  "seq": 2,
  "sender": "@anna:chat.example.org",
  "device_id": "D3fd7e80ca838a59f",
  "type": "chat.message.v1",
  "content": { "body": "Hallo" },
  "enc": "clear",
  "ts": 1796464520986,
  "prev_hash": "$0qND3NhIIM2T2ARHE6gToIEytZlySELfhpsoCEPo_BQ",
  "sig": "K4aymLBT9dZ4zdU4kFl4oRRJyE_hGg6NlPiLsT-tthXrL7jFyDMMOEINkiAi8vPVkHz9VXEFjrJ7Z9niqh-CDA"
}
```

| Feld | Bedeutung |
|---|---|
| `event_id` | `$` und der SHA-256-Hash der kanonischen Form (siehe unten) in Base64url ohne Füllzeichen |
| `room_id` | Raum, in dem das Ereignis steht |
| `seq` | Position im Raum, zählt ab 1 **ohne Lücke** |
| `sender` | Absender (`@name:servername`) |
| `device_id` | Gerät des Absenders; in M1 aus der Sitzung abgeleitet und ohne laufende Nummer |
| `type` | Art mit Version, z. B. `chat.message.v1`. In M1 kann ein Client nur `chat.message.v1` senden; `room.created.v1` schreibt der Server |
| `content` | Inhalt, abhängig von `type`. Nur **ganze Zahlen** sind erlaubt |
| `enc` | in M1 immer `clear` (Klartext) |
| `ts` | Millisekunden seit 1970, Uhr der Datenbank |
| `prev_hash` | `event_id` des Vorgängers; leer bei `seq` 1 |
| `sig` | Ed25519-Signatur **des Servers** über die `event_id` |

### Kanonische Form und Prüfung

Die `event_id` ist der Hash über die **kanonische Form** aller Felder außer `event_id` und `sig`: JSON mit nach den UTF-8-Bytes sortierten Feldnamen, ohne Leerraum, mit eng begrenzter Maskierung. Verboten sind Kommazahlen, Zahlen jenseits von ±2^53−1, doppelte Feldnamen, das Zeichen U+0000 und ungültiges UTF-8. Einen **festen Prüfwert** (unabhängig mit Python nachgerechnet) enthält der Test `TestEventIDKnownValue` in `internal/events`; er dient als Vorlage für eine Gegenprobe in jeder anderen Sprache.

Wer ein Ereignis prüfen will:

1. Den öffentlichen Schlüssel aus `GET /.well-known/shipit/server` lesen (`signing_key`, Ed25519, Base64url).
2. Die kanonische Form bilden, hashen und mit `event_id` vergleichen.
3. Die Signatur über die `event_id` prüfen.
4. Bei einer Folge: `seq` muss ohne Lücke steigen, und `prev_hash` muss auf den Vorgänger zeigen.

Das Go-Paket `internal/events` (`Verify`, `VerifyChain`) macht genau das; seine Tests und die Tests der Schnittstelle weisen nach, dass eine veränderte, umgeordnete oder ausgelassene Folge auffällt.

> **Was diese Signatur beweist und was nicht:** Sie beweist, dass **dieser Server** das Ereignis an dieser Position angenommen hat, und sie macht nachträgliche Änderungen an gespeicherten Ereignissen sichtbar. Sie schützt **nicht** davor, dass der Betreiber des Servers selbst neue Ereignisse erfindet, und sie ist **keine Signatur des Absenders**. Auch das **Abschneiden am Ende** einer Folge fällt nur auf, wenn man die letzte Position vom Server kennt. Die Signatur des Absenders mit Geräteschlüssel folgt mit M2.

> **Der private Signaturschlüssel liegt in der Datenbank** (Tabelle `server_keys`), damit Schlüssel und Ereignisse immer zusammengehören. Ein Datenbankabzug muss deshalb wie ein Geheimnis behandelt werden ([Server betreiben](../server/betrieb.md)).

## N3: Rechte

Es gibt **eine** Funktion, die über Erlaubnis entscheidet: `rights.Can(Handelnder, Aktion, Ressource)`. Sie bekommt fertig geladene Tatsachen (Rolle, Sichtbarkeit des Raums, Mitgliedschaft) und fragt nichts selbst ab; eine unbekannte Aktion wird verweigert. Der Client rechnet nie selbst: Der Server liefert ihm zu jedem Raum die fertigen Antworten (`capabilities`).

| Aktion | Erlaubt für |
|---|---|
| `room.create` | Besitzer |
| `room.manage` (Mitglieder eines privaten Raums ändern) | Besitzer |
| `room.read`, `room.send` in einem **offenen** Raum | jedes Konto dieses Servers |
| `room.read`, `room.send` in einem **privaten** Raum | nur Konten in der Mitgliederliste des Raums. **Auch ein Besitzer ist nicht automatisch Mitglied** |

Antworten bei fehlender Berechtigung: **403** für einen vorhandenen Raum, **404** für einen Raum, den es nicht gibt. Ausnahme: Wer die Besitzer-Rolle nicht hat, bekommt bei der Mitgliederverwaltung immer 403, damit er über die Existenz eines Raums nichts erfährt. Ein Test geht **alle** Endpunkte durch; ein neuer Endpunkt, der nicht in seiner Liste steht, lässt ihn scheitern.

> **Grenze:** Dass ein Nicht-Mitglied bei einem vorhandenen privaten Raum 403 statt 404 bekommt, verrät, dass es eine solche Raumkennung gibt. Weil Raumkennungen 128 Bit Zufall sind, lässt sie sich nicht erraten; ein Nicht-Mitglied lernt sie nur, wenn sie ihm jemand nennt.

## N4: Echtzeit-Kanal

Ein WebSocket unter `/api/v1/ws`. Jede Nachricht ist ein JSON-Textrahmen mit `"v": 1`. Anmeldung über das Sitzungs-Cookie; die `Origin` des Browsers muss **genau** zur öffentlichen Adresse passen (Schema, Host und Port), sonst antwortet der Server mit 403. Programme ohne `Origin` (Bots, Desktop-Client) tragen kein Browser-Cookie und sind mit gültiger Sitzung zugelassen.

**Nachrichten des Clients**

| `type` | Felder | Wirkung |
|---|---|---|
| `ping` | `id` (optional) | Antwort `pong` |
| `subscribe` | `room_id`, `since` (letzte bekannte `seq`, 0 für nichts) | Antwort `ack`, dann alle Ereignisse mit `seq` > `since` als `event` (in Seiten zu 100), danach `synced`, danach live |
| `unsubscribe` | `room_id` | Antwort `ack` |
| `send` | `room_id`, `event_type`, `content`, `txn_id` | Antwort `ack` mit `seq`, `event` und `duplicate` |

**Nachrichten des Servers:** `ready` (nach dem Aufbau, mit dem angemeldeten Konto), `event`, `synced` (alles bis zur aktuellen Position geliefert), `ack`, `since_ahead` (der Client kennt eine spätere Position als der Server, z. B. nach einer Wiederherstellung aus einer Sicherung; er muss neu laden), `unsubscribed` (z. B. Mitgliedschaft entzogen; mit `reason`), `error` (mit `code` und `message`), `pong`.

**Zusagen** (jede ist durch einen Test belegt):

- **Keine Lücken, keine Doppelten:** Die Datenbank ist die einzige Quelle. Eine neue Position weckt die Verbindungen nur; jede liest selbst ab ihrer letzten gesendeten Position. Ein verlorener Weckruf kostet Zeit, nie ein Ereignis.
- **Fortsetzen:** Mit `since` bekommt ein Client nach einem Abbruch genau das Verpasste, in Reihenfolge.
- **Wiederholungsschutz:** Dieselbe `txn_id` desselben Kontos im selben Raum erzeugt **genau ein** Ereignis, auch bei 20 gleichzeitigen Sendungen und nach einem Verbindungsabbruch. Jede Wiederholung bekommt dasselbe Ereignis mit `duplicate: true`. Dieselbe `txn_id` mit **anderem Inhalt** wird mit `txn_conflict` abgelehnt (HTTP 409). Eine abgelehnte oder zurückgerollte Sendung verbraucht keine Position.
- **Rechte gelten laufend:** Wird die Mitgliedschaft entzogen, endet die Zustellung für diesen Raum sofort (`unsubscribed`). Bei jedem `send` wird zusätzlich geprüft, ob die Sitzung noch gilt.
- **Abgemeldete Sitzungen:** Eine ruhende Verbindung prüft alle 10 Sekunden, ob ihre Sitzung noch gilt, und wird sonst geschlossen.
- **Grenzen:** 64 KiB je Nachricht des Clients (größere schließen die Verbindung), höchstens 20 gleichzeitige Verbindungen je Konto (die 21. bekommt 429), höchstens 200 Abonnements je Verbindung. Unbekannte Felder, ungültiges JSON, Binärrahmen und eine falsche Version schließen die Verbindung.

**Noch nicht vorhanden:** eine Begrenzung der Sendehäufigkeit, Bearbeiten und Löschen von Nachrichten, Threads, Anhänge, Anwesenheit und Anrufe. Die Schnittstelle dafür kommt mit den folgenden Scheiben.

## Fehlerformat

Fehler der HTTP-Schnittstelle sind JSON: `{"error": {"code": "…", "message": "…", "field": "…"}}`. `code` ist stabil und für Programme gedacht, `message` ist deutscher Text für Menschen, `field` nennt bei Eingabefehlern das betroffene Feld.
