---
titel: "ADR 0006: Direktnachrichten, Ungelesen-Zähler, Erwähnungen"
zielgruppe: Entwickler
stand: aktuell
geprüft: 2026-12-05
seit: M1
---

# ADR 0006: Direktnachrichten, Ungelesen-Zähler, Erwähnungen

Datum: 2026-12-05 · Status: gilt (gebaut und geprüft)

## Problem

Plan 8.1 verlangt Direktnachrichten zwischen zwei Mitgliedern, Erwähnungen und einen Ungelesen-Zähler. Dabei dürfen die Regeln aus [ADR 0004](0004-ereignisse-rechte-echtzeit.md) und [ADR 0005](0005-loeschen-bearbeiten-threads.md) nicht aufweichen: Rechte nur in `rights.Can`, der Client rechnet keine Berechtigung selbst, Gelöschtes bleibt gelöscht.

## Entscheidungen

### 1. Eine Direktnachricht ist ein privater Raum mit genau zwei Mitgliedern

Es gibt keine eigene Nachrichtentabelle und keinen eigenen Ereignistyp: Alles, was für Räume gebaut ist (Verlauf, Echtzeit, Bearbeiten, Löschen, Fäden, Signatur, Kette), gilt unverändert. Neu sind nur `rooms.kind` (`room` oder `dm`) und `rooms.dm_key`.

- `dm_key` ist `kleinere Konto-ID:größere Konto-ID`. Ein **eindeutiger Index** darauf sorgt dafür, dass es für ein Paar höchstens einen Raum gibt, in welcher Richtung er auch angelegt wird und auch bei gleichzeitigem Anlegen (20 gleichzeitige Aufrufe in beide Richtungen ergeben genau einen Raum, im Test belegt).
- Die Datenbank erzwingt die Form: `kind = 'dm'` heißt `dm_key` gesetzt und `visibility = 'private'`.
- `PUT /api/v1/dm/{username}` legt an (201) oder liefert den vorhandenen Raum (200).
- **Niemand sonst kommt heran, auch kein Besitzer.** Der Besitzer ist wie bei privaten Räumen nicht automatisch Mitglied. `rights.Can` verweigert zusätzlich `room.manage` für eine Direktnachricht (`dm_fixed`): Die Teilnehmer stehen fest.
- Der Raumname in der Datenbank ist fest „Direktnachricht“; angezeigt wird das **andere Konto** (`peer`).

### 2. Neue Rechte `dm.create` und `user.list`

Beide gelten für jedes angemeldete, nicht abgeschaltete Konto. Sie stehen trotzdem in `rights.Can`, damit es nur **eine** Stelle gibt, die Erlaubnis kennt.

**Folge:** Jedes Konto kann die Konten dieses Servers durchsuchen (Benutzername, Anzeigename; nie Rolle oder Hash; höchstens 20 Treffer; das eigene Konto fehlt). Das ist für eine Community mit Einladung gewollt, aber eine Entscheidung: Wer einen Server mit **verdeckten** Mitgliedern betreiben will, braucht später eine Einstellung dafür.

### 3. Erwähnungen stehen im signierten Inhalt

`chat.message.v1` bekommt das optionale Feld `content.mentions`, eine Liste von Kennungen `@name:servername`.

- Der Server prüft: höchstens 20, keine Doppelten, Form stimmt, **jede erwähnte Person muss im Text als `@name` vorkommen** (keine unsichtbaren „Anklingel“-Erwähnungen), das Konto muss es geben, nur Konten **dieses** Servers, und die Person **muss den Raum lesen dürfen** (`rights.Can`). Sonst wird die ganze Nachricht abgelehnt, nicht stillschweigend gekürzt: Eine Erwähnung, die niemand sieht, täuscht den Schreibenden.
- Die Liste liegt im Inhalt und damit im Inhalts-Hash. Sie verschwindet mit dem Inhalt beim Löschen. Zusätzlich legt der Server `event_mentions` an, um Erwähnungen zählen zu können. **Löschen entfernt diese Zeilen in derselben Transaktion.**
- Wer sich selbst erwähnt, wird nicht gespeichert (keine eigene Zahl) und nicht abgelehnt.
- Bearbeiten ändert die Erwähnungen **nicht**: `chat.edit.v1` trägt kein `mentions`. Wird ein Name im bearbeiteten Text entfernt, bleibt die gespeicherte Erwähnung bestehen, und der Client markiert nur Namen, die im jeweils gültigen Text noch stehen. **Bekannte Grenze:** Eine Bearbeitung kann niemanden nachträglich erwähnen.
- Der Client sorgt dafür, dass eine Erwähnung entsteht, wenn jemand einen vorhandenen Namen **von Hand tippt**, nicht nur beim Wählen aus der Liste (`resolveMentions`). Schlägt die Abfrage fehl, geht die Nachricht trotzdem hinaus, nur ohne diese Erwähnung.

