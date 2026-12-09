---
titel: Protokoll und Schnittstellen im Überblick
zielgruppe: Entwickler
stand: aktuell
geprüft: 2026-12-06
seit: M1
---

# Protokoll und Schnittstellen im Überblick

Die Planung legt sechs Nahtstellen fest, die früh feststehen müssen, damit spätere Funktionen eigenständig hinzukommen können. Begründung und Einzelheiten stehen im [Entwicklungsplan](../../plan/entwicklungsplan.md) (Abschnitt 5.7), die Entscheidungen zu N2 bis N4 in [ADR 0004](../../adr/0004-ereignisse-rechte-echtzeit.md) und [ADR 0005](../../adr/0005-loeschen-bearbeiten-threads.md) und [ADR 0006](../../adr/0006-direktnachrichten-ungelesen-erwaehnungen.md).

| Nr. | Nahtstelle | Stand |
|---|---|---|
| N1 | Kennungen (`@name:servername`, `!zufall:servername`) | **gebaut**, siehe [Kennungen und Begriffe](kennungen.md) |
| N2 | Ereignis-Hülle | **gebaut** (unten) |
| N3 | Eine zentrale Rechtefunktion `can(benutzer, aktion, ressource)` | **gebaut** in der Form `rights.Can` (unten) |
| N4 | Ein Echtzeit-Kanal (WebSocket) mit Fortsetzungsposition | **gebaut** (unten) |
| N5 | Kurzlebige Fähigkeits-Token (Medien, Editor, Fernhilfe) | **gebaut für Medien** (unten); Editor und Fernhilfe geplant |
| N6 | Medien-Sitzung als einheitlicher Typ | **gebaut** (nur Audio, unten) |

Die Version der Client-Server-Schnittstelle (`api_version`) steht in `GET /config`. Sie ändert sich nur bei inkompatiblen Änderungen. Alle Endpunkte stehen in [Schnittstellen](../server/schnittstellen.md).

Die maschinenlesbaren Schemas liegen im Repository unter `protocol/schemas/` (JSON Schema, Entwurf 2020-12). Ein Test prüft sie gegen den echten Nachrichtenverkehr des Servers **und** gegen absichtlich falsche Nachrichten.

| Datei | Beschreibt |
|---|---|
| `event.v1.schema.json` | die Ereignis-Hülle |
| `content-chat-message.v1.schema.json` | Inhalt von `chat.message.v1` (auch als Antwort im Faden, mit Erwähnungen) |
| `content-chat-edit.v1.schema.json` | Inhalt von `chat.edit.v1` |
| `content-chat-delete.v1.schema.json` | Inhalt von `chat.delete.v1` |
| `content-room-created.v1.schema.json` | Inhalt von `room.created.v1` |
| `content-room-member.v1.schema.json` | Inhalt von `room.member.v1` (M2 S3) |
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
  "content_hash": "hItsOT3rIN1w-UEz2IX9XXe9K6YoW1KAdVsicUmdYX0",
  "content_salt": "9KRB9c3ddF8Hb4WZqx9qEw",
  "thread_root": "",
  "target": "",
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
| `type` | Art mit Version. Ein Client kann `chat.message.v1`, `chat.edit.v1` und `chat.delete.v1` senden; `room.created.v1` schreibt der Server |
| `content` | Inhalt, abhängig von `type`. Nur **ganze Zahlen** sind erlaubt |
| `content_hash` | SHA-256 über `content_salt`, einen Zeilenumbruch und die kanonische Form von `content` (Base64url) |
| `content_salt` | 16 Zufallsbytes (Base64url, 22 Zeichen); **leer, wenn der Inhalt gelöscht wurde** |
| `thread_root` | Antwort im Faden: `event_id` der Ursprungsnachricht; sonst leer. Bleibt beim Löschen |
| `target` | Ziel einer Bearbeitung oder Löschung; sonst leer. Bleibt beim Löschen |
| `enc` | in M1 immer `clear` (Klartext) |
| `ts` | Millisekunden seit 1970, Uhr der Datenbank |
| `prev_hash` | `event_id` des Vorgängers; leer bei `seq` 1 |
| `sig` | Ed25519-Signatur **des Servers** über die `event_id` |

### Inhalte der Ereignistypen

