---
titel: "ADR 0015: Name OpenSpeakeasy"
zielgruppe: Entwickler
stand: aktuell
geprüft: 2026-12-06
seit: M1
---

# ADR 0015: Name OpenSpeakeasy

Datum: 2026-12-06 · Status: gilt

## Entscheidung

Das Projekt heißt **OpenSpeakeasy** (vorher Arbeitstitel `shipit-connect`). Entscheidung des Auftraggebers am
2026-12-06, 16:30 („ok wir nehmen OpenSpeakeasy“), Umfang 16:54 („du kannst komplett alles umbenennen, auch das repo
und die readme“).

| Was | vorher | jetzt |
|---|---|---|
| Anzeigename | shipit-connect | OpenSpeakeasy |
| Server-Programm | `shipitd` | `speakeasyd` |
| Einstellungen | `SHIPIT_…` | `SPEAKEASY_…` |
| Go-Modul, Repository | `shipit-connect`, `hydrahive/shipit-connect` | `openspeakeasy`, `hydrahive/openspeakeasy` |
| Systembenutzer, Ordner | `shipit`, `/etc/shipit`, `/var/lib/shipit` | `speakeasy`, `/etc/speakeasy`, `/var/lib/speakeasy` |
| Sicherungsskript | `shipit-backup.sh` | `speakeasy-backup.sh` |
| Server-Steckbrief | `/.well-known/shipit/server` | `/.well-known/openspeakeasy/server` |
| Sitzungs-Cookie | `__Host-shipit_session` | `__Host-speakeasy_session` |

## Begründung

Ein *Speakeasy* war in der Prohibitionszeit eine versteckte Bar, in die man nur mit Einladung kam und in der man frei
reden konnte. Das passt zu eigenen Servern mit Einladung. „Open“ steht für Open Source und Selbsthosting und grenzt
von der gleichnamigen US-Firma Speakeasy ab, die Werkzeuge für Entwickler anbietet (SDK-Generatoren, API-Werkzeuge).

Einstellungen heißen `SPEAKEASY_…` statt `OPENSPEAKEASY_…`: kürzer für Betreiber, die sie oft tippen.

## Folgen

- **Sauberer Schnitt ohne Übergangszeit:** Es gibt noch keine fremden Installationen. Alte `SHIPIT_…`-Namen werden
  nicht mehr gelesen.
- Bestehende Testinstallationen müssen Einstellungsdatei, Dienst und Ordner umstellen; die Daten bleiben erhalten.
- Wer angemeldet war, meldet sich einmal neu an (neuer Cookie-Name).
- Laufende Anhang-Links und Medien-Token werden ungültig (neue Namensräume der Ableitung); beide sind kurzlebig.
- **Nicht geprüft:** ob „OpenSpeakeasy“ als Marke eingetragen werden kann oder mit einer Marke kollidiert, und welche
  Domains frei sind. Die GitHub-Organisation `openspeakeasy` war am 2026-12-06 frei.
