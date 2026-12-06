---
titel: "ADR 0012: Knoten, Agenten und Verzeichnis (Entwurf)"
zielgruppe: Entwickler
stand: entwurf
seit: M1
---

# ADR 0012: Knoten, Agenten und Verzeichnis

> **Status: Entwurf** – Nichts davon ist gebaut. Der Entwurf hält die Ausrichtung vom 2026-12-06 fest und trennt, was **entschieden**, was **vorgeschlagen** und was **offen** ist. Die Föderations- und Verzeichnisfrage ist inzwischen entschieden ([ADR 0013](0013-keine-foederation.md), 2026-12-06) und im Plan (`docs/plan/entwicklungsplan.md`) nachgeführt. Agenten, MCP und die genaue Verzeichnis-Variante bleiben Entwurf bzw. offen.

Datum: 2026-12-06

## Ausrichtung (vom Auftraggeber, 2026-12-06)

OpenSpeakeasy ist **kein einzelner Messenger für eine Community**, sondern ein **Projekt, das mehrere Teams auf eigenen Servern installieren**. Jeder Server ist ein **Knoten**. Ein Knoten wird benutzt

- von Menschen mit dem **Client** (Desktop, später mobil) und im **Web**,
- von **Agenten** (KI-Programmen und anderer Automatisierung) über eine **API** und über **MCP** (Model Context Protocol).

Der **API-Schlüssel** eines Agenten ist **an einen Nutzer gebunden**. Der Agent tritt auf als **`agentenname_von_username`**.

Die Knoten sollen untereinander eine Art **Telefonbuch** austauschen. Ob zentral oder dezentral, ist **offen**.

## Was davon schon im Plan steht und was neu ist