| `type` | `content` | Wer darf |
|---|---|---|
| `chat.message.v1` | `{"body": "Text"}`, als Antwort im Faden zusätzlich `"thread_root": "$…"`, mit Erwähnungen zusätzlich `"mentions": ["@name:servername", …]`, mit Dateien zusätzlich `"attachments": [{"id","name","size","type"}, …]` (höchstens 10; mit Anhang darf `body` leer sein) | jedes Konto mit Schreibrecht im Raum |
| `chat.edit.v1` | `{"target": "$…", "body": "neuer Text"}` | nur der Verfasser der Nachricht |
| `chat.delete.v1` | `{"target": "$…"}` | nur der Verfasser der Nachricht |
| `room.created.v1` | `{"name": "…", "visibility": "community"\|"private"}` | der Server (immer `seq` 1) |
| `room.member.v1` | `{"username": "…", "change": "added"\|"removed"}` | der Server, nur in Ende-zu-Ende-Räumen (M2 S3) |

Ein Text ist höchstens 16 384 Bytes lang und nicht leer. Unbekannte Felder werden abgelehnt.

### Kanonische Form und Prüfung

Die `event_id` ist der Hash über die **kanonische Form** der Felder `room_id`, `seq`, `sender`, `device_id`, `type`, `content_hash`, `enc`, `ts`, `prev_hash`, `thread_root` und `target` (also **nicht** über `content`, `content_salt`, `event_id` und `sig`): JSON mit nach den UTF-8-Bytes sortierten Feldnamen, ohne Leerraum, mit eng begrenzter Maskierung. Verboten sind Kommazahlen, Zahlen jenseits von ±2^53−1, doppelte Feldnamen, das Zeichen U+0000, ungültiges UTF-8 und einzelne UTF-16-Hälften in `\u`-Maskierungen. **Feste Prüfwerte** (unabhängig mit Python nachgerechnet) enthalten die Tests `TestKnownValues` und `TestKnownValuesWithThreadRootAndTarget` in `internal/events`; sie dienen als Vorlage für eine Gegenprobe in jeder anderen Sprache.

Wer ein Ereignis prüfen will:

1. Den öffentlichen Schlüssel aus `GET /.well-known/openspeakeasy/server` lesen (`signing_key`, Ed25519, Base64url).
2. Bei einem Ereignis mit Inhalt: Den Inhalts-Hash aus `content_salt` und `content` neu bilden und mit `content_hash` vergleichen. Bei einem gelöschten Ereignis (`content_salt` leer) muss `content` gleich `{}` sein.
3. Die kanonische Form bilden, hashen und mit `event_id` vergleichen.
4. Die Signatur über die `event_id` prüfen.
5. Bei einer Folge: `seq` muss ohne Lücke steigen, und `prev_hash` muss auf den Vorgänger zeigen.

Das Go-Paket `internal/events` (`Verify`, `VerifyChain`) macht genau das; seine Tests und die Tests der Schnittstelle weisen nach, dass eine veränderte, umgeordnete oder ausgelassene Folge auffällt.

> **Was diese Signatur beweist und was nicht:** Sie beweist, dass **dieser Server** das Ereignis an dieser Position angenommen hat, und sie macht nachträgliche Änderungen an gespeicherten Ereignissen sichtbar. Sie schützt **nicht** davor, dass der Betreiber des Servers selbst neue Ereignisse erfindet, und sie ist **keine Signatur des Absenders**. Auch das **Abschneiden am Ende** einer Folge fällt nur auf, wenn man die letzte Position vom Server kennt. Die Signatur des Absenders mit Geräteschlüssel folgt mit M2.

> **Der private Signaturschlüssel liegt in der Datenbank** (Tabelle `server_keys`), damit Schlüssel und Ereignisse immer zusammengehören. Ein Datenbankabzug muss deshalb wie ein Geheimnis behandelt werden ([Server betreiben](../server/betrieb.md)).

### Bearbeiten und Löschen

- **Bearbeiten** ist ein neues Ereignis. Der Client zeigt den jüngsten Text. **Der alte Text bleibt gespeichert und über die Schnittstelle lesbar**, bis die Nachricht gelöscht wird. Bearbeiten ist deshalb **kein** Weg, ein versehentlich gepostetes Geheimnis zu entfernen.
- **Löschen entfernt den Inhalt wirklich.** Die Löschung ist selbst ein Ereignis (`chat.delete.v1`). In derselben Transaktion werden der Inhalt und das Salz der Nachricht **und aller ihrer Bearbeitungen** entfernt; `content` wird `{}`. `event_id`, `sig`, `content_hash`, `seq`, `thread_root` und `target` bleiben, die Kette bleibt prüfbar. Am laufenden Server geprüft: Nach dem Löschen steht der Text weder in einer Antwort der Schnittstelle noch in der Datenbank.
- **Nur der Verfasser** darf bearbeiten, und nur in Räumen, in denen er schreiben darf. **Löschen** darf der Verfasser, UND wer der Mensch eines Agenten ist (`owner_id`), darf die Nachrichten **seines eigenen Agenten** löschen (Agenten S1-Nachtrag „agent-loeschen“) — bearbeiten bleibt dabei trotzdem ausschließlich dem Verfasser (dem Agenten selbst) vorbehalten. **Auch ein Besitzer kann sonst fremde Nachrichten nicht löschen**; Moderation mit Protokoll kommt mit M4.
- Antworten: Nachricht nicht gefunden oder keine Textnachricht: 404. Fremde Nachricht: 403. Bereits gelöscht: 409 `target_deleted`.

