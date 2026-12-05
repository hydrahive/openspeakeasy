---
titel: ADR 0005: Löschen entfernt den Inhalt, Bearbeiten, Threads
zielgruppe: Entwickler
stand: aktuell
geprüft: 2026-12-05
seit: M1
---

# ADR 0005: Löschen entfernt den Inhalt, Bearbeiten, Threads

Datum: 2026-12-05 · Status: gilt (gebaut und geprüft)

Diese Entscheidung **ändert die Bildung der `event_id` aus [ADR 0004](0004-ereignisse-rechte-echtzeit.md)**. Sie geschieht vor dem ersten Release; es gibt keine Betreiber mit gespeicherten Ereignissen (siehe „Folgen“). ADR 0004 bleibt in allem anderen gültig.

## Problem

Der Plan verlangt für T5: „Löschung verschwindet bei beiden.“ Ein bloßer Grabstein (ein Ereignis „gelöscht“, der Text bleibt gespeichert) blendet die Nachricht nur aus. Der Text bliebe in der Datenbank und in der Schnittstelle lesbar. In einer Coding-Community wird gelöscht, weil jemand versehentlich ein Zugangstoken, ein Passwort oder einen privaten Schlüssel gepostet hat. Dann muss der Inhalt **weg** sein, nicht versteckt.

Gleichzeitig soll die Hash-Kette ([ADR 0004](0004-ereignisse-rechte-echtzeit.md)) prüfbar bleiben: Wer den Inhalt entfernt, darf `event_id` und Signatur nicht ungültig machen.

## Entscheidungen

### 1. Die `event_id` hängt am Inhalts-Hash, nicht am Inhalt

Neue Felder der Hülle: `content_hash`, `content_salt`, `thread_root` und `target`.

- `content_salt`: 16 Zufallsbytes, Base64url ohne Füllzeichen (22 Zeichen), je Ereignis neu.
- `content_hash` = Base64url ohne Füllzeichen von SHA-256 über den UTF-8-Text `content_salt` + `"\n"` + kanonische Form von `content`.
- `event_id` und `sig` werden über die kanonische Form der Felder `room_id`, `seq`, `sender`, `device_id`, `type`, **`content_hash`**, `enc`, `ts`, `prev_hash`, **`thread_root`** und **`target`** gebildet. **`content` und `content_salt` gehen nicht mehr in den Hash ein**, nur ihr Hash.
- `thread_root` (Antwort im Faden: `event_id` der Ursprungsnachricht) und `target` (Ziel einer Bearbeitung oder Löschung) sind **Struktur, kein Text**. Sie stehen in der Hülle, sind signiert und **bleiben beim Löschen erhalten**. Leer, wenn nicht zutreffend; beide zugleich gibt es nie. Sie verraten nach dem Löschen nur „war eine Antwort auf X“ beziehungsweise „betraf Nachricht X“, nie einen Text. Ohne sie wüsste der Client nach dem Löschen nicht mehr, zu welchem Faden eine gelöschte Antwort gehörte.
- **Der Salt ist nötig:** Ohne ihn ließe sich ein kurzer gelöschter Text (`ok`, `ja`, eine PIN) aus dem Hash durch Ausprobieren wiederfinden. Mit Salt, der mit dem Inhalt verschwindet, ist der Hash nach dem Löschen ohne Aussage.

### 2. Löschen entfernt den Inhalt wirklich

Ein Ereignis `chat.delete.v1` mit `content.target` (die `event_id` der Nachricht; auch als Hüllenfeld `target`) schwärzt in derselben Transaktion:

- den Inhalt der **Ursprungsnachricht** (`content` wird `{}`, `content_salt` wird leer),
- den Inhalt **aller Bearbeitungen** dieser Nachricht (`chat.edit.v1`).

`event_id`, `sig`, `seq`, `prev_hash` und `content_hash` bleiben. Die Kette bleibt prüfbar. Ein Ereignis mit leerem `content_salt` heißt **geschwärzt**; sein `content` ist dann immer `{}`. Die Datenbank erzwingt das (`CHECK`).

**Grenzen, offen gesagt:**

- Wer die Nachricht **vor dem Löschen** gelesen hat, hat sie. Löschen holt nichts zurück (Plan 6.2).
- **Datenbanksicherungen**, die vor dem Löschen gemacht wurden, enthalten den Text weiter. Der Betreiber muss das wissen.
- Der Inhalt bleibt in den Sicherungen und Protokollen des Betriebssystems und der Datenbank (z. B. im Schreibprotokoll von PostgreSQL), bis diese rotiert werden.
- Ein Ereignis, das schon an **andere Server** geliefert wurde (M8), lässt sich dort nicht erzwingen zu löschen; das wird mit der Föderation entschieden.
- Der **Hash** der Nachricht bleibt. Er verrät ohne Salt nichts über den Text.

### 3. Bearbeiten

`chat.edit.v1` mit `content.target` und `content.body`; der Server setzt zusätzlich das Hüllenfeld `target`. Der Client zeigt den **jüngsten** Text, markiert die Nachricht als „bearbeitet“.

- **Der alte Text bleibt gespeichert und über die Schnittstelle lesbar**, bis die Nachricht gelöscht wird. Bearbeiten ist **kein** Weg, ein versehentlich gepostetes Geheimnis zu entfernen; dafür gibt es Löschen. Das steht auch in der Bedienungsanleitung.
- Nur der **Verfasser** darf bearbeiten, nur **Textnachrichten** (`chat.message.v1`), nur **nicht gelöschte**. Ein Bearbeiten ändert nie, ob eine Nachricht eine Antwort in einem Faden ist.

