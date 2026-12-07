# Mitmachen

## Bevor du anfängst

1. `make hooks` (einmalig): aktiviert die Prüfungen beim Commit.
2. Lies [Adressregel](docs/entwicklung/adressregel.md) und [Handbuch-Pflege](docs/entwicklung/handbuch-pflege.md). Beide Regeln werden **automatisch** durchgesetzt.
3. Willst du nur an einem Client arbeiten, ohne selbst einen Server aufzusetzen: [Gegen einen entfernten Server entwickeln](docs/entwicklung/client-entwicklung.md).

## Jede Änderung

- `make check` muss grün sein (Format, `go vet`, Tests, Adressregel, erzeugte Dokumentation, Handbuch).
- **Code ändern heißt Handbuch ändern.** Die Zuordnung steht in [`docs/manual/_abdeckung.txt`](docs/manual/_abdeckung.txt). Ist keine Handbuchänderung nötig, steht in der Commit-Nachricht `Docs-Ausnahme: <Begründung>`.
- **Neue Einstellung:** nur im Register `internal/config/register.go`, danach `make docs`.
- **Neue Abhängigkeit:** Zweck und Lizenz in [THIRD_PARTY.md](THIRD_PARTY.md) eintragen, **bevor** sie eingebunden wird. Es wird kein Quelltext aus anderen Projekten übernommen.
- **Wichtige Entscheidung:** kurze Seite unter `docs/adr/`.
- Jede Handbuchseite, die du als `aktuell` führst, hast du gegen die laufende Software geprüft.

## Commit-Nachrichten

Kurze Zusammenfassung in der ersten Zeile, im Text das Warum. Eine Zeile `Docs-Ausnahme: …` nur, wenn begründet.
