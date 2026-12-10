---
titel: Wie das Handbuch gepflegt wird
zielgruppe: Entwickler
stand: aktuell
geprüft: 2026-12-05
seit: M1
---

# Wie das Handbuch gepflegt wird

Das Handbuch ist **Teil der Software**. Eine Funktion ist erst fertig, wenn ihre Handbuchseite stimmt. Dieses Kapitel beschreibt die Regeln und die Werkzeuge, die sie durchsetzen. Die Werkzeuge prüfen nicht, ob ein Text *gut* ist, aber sie verhindern die häufigsten Arten, wie Handbücher verrotten.

## Aufbau

| Ordner | Inhalt | Leser |
|---|---|---|
| `docs/manual/konzepte/` | Wie das System gedacht ist (Kennungen, Rechte, Verschlüsselung) | alle |
| `docs/manual/server/` | Installation, Konfiguration, Betrieb, Sicherung | Betreiber |
| `docs/manual/clients/` | Eine Anleitung je Client (Web, Desktop, Mobil, Fernhilfe-Helfer) | Nutzer |
| `docs/manual/anleitungen/` | Aufgabenorientierte Wege („Jemandem bei einem Fehler helfen“) | Nutzer |
| `docs/entwicklung/` | Regeln für Mitwirkende | Entwickler |
| `docs/plan/` | Entwicklungsplan (Begründungen, Roadmap) | Entwickler |
| `docs/adr/` | Einzelne Architekturentscheidungen mit Datum | Entwickler |

Der Einstieg ist [`docs/manual/README.md`](../manual/README.md). Jede Seite im Handbuch muss von dort erreichbar sein.

## Kopfdaten jeder Seite

Jede Seite beginnt mit einem Kopfblock:

```text
---
titel: Seitentitel
zielgruppe: Server-Betreiber | Nutzer | Entwickler | alle
stand: erzeugt | aktuell | geplant | entwurf
geprüft: JJJJ-MM-TT        (nur bei stand: aktuell)
seit: M1                   (Meilenstein, in dem die Funktion erschien oder erscheinen soll)
vorlage: client            (nur bei Client-Anleitungen)
---
```

Die vier Stände bedeuten:

- **`aktuell`** – von Hand geschrieben und **gegen die laufende Software geprüft**. Das Datum bei `geprüft` ist das Datum dieser Prüfung. Wird es älter als 180 Tage, schlägt die Prüfung fehl: Die Seite muss erneut durchgegangen werden. Das Datum wird nur geändert, wenn wirklich geprüft wurde.
- **`erzeugt`** – entsteht aus dem Code (`make docs`). Nie von Hand ändern.
- **`geplant`** – beschreibt etwas, das **es noch nicht gibt**. Muss im Text den Hinweis `> **Status: geplant …**` tragen. So vermutet kein Leser eine Funktion, die nicht existiert.
- **`entwurf`** – unvollständig oder ungeprüft. Trägt `> **Status: Entwurf …**`.

## Was die Werkzeuge erzwingen

| Regel | Werkzeug | Wann |
|---|---|---|
| Kopfdaten vollständig, Stand gültig, Datum nicht zu alt | `docs-check` | `make check`, CI |
| Keine toten Links, keine falschen Anker | `docs-check` | `make check`, CI |
| Keine verwaisten Seiten (nicht vom Index erreichbar) | `docs-check` | `make check`, CI |
| Jede Client-Anleitung hat dieselben neun Abschnitte | `docs-check` | `make check`, CI |
| Konfigurationsreferenz, Schnittstellenliste und `.env.example` stimmen mit dem Code überein | `gen-config-docs -verify` | `make check`, CI |
| **Wer Code ändert, ändert die zugehörige Seite mit** (Zuordnung in `docs/manual/_abdeckung.txt`) | `docs-check -abdeckung` | Git-Hook, CI |

### Abdeckungsregel

`docs/manual/_abdeckung.txt` ordnet Codepfade Handbuchseiten zu. Ändert ein Commit Dateien unter einem Codepfad, muss er auch die zugehörige Seite ändern. Ist das nicht nötig (reines Umbenennen, Formatierung, interne Umbauten ohne Wirkung), steht in der Commit-Nachricht eine Zeile:

```text
Docs-Ausnahme: reine Umbenennung, Verhalten unverändert
```

Die Begründung muss mindestens zehn Zeichen lang sein. Wer eine Ausnahme als Gewohnheit nutzt, wird im Review darauf angesprochen.

Wird ein **neuer Codebereich** angelegt (neues Paket, neuer Client), gehört **im selben Commit** eine Zeile in `_abdeckung.txt` und die zugehörige Seite dazu.

## Wie man eine Seite schreibt

1. **Beschreibe, was der Leser tut, nicht was der Code ist.** Schritte in der Reihenfolge, in der man sie ausführt.
2. **Jeder Befehl und jeder Klickweg wurde ausgeführt**, bevor er ins Handbuch kommt. Nicht Geprüftes bleibt `entwurf`.
3. **Nenne Fehlermeldungen wörtlich** und was sie bedeuten. Leser suchen danach.
4. **Sage ehrlich, was nicht geht.** Jede Client-Anleitung hat den Abschnitt „Bekannte Grenzen“. Dort steht z. B., dass der Browser keine Fernsteuerung kann.
5. **Keine festen Adressen.** Beispiele nutzen `chat.example.org` oder `*.invalid` (Adressregel: [adressregel.md](adressregel.md)).
6. **Gleiche Wörter für gleiche Dinge** (Wörterverzeichnis in [Kennungen und Begriffe](../manual/konzepte/kennungen.md)).