> **Grenzen des Löschens (ehrlich gesagt):** Wer die Nachricht **vor dem Löschen** gelesen hat, behält sie. **Datenbanksicherungen**, die vor dem Löschen angelegt wurden, enthalten den Text weiter; auch Schreibprotokolle der Datenbank halten ihn, bis sie rotiert werden. Was an **andere Server** geliefert wurde (ab M8), lässt sich dort nicht erzwingen zu löschen. Der **Hash** bleibt, verrät aber wegen des Salzes, das mit dem Inhalt verschwindet, nichts über den Text.

### Erwähnungen

`content.mentions` ist eine Liste von Kennungen `@name:servername`. Der Server nimmt die Nachricht **nur** an, wenn: es höchstens 20 sind, keine doppelt, jede der Form entspricht, **jede im Text als `@name` vorkommt**, das Konto existiert und zu **diesem** Server gehört, und die Person **den Raum lesen darf**. Sonst wird die ganze Nachricht abgelehnt (400, `invalid_mentions`, `too_many_mentions`, `mention_not_in_body`, `mention_unknown_user`, `mention_foreign_server`, `mention_cannot_read`) und verbraucht keine Position. Wer sich selbst erwähnt, wird nicht abgelehnt und nicht gezählt. Die Liste steht im signierten Inhalt und verschwindet mit ihm beim Löschen; die Zählung des Servers (`event_mentions`) wird dabei in derselben Transaktion entfernt. Eine **Bearbeitung ändert die Erwähnungen nicht** und kann niemanden nachträglich erwähnen.

### Fäden

Eine Antwort ist eine `chat.message.v1` mit `thread_root`. Die Ursprungsnachricht muss in **demselben Raum** liegen, eine **Textnachricht** sein, **selbst keine Antwort** (keine verschachtelten Fäden) und **nicht gelöscht**. Fehler: 404 `thread_root_not_found`, 400 `thread_root_is_reply`, 409 `thread_root_deleted`. Antworten erscheinen **nicht im Hauptverlauf**; am Ursprung steht ein **Zähler** der nicht gelöschten Antworten. Zähler und Zuordnung bildet der **Client** aus den Ereignissen. Wird der Ursprung gelöscht, bleiben die Antworten bestehen.

## N3: Rechte

Es gibt **eine** Funktion, die über Erlaubnis entscheidet: `rights.Can(Handelnder, Aktion, Ressource)`. Sie bekommt fertig geladene Tatsachen (Rolle, Sichtbarkeit des Raums, Mitgliedschaft) und fragt nichts selbst ab; eine unbekannte Aktion wird verweigert. Der Client rechnet nie selbst: Der Server liefert ihm zu jedem Raum die fertigen Antworten (`capabilities`).

