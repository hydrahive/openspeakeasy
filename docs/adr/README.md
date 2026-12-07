---
titel: Architekturentscheidungen
zielgruppe: Entwickler
stand: aktuell
geprüft: 2026-12-05
seit: M1
---

# Architekturentscheidungen (ADR)

Jede wichtige Entscheidung bekommt eine kurze Seite mit Datum, Begründung und Folgen. Geändert wird nie die alte Seite, sondern eine neue Entscheidung ersetzt sie (die alte bekommt den Vermerk „ersetzt durch …“).

| Nr. | Entscheidung | Datum |
|---|---|---|
| [0001](0001-keine-festen-adressen.md) | Keine festen Adressen im Code | 2026-12-05 |
| [0002](0002-sprache-datenbank-lizenz.md) | Go, PostgreSQL, AGPL-3.0-or-later | 2026-12-05 |
| [0003](0003-heimserver-pro-raum.md) | Ein maßgeblicher Heimserver pro Raum (abgelöst durch 0013) | 2026-12-05 |
| [0004](0004-ereignisse-rechte-echtzeit.md) | Ereignis-Hülle, Rechtefunktion und Echtzeit-Kanal (Bildung der `event_id` teilweise ersetzt durch 0005) | 2026-12-05 |
| [0005](0005-loeschen-bearbeiten-threads.md) | Löschen entfernt den Inhalt, Bearbeiten, Threads | 2026-12-05 |
| [0006](0006-direktnachrichten-ungelesen-erwaehnungen.md) | Direktnachrichten, Ungelesen-Zähler, Erwähnungen | 2026-12-05 |
| [0007](0007-adresse-aus-der-anfrage.md) | Adresse aus der Anfrage (Host-Modus) | 2026-12-05 |
| [0008](0008-anwesenheit.md) | Anwesenheit (online / offline) | 2026-12-05 |
| [0009](0009-anhaenge.md) | Anhänge | 2026-12-05 |
| [0010](0010-medienserver.md) | Eigener Medienserver (SFU) auf Pion, Anrufverwaltung, Fähigkeits-Token | 2026-12-05 |
| [0011](0011-installation.md) | Installation durch Fremde: Plattform, mitgebrachte Datenbank, HTTPS (Entwurf, zwei Fragen offen) | 2026-12-06 |
| [0012](0012-knoten-agenten-verzeichnis.md) | Knoten, Agenten und Verzeichnis (Entwurf) | 2026-12-06 |
| [0013](0013-keine-foederation.md) | Keine Föderation | 2026-12-06 |
| [0014](0014-erweiterungsmodule.md) | Erweiterungsmodule (Entwurf) | 2026-12-06 |
| [0015](0015-name-openspeakeasy.md) | Name OpenSpeakeasy | 2026-12-06 |
| [0016](0016-gruppenverschluesselung-mls.md) | Gruppenverschlüsselung: MLS mit ts-mls | 2026-12-07 |

Neue Entscheidung: Datei `NNNN-kurztitel.md` anlegen und hier eintragen.
