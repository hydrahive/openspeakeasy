---
titel: "ADR 0009: Anhänge"
zielgruppe: Entwickler
stand: aktuell
geprüft: 2026-12-05
seit: M1
---

# ADR 0009: Anhänge

Datum: 2026-12-05 · Status: gilt (gebaut und geprüft; die Bedienung im Browser ist belegt, siehe Handbuch)

## Problem

Der Plan verlangt Anhänge (Plan 8.1 Nr. 5): **Upload bis 25 MB, Auslieferung über kurzlebige Links, Blob-Store hinter einer Schnittstelle** (später S3 möglich). Test T8: 25 MB laden, 26 MB werden abgelehnt, der Link ist nach 5 Minuten ungültig, ein Nicht-Mitglied bekommt 403.

## Entscheidungen

### 1. Zwei Schritte: hochladen, dann mit der Nachricht senden

`POST /api/v1/rooms/{room}/attachments?name=…` nimmt die Datei roh entgegen und liefert `id`, `name`, `size`, `type`. Die Nachricht trägt diese vier Angaben in `content.attachments`. Beim Senden prüft der Server, dass jeder Anhang **vom Absender stammt, zu diesem Raum gehört, noch an keiner Nachricht hängt** und in Name, Größe und Typ genau stimmt; sonst scheitert die ganze Nachricht (409), nichts hängt halb. Eine Nachricht darf **ohne Text** gesendet werden, wenn sie einen Anhang hat.

Die Angaben stehen im signierten Inhalt der Nachricht und verschwinden mit ihm beim Löschen.

### 2. Blob-Store hinter einer Schnittstelle

`internal/blobs.Store` (`Put`, `Open`, `Delete`, `List`). Heute gibt es einen Speicher im Dateisystem unter `<SPEAKEASY_DATA_DIR>/anhaenge/`. Die Datei liegt unter einer **zufälligen Kennung** (128 Bit), nicht unter dem Namen des Nutzers; nur wohlgeformte Kennungen erreichen das Dateisystem. Das Verzeichnis hat die Rechte `0700`. Geschrieben wird erst in eine Zwischendatei und dann umbenannt, damit nie eine halbe Datei unter ihrer Kennung liegt. Ein Objektspeicher ließe sich hinter dieselbe Schnittstelle setzen.

> **Abweichung vom Plan:** Der Plan nennt Speicherung „unter Hash-Namen“ (Abschnitt 5.1). Hier ist es eine **Zufalls**kennung; der SHA-256 der Datei steht zusätzlich in der Datenbank. Grund (Überlegung des Entwicklers, nicht gemessen): Eine Kennung aus dem Inhalt ließe erkennen, ob eine bestimmte Datei schon auf dem Server liegt. Der Auftraggeber ist über diese Abweichung noch nicht befragt; sie ist rückholbar.

### 3. Grenzen

- **25 MiB** (26 214 400 Bytes) je Datei; eine Datei von 25 MiB + 1 Byte wird abgelehnt (413). Der Server liest nie mehr als die Grenze plus eine kleine Reserve, auch wenn der Client keine Länge angibt.
- Leere Dateien werden abgelehnt.
- Dateiname: ohne Pfad (auch Windows-Pfade), ohne Steuer- und Umkehrzeichen (`U+202E`), höchstens 200 Zeichen, nie leer.

> **Hinzugefügt über den Plan hinaus** (vom Auftraggeber vorläufig behalten, Entscheidung offen): höchstens **10 Anhänge je Nachricht**, höchstens **20 noch nicht gesendete Uploads je Konto**, Aufräumen nicht gesendeter Uploads nach **einer Stunde**, Bildvorschau, Hineinziehen und Einfügen aus der Zwischenablage, Fortschrittsanzeige.

### 4. Kurzlebige Links, Recht beim Abruf

`GET /api/v1/attachments/{id}/link` verlangt das Leserecht im Raum und liefert einen Link, der **5 Minuten** gilt. Der Link enthält Frist, Konto und eine HMAC-Signatur über **Datei, Konto und Frist**; der Schlüssel wird aus dem Signaturschlüssel des Servers abgeleitet. Der Abruf `GET /api/v1/files/{id}?t=…` braucht **kein** Cookie (damit `<img>` und Download funktionieren), prüft aber:

1. Form der Kennung,
2. Signatur und Frist,
3. das Recht des Kontos im Link **im Moment des Abrufs** (`rights.Can`, Aktion `attachment.read`): Wer inzwischen aus einem privaten Raum entfernt wurde, bekommt auch mit gültigem Link nichts mehr,
4. dass ein noch nicht gesendeter Upload nur dem Hochladenden gehört.

`attachment.upload` und `attachment.read` stehen in `rights.Can` und folgen genau `room.send` und `room.read`.

### 5. Auslieferung: Bilder angezeigt, alles andere nur als Download

Der Typ wird **aus dem Inhalt** erkannt, nicht aus Angaben des Clients oder der Endung. Nur PNG, JPEG, GIF und WebP werden zur Anzeige geliefert (`inline`). **SVG und HTML gehören nicht dazu:** Sie können Skripte enthalten. Alles andere kommt als `application/octet-stream` mit `Content-Disposition: attachment`. Jede Datei trägt zusätzlich `Content-Security-Policy: default-src 'none'; sandbox`, `X-Content-Type-Options: nosniff` und `Cross-Origin-Resource-Policy: same-origin`.

### 6. Löschen und Aufräumen

Löscht der Verfasser eine Nachricht, entfernt der Server in derselben Transaktion die Zeilen der Anhänge und danach die Dateien (ADR 0005). Ein Hochladender kann eine noch nicht gesendete Datei wieder wegnehmen (`DELETE /api/v1/attachments/{id}`). Der Server räumt alle 10 Minuten nicht gesendete Uploads auf, die älter als eine Stunde sind, und Dateien ohne Zeile in der Datenbank.

## Grenzen, offen gesagt

- **Nicht verschlüsselt.** Dateien liegen im Klartext im Datenverzeichnis; der Betreiber kann sie lesen. Mit M2 sollen Anhänge verschlüsselt werden (Plan 6.1); dann entfällt die Erkennung des Typs durch den Server.
- **Keine Virenprüfung.** Der Server prüft Dateien nicht auf Schadsoftware. Wer eine Datei herunterlädt und öffnet, trägt das Risiko selbst.
- **Der Link ist ein Träger-Zugang.** Wer den Link innerhalb von 5 Minuten kennt, bekommt die Datei, solange das Konto im Link den Raum noch lesen darf. Der Link steht in der Adresszeile und im Browserverlauf des Nutzers.
- **Keine Anhänge in Fäden und keine Bearbeitung von Anhängen.** Die Oberfläche bietet die Dateiauswahl nur im Hauptfeld; der Server erlaubt `attachments` in jeder Nachricht. Eine Bearbeitung ändert Anhänge nicht.
- **Datenbanksicherung und Dateien gehören zusammen.** Eine Sicherung der Datenbank allein enthält keine Dateien; eine Sicherung des Datenverzeichnisses allein keine Zuordnung.
- **Die Aufräumzeit und die Grenzen in Abschnitt 3 sind nicht lastgeprüft.**

## Folgen

- Migration `0005` (Tabelle `attachments`).
- Neue Schnittstellen: vier Routen (Hochladen, Link, Abruf, Entfernen), Feld `content.attachments`.
- Backups müssen `<SPEAKEASY_DATA_DIR>/anhaenge/` einschließen (Handbuch Betrieb).