| Aktion | Erlaubt für |
|---|---|
| `room.create` | Besitzer |
| `room.manage` (Mitglieder eines privaten Raums ändern) | Besitzer |
| `room.read`, `room.send` in einem **offenen** Raum | jedes Konto dieses Servers |
| `room.read`, `room.send` in einem **privaten** Raum | nur Konten in der Mitgliederliste des Raums. **Auch ein Besitzer ist nicht automatisch Mitglied** |
| `dm.create` (eine Direktnachricht beginnen), `user.list` (Konten suchen) | jedes angemeldete Konto |
| `room.manage` in einer **Direktnachricht** | niemand (`dm_fixed`): Die zwei Teilnehmer stehen fest, auch für den Besitzer |
| `message.edit` | nur der Verfasser |
| `message.delete` | der Verfasser, UND der Mensch eines Agenten für die Nachrichten seines eigenen Agenten |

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
| `watch_unread` | nichts | Antwort `ack`, dann **einmal der Gesamtstand** aller lesbaren Räume als `unread` (auch mit leerer Liste), danach nur noch Änderungen. Kann jederzeit wiederholt werden und liefert dann wieder den Gesamtstand |
| `watch_presence` | nichts | Antwort `ack`, dann **sofort die vollständige Liste** der Konten, die online sind, als `presence`, danach bei jeder Änderung wieder die vollständige Liste. Kann wiederholt werden |
| `send` | `room_id`, `event_type` (`chat.message.v1`, `chat.edit.v1` oder `chat.delete.v1`), `content`, `txn_id` | Antwort `ack` mit `seq`, `event` und `duplicate` |
| `call_start` | `username`, `id` | Antwort `ack` mit dem Anruf (`call`); der Angerufene bekommt `call_ring` |
| `call_accept` | `call_id` | Antwort `ack` mit dem Anruf; alle Beteiligten bekommen `call_state` |
| `call_decline` | `call_id` | Anruf endet mit Grund `declined` |
| `call_hangup` | `call_id` | Anruf endet (`hangup`, beim Klingeln `cancelled` oder `declined`) |
| `call_mute` | `call_id`, `muted` | Stummschaltung melden; nur im aktiven Anruf; beide bekommen `call_state` |
| `media_join` | `call_id` | Nur Teilnehmer eines **aktiven** Anrufs mit dem Recht `voice.connect`. Antwort `media_token` |
| `media_signal` | `kind` (`offer`, `answer`, `candidate`), `sdp` oder `candidate` | Signalisierung zum Medienserver; `candidate` ist der JSON-Text eines ICE-Kandidaten |

**Nachrichten des Servers:** `ready` (nach dem Aufbau, mit dem angemeldeten Konto), `event`, `synced` (alles bis zur aktuellen Position geliefert), `ack`, `since_ahead` (der Client kennt eine spätere Position als der Server, z. B. nach einer Wiederherstellung aus einer Sicherung; er muss neu laden), `unsubscribed` (z. B. Mitgliedschaft entzogen; mit `reason`), `error` (mit `code` und `message`), `pong` nach `watch_unread` `unread` (`rooms`: je Raum `room_id`, `last_seq`, `unread`, `mentions`) und nach `watch_presence` `presence` (`online`: sortierte Liste der Benutzernamen; Konten ohne offene Verbindung erscheinen nach einer Schonfrist von 3 Sekunden nicht mehr).

**Zusagen** (jede ist durch einen Test belegt):

- **Keine Lücken, keine Doppelten:** Die Datenbank ist die einzige Quelle. Eine neue Position weckt die Verbindungen nur; jede liest selbst ab ihrer letzten gesendeten Position. Ein verlorener Weckruf kostet Zeit, nie ein Ereignis.
- **Fortsetzen:** Mit `since` bekommt ein Client nach einem Abbruch genau das Verpasste, in Reihenfolge.
- **Wiederholungsschutz:** Dieselbe `txn_id` desselben Kontos im selben Raum erzeugt **genau ein** Ereignis, auch bei 20 gleichzeitigen Sendungen und nach einem Verbindungsabbruch. Das gilt auch für Bearbeiten und Löschen. Wird eine Nachricht gelöscht und danach ihre ursprüngliche Sendung wiederholt, liefert der Server das geschwärzte Ereignis zurück; der Text kommt nicht wieder. Jede Wiederholung bekommt dasselbe Ereignis mit `duplicate: true`. Dieselbe `txn_id` mit **anderem Inhalt** wird mit `txn_conflict` abgelehnt (HTTP 409). Eine abgelehnte oder zurückgerollte Sendung verbraucht keine Position.
- **Rechte gelten laufend:** Wird die Mitgliedschaft entzogen, endet die Zustellung für diesen Raum sofort (`unsubscribed`). Bei jedem `send` wird zusätzlich geprüft, ob die Sitzung noch gilt.
- **Abgemeldete Sitzungen:** Eine ruhende Verbindung prüft alle 7 Sekunden, ob ihre Sitzung noch gilt und die Leitung noch lebt (Ping; Antwort binnen 4 Sekunden), und wird sonst geschlossen ([ADR 0008](../../adr/0008-anwesenheit.md)).
- **Grenzen:** 64 KiB je Nachricht des Clients (größere schließen die Verbindung), höchstens 20 gleichzeitige Verbindungen je Konto (die 21. bekommt 429), höchstens 200 Abonnements je Verbindung. Unbekannte Felder, ungültiges JSON, Binärrahmen und eine falsche Version schließen die Verbindung.
- **Drosselung je Konto (Prüfbericht M1):** `send` ist auf `SPEAKEASY_RATE_MESSAGES_PER_SEC` (Standard 5/s) mit Puffer `SPEAKEASY_RATE_MESSAGES_BURST` (Standard 20) begrenzt, `call_start` auf `SPEAKEASY_RATE_CALLS_PER_SEC` (Standard ≈0,33/s, ein Versuch alle 3 s) mit Puffer `SPEAKEASY_RATE_CALLS_BURST` (Standard 3). Wird die Grenze überschritten, antwortet der Server mit dem Fehlercode `rate_limited` statt des üblichen `ack`. Details: [Betrieb](../server/betrieb.md).

