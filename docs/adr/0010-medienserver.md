---
titel: "ADR 0010: Eigener Medienserver (SFU) auf Pion"
zielgruppe: Entwickler
stand: aktuell
geprüft: 2026-12-06
seit: M1
---

# ADR 0010: Eigener Medienserver (SFU) auf Pion

Datum: 2026-12-05 · Status: gilt (gebaut; im Browser belegt für zwei Browser auf einem Rechner, **nicht** belegt für getrennte Netze, siehe „Grenzen, offen gesagt“)

## Problem

Der Plan (Abschnitt 8.1 Nr. 7, 4.6, 5.1) sah **LiveKit** als Medienserver vor. Der Auftraggeber hat entschieden: Der Medienserver wird **selbst gebaut**, ohne Softwarepaket als Abhängigkeit. **Go-Module sind ausdrücklich erlaubt** (Entscheidung vom 2026-12-05, „Weg A“). Dies ist die einzige Abweichung vom Plan in Scheibe 6: Statt LiveKit läuft unser Code. Alles andere (Fluss „Anruf“ 5.1, Nahtstellen N3 bis N6, Tests T10 und T11) bleibt wie geplant.

## Entscheidungen

### 1. Aufbau auf dem Go-Modul Pion

Wir bauen Sitzungen, Teilnehmer, Weiterleitung, Signalisierung, Token und Rechte selbst. Für ICE, DTLS, SRTP und SDP benutzen wir das Go-Modul `pion/webrtc` (Version steht in `go.mod`, Lizenz MIT, am Quelltext im Modulcache gelesen). Diese Kryptografie und die Netzwege selbst zu schreiben, wäre ein eigenes Projekt mit hohem Sicherheitsrisiko und ohne Nutzen für einen Messenger.

### 2. Eine Sitzung, beliebig viele Teilnehmer, nur Audio

`internal/media` kennt **Sitzung** (Plan N6) und **Teilnehmer**. Jeder eingehende Audio-Track wird an alle **anderen** Teilnehmer weitergereicht, nie an den Absender zurück, die Nutzlast unverändert. Wer später beitritt, bekommt die schon laufenden Tracks. In M1 wird nur Opus angeboten und die Anruflogik begrenzt auf zwei Personen, der Medienserver selbst ist aber nicht auf zwei festgelegt: Ein Test lässt drei Teilnehmer sich gegenseitig hören. Video, Gruppen und Bildschirmfreigabe kommen später, ohne dass sich der Aufbau ändert.

### 3. Fähigkeits-Token (N5)

Der Medienserver kennt **keine Konten**, nur ein Token: Sitzung, Benutzername, Recht zum Senden und zum Empfangen, Ablauf. Es ist mit HMAC-SHA256 signiert, der Schlüssel wird aus dem Serverschlüssel abgeleitet (eigener Namensraum, wie bei den Anhang-Links). Standardgültigkeit **5 Minuten** (Plan N5). Ein Token ohne Senden- und ohne Empfangsrecht ist ungültig. Abgelaufen und manipuliert sind intern unterscheidbar (`ErrExpired`, `ErrInvalid`), nach außen meldet der Server beides gleich.

### 4. Anrufverwaltung getrennt (`internal/calls`)

Anrufe liegen **nur im Arbeitsspeicher** (wie die Anwesenheit). Der Anruf-Verwalter kennt weder Datenbank noch WebSocket, nur eine kleine Umgebungsschnittstelle (Uhr, Fristen, Zustellen, Rechteprüfung, Medien schließen). Regeln:

- Ein Anruf je Konto gleichzeitig. „Besetzt“, wenn das Ziel schon in einem Anruf ist. Anruf an sich selbst und an ein Konto ohne offene Verbindung scheitern.
- **Klingeln auf allen offenen Verbindungen** des Angerufenen. Nimmt eine an, hören die anderen mit dem Grund `answered_elsewhere` auf (T11: gemessen 0,02 s im Browser, Grenze 1 s).
- **Gegenanruf:** Ruft B den A an, während A gerade B anklingelt, gilt das als Annehmen. Begründung: In dieser Lage rufen sich zwei Menschen fast immer gleichzeitig an. Ein zweiter Anruf wäre nur verwirrend.
- Klingeln endet nach **30 s** („nicht angenommen“). Ist im aktiven Anruf eine Seite weder per WebSocket noch per Medienverbindung erreichbar, endet er nach **10 s** („Verbindung verloren“). Fehlte eine Seite schon beim Annehmen (der Anrufer schloss beim Klingeln den letzten Tab), beginnt die Frist mit dem Annehmen.
- Wer nicht Teil eines Anrufs ist, bekommt `call_not_found`, nicht `call_not_participant`: Ein Fremder soll nicht erfahren, ob eine fremde Anruf-Kennung existiert.

