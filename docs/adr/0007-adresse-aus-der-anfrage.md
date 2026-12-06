---
titel: "ADR 0007: Adresse aus der Anfrage (Host-Modus)"
zielgruppe: Entwickler
stand: aktuell
geprüft: 2026-12-05
seit: M1
---

# ADR 0007: Adresse aus der Anfrage (Host-Modus)

Datum: 2026-12-05 · Status: gilt (gebaut und geprüft)

## Problem

Das Projekt wird öffentlich. Wer es herunterlädt, hat ein beliebiges Netz (`192.168.0.x`, `192.168.12.x`, `10.x`, IPv6, ein eigener Name, mehrere Namen). Bisher war `SPEAKEASY_PUBLIC_BASE_URL` ein **Pflichtwert**: Der Betreiber musste eine Adresse eintragen, und jede Änderung am Netz (neue IP per DHCP) brach Einladungslinks und Anmeldung, bis er sie nachzog. Für einen Test im Heimnetz ist das unzumutbar, und es widerspricht dem Ziel „derselbe Build läuft überall“.

## Entscheidung

`SPEAKEASY_PUBLIC_BASE_URL` ist **optional**. Ist sie **leer** (Host-Modus), gilt je Anfrage die Adresse, unter der der Browser den Server aufgerufen hat:

- **Host:** die Kopfzeile `Host` der Anfrage.
- **Schema:** `https`, wenn die Verbindung TLS trägt, oder wenn `SPEAKEASY_TRUSTED_PROXY_HEADER` gesetzt ist **und** der Proxy `X-Forwarded-Proto: https` meldet (es zählt der **letzte** Eintrag, denn nur er stammt vom eigenen Proxy). Ohne gesetzten Proxy-Kopf wird `X-Forwarded-Proto` **nicht** geglaubt: Ein Besucher kann sich nicht selbst zu `https` erklären.
- Ist sie **gesetzt**, gilt genau diese Adresse und die Host-Zeile bleibt unbeachtet (öffentlicher Server mit fester Domain, unverändertes Verhalten).

Daraus werden abgeleitet: die Herkunftsprüfung (`Origin` muss **genau** Schema und Host der Anfrage sein, bei Schnittstelle und WebSocket), das Cookie (`__Host-`, `Secure`, `HttpOnly`, `SameSite=Strict`), Einladungslinks der Weboberfläche, `/config`, das Erkennungsdokument und `Strict-Transport-Security`.

### Warum das sicher bleibt

Die Herkunftsprüfung schützt vor fremden Webseiten (CSRF), nicht vor falschen Adressen. Eine fremde Seite kann keine `Origin` fälschen (der Browser setzt sie) und kann auch den `Host` nicht auf etwas anderes als ihre eigene Adresse richten: Ruft sie den Server an, steht ihr eigener Name in `Origin` und der Server-Name im `Host`, beides passt nicht zusammen. Im Test belegt: fremde Seite, anderer Port, anderes Schema, `null`, Pfad, Groß-/Kleinschreibung, Unterdomain, Anhängsel: alles 403.

### Eingrenzungen

- **Der Host wird geprüft.** Er muss die Form eines Namens, einer IPv4- oder einer IPv6-Adresse (in Klammern) mit optionalem Port haben (`bad_host`, 400). Damit kommen weder Zeilenumbrüche noch Pfade oder Leerzeichen in Links und Prüfungen.
- **Ohne `https` keine Anmeldung.** Im Host-Modus lehnt der Server Anfragen über `http` ab (`insecure_transport`, 400), solange `SPEAKEASY_ALLOW_INSECURE_HTTP` nicht gesetzt ist. Sonst trüge das Cookie `Secure` und der Browser verwürfe es: Die Anmeldung scheiterte, ohne dass jemand erfährt, warum.
- **Einladungslinks auf der Kommandozeile.** `speakeasyd invite` kennt im Host-Modus keine Anfrage und zeigt `<Adresse des Servers>/#/einladung/<Code>`. Der Betreiber setzt vorn die Adresse ein, unter der er den Server öffnet. Einladungen aus der Weboberfläche tragen die richtige Adresse.
- **Feste Adresse und Proxys, die den Host umschreiben:** Bei gesetzter Adresse zählt die Host-Zeile nicht; ein seltsamer Host ändert die Prüfung nicht.

### Was das nicht löst

- **Der Servername** (`SPEAKEASY_SERVER_NAME`) bleibt ein Pflichtwert und ein Name (Kennungen `@name:servername`, Plan 5.8). Er erscheint nie in einer Adresse, die ein Browser aufruft; für ein Heimnetz genügt ein ausgedachter Name wie `chat.example.org`. Erst die Föderation (M8) bräuchte einen echten, auflösbaren Namen.
- **Das Zertifikat.** Ohne Domain gibt es kein öffentliches Zertifikat. Der Proxy muss eines erzeugen (zum Beispiel Caddy mit eigener Stelle, `tls internal` mit `on_demand`), und der Browser meldet eine unbekannte Stelle, bis der Betreiber deren Wurzelzertifikat importiert. Das ist eine Grenze des Heimnetzes, keine der Software.
- **Mehrere Adressen für denselben Server teilen sich keine Anmeldung.** Das Cookie gehört zu einem Host: Wer den Server über seine IP-Adresse und zusätzlich über einen Namen öffnet, meldet sich zweimal an. Die Konten und Räume sind dieselben.

## Folgen

- Das Handbuch nennt für jede Betriebsart (feste Domain, Heimnetz mit IP) den Weg und was geprüft ist.
- Die erzeugte Konfigurationsreferenz und `deploy/.env.example` zeigen die Einstellung als optional.
- Test T18 (Pflichtwerte) verlangt `SPEAKEASY_PUBLIC_BASE_URL` nicht mehr; ein gesetzter, aber falscher Wert bricht den Start weiter ab (kein stilles Zurückfallen in den Host-Modus).
