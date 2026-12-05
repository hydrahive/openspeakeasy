---
titel: Schnittstellen des Servers
zielgruppe: Entwickler, Betreiber
stand: erzeugt
seit: M1
---

<!-- ERZEUGT von tools/gen-config-docs. NICHT von Hand ändern: Änderungen gehen verloren und fallen in der Prüfung auf. -->

# Schnittstellen des Servers

Alle Antworten sind JSON und werden nicht zwischengespeichert. Diese Liste entsteht aus dem Code (`internal/httpapi`); sie enthält genau die Endpunkte, die der Server tatsächlich anbietet.

| Methode | Pfad | Anmeldung | Seit | Beschreibung |
|---|---|---|---|---|
| GET | `/healthz` | keine | M1 | Lebenszeichen für Reverse-Proxy und Überwachung. Verrät keine Konfiguration. |
| GET | `/config` | keine | M1 | Client-Konfiguration: Servername, öffentliche Adresse und Versionen. Hier holt jeder Client alles, was nicht im Build steht (keine Geheimnisse). Ohne feste Adresse in der Konfiguration (Host-Modus) ist `public_base_url` die Adresse, unter der diese Anfrage eingegangen ist. |
| GET | `/.well-known/shipit/server` | keine | M1 | Erkennungsdokument: Clients und später andere Server erfahren hier, wer hinter einem Servernamen steckt, wo er erreichbar ist und mit welchem Schlüssel (`signing_key`, Ed25519) seine Ereignisse signiert sind. |
| POST | `/api/v1/register` | keine (Einladung nötig) | M1 | Legt mit einer Einladung ein Konto an und meldet das Gerät an (setzt das Sitzungs-Cookie). |
| POST | `/api/v1/login` | keine | M1 | Meldet mit Benutzername und Passwort an (setzt das Sitzungs-Cookie). Nach 10 Fehlversuchen in 10 Minuten je Benutzername und je Adresse Sperre (HTTP 429, Kopfzeile Retry-After). |
| POST | `/api/v1/logout` | Sitzung | M1 | Beendet die aktuelle Sitzung sofort und löscht das Cookie. |
| GET | `/api/v1/me` | Sitzung | M1 | Liefert das angemeldete Konto. Der Client nutzt das beim Start, um zu erfahren, ob eine Anmeldung besteht. |
| GET | `/api/v1/sessions` | Sitzung | M1 | Listet die angemeldeten Geräte des Kontos. |
| DELETE | `/api/v1/sessions/{id}` | Sitzung | M1 | Meldet ein eigenes Gerät ab. Wirkt sofort. Fremde Sitzungen lassen sich nicht beenden (404). |
| POST | `/api/v1/password` | Sitzung | M1 | Ändert das Passwort. Alle anderen Geräte werden dabei abgemeldet. |
| GET | `/api/v1/invites` | Sitzung, Rolle Besitzer | M1 | Listet alle Einladungen mit Zustand (offen, verbraucht, abgelaufen, zurückgezogen). Die Token selbst sind nicht abrufbar. |
| POST | `/api/v1/invites` | Sitzung, Rolle Besitzer | M1 | Erstellt eine Einladung und liefert den Einladungslink genau einmal. Das Token wird nur als Hash gespeichert. |
| DELETE | `/api/v1/invites/{id}` | Sitzung, Rolle Besitzer | M1 | Zieht eine Einladung zurück. Schon angelegte Konten bleiben bestehen. |
| GET | `/api/v1/rooms` | Sitzung | M1 | Listet die Räume, die das Konto lesen darf (alle Community-Räume und die eigenen privaten), jeweils mit den fertigen Berechtigungen für die Anzeige. |
| POST | `/api/v1/rooms` | Sitzung, Rolle Besitzer | M1 | Legt einen Raum an (`community` oder `private`). Das Ereignis `room.created.v1` ist seine erste Position (`seq` 1). Wer einen privaten Raum anlegt, ist dessen Mitglied. |
| GET | `/api/v1/rooms/{room}/events` | Sitzung, Leserecht im Raum | M1 | Liefert Ereignisse eines Raums. Mit `after=N` die Ereignisse nach Position N aufsteigend (höchstens `limit`, Standard und Höchstwert 100); mit `before=N` die letzten davor (für das Nachladen älterer Nachrichten; `before=0` liefert die jüngsten). |
| POST | `/api/v1/rooms/{room}/events` | Sitzung, Schreibrecht im Raum | M1 | Sendet ein Ereignis (`chat.message.v1` mit `content.body`, optional `content.thread_root` für eine Antwort im Faden und `content.mentions` (Liste von Kennungen `@name:servername`, jede muss im Text als `@name` vorkommen; höchstens 20; die Person muss den Raum lesen dürfen); `chat.edit.v1` mit `content.target` und `content.body`; `chat.delete.v1` mit `content.target`). `txn_id` ist Pflicht: Dieselbe `txn_id` desselben Kontos im selben Raum erzeugt genau ein Ereignis; eine Wiederholung liefert dasselbe Ereignis mit `duplicate: true`. Bearbeiten und Löschen darf nur der Verfasser (403 sonst; auch ein Besitzer darf fremde Nachrichten nicht löschen). Eine Löschung entfernt den Inhalt der Nachricht und ihrer Bearbeitungen wirklich. |
| PUT | `/api/v1/rooms/{room}/members/{username}` | Sitzung, Rolle Besitzer | M1 | Trägt ein Konto in die Mitgliederliste eines privaten Raums ein. Doppeltes Eintragen ist harmlos. |
| DELETE | `/api/v1/rooms/{room}/members/{username}` | Sitzung, Rolle Besitzer | M1 | Entfernt ein Konto aus der Mitgliederliste eines privaten Raums. Wirkt sofort, auch für offene Echtzeit-Verbindungen. |
| GET | `/api/v1/users` | Sitzung | M1 | Sucht Konten dieses Servers nach Benutzername (Anfang) oder Anzeigename (Teilstück), höchstens 20, ohne das eigene Konto. `q` ist der Suchtext (leer: die ersten 20). Mit `room=<Raumkennung>` erscheinen nur Konten, die diesen Raum lesen dürfen (für Erwähnungen); der Aufrufer muss den Raum selbst lesen dürfen. |
| PUT | `/api/v1/dm/{username}` | Sitzung | M1 | Öffnet die Direktnachricht mit einem anderen Konto und legt sie an, falls es sie noch nicht gibt (201, sonst 200). Für ein Paar gibt es genau einen Raum, gleich wer ihn zuerst öffnet. Es ist ein privater Raum mit zwei Mitgliedern, den auch ein Besitzer nicht lesen kann. Mit dem eigenen Konto: 400 `dm_with_self`; unbekanntes Konto: 404 `user_not_found`. |
| PUT | `/api/v1/rooms/{room}/read` | Sitzung, Leserecht im Raum | M1 | Setzt die Lesemarke des Kontos in diesem Raum auf `seq` (die Marke steigt nur, ein kleinerer Wert ändert nichts; ein Wert hinter dem Ende wird auf das Ende gekürzt). Antwort: die gültige Marke. |
| GET | `/api/v1/rooms/{room}/members` | Sitzung, Leserecht im Raum | M1 | Liefert die Konten, die diesen Raum lesen dürfen (Mitgliederliste): in einem offenen Raum alle Konten dieses Servers, in einem privaten Raum und in einer Direktnachricht die eingetragenen. Je Konto Kennung, Benutzername, Anzeigename und `owner` (ob es Besitzer ist). Besitzer stehen zuerst, danach alphabetisch. Das eigene Konto ist enthalten. |
| POST | `/api/v1/rooms/{room}/attachments` | Sitzung, Schreibrecht im Raum | M1 | Lädt eine Datei in einen Raum hoch. Der Rumpf ist die Datei selbst (roh, kein Formular), ihr Name steht in der Anfrage als `name`. Erlaubt sind bis zu 25 MB (26 214 400 Bytes); der Typ wird aus dem Inhalt erkannt, nicht aus Angaben des Clients. Die Antwort enthält `id`, `name`, `size` und `type`; diese vier Angaben schickt der Client mit der nächsten Nachricht in `content.attachments`. Bis dahin sieht nur der Hochladende die Datei; nicht gesendete Uploads räumt der Server nach einer Stunde auf. Höchstens 20 ungesendete Uploads je Konto. |
| GET | `/api/v1/attachments/{id}/link` | Sitzung, Leserecht im Raum | M1 | Liefert einen kurzlebigen Link (`url`, gültig bis `expires_at`, fünf Minuten) zum Abrufen eines Anhangs. Den Link zu holen verlangt das Leserecht im Raum; den Abruf selbst prüft der Server beim Öffnen noch einmal. |
| GET | `/api/v1/files/{id}` | Abruf-Link (Angabe `t`), Leserecht im Raum | M1 | Liefert die Datei eines Anhangs. Der Zugang ist der kurzlebige Link aus `GET /api/v1/attachments/{id}/link`; zusätzlich muss das Konto den Raum im Moment des Abrufs noch lesen dürfen. Bilder (PNG, JPEG, GIF, WebP) werden zur Anzeige geliefert, alles andere nur als Download (`Content-Disposition: attachment`, Typ `application/octet-stream`). Teilabrufe (`Range`) sind möglich. |
| DELETE | `/api/v1/attachments/{id}` | Sitzung, nur der Hochladende | M1 | Entfernt einen hochgeladenen Anhang, der noch an keiner Nachricht hängt (der Nutzer nimmt ihn vor dem Senden wieder weg). Einen gesendeten Anhang entfernt man, indem man die Nachricht löscht. |
| GET | `/api/v1/ws` | Sitzung (Cookie), Herkunft muss zur öffentlichen Adresse passen | M1 | Echtzeit-Kanal (WebSocket, Nachrichten als JSON mit `v: 1`): `subscribe` mit Fortsetzungsposition `since`, `unsubscribe`, `watch_unread` (Zähler anfordern), `watch_presence` (Anwesenheit anfordern), `send` mit `txn_id`, `ping`. Der Server liefert `event`, `synced`, `ack`, `error`, `since_ahead`, `unsubscribed`, `pong` und, nach den Anforderungen, `unread` und `presence`. Höchstens 20 Verbindungen je Konto, 64 KiB je Nachricht des Clients. |
