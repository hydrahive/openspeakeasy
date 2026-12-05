---
titel: "ADR 0008: Anwesenheit (online / offline)"
zielgruppe: Entwickler
stand: aktuell
geprüft: 2026-12-05
seit: M1
---

# ADR 0008: Anwesenheit (online / offline)

Datum: 2026-12-05 · Status: gilt (gebaut und geprüft)

## Problem

Der Plan verlangt in M1 eine Anwesenheitsanzeige: Online oder offline, **flüchtig, nicht gespeichert** (Plan 8.1 Nr. 6). Test T9: Nach hartem Schließen des Tabs steht bei anderen nach **höchstens 15 Sekunden** „offline“. Nicht verlangt sind „tippt“, „abwesend“ und Anwesenheit im Sprachraum (das gehört zu M3).

## Entscheidungen

### 1. Online ist, wer mindestens eine offene Verbindung hat

Ein Konto ist online, solange mindestens eine Echtzeit-Verbindung (Tab, Gerät, Programm) offen ist. Der Server zählt die Verbindungen je Benutzername im **Arbeitsspeicher** (`internal/presence`). Es gibt keine Tabelle, keinen Zeitstempel in der Datenbank und keine Datei: Ein Neustart des Servers vergisst alles, und die Clients holen den Stand beim Wiederverbinden neu. Das ist die im Plan erlaubte Flüchtigkeit.

Wer nur mitliest und nie `watch_presence` sendet, zählt trotzdem als online.

### 2. Schonfrist von 3 Sekunden

Beendet sich die letzte Verbindung, gilt das Konto noch **3 Sekunden** als online. Wer die Seite neu lädt, soll bei anderen nicht kurz verschwinden und wieder auftauchen. Öffnet das Konto in dieser Zeit eine neue Verbindung, ändert sich für die anderen nichts.

### 3. Hartes Schließen: Ping alle 7 Sekunden, Antwort binnen 4 Sekunden

Schließt der Browser den Tab ordentlich, merkt der Server es sofort. Reißt die Leitung dagegen **still** ab (Netz weg, Rechner schläft), merkt er es erst beim nächsten Ping. Eine ruhende Verbindung prüft alle 7 Sekunden (`wsTick`), ob die Sitzung noch gilt, und schickt einen Ping; antwortet der Client nicht binnen 4 Sekunden (`wsPingTimeout`), wird die Verbindung beendet. Rechnerisch ergibt das im schlimmsten Fall 7 + 4 + 3 = **14 Sekunden**, also unter den 15 Sekunden des Plans. Dafür wurde der Takt von 10 auf 7 Sekunden gesenkt; er dient weiter auch der Sitzungsprüfung (ADR 0004).

**Was gemessen ist und was nicht:** Im Browser-Test (Chromium) wird der Kontext des anderen Kontos hart verworfen; „offline“ erschien nach **3,3 Sekunden**. Das ist der Fall, in dem der Server das Schließen sofort bemerkt. Der Fall einer **still** abgerissenen Leitung (die 14 Sekunden) ist **nur gerechnet**, nicht gemessen; ein Test dafür ist offen.

### 4. Der Kanal meldet nur auf Anfrage, immer die vollständige Liste

Neue Client-Nachricht `watch_presence` (Antwort `ack`). Danach sendet der Server `presence` mit `online`, der **vollständigen sortierten Liste** der Benutzernamen, zuerst sofort, danach bei jeder Änderung. Die Liste ist klein, und so kann keine einzelne Änderung verloren gehen. Ohne `watch_presence` kommt nie ein `presence` (Bots und alte Clients bleiben unbehelligt). Wiederholt ein Client `watch_presence`, bekommt er den Gesamtstand erneut.

### 5. Sichtbar für alle angemeldeten Konten

Die Liste enthält **alle** Konten dieses Servers, die online sind, nicht nur die aus gemeinsamen Räumen. Das passt zu `user.list` (ADR 0006): Jedes Konto kann ohnehin alle Konten finden. Der Web-Client zeigt es bei den Direktnachrichten (Punkt, dazu Text „online“ oder „offline“ für Bildschirmleser).

## Grenzen, offen gesagt

- **Ein Konto kann sich nicht unsichtbar machen.** Eine Einstellung dafür gibt es nicht. Wer einen Server mit verdeckten Mitgliedern betreiben will, braucht später eine Einstellung (wie bei ADR 0006).
- **Nur ein Server-Prozess.** Der Stand liegt im Speicher dieses Prozesses. Mehrere Prozesse hinter einem Verteiler würden jeweils nur ihre eigenen Verbindungen kennen. Das ist für M1 (ein Prozess) richtig und müsste bei Mehrprozessbetrieb neu entschieden werden.
- **Kein „zuletzt online“.** Weil nichts gespeichert wird, gibt es keine Zeit des letzten Besuchs.

## Folgen

- Neue Schnittstelle: `watch_presence` und `presence` im Echtzeit-Kanal (Schemata in `protocol/schemas/`).
- Das Takt-Intervall der Sitzungsprüfung sank von 10 auf 7 Sekunden (Handbuch Protokoll).
- Für Sprachkanäle (M3) kommt Anwesenheit je Kanal hinzu; die Struktur hier (Verbindungen zählen, vollständige Liste melden) bleibt dafür nutzbar.