### 5. Signalisierung über den vorhandenen WebSocket

Neue Nachrichten (`call_*`, `media_join`, `media_signal`) laufen über denselben Kanal (N4, `v: 1`, Schemata in `protocol/schemas`). Die Rechte werden beim Annehmen **und** beim Medienbeitritt geprüft. Ein erneuter Beitritt desselben Benutzers in derselben Sitzung ersetzt den alten Teilnehmer. Der Anrufer erfährt den neuen Anruf nur über die Bestätigung seiner Anfrage (nicht als eigene Nachricht), der Client übernimmt ihn von dort.

### 6. Angebotskollision: der Server gewinnt

Schickt der Server ein Angebot (weil ein Track hinzukommt), während der Client gerade ein eigenes schickt, ignoriert der Server das Angebot des Clients. Der Client (die „höfliche“ Seite im Sinn der Perfect Negotiation) rollt sein Angebot zurück und beantwortet das des Servers. Der Server serialisiert die Aushandlung je Teilnehmer. Eine Antwort, die die Aushandlung wirklich unbrauchbar macht — die Verbindung bliebe sonst für immer mit einem offenen eigenen Angebot stehen (Zustand „have-local-offer“) —, beendet den Teilnehmer: Pion lässt aus diesem Zustand kein lokales Zurückrollen zu (gemessen), ein halber Zustand würde alle weiteren Angebote still blockieren. Eine Antwort, die nur deshalb scheitert, weil sie doppelt oder verspätet eintrifft (der Zustand ist danach weiter `stable`, nicht `have-local-offer`), beendet den Teilnehmer dagegen **nicht** mehr; sie wird nur gemeldet (Prüfbericht N2, cffa67f nachgebessert). Ein Teilnehmer, der einer laufenden Sitzung beitritt, bekommt seine Rückrufe **vor** der Weiterleitung der schon laufenden Tracks gesetzt, sonst ginge das erste Angebot ins Leere und die Aushandlung bliebe hängen.

### 7. Ein Port für UDP und TCP

Der Medienserver belegt **einen** Port (`SPEAKEASY_MEDIA_PORT`, Standard 7881) für UDP und für TCP. Die Firewall braucht eine Regel für beide Protokolle. Die Adressen, die er als Kandidaten meldet, kommen aus der Konfiguration (`SPEAKEASY_MEDIA_PUBLIC_IPS`) oder, wenn nichts gesetzt ist, aus den Schnittstellen des Rechners. Loopback gibt es nur mit `SPEAKEASY_MEDIA_ALLOW_LOOPBACK=true` (Tests, lokale Entwicklung). Ein belegter Port ist ein klarer Startfehler. Der Medienserver startet erst **nach** der Verzweigung der Befehle (`speakeasyd invite` und Verwandte laufen neben dem Server und dürfen den Port nicht belegen).

### 8. Wahl der Route im Log

Beim Verbindungsaufbau schreibt der Server je Teilnehmer die gewählte Route ins Protokoll (`host/udp`, `host/tcp` und so weiter). Das ist der Nachweis aus Plan E2 Schritt 3. Der Client zeigt dieselbe Information aus den WebRTC-Statistiken in der Anrufleiste.

## Grenzen, offen gesagt

- **Kein TURN-Relay.** Der Plan sah LiveKit **mit eingebautem TURN** auf TCP/443 vor (E2 Schritt 4: Anruf klappt auch bei gesperrtem UDP). Unser Medienserver ist selbst Endpunkt und bietet **UDP und TCP auf einem Port** an. Das deckt Netze ab, die UDP sperren, aber **nur, wenn dieser Port erreichbar ist.** Ein Netz, das nur ausgehend 443 erlaubt, erreicht den Medienserver damit **nicht**. Auf 443 liegt außerdem Caddy. Ob und wie ein TURN-Relay (oder ein Medien-Tunnel über 443) kommt, ist **offen und Sache des Auftraggebers**; ohne es ist E2 Schritt 4 nicht erfüllt.
- **Nur auf einem Rechner belegt.** Der Browser-Test lässt zwei Chromium-Instanzen mit simuliertem Mikrofon über Loopback sprechen. Das belegt den Weg über den Medienserver, **nicht** getrennte Netze, Firewalls, NAT und den Netzwechsel (E2 Schritte 1 bis 5, Test T10). Das braucht zwei echte Netze und ist **nicht geprüft**.
- Die Zeit „Anrufaufbau unter 3 s“ und „Mund zu Ohr unter 400 ms“ ist nur am Loopback gemessen und sagt über echte Netze nichts.
- Der Netzwechsel-Schritt (ICE-Neustart durch den Browser, Fortsetzung binnen 10 s) ist im Server-Test mit einem Pion-Client belegt, **nicht** mit einem echten Browser und einem echten Netzwechsel.
- Keine Ende-zu-Ende-Verschlüsselung der Medien (kommt mit M2/M3, Plan 6.1). Der Betreiber des Servers kann technisch mithören, wie im Plan für M1 vorgesehen.
- Stummschaltung macht der Client (er sendet keinen Ton). Der Server merkt sie nur und meldet sie dem Gegenüber.
- Kein Klingelton, keine Systembenachrichtigung (Projektregel).