Anrufe stehen im Abschnitt „Anrufe und Medien“ unten.

## Anrufe und Medien

Ein privates Gespräch zwischen zwei Konten ([ADR 0010](../../adr/0010-medienserver.md)). Anrufe liegen **nur im Arbeitsspeicher** des Servers; ein Neustart beendet sie. Die Nachrichten stehen in der Tabelle oben; die Server-Nachrichten dazu sind `call_ring` (nur beim Angerufenen), `call_state` (an beide und, bei Annahme, an die übrigen Verbindungen des Angerufenen mit Grund `answered_elsewhere`), `media_token` und `media_signal`.

**Der Anruf** (`call`) hat `call_id`, `caller`, `callee`, `state` (`ringing`, `active`, `ended`), `muted` (je Benutzername) und `started` (Millisekunden). Der Grund eines Endes (`reason`) ist `hangup`, `declined`, `timeout`, `gone`, `cancelled` oder `answered_elsewhere`.

**Zusagen** (jede ist durch einen Test belegt):

- **Klingeln auf allen Verbindungen:** Alle offenen Verbindungen des Angerufenen bekommen `call_ring`; ein neu geöffneter Tab bekommt einen laufenden oder klingelnden Anruf sofort.
- **Annehmen auf einer Verbindung beendet das Klingeln auf den anderen:** Im Browser gemessen **0,02 s** (Grenze im Plan: 1 s, Test T11).
- **Ein Anruf je Konto.** Gründe für eine Abweisung: `call_busy`, `call_offline`, `call_self`, `forbidden`. Ruft B den A an, während A bei B anklingelt, gilt das als Annehmen.
- **Fristen:** Klingeln 30 Sekunden (`timeout`); im aktiven Anruf 10 Sekunden ohne Verbindung einer Seite (`gone`). Schließt der Anrufer beim Klingeln seinen letzten Tab, endet das Klingeln deswegen nicht; nimmt der Angerufene danach an, beginnen die 10 Sekunden mit dem Annehmen (im Test belegt).
- **Fremde erfahren nichts:** Wer nicht an einem Anruf beteiligt ist, bekommt `call_not_found`, auch für fremde Kennungen, die es gibt.
- **Rechte:** Die Aktionen `call.start`, `call.answer` und `voice.connect` laufen über `rights.Can` und werden beim Annehmen und beim Medienbeitritt geprüft. Ein gesperrtes Konto wird sofort abgewiesen.

**Das Fähigkeits-Token (N5)** für `media_join` enthält Sitzung, Benutzername, Recht zum Senden und zum Empfangen und den Ablauf. Es ist mit HMAC-SHA256 signiert und gilt **5 Minuten**. Der Medienserver prüft nur das Token und kennt keine Konten.

**Medien (N6):** Eine Sitzung gehört zu einem Anruf und hat Teilnehmer. Jeder Audio-Track (nur Opus) geht an alle **anderen** Teilnehmer, die Nutzlast unverändert. Der Server schickt ein eigenes Angebot, wenn sich Tracks ändern; bei einer Kollision gewinnt der Server, der Client nimmt sein Angebot zurück. Beantwortet der Client ein Angebot mit einer Antwort, die inhaltlich zwar gültig, aber doppelt oder verspätet ist (z. B. eine Wiederholung nach kurzer Wiederverbindung), meldet der Server nur den Fehler und behält den Teilnehmer. Nur wenn die Antwort die Aushandlung wirklich unbrauchbar macht — die Verbindung bliebe sonst für immer mit einem offenen eigenen Angebot stehen (`have-local-offer`, Pion kann aus diesem Zustand nicht zurückrollen, gemessen) —, beendet der Server diesen Teilnehmer und meldet es dem Anruf-Verwalter wie einen Medienverlust. Das Protokoll erlaubt dem Client danach, mit `media_join` neu beizutreten; **der Web-Client tut das aber (Stand dieses Dokuments) nicht von selbst** — er bricht ab, solange noch eine Sitzung läuft, und würde dem Nutzer den Anruf als beendet anzeigen, statt automatisch neu beizutreten. Ein ICE-Neustart durch den Client wird wie jedes Angebot beantwortet. Die Fehlercodes des Medienteils sind `media_unavailable`, `media_join_failed`, `media_not_joined` und `media_signal_failed`.