| Punkt | Stand im Plan | Folge |
|---|---|---|
| Jeder Betreiber hostet selbst, ein Build, kein eingebauter Server | steht (5.8, ADR 0001) | keine Änderung |
| Fremde Server über `server_name` finden, ohne Serverliste | steht (O14, 5.8) | siehe „Verzeichnis" |
| Föderation | **entfällt** (M8, [ADR 0013](0013-keine-foederation.md)): Server reden nicht miteinander, keine gemeinsamen Räume | M8 heißt jetzt Serververzeichnis (Telefonbuch) |
| Mehrere Serverkonten im Client | steht (M7) | keine Änderung |
| Bots als Konto mit Token | steht kurz (3.x „Bots", M4; 6.3) | **wird ersetzt** durch das Agentenmodell unten |
| **MCP** | **kommt im Plan nicht vor** | **neu**, Abweichung |
| **Agenten, an Nutzer gebundener Schlüssel, Name `…_von_…`** | **kommt nicht vor** | **neu**, Abweichung |
| **Telefonbuch zwischen Knoten** | nur „Auffinden nach Namen" | **neu**, Abweichung; seit [ADR 0013](0013-keine-foederation.md) ein reines Serververzeichnis (Entdecken/Auswählen), keine Verbindung zwischen Servern; Variante noch offen, Vorschlag im Plan (Abschnitt 3.8) |
| Zielgruppe „Coding-Communities" | steht in Plan, README, Handbuch | **zu weit gefasst**, siehe „Zielgruppe" |

## Befund im Code (geprüft am 2026-12-06)

- **Es gibt nur Anmeldung per Cookie.** `s.auth` liest ausschließlich `r.Cookie(...)`; ein `Authorization`-Kopf wird nirgends gelesen (`internal/httpapi/auth.go:170ff`, `ws.go:261`). Ein Agent kann sich heute nicht anmelden.
- **Der Schutz gegen fremde Webseiten setzt Cookies voraus.** `sameOrigin` lässt Schreibanfragen ohne `Origin` nur durch, wenn auch kein Cookie dabei ist (`auth.go`, `sameOrigin`). Ein Schlüssel im Kopf (`Authorization: Bearer`) wird vom Browser nicht automatisch mitgesendet; er braucht dieses Schutzes nicht, **aber** eine eigene Regel, damit er nicht versehentlich zusammen mit einem Cookie gilt.
- **Benutzernamen** dürfen Unterstriche enthalten (`^[a-z0-9][a-z0-9._-]{2,31}$`, `accounts.go:167`), die Kennung `@name:server` bis 64 Zeichen aus `a-z 0-9 . _ = -` (`ids.go:21`). Ein Nutzer `anna_von_bob` ist heute erlaubt und **nicht unterscheidbar** von einem Agenten `anna` des Nutzers `bob`.
- **Rollen** gibt es zwei: `owner` und `member` (`accounts.go:35`). Jede Aktion läuft durch eine reine Funktion `rights.Can(Subject, Aktion, Ressource)`. Das ist der richtige Haken für das Agentenmodell: Ein Agent ist ein weiteres `Subject` mit eingeschränkten Rechten.
- **Jede Funktion des Web-Clients nutzt dokumentierte Schnittstellen.** Ich habe die Pfade verglichen, die `clients/web/src/api.ts` aufruft, mit denen der erzeugten Schnittstellenseite: Es gibt **keinen Aufruf, der nicht dokumentiert wäre**. Die Seite nennt zusätzlich `GET /rooms/{room}/members`, `POST /rooms/{room}/events` (der Client sendet über den WebSocket) und `GET /files/{id}`. Die WebSocket-Nachrichten (`subscribe`, `send`, `media_join`, `call_*`) sind dagegen **nicht** in der Schnittstellenseite beschrieben, nur im Quelltext.

## Deine Frage: Soll ein Client alles können, was der Nutzer kann?

**Empfehlung: Ja für Menschen, mit einer Grenze für Agenten.** Begründung:

1. **Eine Schnittstelle für alle.** Wenn der Web-Client nichts kann, was die API nicht auch kann, gibt es keine „geheimen" Funktionen, und jede neue Funktion wird für Mensch und Agent zugleich nutzbar. Das ist heute schon fast so (siehe Befund oben). Es wird zur **Regel**: Eine Funktion ohne dokumentierte Schnittstelle gilt nicht als fertig. Ein Test kann das prüfen (die Pfade des Clients müssen in der Schnittstellenseite stehen), so wie T3 schon jede Route einordnen lässt.
2. **Der Mensch kann alles, was sein Konto darf.** Es gibt keine Aktion, die nur der Agent oder nur der Mensch kann, **außer** den Aktionen, die an einen Menschen gebunden sein müssen (siehe unten).
3. **Der Agent bekommt nie mehr als sein Nutzer, standardmäßig weniger.** Das ist der Kern des Modells, kein Zusatz: Der Schlüssel gehört dem Nutzer, der Nutzer haftet dafür.

**Was ein Agent bewusst nicht kann (Vorschlag):**

| Aktion | Agent? | Grund |
|---|---|---|
| Nachrichten lesen und schreiben, Anhänge, Fäden, Reaktionen in Räumen, in die sein Nutzer ihn aufgenommen hat | ja | Kernzweck |
| Direktnachricht an Menschen | ja, **nur an Nutzer, die ihm zugestimmt haben** (Vorschlag) | sonst Spam-Kanal |
| Einladungen erzeugen, Konten anlegen oder sperren | **nein** | Wer ins System darf, entscheidet ein Mensch |
| Passwort ändern, Sitzungen anderer Geräte beenden, Schlüssel anlegen oder widerrufen | **nein** | Ein Schlüssel darf nicht sich selbst oder andere Schlüssel verwalten |
| Räume anlegen | nur, wenn sein Nutzer es darf **und** es erlaubt hat | Vorschlag: aus |
| Anrufe annehmen und starten | **offen** (Sprache durch Agenten ist ein eigenes Thema) | M3 und später |
| Als Besitzer handeln (Mitglieder verwalten, Räume löschen) | **nein**, auch wenn sein Nutzer Besitzer ist | Der Besitzer-Schlüssel eines Agenten wäre der größte denkbare Schaden bei Diebstahl |

## Entwurf des Agentenmodells (Vorschlag, nicht beschlossen)

- **Eigene Kontoart** `agent` in der Tabelle `users` (neue Spalte `kind`: `human` oder `agent`; `owner_id` verweist auf den Nutzer; `owner_id` ist bei `human` leer).
- **Kennung:** `@<agent>_von_<nutzer>:<server>`. **Der Namensbereich ist für Menschen gesperrt:** Ein Mensch darf sich nicht so nennen, dass der Name auf `_von_<existierender Nutzer>` endet; sonst könnte jemand einen Agenten **vortäuschen**. Heute ist das möglich, weil Unterstriche erlaubt sind. Eine Regel „kein Benutzername enthält `_von_`" wäre eindeutig und einfach; bestehende Konten müssten geprüft werden (ich habe in diesem Repo keine solchen Namen gefunden, auf anderen Knoten gäbe es keine Garantie).
- **Länge:** `<agent>_von_<nutzer>` muss in 64 Zeichen passen; der Agentenname ist daher begrenzt.
- **Schlüssel:** zufällig (256 Bit), nur als Hash gespeichert, **einmal angezeigt**, mit **Ablaufdatum**, **Bezeichnung** und **Bereich** (Räume, Aktionen), jederzeit widerrufbar durch den Nutzer **und** den Betreiber. Der Schlüssel steht im Kopf `Authorization: Bearer …`; er gilt **nicht** zugleich mit einem Cookie (Anfrage mit beidem wird abgelehnt).
- **Sperre des Nutzers sperrt seine Agenten** sofort (gleiche Prüfung wie bei Sitzungen: bei jeder Anfrage).
- **Sichtbarkeit:** In Oberfläche und Verlauf ist ein Agent **immer als Agent erkennbar** (Kennzeichen), mit Verweis auf den verantwortlichen Nutzer. In **Ende-zu-Ende-Räumen** (M2) ist er ein **sichtbares Mitglied** („kann mitlesen"), wie im Plan 6.3.
- **Ratenbegrenzung** je Schlüssel (siehe unten: es gibt heute **keine** Begrenzung der Sendehäufigkeit, `betrieb.md`; für Agenten ist sie Pflicht, nicht nur wünschenswert).
- **Protokollierung:** Jede Aktion eines Agenten trägt die Kennung des Agenten **und** des Schlüssels im Ereignis, damit ein Missbrauch nachvollziehbar ist.

## MCP (Entwurf)

- Ein **MCP-Server als Teil von `speakeasyd`** (kein zweites Programm), der dieselben Funktionen wie die API anbietet: Räume auflisten, Verlauf lesen, Nachricht senden, Anhang laden, Benutzer suchen.
- Anmeldung über denselben Agenten-Schlüssel.
- **Nicht geprüft:** Welche MCP-Version und welcher Transport (Streamable HTTP oder Standard-Ein/Ausgabe) der Zielprogramme der Teams entspricht. Der Stand der MCP-Spezifikation ist mir **nicht aus dem Repo belegbar** und ändert sich schnell. **Vor dem Bau** ist die aktuelle Spezifikation zu lesen. Auf diesem Rechner kann ich sie nicht laden (kein Netz), das müsste jemand mit Netz tun oder mir den Text geben.
- Ob MCP eine **eigene Abhängigkeit** braucht (Go-Bibliothek) oder selbst geschrieben wird, ist **offen**. Das Prinzip des Projekts („Medienserver selbst bauen, keine Softwarepakete als Abhängigkeit, Go-Module zählen nicht dazu") spricht dafür, dass ein Go-Modul erlaubt ist, aber ein neues Modul braucht den Eintrag in `THIRD_PARTY.md` und eine Lizenzprüfung.

## Verzeichnis („Telefonbuch") zwischen Knoten

**Seit [ADR 0013](0013-keine-foederation.md) (2026-12-06): kein Austausch zwischen Knoten, nur ein Weg, Server zu
entdecken und auszuwählen.** Es gibt keine gemeinsamen Räume, also auch kein „Telefonbuch zwischen Knoten" im
ursprünglichen Sinn (Knoten, die sich gegenseitig vertrauen und Räume teilen). Übrig bleibt die Frage, wie ein
Nutzer einen Server **findet**, bevor er sich dort anmeldet.

**Variante noch nicht entschieden.** Vorschlag im Plan (Abschnitt 3.8), angelehnt an eMule:

- Jeder Server veröffentlicht freiwillig ein **signiertes Selbstzeugnis**: Name, Adresse, Beschreibung,
  Beitrittsart, Version, öffentlicher Schlüssel. Nie Nutzer- oder Raumlisten. Voreinstellung: nicht veröffentlicht.
  Der Server liefert Name, Adresse und Schlüssel schon (`/.well-known/openspeakeasy/server`), **ungesichert**; die
  Signatur des Dokuments ist die einzige Vorarbeit.
- **Serverlisten** sind einfache Dateien unter einer Adresse, die jeder hosten kann (wie `server.met` bei eMule).
  Der Client kann **mehrere Listen abonnieren**. Es gibt **keine** Liste im Programm (Adressregel).
- Optional, später: Server geben beim Verbinden bekannte Server weiter (wie eMule). Ein verteiltes Netz wie Kad
  (DHT) gilt als unnötig groß für diesen Zweck.

Damit entfällt die frühere Variante „B: Austausch unter Bekannten" (Knoten tauschen direkt Listen befreundeter
Knoten) als eigener Weg; sie geht in der Serverlisten-Idee auf, nur über Dateien statt direktem Peer-Austausch. Ein
zentrales Verzeichnis (frühere Variante „C") bleibt möglich, ist aber nur eine von mehreren Listen, keine
eingebaute.

**Datenschutz als Vorbedingung:** Ein Server entscheidet selbst, **ob** er sich veröffentlicht (Voreinstellung:
nein) und **was** über ihn bekannt wird (nie Nutzerlisten, nie Räume, höchstens Name, Adresse, Schlüssel,
Beschreibung).

## Zielgruppe

README, Handbuch und Plan nennen „Coding-Communities". Die neue Ausrichtung (mehrere Teams, Menschen und Agenten) ist **weiter**. Ich habe **README und Handbuchstartseite** darauf angepasst (beide nennen Agenten, MCP und den Austausch zwischen Knoten ausdrücklich als **geplant**). Der **Plan** nennt die Zielgruppe an vielen Stellen (Funktionsliste, Annahme A3 „Community teilweise öffentlich, teilweise privat"); ich habe ihn **nicht** umgeschrieben.

## Reihenfolge (Vorschlag)

1. Review abschließen (läuft).
2. Installer (ADR 0011; zwei Fragen offen).
3. Agenten-Zugang: Kontoart, Schlüssel, Rechte, Ratenbegrenzung, API (vorgezogen aus M4).
4. MCP (nach Lesen der Spezifikation).
5. Mehrere Serverkonten (M7, inklusive gemeinsamer Posteingang), dann Serververzeichnis (M8).

Ratenbegrenzung und Schlüsselverwaltung sind **Voraussetzung** für Schritt 3, nicht nachträglich: Ein Agent kann in einer Minute tausende Nachrichten schreiben.

## Offen (für den Auftraggeber)

1. ~~Plan nachführen?~~ **Erledigt** (2026-12-06): Föderation/Verzeichnis ist entschieden und im Plan nachgeführt
   (ADR 0013). Agenten, MCP und die Erweiterungsmodule ([ADR 0014](0014-erweiterungsmodule.md)) folgen in eigenen
   Schritten.
2. **Namensbereich:** Ist „kein Benutzername enthält `_von_`" in Ordnung? Alternative: Agenten bekommen eine eigene Kennung (`@anna_von_bob` mit Sonderzeichen, das Menschen nicht haben dürfen, etwa `+`), das aber das Kennungsformat ändert (`localRE`).
3. **Anrufe durch Agenten:** erlaubt, verboten, später?
4. ~~Telefonbuch: vertagt auf M8, nur Selbstzeugnis vorbereiten?~~ **Teilweise entschieden** (2026-12-06, ADR 0013):
   M8 ist ein reines Serververzeichnis ohne Server-zu-Server-Verkehr. Die genaue Variante (eMule-artige
   Serverlisten, Vorschlag) ist noch offen.
5. **MCP-Spezifikation:** Kannst du mir den aktuellen Text oder die Version geben? Ohne ihn baue ich MCP nicht.
