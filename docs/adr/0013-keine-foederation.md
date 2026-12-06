---
titel: ADR 0013: Keine Föderation
zielgruppe: Entwickler
stand: aktuell
geprüft: 2026-12-06
seit: M1
---

# ADR 0013: Keine Föderation

Datum: 2026-12-06 · Status: gilt · Ersetzt: [ADR 0003](0003-heimserver-pro-raum.md)

## Entscheidung

Server reden nicht miteinander. Es gibt keine gemeinsamen Räume, keine Nachrichten und keine Sprache über
Servergrenzen. Der Client verbindet sich mit mehreren Servern gleichzeitig, auf jedem mit einem eigenen Konto
(M7, unverändert).

## Wortlaut des Auftraggebers (2026-12-06, 03:37)

> die sprache soll nicht geroutet wrden, der client soll sich nur mit mehreren servern verbinden können, es soll
> nicht von einem auf den anderen server gesprochen oder sonnst was werden. das telefoinbuch soll ncur zum
> ausssuchen der server sein wie bei discord da kann ich auch nicht von einem server auf nem anderen reden.

Freigabe der Planänderung: 2026-12-06, 14:58 („ja darfst du“).

## Begründung

Föderation (Matrix-artiger Heimserver-Austausch, ADR 0003, Plan 5.5/5.6) war der aufwendigste und riskanteste Teil
des ursprünglichen Plans (geschätzt 10–14 Wochen, Test E4). Der Auftraggeber will diesen Weg nicht: Ein Server soll
ein eigenständiges Gegenüber bleiben, wie ein Discord-Server. Wer mit mehreren Communitys reden will, meldet sich
mit einem eigenen Konto auf jedem Server an (M7).

## Folgen

- **Entfällt:** Plan-Abschnitt 5.6 (Föderationsablauf), der größte Teil von 5.5 (Heimserver-Regeln, Rollenentzug
  bei Trennung, Doppelzustellung über Servergrenzen), Test E4, Serverschlüssel zum gegenseitigen Beweis zwischen
  Servern.
- **Bleibt, mit neuer Begründung:**
  - Der Servername in Kennungen (`@name:server`, `!zufall:server`): Er unterscheidet im Client Konten und Räume
    verschiedener Server, auch ohne Föderation (`@anna:a` ≠ `@anna:b`).
  - `/.well-known/openspeakeasy/server`: Client und ein mögliches Serververzeichnis (M8) lesen dort Name, Adresse und
    Version.
  - `seq`, Ereignis-Hash und Signatur (ADR 0004): Sie sichern eine lückenlose Fortsetzung im Client und machen
    nachträgliche Änderungen sichtbar, unabhängig von Föderation.
  - M7 (mehrere Serverkonten im Client), unverändert. Neu dazu: ein gemeinsamer Posteingang für Direktnachrichten,
    Zähler und Erwähnungen aller eigenen Konten (Plan 3.8).
- **M8** heißt jetzt **Serververzeichnis (Telefonbuch)**: ein Weg, Server zum Beitreten zu finden und auszuwählen,
  nicht ein Weg, sie miteinander reden zu lassen. Die Variante ist **offen**, ein Vorschlag nach eMule-Vorbild
  steht im Plan (Abschnitt 3.8) und in [ADR 0012](0012-knoten-agenten-verzeichnis.md).
- **M9** heißt jetzt „eigene Daten exportieren" statt „Kontoumzug" und „Sicherung/Wiederherstellung des eigenen
  Servers" statt „Ausfallsicherung" (die gibt es als Sicherung/Wiederherstellung schon, siehe T13). Beides ist
  Sache eines einzelnen Servers, keine Zusammenarbeit zwischen Servern.
- **Direktnachrichten** bleiben auf einem Server, zwischen zwei Konten dieses Servers. Der Client führt eine
  Kontaktliste über alle eigenen Server und wählt für eine Direktnachricht automatisch einen gemeinsamen Server (M7).

## Eingeplante Ausnahme: Direktnachrichten zwischen Servern (M10)

Nachtrag 2026-12-06, 15:35. Der Auftraggeber fragte, was passiert, wenn zwei Menschen keinen gemeinsamen Server
haben. Entscheidung: „zu start reicht a, aber b auf jeden fall in die planung mit einbeziehen“.

- **Zum Start (A):** Ohne gemeinsamen Server tritt einer dem Server des anderen bei.
- **Eingeplant (B, M10):** Server dürfen sich **nur Direktnachrichten** zustellen, mit signierten Anfragen,
  Zustimmung des Empfängers und Sperrmöglichkeit des Betreibers. Räume, Sprache und Raumkopien bleiben getrennt;
  der Rest dieser Entscheidung gilt unverändert. Einzelheiten und Abnahme-Vorschlag: Plan, Abschnitt 3.8 (M10).

## Betroffene Stellen

Entwicklungsplan Abschnitte 3.1, 3.8 (neu), 4.2, 4.12, 5.4, 5.5, 5.6 (entfernt), 5.7, 5.8, 6.2, 6.4, 6.5, 7.1, 7.2
(E4 entfernt), 9 (O2, O7, O14); ADR 0003 (abgelöst), ADR 0004, ADR 0005, ADR 0012, `docs/manual/konzepte/kennungen.md`,
`docs/entwicklung/adressregel.md`.