**Noch nicht vorhanden:** Video, Gruppen, Bildschirmfreigabe, ein Relay für Netze, die nur Port 443 erlauben, und Ende-zu-Ende-Verschlüsselung der Medien.

## Direktnachrichten, Lesemarken und Zähler

Eine **Direktnachricht** ist ein privater Raum (`kind: "dm"`) mit genau zwei Mitgliedern. Für ein Paar gibt es **genau einen** Raum, gleich wer ihn zuerst öffnet und auch bei gleichzeitigem Öffnen (im Test: 20 gleichzeitige Aufrufe, ein Raum). `PUT /api/v1/dm/{username}` legt ihn an (201) oder liefert ihn (200); die Antwort enthält `peer`, das andere Konto. Der Raumname in der Datenbank ist fest „Direktnachricht“. **Niemand sonst kommt heran, auch kein Besitzer** (lesen, schreiben, eintragen, Lesemarke: 403, am laufenden Server geprüft).

`GET /api/v1/users?q=…[&room=…]` sucht Konten nach Anfang des Benutzernamens oder Teil des Anzeigenamens (höchstens 20, ohne das eigene Konto, ohne abgeschaltete). Die Antwort enthält nur `id`, `username` und `display_name`. Mit `room` erscheinen nur Konten, die den Raum lesen dürfen; der Aufrufer muss ihn selbst lesen dürfen. **Jedes angemeldete Konto kann so alle Konten des Servers finden** (siehe [ADR 0006](../../adr/0006-direktnachrichten-ungelesen-erwaehnungen.md)).

Die **Lesemarke** setzt `PUT /api/v1/rooms/{room}/read` mit `{"seq": N}`. Sie **steigt nur**: Ein kleinerer Wert ändert nichts, ein Wert hinter dem Ende wird auf das Ende gekürzt; die Antwort nennt die gültige Marke.

**Gezählt** (`unread`, davon `mentions`) werden Textnachrichten **anderer** Konten, die **nicht gelöscht** sind, nach der Lesemarke und nicht älter als der Beitritt: in privaten Räumen und Direktnachrichten ab der Position beim Eintragen, in offenen Räumen ab der Anlage des Kontos (auf die Millisekunde). Bearbeitungen, Löschungen und `room.created` zählen nicht; Antworten in Fäden zählen als Nachrichten des Raums. `GET /api/v1/rooms` liefert die Zähler und `kind` mit.

> **Grenze:** Der Server berechnet die Zähler bei jedem Weckruf für alle Räume jeder Verbindung neu, die `watch_unread` gesendet hat. Das ist für 50 bis 200 Konten gedacht und **nicht gemessen**.

## Anhänge

Eine Datei wird in zwei Schritten gesendet ([ADR 0009](../../adr/0009-anhaenge.md)): `POST /api/v1/rooms/{room}/attachments?name=…` mit der Datei als rohem Rumpf liefert `id`, `name`, `size` und `type`; diese vier Angaben stehen danach in `content.attachments` der Nachricht. Beim Senden prüft der Server, dass jeder Anhang vom Absender stammt, zu **diesem** Raum gehört, noch frei ist und in Name, Größe und Typ stimmt; sonst scheitert die Nachricht mit 409 (`attachment_unavailable` oder `attachment_mismatch`) und nichts bleibt halb verknüpft.

