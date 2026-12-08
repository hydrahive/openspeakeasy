---
titel: "Vertrag M3, Scheibe 1: Offene Sprachkanäle mit Push-to-Talk und Sprachaktivierung"
zielgruppe: Entwickler
stand: entwurf
seit: M3
---

# Vertrag M3, Scheibe 1: Offene Sprachkanäle

> **Status: Entwurf** – Vertrag vor dem Bau (2026-12-09). Till: „erst offen, privat später – also mit einplanen.
> Push-to-Talk und Sprachaktivierung wären gut.“

Grundlage: [ADR 0010](../adr/0010-medienserver.md) (eigener Medienserver auf Pion), Plan M3. Kein neues ADR: Der
Medienserver kann schon mehrere Teilnehmer je Sitzung (`mediaSession.participants`, Weiterleitung an alle anderen);
bisher nutzt ihn nur das 1:1-Gespräch. S1 macht daraus dauerhafte Sprachkanäle.

## 0. Was S1 liefert / nicht liefert

- **Ja:** Besitzer legt einen Sprachkanal an (Community, für alle Konten offen). Jeder kann ihn betreten und
  verlassen. Alle im Kanal hören sich. Die Seitenleiste zeigt, wer drin ist und wer gerade spricht.
  Stummschalten, **Push-to-Talk** (Taste im Tab) und **Sprachaktivierung** (Schwelle einstellbar). Höchstens 25
  Teilnehmer je Kanal.
- **Nein (später):** private Sprachkanäle mit Mitgliederliste (**vorbereitet**, Abschnitt 7), Kamera,
  Bildschirm, Ende-zu-Ende für Ton (M3 SFrame), globale Tastenkürzel außerhalb des Tabs (Desktop-App, M6),
  Moderation (anderen stummschalten/rauswerfen).
- Das 1:1-Gespräch (Anrufe in DMs) bleibt **unverändert**.

## 1. Datenmodell

Ein Sprachkanal ist ein **Raum** mit neuer Art `voice` (Migration `0012_sprachkanaele.sql`):
```sql
ALTER TABLE rooms DROP CONSTRAINT rooms_kind_check;           -- unbenannter CHECK aus 0004, Postgres-Name
ALTER TABLE rooms ADD CONSTRAINT rooms_kind_check CHECK (kind IN ('room', 'dm', 'voice'));
```
- `POST /api/v1/rooms` bekommt optional `"kind": "voice"` (Standard `room`). `voice` nur mit `visibility:
  "community"` in S1, sonst `400 invalid_input` (Feld `kind`). Recht: wie Raum anlegen (Besitzer).
- `GET /api/v1/rooms` liefert Sprachkanäle mit `kind: "voice"` mit; dazu `voice: {participants: [{username,
  muted, speaking}]}` (aktueller Stand, siehe Abschnitt 3).
- Ein Sprachkanal hat **keine** Ereigniskette für Nachrichten in S1 (`POST …/events` → `400 not_a_text_room`).
  Text-Chat im Sprachkanal kommt später.

## 2. Beitreten und Ton (WebSocket)

Neue Client-Nachrichten (Muster der bestehenden Anruf-Nachrichten in `internal/httpapi/ws_calls.go`):

| Client → Server | Wirkung |
|---|---|
| `voice_join {room_id}` | Betritt den Kanal. Antwort `ack` + `media_token`-Nachricht wie beim Anruf. Ist das Konto schon in einem anderen Sprachkanal oder Anruf: verlässt es diesen zuerst (ein Konto, ein Gespräch). |
| `voice_leave {room_id}` | Verlässt den Kanal. |
| `voice_state {room_id, muted, speaking}` | Eigener Zustand (Stumm, spricht gerade). `speaking` höchstens 5×/s je Verbindung (Drosselung, sonst `rate_limited`). |
| `media_join {room_id}` | wie heute mit `call_id`, jetzt alternativ mit `room_id` für Sprachkanäle (Fähigkeits-Token Sitzung = `voice:<room_id>`). |
| `media_signal …` | unverändert. |

Server → Client: `voice_participants {room_id, participants: [{username, muted, speaking}]}` an **alle offenen
Verbindungen**, die den Raum sehen dürfen (bei Community: alle), bei jeder Änderung (beitreten, verlassen,
stumm, spricht). Damit sieht die Seitenleiste, wer drin ist, auch ohne selbst drin zu sein.

- **Medien-Sitzung:** `voice:<room_id>`, wird beim ersten Beitritt angelegt und beim letzten Verlassen beendet.
- **Rechte:** `rights.VoiceConnect` (gibt es schon) zum Betreten; `Publish` im Token nur, wenn `VoiceSpeak`
  (neu, in S1 für alle erlaubt; Moderation später).
- **Verbindung weg:** Wie beim Anruf mit Gnadenfrist (`calls.ConnectionLost`-Muster): 15 s, dann gilt der
  Teilnehmer als gegangen. Neuer Tab desselben Kontos ersetzt den alten Teilnehmer (`joinReplacing`).

