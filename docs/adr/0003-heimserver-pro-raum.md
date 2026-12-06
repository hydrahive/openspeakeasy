---
titel: ADR 0003: Ein maßgeblicher Heimserver pro Raum
zielgruppe: Entwickler
stand: aktuell
geprüft: 2026-12-06
seit: M1
---

# ADR 0003: Ein maßgeblicher Heimserver pro Raum

Datum: 2026-12-05 · Status: abgelöst durch [ADR 0013](0013-keine-foederation.md) (2026-12-06)

> **Hinweis:** Diese Entscheidung ging von Föderation (M8) zwischen mehreren Heimservern aus. Seit ADR 0013 gibt es
> keine Föderation mehr: Server reden nicht miteinander. Was bleibt, ist einfacher als hier beschrieben: Jeder Raum
> lebt auf genau einem Server, es gibt keinen zweiten Server, der Kopien hält. Diese Seite bleibt als Beleg des
> früheren Standes erhalten.

## Entscheidung

Jeder Raum hat einen Heimserver, der für Mitgliedschaft, Rollen und die Reihenfolge der Ereignisse maßgeblich ist. Andere Server halten Kopien. Der Heimserver vergibt eine lückenlose Raumposition.

## Begründung

Einfacher als ein gleichberechtigtes Verfahren mit Zustandsauflösung (Vergleich im [Entwicklungsplan](../plan/entwicklungsplan.md), Abschnitt 4.2 und 5.5/5.6).

## Folgen

Der Heimserver ist ein einzelner Ausfallpunkt pro Raum. Gemildert wird das später durch einen von den Raumadministratoren beglaubigten Heimserver-Wechsel (M9). Signaturen der Absender und eine Hash-Kette machen Manipulation durch den Heimserver sichtbar.
