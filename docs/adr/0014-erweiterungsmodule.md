---
titel: "ADR 0014: Erweiterungsmodule (Entwurf)"
zielgruppe: Entwickler
stand: entwurf
seit: M1
---

# ADR 0014: Erweiterungsmodule

> **Status: Entwurf** – Nichts davon ist gebaut. Die Grundsatzentscheidung (Weg A zuerst, Stufe 1/2 der
> Oberfläche, Stufe 3 nie) steht fest (Auftraggeber, 2026-12-06, 14:38/14:52). Offen sind Umfang, genaue
> Schnittstellen und die Einordnung der Größe in der Roadmap.

Datum: 2026-12-06 · Status: Entwurf

## Ausrichtung (vom Auftraggeber, 2026-12-06)

> servermodule für erweiterungen, also da communitys ihre eigenen server erweiterungen bauen können, diese müssen
> aber ohne core änderungen auskommen. so könnten gaming communitys ihre eigenen module bauen und coder ihre
> eigenen und diese auf ihrem server nachinstallieren.

Communitys sollen eigene Erweiterungen für ihren Server bauen können, ohne den Core (`speakeasyd`) zu ändern. Eine
Gaming-Community baut andere Module als eine Coder-Community, jede auf ihrem eigenen Server.

## Entscheidung

**Weg A zuerst:** Ein Modul ist ein eigenes Programm, das über API, Ereignisse und Webhooks mit `speakeasyd` spricht,
wie ein Agent nach [ADR 0012](0012-knoten-agenten-verzeichnis.md). Die Rechte vergibt der Betreiber über die
Rechtefunktion `rights.Can` (N3 im Plan). Das fällt fast umsonst ab, sobald Agenten-API und Webhooks (M4) gebaut
sind.

**Oberfläche, in Stufen, ohne Clients je Modul zu patchen:**

| Stufe | Wie | Stand |
|---|---|---|
| 1: Karten aus festen Bausteinen | Modul schickt eine Beschreibung (Text, Bild, Knopf, Liste, Fortschritt, Formularfeld); der Client kennt die Bausteine und zeichnet sie. Kein fremder Code im Client. | **entschieden, zusammen mit Weg A** |
| 2: eigene Ansicht im abgeschotteten Rahmen | Modul liefert eine eigene Webseite, der Client zeigt sie in einem `iframe` mit `sandbox` als Panel oder Kanal; Austausch nur über eine kleine Nachrichten-Schnittstelle (eigene Herkunft, keine Cookies des Clients, nur erlaubte Aktionen). | **entschieden, danach** |
| 3: Code im Client | Modul liefert JavaScript, das im Client läuft; fremder Code sähe Sitzung und Nachrichten. | **kommt nie** |

Desktop (Electron) und Mobil (PWA, dann Capacitor) sind dieselbe Weboberfläche in einer Hülle (Plan, Abschnitt 7.1,
Zeile 65/924). Was der Web-Client für Stufe 1 und 2 anbietet, können damit alle Clients ohne eigene Arbeit.

## Verworfene Wege (mit Begründung)

| Weg | Wie | Warum nicht/später |
|---|---|---|
| B: WASM-Sandbox | Modul als `.wasm`, der Server führt es in einer Sandbox aus. | **Später möglich**, falls Module tief in den Ablauf eingreifen sollen; braucht eine Go-Laufzeit für WASM (neue Abhängigkeit) und eine sorgfältig gebaute Schnittstelle. |
| C: Go-Plugins im Prozess | Go-`plugin`-Paket, im selben Prozess wie `speakeasyd`. | **Ungeeignet**: nur Linux, exakt gleiche Go-Version wie der Server nötig, keine Abschottung, ein Absturz im Modul reißt den ganzen Server mit. |

## Einordnung in die Roadmap

Nach M4 (Webhooks, Agenten-API, ADR 0012): Erweiterungsmodule brauchen dieselbe Schnittstelle (API, Ereignisse,
Rechtefunktion) wie Agenten, die dort entstehen. **Größe: offen.**

## Was ein Modul können müsste (zu klären, Vorschlag)

- Auf Ereignisse reagieren (neue Nachricht, Beitritt, Befehl wie `/würfeln`).
- Eigene Befehle und Nachrichten-Karten anbieten (Stufe 1 der Oberfläche).
- Eigene Daten speichern, in einem eigenen Speicherbereich je Modul, nicht direkt in den Tabellen des Cores.
- Installiert, aktualisiert und entfernt werden durch den Betreiber; Rechte beim Installieren anzeigen (wie bei
  Handy-Apps).

## Offen

- Konkrete Beispiele für ein Gaming- und ein Coder-Modul (zwei, drei Stück), um die Anforderungen zu schärfen.
- Ein Verzeichnis für Module (wie das Serververzeichnis, M8) oder nur Installation per Datei/Adresse.
- Genaues Format der Stufe-1-Karten (Bausteine).
- Die genaue Schnittstelle (API-Endpunkte, Ereignistypen) wird erst mit der Agenten-API (M4, ADR 0012)
  festgelegt.

## Quelle

Gespräch mit dem Auftraggeber am 2026-12-06 (Entscheidungen 14:38 und 14:52), festgehalten im Entwicklungsplan, Abschnitt 3.9.
