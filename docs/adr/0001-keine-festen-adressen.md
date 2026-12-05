---
titel: ADR 0001: Keine festen Adressen im Code
zielgruppe: Entwickler
stand: aktuell
geprüft: 2026-12-05
seit: M1
---

# ADR 0001: Keine festen Adressen im Code

Datum: 2026-12-05 · Status: gilt

## Entscheidung

Im Repository stehen keine festen IP-Adressen oder Domains eines Betreibers. Alle Adressen sind Konfiguration. Servername (Identität) und öffentliche Adresse sind getrennt.

## Begründung

Das Projekt liegt öffentlich in Git und soll von beliebigen Betreibern betrieben werden; mehrere unabhängige Server müssen aus demselben Build laufen. Vorgabe des Projektinhabers.

## Folgen

Pflichtwerte ohne Standard, Prüfwerkzeug `check-addresses`, Ende-zu-Ende-Tests T17/T18. Regeln: [Adressregel](../entwicklung/adressregel.md).
