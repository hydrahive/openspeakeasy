# Abhängigkeiten von Dritten

Jede Abhängigkeit steht hier mit **Zweck** und **Lizenz**. Es wird kein Quelltext aus Referenzprojekten übernommen
(Referenzen dienten nur als Lesematerial, siehe [Entwicklungsplan](docs/plan/entwicklungsplan.md), Abschnitt 4).

## Go-Module (Server und Werkzeuge)

Der Server und die Werkzeuge verwenden **ausschließlich die Go-Standardbibliothek** (Lizenz: BSD-3-Klausel, Go-Projekt).
Es gibt keine weiteren Go-Abhängigkeiten (`go.mod` enthält keine `require`-Zeilen).

## Geplant (noch nicht eingebunden)

Diese Bausteine sind im Plan vorgeschlagen. **Die Lizenz ist vor der Aufnahme zu prüfen**; die Angaben unten sind nicht geprüft.

| Baustein | Zweck | Lizenz (Angabe aus dem Plan) | Geprüft |
|---|---|---|---|
| LiveKit-Server | Medienweiterleitung (SFU) und TURN | Apache-2.0 (Datei `LICENSE` im Repository gelesen) | ja, 2026-12-05 |
| `livekit-client` | Medienverbindung im Browser | nach Wissen Apache-2.0 | **nein** |
| `livekit/server-sdk-go` | Token ausstellen, Raumverwaltung | nach Wissen Apache-2.0 | **nein** |
| Yjs | Zusammenführung gemeinsamer Texte | MIT (Datei `LICENSE` im Repository gelesen) | ja, 2026-12-05 |
| `y-protocols` | Cursor und Anwesenheit im Editor | nach Wissen MIT | **nein** |
| PostgreSQL | Datenbank | PostgreSQL-Lizenz (nach Wissen) | **nein** |
| MLS-Bibliothek (z. B. OpenMLS) | Gruppenschlüssel (ab M2) | offen | **nein** |

## Lizenz dieses Projekts

Eigener Code: **AGPL-3.0-or-later** ([LICENSE](LICENSE)). Schemata und Bot-SDK (später): **Apache-2.0** ([LICENSES/Apache-2.0.txt](LICENSES/Apache-2.0.txt)).
Die Lizenztexte sind die unveränderten Standardtexte.