- **Grenzen:** 25 MiB (26 214 400 Bytes) je Datei, 413 darüber (auch ohne Längenangabe der Anfrage); leere Datei 400; höchstens 10 Anhänge je Nachricht; höchstens 20 noch nicht gesendete Uploads je Konto (429), auch bei gleichzeitigen Uploads; Drosselung `SPEAKEASY_RATE_UPLOADS_PER_SEC` (Standard 2/s, Puffer 10, 429 `rate_limited`); Tageskontingent `SPEAKEASY_ATTACH_QUOTA_MB` (Standard 500 MiB je 24 h, 429 `quota_exceeded`, auch bei gleichzeitigen Uploads, Prüfbericht M2); Mindest-Freispeicher `SPEAKEASY_ATTACH_MIN_FREE_MB` (Standard 1024 MiB, 507 unabhängig vom Kontingent, Prüfbericht M2).
- **Typ:** wird aus den ersten Bytes erkannt, nicht aus Angaben des Clients. Nur PNG, JPEG, GIF und WebP werden angezeigt, alles andere ist Download.
- **Name:** ohne Pfad (auch Windows-Pfade), ohne Steuer- und Umkehrzeichen, höchstens 200 Zeichen.
- **Link:** `GET /api/v1/attachments/{id}/link` (Leserecht im Raum nötig) liefert einen **Pfad**, der **5 Minuten** gilt. Er trägt eine Signatur über Datei, Konto und Frist; keine dieser drei Angaben lässt sich austauschen.
- **Abruf:** `GET /api/v1/files/{id}?t=…` braucht kein Cookie, prüft aber Form, Signatur, Frist und **das Recht des Kontos im Link im Moment des Abrufs**. Ein noch nicht gesendeter Upload gehört nur dem Hochladenden. Im Host-Modus nur über https.
- **Auslieferung:** Nicht-Bilder mit `Content-Disposition: attachment` und Typ `application/octet-stream`; jede Datei mit `Content-Security-Policy: default-src 'none'; sandbox`, `X-Content-Type-Options: nosniff` und `Cross-Origin-Resource-Policy: same-origin`. Teilabrufe (`Range`) gehen.
- **Löschen:** Löscht der Verfasser die Nachricht, entfernt der Server die Anhänge in derselben Transaktion aus der Datenbank und danach die Dateien. Eine noch nicht gesendete Datei nimmt `DELETE /api/v1/attachments/{id}` weg (nur der Hochladende).

## Ende-zu-Ende-Verschlüsselung (M2 Scheibe 1)

Geräte, Kontoschlüssel, signierte Geräteliste und KeyPackages (MLS, RFC 9420) nach [ADR 0016](../../adr/0016-gruppenverschluesselung-mls.md) und dem Vertrag `docs/entwicklung/m2-s1-vertrag.md`. Die Endpunkte stehen in [Schnittstellen](../server/schnittstellen.md) (`/api/v1/e2e/...`). Der Server prüft bei KeyPackages **nur Form und Bindung** (lesbar als `MLSMessage`, `cipher_suite`, `signature_key` = `device_key`, `ref` nach RFC 9420 §5.2), keine MLS-Logik selbst.

Zwei neue Ereignisse im Echtzeit-Kanal (`ws.server.v1.schema.json`):
- `e2e.key_packages_low`: an die Sitzung, die an das betroffene Gerät gebunden ist, sobald weniger als 10 normale KeyPackages übrig sind.
- `e2e.device_list_changed`: an alle offenen Sitzungen des Servers, nachdem ein Konto eine neue Geräteliste geschrieben hat (S1: ohne gezielte Auswahl der Betroffenen).

## Verschlüsselte Direktnachrichten (M2 Scheibe 2)

Vertrag `docs/entwicklung/m2-s2-vertrag.md`. Eine verschlüsselte Direktnachricht ist eine MLS-Gruppe, deren
Gruppen-ID gleich der `room_id` ist. `POST /api/v1/rooms/{room}/mls/commits` ordnet die Commits je Gruppe über
eine **Epoche**: Der Server nimmt einen Commit nur an, wenn die mitgeschickte `epoch` genau der gespeicherten
entspricht (atomar), sonst `409 epoch_conflict` mit der jetzt gültigen Epoche; die erste Epoche (0) legt der
Server beim ersten erfolgreichen Commit selbst an. Ein angenommener Commit wird als Ereignis `mls.commit.v1`
(`enc = "mls"`) in die normale Ereigniskette des Raums eingetragen — er holt sich also wie jede Nachricht über
die vorhandene `since`-Fortsetzung nach, keine eigene Nachholschnittstelle nötig. Mitgeschickte Welcomes legt
der Server geräteweise ab und liefert sie über `GET /api/v1/rooms/{room}/mls/welcomes` (mit Raumbezug) bzw.
`GET /api/v1/e2e/welcomes` (ohne Raumbezug, für ein Gerät, das offline eingeladen wurde; Antwort zusätzlich mit
`room_id` je Eintrag) — genau einmal je Welcome, wie ein KeyPackage-Claim. Zusätzlich meldet der Server dem
betroffenen, gerade verbundenen Gerät sofort das Ereignis `mls.welcome` (`room_id`, `epoch`, kein Chiffrat —
reiner Weckruf, der Inhalt kommt über die GET-Endpunkte). Geprüft wird **nur Form** (lesbar als `MLSMessage`,
Commit als `wire_format = mls_private_message` mit `content_type = commit`, Welcome als
`wire_format = mls_welcome`, `group_id` passend zum Raum), keine MLS-Logik (ADR 0016).