### 4. Löschen und Bearbeiten: wer darf

Nur der **Verfasser**, und nur in Räumen, in denen er schreiben darf. **Auch ein Besitzer kann fremde Nachrichten nicht löschen.** Moderation (Löschen fremder Nachrichten mit Protokolleintrag) ist laut Plan M4. Eine Nachricht eines anderen: **403**. Nachricht nicht gefunden (nicht in diesem Raum, kein Textbeitrag): **404**. Bereits gelöscht: **409** `target_deleted`.

Das Recht ist eine Aktion in `rights.Can` (`message.edit`, `message.delete`), kein Sonderfall im Raum-Dienst.

### 5. Threads

Eine Antwort ist eine `chat.message.v1` mit `content.thread_root` (die `event_id` der Ursprungsnachricht). Der Server übernimmt den Wert zusätzlich in das Hüllenfeld `thread_root`.

- Die Ursprungsnachricht muss in **demselben Raum** liegen, eine **Textnachricht** sein, **selbst keine Antwort** (keine verschachtelten Fäden) und **nicht gelöscht** sein.
- Hüllenfeld und Datenbankspalte `thread_root` erlauben es, Antworten ohne Entschlüsseln des Inhalts zuzuordnen (M2) und überstehen das Löschen.
- Eine Antwort erscheint **nicht im Hauptverlauf**, nur im Faden. Am Ursprungsbeitrag steht ein **Zähler** der nicht gelöschten Antworten. Zähler und Zuordnung bildet der **Client** aus den Ereignissen, die er hält; der Server liefert sie nicht zusätzlich.
- Weil der Client immer ein **zusammenhängendes Ende** des Verlaufs hält (die jüngsten Ereignisse, beim Nachladen weiter zurück), liegen Antworten, Bearbeitungen und Löschungen einer geladenen Nachricht stets mit im Bestand: Sie kommen nach ihr.
- Wird die Ursprungsnachricht gelöscht, bleiben die Antworten bestehen; der Faden zeigt „Ursprungsnachricht gelöscht“.

### 6. Wiederholungsschutz

Für `chat.edit.v1` und `chat.delete.v1` gilt dieselbe `txn_id`-Regel wie für Nachrichten. Wird eine Nachricht gelöscht und danach ihre ursprüngliche Sendung mit derselben `txn_id` wiederholt, liefert der Server das (geschwärzte) Ereignis mit `duplicate: true` zurück und prüft den Inhalt nicht mehr (er ist nicht mehr da).

### 7. Darstellung von Code (nur Client)

Die Darstellung ist reine Sache des Clients; der Server speichert Text. Der Client erkennt

- **Codeblöcke:** eine Zeile mit drei Rückwärtsstrichen und optionaler Sprache, Zeilen darunter, bis eine Zeile aus drei Rückwärtsstrichen. Fehlt der Abschluss, reicht der Block bis zum Ende der Nachricht.
- **Code im Text** zwischen einzelnen Rückwärtsstrichen.
- **Diff** (Sprache `diff` oder `patch`): Zeilen mit `+` und `-` werden gefärbt.

Die Hervorhebung wird **ohne `innerHTML`** aus React-Elementen gebaut. Für jeden Block gilt die Invariante: **Der angezeigte und der kopierte Text sind byte-genau der Quelltext** (Zeilenumbrüche, Tabs, Leerzeichen am Zeilenende).

### 8. Neue Abhängigkeiten

Keine. Die Hervorhebung ist eigener, kleiner Code (wenige Sprachen). Das vermeidet eine Bibliothek im ausgelieferten Client und ist Teil dieser Entscheidung; sie lässt sich später durch eine geprüfte Bibliothek ersetzen, ohne die Daten zu ändern.

## Folgen

- **Bruch der Ereignisform vor dem ersten Release.** Datenbanken, die mit der Fassung aus ADR 0004 Ereignisse gespeichert haben, lassen sich nicht umstellen (die `event_id`s und damit die Kette ändern sich). Die Migration `0003` **bricht ab**, wenn Ereignisse der alten Form vorhanden sind, mit einer klaren Meldung: Entwicklungsdatenbanken sind neu anzulegen. Es gibt keine Betreiber mit Daten.
- Ereignisse sind **nicht mehr unveränderlich**: Nur der Inhalt (`content`, `content_salt`) wird beim Löschen geschwärzt, nie ein anderes Feld. Die Datenbank erzwingt, dass ein geschwärztes Ereignis den Inhalt `{}` hat.
- **Löschen verbraucht eine Position**: Die Löschung ist selbst ein Ereignis und bleibt sichtbar (Zeitpunkt, wer, welche Nachricht, aber kein Text).
- **Grenze der Rechteprüfung beim Wiederholen:** Eine Wiederholung mit derselben `txn_id` wird vor der Rechte- und Zielprüfung erkannt. Wer eine Sendung nach einer Löschung wiederholt, bekommt das (geschwärzte) Ursprungsereignis zurück.
- Mit M2 (Verschlüsselung) entfällt die Sonderstellung des Servers: Ein verschlüsseltes Ereignis trägt `content_hash` über den Chiffretext; Löschen entfernt dann den Chiffretext.
- Der Salt macht den Hash für den Absender-Beweis nutzlos, wenn der Inhalt weg ist. Wer später beweisen will, **was** gesagt wurde, kann es nach dem Löschen nicht mehr. Das ist Absicht.