## Folgen

- Neue Abhängigkeiten sind Go-Module (Pion und seine Module, alle MIT, BSD-3 oder Go-Lizenz). Sie gehören in `THIRD_PARTY` (Scheibe 7).
- Neue Rechte-Aktionen: `call.start`, `call.answer`, `voice.connect`. In M1 darf jedes aktive Konto ein anderes anrufen (wie `dm.create`).
- Neue Einstellungen: `SPEAKEASY_MEDIA_PORT`, `SPEAKEASY_MEDIA_PUBLIC_IPS`, `SPEAKEASY_MEDIA_ALLOW_LOOPBACK`.
- Der Web-Client holt beim Start über `GET /config`, ob Anrufe verfügbar sind (`calls_enabled`) und welche ICE-Server er nutzen soll (`ice_servers`, in M1 leer).

## Nachtrag (Sicherheitsreview 2026-12-10, Befund 6): Medienplatz an die Sitzung binden

**Problem:** `internal/media.Server` ersetzt den Teilnehmer einer Sitzung über `JoinReplacing` allein nach
Benutzername (Abschnitt 5 oben, „Ein erneuter Beitritt desselben Benutzers … ersetzt den alten Teilnehmer“). In
einem 1:1-Anruf (`internal/calls`) bedeutete das: Jede offene WebSocket-Verbindung desselben KONTOS — ein
zweiter Tab, ein anderes Gerät, nicht nur ein Neuladen derselben Seite — konnte mit `media_join` den aktiven
Medienplatz übernehmen, ohne dass die ursprüngliche Seite zugestimmt hätte. Der Anruf selbst blieb unberührt
(er kennt nur Benutzernamen, Plan 5.1), nur die Medienverbindung wechselte heimlich die Seite.

**Entscheidung:** `internal/calls.Manager` merkt sich zusätzlich zum Benutzernamen je Seite die **Sitzungs-ID**
(`rooms.Actor.SessionID`, aus der Datenbank-Sitzung — NICHT die rohe WebSocket-Verbindungskennung), die
angerufen bzw. angenommen hat (`callState.callerSessionID`/`calleeSessionID`). `media_join` und `media_signal`
für einen 1:1-Anruf prüfen diese Sitzungs-ID (`Manager.IsAuthorizedSession`) VOR jedem Beitritt zum
Medienserver; eine andere Sitzung bekommt `call_other_device` und niemals ein Fähigkeits-Token — der
Medienserver sieht sie also nie, `JoinReplacing` wird gar nicht erst aufgerufen.

Eine Sitzungs-ID bleibt über ein Neuladen derselben Seite (F5) erhalten, solange das Sitzungs-Cookie gültig
bleibt — nur eine neue Anmeldung (neues Gerät, neuer Browser, erneutes Einloggen) bekommt eine neue. Das trifft
genau die gewünschte Unterscheidung „dieselbe Seite darf übernehmen, eine andere nicht“, ohne eine zusätzliche,
rein clientseitige Kennung einzuführen.

**Nicht geändert:** Offene Sprachkanäle (`internal/voice`, Räume, `media_join` mit `room_id` statt `call_id`)
bleiben unverändert — dort melden sich ohnehin beliebig viele Mitglieder desselben Raums gleichzeitig an, eine
einzelne „berechtigte“ Sitzung ergibt dort keinen Sinn (M3 S1, Vertrag Abschnitt 2).

**Offen (als spätere Scheibe vorgemerkt, nicht Teil dieses Nachtrags):** eine **bestätigte Übergabe**
(`call_transfer`) zwischen zwei Sitzungen desselben Kontos — etwa „auf dem Handy weitersprechen“ — ist in dieser
Scheibe NICHT gebaut (zu groß für einen Sicherheitsnachtrag: Signatur/Prüfung der Ziel-Sitzung, Zustimmung der
abgebenden Seite, Oberfläche). Wer heute die Seite wechseln will, legt bewusst auf und wird erneut angerufen.
