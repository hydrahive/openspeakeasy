---
titel: ADR 0003: Ein maßgeblicher Heimserver pro Raum
zielgruppe: Entwickler
stand: aktuell
geprüft: 2026-12-05
seit: M1
---

# ADR 0003: Ein maßgeblicher Heimserver pro Raum

Datum: 2026-12-05 · Status: gilt

## Entscheidung

Jeder Raum hat einen Heimserver, der für Mitgliedschaft, Rollen und die Reihenfolge der Ereignisse maßgeblich ist. Andere Server halten Kopien. Der Heimserver vergibt eine lückenlose Raumposition.

## Begründung

Einfacher als ein gleichberechtigtes Verfahren mit Zustandsauflösung (Vergleich im [Entwicklungsplan](../plan/entwicklungsplan.md), Abschnitt 4.2 und 5.5/5.6).

## Folgen

Der Heimserver ist ein einzelner Ausfallpunkt pro Raum. Gemildert wird das später durch einen von den Raumadministratoren beglaubigten Heimserver-Wechsel (M9). Signaturen der Absender und eine Hash-Kette machen Manipulation durch den Heimserver sichtbar.