## 3. Sprechanzeige, Push-to-Talk, Sprachaktivierung (nur Client)

Alles im Browser, der Server leitet nur weiter:
- **Pegel:** WebAudio `AnalyserNode` am eigenen Mikrofon-Track. „Spricht“, wenn der Pegel 150 ms über der
  Schwelle liegt; „spricht nicht“ nach 400 ms darunter.
- **Modus „Sprachaktivierung“ (Standard):** Der Track ist aktiv (`track.enabled = true`), solange „spricht“;
  sonst stumm (`enabled = false`). Schwelle per Regler (Einstellung, `localStorage`), mit Live-Pegelanzeige.
- **Modus „Push-to-Talk“:** Track nur aktiv, solange die PTT-Taste gedrückt ist (Standard: Leertaste außerhalb
  von Eingabefeldern; frei belegbar). Nur im **Tab** (Browser-Grenze; global erst mit Desktop-App M6).
- **Stumm** schlägt beide Modi. Der Client meldet `voice_state` bei jeder Änderung von `muted`/`speaking`.
- Fremde Sprecher: Die Anzeige kommt aus `voice_participants.speaking` (vom jeweiligen Client gemeldet).

## 4. Oberfläche (Web)

- **Seitenleiste:** neue Kategorie „Sprachkanäle“ (Besitzer: „+“ zum Anlegen). Je Kanal die Liste der Teilnehmer
  (Avatar, Name, Symbol stumm, grüner Rand beim Sprechen). Klick auf den Kanal = beitreten.
- **Sprachleiste** unten in der Seitenleiste, solange man in einem Kanal ist: Kanalname, „Verbunden“,
  Knöpfe Stumm, Einstellungen (Modus, PTT-Taste, Schwelle), Verlassen. Gleiches Aussehen wie die Anrufleiste.
- **Einstellungen:** Modus Sprachaktivierung/Push-to-Talk, Taste, Schwelle mit Pegelbalken, Mikrofon (vorhandene
  Geräteauswahl `useMicDevices`).
- Der Hinweis „nicht Ende-zu-Ende verschlüsselt“ steht wie beim Anruf an der Sprachleiste.

## 5. Grenzen

- Höchstens **25** Teilnehmer je Kanal (`409 voice_full`). Der Medienserver leitet jeden Ton an alle anderen
  weiter (n×(n−1) Ströme); für 25 Sprecher mit Opus (~32 kbit/s) sind das am Server ~20 Mbit/s – für den VPS
  vertretbar. Mehr erst mit Messung.
- Kein TURN (ADR 0010): wer den Medien-Port nicht erreicht, hört nichts – wie beim Anruf.

## 6. Abnahme

**Go:** Kanal anlegen (nur community, nur Besitzer); kind=voice in der Liste; `voice_join` legt Sitzung an,
zweiter Beitritt teilt sie, letzter `voice_leave` beendet sie; ein Konto nur in einem Gespräch (Join in Kanal B
verlässt A, Anruf wird beendet); `voice_participants` an Zuschauer; Drosselung `voice_state`; 26. Teilnehmer
`409 voice_full`; Gnadenfrist bei Verbindungsverlust. Medienserver-Test: 3 Pion-Teilnehmer in einer Sitzung,
jeder hört die beiden anderen, keiner sich selbst.

**Vitest:** Sprecherkennung (Pegel → speaking mit 150/400 ms), PTT (Taste gedrückt → enabled), Stumm schlägt beides.

**Playwright (3 Browser, simuliertes Mikrofon):** A legt „Lounge“ an; A, B, C treten bei; jeder empfängt Ton von den
beiden anderen (Bytes steigen, Muster `zuletzt-ton.spec.ts`); Seitenleiste von D (nicht im Kanal) zeigt A, B, C;
B schaltet stumm → bei A sichtbar; C verlässt → bei A und D verschwunden; PTT bei B: ohne Taste kein Ton von B,
mit Taste Ton.

## 7. Privat später (vorbereitet)

Private Sprachkanäle nutzen `visibility: "private"` und die vorhandene Mitgliederliste (`room_members`, S3): Nur
Mitglieder sehen den Kanal und `voice_participants`, nur sie bekommen ein Token. Dafür ist in S1 schon die
Rechteprüfung über `rights.Can(RoomRead)` statt „alle“ zu bauen, damit private Kanäle nur die Zulassung von
`private` in Abschnitt 1 brauchen.

## 8. Schnitt in Aufträge

| Teil | Inhalt | Dateien |
|---|---|---|
| **Backend** | Migration 0012, kind=voice in rooms, WS voice_join/leave/state, voice_participants, media_join mit room_id, Gnadenfrist, Grenze 25, Go-Tests | `internal/rooms`, neue `internal/voice/`, `internal/httpapi/ws_voice.go` |
| **Frontend** | Sprachkanäle in der Seitenleiste, Sprachleiste, Einstellungen, Pegel/PTT/Sprachaktivierung (`src/voice/`), Vitest, Handbuch, Playwright | `clients/web/src/voice/`, `components/VoiceBar.tsx`, Sidebar-Kategorie |