### 4. Ungelesen: Lesemarken, vom Server gezählt

Pro Konto und Raum steht in `read_marks` eine Position. `PUT /api/v1/rooms/{room}/read` setzt sie; sie **steigt nur** (`GREATEST`): Ein Gerät mit altem Stand kann die Marke eines anderen nicht zurücksetzen. Eine Position hinter dem Ende wird auf das Ende gekürzt.

**Gezählt wird** (serverseitig, damit alle Geräte dieselbe Zahl sehen):

- Textnachrichten **anderer** Konten (Bearbeitungen, Löschungen und `room.created` zählen nicht),
- die **nicht gelöscht** sind,
- nach der Lesemarke,
- und nicht älter als der **Beitritt**: In privaten Räumen und Direktnachrichten ist das die Position beim Eintragen (`room_members.joined_seq`, genau); in offenen Räumen der Zeitpunkt der Kontoanlage, auf die Millisekunde (eine Nachricht in derselben Millisekunde zählt nicht). Ein neues Konto beginnt nicht mit hunderten „ungelesen“.
- Antworten in Fäden zählen als Nachrichten des Raums (es gibt in M1 keinen Ungelesen-Zähler je Faden).
- `mentions` zählt davon die Nachrichten, in denen **dieses** Konto erwähnt ist.

**Der Client meldet einen Raum nur als gelesen, wenn der Tab sichtbar ist** (`document.visibilityState`). Ein offener Raum in einem verdeckten Tab bleibt ungelesen (im Browser geprüft).

### 5. Zähler kommen über den Echtzeit-Kanal, nur auf Anfrage

Neue Client-Nachricht `watch_unread` (Antwort `ack`). Danach liefert der Server:

- **zuerst den Gesamtstand** aller lesbaren Räume, immer, auch als leere Liste, und
- danach nur noch **Änderungen** (eine Nachricht `unread` mit den geänderten Räumen).

Das schließt neue Räume ein: Beginnt jemand eine Direktnachricht mit dir, erscheint sie ohne Neuladen. Ohne `watch_unread` kommt nie ein `unread` (Bots und alte Clients bleiben unbehelligt). Die Zähler richten sich nach den Rechten: Ein Konto bekommt nie die Zähler eines Raums, den es nicht lesen darf (getestet, auch mit privaten Räumen).

**Grenzen, offen gesagt:**

- Der Server berechnet die Zähler für **alle** Räume des Kontos bei **jedem** Weckruf neu (jede Nachricht auf dem Server weckt jede Verbindung, die Zähler angefordert hat). Das ist für eine Community mit 50 bis 200 Konten genügend einfach und **nicht gemessen**. Wächst es, müssen die Zähler inkrementell geführt werden. Das ist als Aufgabe vor einem öffentlichen Betrieb zu prüfen.
- `GET /api/v1/rooms` rechnet die Zähler bei jedem Aufruf neu.
- Es gibt keine Ruhezeit-Einstellung und keine Benachrichtigung außerhalb der Seite (Töne, Systembenachrichtigung): Das kommt später.

## Folgen

- Migration `0004` ändert keine vorhandenen Daten. Vorhandene Räume werden `kind = 'room'`; vorhandene Mitglieder bekommen `joined_seq = 0` (für sie zählt also alles seit Beginn als ungelesen; vor dem ersten Release gibt es keine solchen Betreiber).
- Neue Schnittstellen: `GET /api/v1/users`, `PUT /api/v1/dm/{username}`, `PUT /api/v1/rooms/{room}/read`; neue Kanal-Nachrichten `watch_unread` und `unread`; neues Feld `content.mentions`.
- Spätere Verschlüsselung (M2): Der Server kann in einem verschlüsselten Raum den Inhalt nicht lesen und deshalb **nicht** prüfen, ob die Person im Text steht. Wie Erwähnungen dann geprüft und gezählt werden, ist eine eigene Entscheidung (offen).
