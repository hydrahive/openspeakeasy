---
titel: ADR 0002: Go, PostgreSQL, AGPL-3.0-or-later
zielgruppe: Entwickler
stand: aktuell
geprüft: 2026-12-05
seit: M1
---

# ADR 0002: Go, PostgreSQL, AGPL-3.0-or-later

Datum: 2026-12-05 · Status: gilt

## Entscheidung

Server in Go, Datenbank PostgreSQL. Eigener Code unter AGPL-3.0-or-later; Schemata und Bot-SDK unter Apache-2.0.

## Begründung

Go: eine statische Datei, einfache Nebenläufigkeit. PostgreSQL: Volltextsuche und Mehrbenutzerbetrieb. AGPL verhindert geschlossene Dienst-Forks; offene Schemata erleichtern fremde Clients und Bots. Siehe [Entwicklungsplan](../plan/entwicklungsplan.md), Abschnitt 1.3.

## Folgen

Abhängigkeiten werden einzeln mit Lizenz in [THIRD_PARTY.md](../../THIRD_PARTY.md) geführt. Bibliotheken mit unverträglicher Lizenz sind ausgeschlossen.