Nur Räume mit `mls_enabled = true` nehmen Commits und verschlüsselte Nachrichten an (`rooms.mls_enabled`, in
Scheibe 2 nur für Direktnachrichten). `PUT /api/v1/dm/{username}` setzt `mls_enabled = true` beim Anlegen einer
**neuen** DM, wenn zu diesem Zeitpunkt beide Konten mindestens ein nicht widerrufenes Gerät haben (`e2e_devices`,
M2 S1); eine **bestehende** DM bleibt unverändert. `chat.message.v1`/`chat.edit.v1`/`chat.delete.v1` bekommen in
einem `mls_enabled`-Raum `enc = "mls"` mit `content = {"ciphertext":"<base64url>"}` (bei `edit`/`delete`
zusätzlich `target` im Klartext der Hülle); der Server prüft nur, dass der Ciphertext als `MLSMessage` mit
`wire_format = mls_private_message` und `content_type = application` lesbar ist, zu `group_id = room_id` passt
und die Epoche im Kopf gleich der aktuellen `current_epoch` der Gruppe ist (sonst `409 epoch_conflict` mit
`current_epoch`). Ein `mls_enabled`-Raum lehnt `enc = "clear"` ab (`400 encryption_required`), ein normaler Raum
lehnt `enc = "mls"` ab (`400 encryption_not_enabled`) — es gibt pro Raum nie eine Mischung. In einem
verschlüsselten Raum gibt es keine serverseitig geprüften und gezählten Erwähnungen; der Ungelesen-Zähler zählt
jede nicht gelöschte `chat.message.v1` unabhängig von `enc` weiter (ADR 0006 §4).

### Verschlüsselte private Räume (M2 Scheibe 3)

Nach dem Vertrag `docs/entwicklung/m2-s3-vertrag.md`. `POST /api/v1/rooms` mit `"e2e": true` legt einen privaten
Raum mit `mls_enabled = true` an (nur `visibility: private`, sonst `400 invalid_input`; nur mit registriertem Gerät,
sonst `403 device_required`). Alles aus Scheibe 2 (Epochen, Commits, Welcomes, Durchsetzung von `enc`) gilt
unverändert. Neu:

- **`room.member.v1`:** Jede echte Änderung der Mitgliederliste eines solchen Raums (`PUT`/`DELETE
  …/members/{username}`, `POST …/leave`) schreibt in derselben Transaktion `{"username","change"}` mit
  `enc = "clear"` in die Kette. Doppeltes Hinzufügen oder das Entfernen eines Nicht-Mitglieds schreibt nichts.
  Die Geräte der Mitglieder ziehen die MLS-Gruppe per Commit nach. Höchstens 50 Mitglieder (`400 too_many_members`).
- **Sperre nach dem Entfernen:** Solange die letzte Entfernung nicht quittiert ist, lehnt der Server
  verschlüsselte `chat.*` mit `409 membership_pending` ab. Quittiert wird mit `"acks_member_seq": <seq>` in
  `POST …/mls/commits`; der Wert muss auf eine Entfernung in diesem Raum zeigen (sonst `400 invalid_input`),
  steigt nur und steht zusätzlich im gespeicherten `mls.commit.v1`, damit jedes Mitglied ihn prüfen kann.
- **`POST /api/v1/rooms/{room}/leave`:** Austritt aus einem privaten Raum (nicht DM, nicht Community: `400`).

## Anwesenheit

Der Server zählt die offenen Echtzeit-Verbindungen je Konto im Arbeitsspeicher; **nichts davon wird gespeichert** ([ADR 0008](../../adr/0008-anwesenheit.md)). Ein Konto ist online, solange eine Verbindung offen ist, und danach noch 3 Sekunden (Schonfrist gegen Aufblitzen beim Neuladen). Eine still abgerissene Leitung erkennt der Server am ausbleibenden Ping (Takt 7 Sekunden, Antwort binnen 4 Sekunden): rechnerisch höchstens 14 Sekunden bis „offline“ (**nur gerechnet**, nicht gemessen; gemessen ist das ordentliche Schließen: 3,3 Sekunden im Browser). Die Liste enthält alle Konten des Servers, die online sind; es gibt keine Möglichkeit, unsichtbar zu sein.

## Fehlerformat

Fehler der HTTP-Schnittstelle sind JSON: `{"error": {"code": "…", "message": "…", "field": "…"}}`. `code` ist stabil und für Programme gedacht, `message` ist deutscher Text für Menschen, `field` nennt bei Eingabefehlern das betroffene Feld.