## Client-Anleitungen: feste Gliederung

Jede Client-Anleitung (`vorlage: client`) enthält diese Abschnitte in dieser Reihenfolge. Die Vorlage liegt in [`docs/manual/_vorlagen/client.md`](../manual/_vorlagen/client.md):

1. Voraussetzungen
2. Installation
3. Erste Schritte
4. Bedienung
5. Einstellungen
6. Berechtigungen und Datenschutz
7. Fehlerbehebung
8. Bekannte Grenzen
9. Änderungen

Der gleiche Aufbau macht die Anleitungen vergleichbar: Wer die Web-Anleitung kennt, findet in der Desktop-Anleitung alles am selben Ort.

## Pflege im Alltag

- **Vor dem Commit:** `make check` ausführen. Der Git-Hook prüft die Abdeckungsregel automatisch (Einrichtung: `make hooks`).
- **Vor jedem Meilenstein-Abschluss:** Alle Seiten der betroffenen Bereiche durchgehen, Daten bei `geprüft` nur für wirklich geprüfte Seiten erneuern, `geplant`-Seiten auf `aktuell` setzen, sobald die Funktion existiert.
- **Neue Meldung oder neue Einstellung:** erscheint automatisch in den erzeugten Seiten. Zusätzlich gehört eine Zeile in „Fehlerbehebung“ der betroffenen Anleitung, wenn Nutzer die Meldung sehen können.
- **Jeder Meilenstein** endet mit einem Eintrag in [`CHANGELOG.md`](../../CHANGELOG.md) und einer Durchsicht der Spalte „Änderungen“ jeder betroffenen Client-Anleitung.

## Veröffentlichung und Autorenangabe

Der Code liegt auf GitHub (`hydrahive/openspeakeasy`, Zweig `main`). Bei jedem Push läuft derselbe Prüflauf wie lokal (`.github/workflows/check.yml`, ruft `make check` auf). Bei Pull Requests prüft er zusätzlich die Abdeckungsregel für alle Commits des Pull Requests.

- Commits tragen als Autor eine **GitHub-noreply-Adresse**, keine interne oder private Adresse. Vor dem ersten Push in ein öffentliches Repository wird die Historie nach internen Namen durchsucht.
- Mitwirkende stellen `git config user.name` und `git config user.email` auf ihre noreply-Adresse (GitHub: Einstellungen, E-Mail-Adressen, „Keep my email address private“).

## Das Wiki ist eine Spiegelung

Das GitHub-Wiki des Repositories wird **automatisch aus `docs/` erzeugt** (`tools/wiki-sync`, Workflow `wiki.yml`). Es läuft nach jedem erfolgreichen Prüflauf, der durch einen Push auf `main` im eigenen Repository ausgelöst wurde (nie nach Pull Requests oder aus Forks), oder per Hand auf `main`.

- **Quelle ist immer das Repository.** Änderungen direkt im Wiki werden beim nächsten Lauf überschrieben. Jede erzeugte Seite sagt das im Kopf und nennt ihre Quelldatei.
- **Gespiegelt werden** `docs/manual/`, `docs/entwicklung/` und `docs/adr/`. Nicht gespiegelt werden der Entwicklungsplan, Vorlagen und die Abdeckungsliste; Links darauf zeigen ins Repository.
- **Seitennamen** entstehen aus Ordner und Titel (`Server-betreiben`, `Clients-Web-Client-Desktopbrowser`). Wer einen Titel ändert, ändert den Seitennamen und damit die Adresse der Wiki-Seite. Zwei Seiten mit gleichem Namen lassen den Lauf scheitern.
- **Freie Wiki-Seiten** ohne Marker in der ersten Zeile bleiben unberührt: Das Werkzeug überschreibt oder löscht nur Seiten, die es selbst erzeugt hat. Eine Ausnahme ist die erste Standardseite `Home`, die beim ersten Lauf ersetzt wird.
- **Lokal ausprobieren:** `go run ./tools/wiki-sync -out <geklontes-wiki> -repo-url <adresse-des-repos> -dry-run`. Die Adresse des Repositories steht nie im Code (Adressregel), sie kommt als Parameter oder aus der Umgebung des Workflows.
- **Voraussetzung auf GitHub:** Das Wiki muss eingeschaltet und mindestens eine Seite angelegt sein. Der Workflow braucht Schreibrecht (`permissions: contents: write`).

## Grenzen dieser Prüfung

`docs-check` erkennt **nicht**, ob ein Text inhaltlich richtig ist. Es erkennt fehlende Seiten, tote Links, alte Prüfdaten und Code ohne Handbuchänderung. Ob der Inhalt stimmt, sichert nur die Regel: *Handbuchseiten werden gegen die laufende Software geprüft und mit Datum versehen.* Das Review fragt bei jeder Änderung: „Wurde das ausgeführt?“
