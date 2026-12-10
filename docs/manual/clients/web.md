---
titel: Web-Client (Desktopbrowser)
zielgruppe: Nutzer
stand: aktuell
geprüft: 2026-12-09
seit: M1
vorlage: client
---

# Web-Client (Desktopbrowser)

Der Web-Client läuft im Browser und wird vom Server selbst ausgeliefert. Es gibt keinen zentralen Server: Jeder Betreiber liefert den Client von seiner eigenen Adresse aus, und der Client spricht immer nur mit dem Server, von dem er geladen wurde.

> **Umfang heute (M1, Scheiben 1 bis 6):** Du kannst ein Konto anlegen, dich anmelden, deine Geräte verwalten, dein Passwort ändern, Räume sehen, **Textnachrichten schreiben und in Echtzeit lesen**, eigene Nachrichten bearbeiten und löschen, in Fäden antworten, Code teilen, **Direktnachrichten führen, ungelesene Nachrichten gezählt sehen und Personen erwähnen**, **Dateien anhängen und sehen, wer online ist**, **ein privates Sprachgespräch mit einer Person führen**, eine **Nutzerkarte** mit Konto-Angaben öffnen, und (als Besitzer) Einladungen erstellen, Räume anlegen und **Konten über eine Verwaltungsseite sperren, entsperren und ihre Passwörter zurücksetzen**. **Kamera, Gruppenanrufe, Bildschirmfreigabe und Editor gibt es noch nicht.** Sie sind weiter unten ausdrücklich als *geplant* gekennzeichnet. Das Sprachgespräch ist bisher nur zwischen zwei Browsern **auf einem Rechner** geprüft, nicht aus getrennten Netzen (siehe [Bekannte Grenzen](#bekannte-grenzen)).

## Voraussetzungen

- Ein aktueller Desktopbrowser. Geprüft ist bisher **nur Chromium** (automatische Browser-Tests). Firefox, Safari und Edge sind **nicht geprüft**.
- Die Adresse deines Servers oder ein Einladungslink.
- Der Server muss über `https` erreichbar sein. Das Anmelde-Cookie trägt das Präfix `__Host-`; Browser nehmen so ein Cookie nur über `https` an. Nur für lokale Entwicklung erlaubt der Server `http` ([Konfigurationsreferenz](../server/konfigurationsreferenz.md), `SPEAKEASY_ALLOW_INSECURE_HTTP`).

## Installation

Keine Installation: Öffne die Adresse des Servers im Browser.

## Einrichtung

Ein Server, der noch keine Konfiguration hat, startet automatisch einen **Einrichtungsassistenten** (ADR 0011, Scheibe 2) und lauscht dabei nur auf einer Loopback-Adresse (`127.0.0.1`, Standard `127.0.0.1:8080`). Im Server-Protokoll (stderr) erscheinen eine Adresse und ein **Einrichtungscode**, zum Beispiel:

```
OpenSpeakeasy ist noch nicht eingerichtet.
Öffne im Browser:  http://127.0.0.1:8080/#/einrichtung
Einrichtungscode:  ABCD1234EFGH
```

Auf einem entfernten Server zuerst einen SSH-Tunnel öffnen (die Protokollzeile nennt den genauen Befehl), dann die Adresse im eigenen Browser aufrufen. Ruft der Browser eine beliebige Seite des unkonfigurierten Servers auf, leitet der Client automatisch zu `#/einrichtung` weiter (jede andere Anfrage liefert `503 setup_required`).

Der Assistent führt durch sechs Schritte, jeweils als Karte:

1. **Code eingeben** — der Code aus dem Protokoll. Fünf falsche Versuche sperren die Einrichtung für eine Minute.
2. **Servername** — steckt später in jeder Kennung (`@name:servername`) und lässt sich danach **nicht mehr ändern**.
3. **Erreichbarkeit** — öffentliche Adresse (optional; leer = Heimnetz/Host-Modus) und TLS-Wahl: „kein TLS“, „TLS endet an einem Proxy“, „selbst erzeugtes Zertifikat“ (Heimnetz ohne Domain) oder „automatisches Zertifikat für eine eigene Domain“. Die gewählte Option erklärt sich mit einem kurzen Hinweis. Das automatische Zertifikat verlangt eine öffentliche Adresse mit `https://` und einem Domainnamen; sonst bleibt „Weiter“ gesperrt und ein Hinweis nennt den Grund ([Server installieren](../server/installation.md)).
4. **Datenverzeichnis und Datenbank** — ein Pfad für Dateien des Servers, und die Wahl zwischen einer **eigenen, vom Server selbst betriebenen Datenbank** (Voreinstellung) oder einem **vorhandenen PostgreSQL** mit eigener Adresse und einem Knopf „Verbindung testen“.
5. **Erster Besitzer** — Benutzername, Anzeigename, Passwort und Wiederholung; dieselben Regeln wie beim [Konto anlegen](#konto-anlegen).
6. **Zusammenfassung** — alle Angaben noch einmal zum Prüfen, dann „Einrichtung abschließen“.

Nach dem Abschluss zeigt eine letzte Karte den Pfad der geschriebenen Konfigurationsdatei und wartet (mit `/healthz`), bis der Server in den Normalbetrieb gewechselt ist — das kann einige Sekunden dauern, weil der Server dabei die Datenbank migriert und den ersten Besitzer anlegt. Danach führt ein Knopf zur Anmeldeseite. Ist keine öffentliche Adresse eingetragen, verweist die Seite nur allgemein auf „diese Adresse“; **die Anmeldung braucht eine sichere Verbindung (`https`)**, zum Beispiel über einen vorgeschalteten Proxy, außer der Server wurde ausdrücklich für unsichere Verbindungen freigegeben (`SPEAKEASY_ALLOW_INSECURE_HTTP`) — das weiß die Seite selbst nicht sicher und formuliert es als Hinweis, nicht als Zusage.

Macht der Server TLS selbst (selbst erzeugtes oder automatisches Zertifikat), wechselt er nach dem Abschluss auf `https`. Die Abschlusskarte nennt dann die https-Adresse, und „Zur Anmeldung“ führt dorthin: zur öffentlichen Adresse, falls eingetragen, sonst zur selben Adresse mit `https`. Beim selbst erzeugten Zertifikat warnt der Browser dort einmal.

Geprüft (automatischer Browser-Test, siehe [Server betreiben](../server/betrieb.md)): der volle Ablauf mit eigener Datenbank, von einem frisch gestarteten, unkonfigurierten Server bis zur Anmeldung als der neu angelegte Besitzer; ein zweiter Durchlauf mit „selbst erzeugtes Zertifikat“ bis zur Anmeldung über `https` (die Browserwarnung wird dabei automatisch bestätigt). Gesperrtes „Weiter“ bei automatischem Zertifikat ohne Adresse. **Nicht geprüft:** ein vorhandenes PostgreSQL als Ziel, ein abgebrochener und neu gestarteter Assistent, und der Rückfallpfad der Konfigurationsdatei, wenn `/etc/speakeasy/` nicht beschreibbar ist (die Seite selbst verhält sich in jedem Fall gleich, geprüft ist nur der eine Pfad).

## Erste Schritte

### Konto anlegen

Ein Konto bekommst du nur mit einem **Einladungslink**. Er sieht so aus: `https://<server>/#/einladung/<langer Code>`. Den Link erstellt der Besitzer des Servers (siehe unten) oder, bei der allerersten Einrichtung, der Betreiber mit dem Befehl `speakeasyd invite -role owner` ([Server betreiben](../server/betrieb.md)).

1. Öffne den Einladungslink. Es erscheint die Seite **Konto anlegen**.
2. Wähle einen **Benutzernamen**: 3 bis 32 Zeichen, nur `a–z`, `0–9`, Punkt, Unterstrich und Bindestrich, am Anfang ein Buchstabe oder eine Ziffer. Groß- und Kleinschreibung wird nicht unterschieden (`Anna` wird `anna`). Darunter siehst du sofort deine Kennung, zum Beispiel `@anna:chat.example.org`.
3. Wähle einen **Anzeigenamen** (1 bis 64 Zeichen) und ein **Passwort** (mindestens 10 Zeichen, höchstens 256 Bytes). Es gibt keine Pflicht zu Sonderzeichen; ein langer Satz ist besser als ein kurzes kompliziertes Passwort. Das Passwort darf nicht aus einem einzigen wiederholten Zeichen bestehen und nicht dem Benutzernamen ähneln.
4. Wiederhole das Passwort und wähle **Konto anlegen**. Du bist danach angemeldet und siehst die Startseite („Willkommen“).

Der Code verschwindet danach aus der Adresszeile des Browsers, damit er nicht im Verlauf oder in einer Bildschirmfreigabe stehen bleibt.

Kennt der Server das Token gar nicht (Tippfehler im Link, Link abgeschnitten), meldet er „Ohne gültige Einladung ist keine Registrierung möglich“ (Status 403); es wird kein Konto angelegt. Ist die Einladung abgelaufen, schon verbraucht oder zurückgezogen, erscheint „abgelaufen, schon verbraucht oder zurückgezogen“; es wird dann kein Konto angelegt. Ist der Benutzername vergeben, zeigt das Feld einen Fehler und **die Einladung bleibt gültig**: Wähle einen anderen Namen.

### Anmelden

Öffne die Adresse des Servers, gib Benutzername und Passwort ein und wähle **Anmelden**. Bei falschem Passwort **und** bei unbekanntem Benutzernamen erscheint dieselbe Meldung („Benutzername oder Passwort falsch.“). Das ist Absicht: Niemand soll herausfinden können, welche Konten es gibt.

Nach **10 Fehlversuchen innerhalb von 10 Minuten** (je Benutzername und je Adresse) sperrt der Server die Anmeldung zeitweise und nennt, wie lange du warten musst. Dasselbe gilt für ein falsch eingegebenes **aktuelles Passwort** beim Ändern des Passworts.

Anmeldung, Registrierung und die Einrichtung (oben) zeigen dieselbe Hintergrund-Illustration (rein dekorativ, eine Projektgrafik, siehe `THIRD_PARTY.md`): Auf breiten Bildschirmen geteilt: links eine ruhige Fläche mit Logo, Name und Formular, rechts das Bild; auf schmalen/hochkantigen Geräten als Streifen oben, darunter das Formular.

## Bedienung

Es gibt **keine Kopfleiste und keine Fußzeile** mehr. Geräte, Passwort, Abmelden (und, nur für Besitzer, Einladungen und Verwaltung) sowie die Serverversion stehen im **Menü hinter dem Zahnrad** in der Nutzerleiste unten links (Klick auf ⚙ neben deinem Namen).

### Aufbau der Seite

Angemeldet zeigt der Client vier Bereiche nebeneinander (an Discord und TeamSpeak angelehnt, Entwurf abgenommen):

- **Server-Leiste** (ganz links, schmal): zeigt den Namen deines Servers als Kürzel. Es gibt heute nur den eigenen Server; mehrere Serverkonten in einem Client sind geplant (M7).
- **Kanalliste** (links daneben): deine **Räume**, die **Sprachkanäle** und **Direktnachrichten** in eigenen Kategorien, mit Zähler-Abzeichen für Ungelesenes und Erwähnungen, dem gerade offenen Raum hervorgehoben. Ein **„+“ neben der Kategorie** öffnet einen Dialog: bei „Räume“ zum Anlegen eines Raums (nur Besitzer), bei „Sprachkanäle“ zum Anlegen eines Sprachkanals (nur Besitzer), bei „Direktnachrichten“ zur Suche nach einer Person. Unten steht die **Nutzerleiste** mit deinem Namen, deiner Anwesenheit und dem Zahnrad-Menü.
- **Hauptbereich** (Mitte): Verlauf und Eingabefeld des gerade offenen Raums. Ohne offenen Raum zeigt er eine schlichte Begrüßung im selben Rahmen; das Anlegen eines Raums oder einer Direktnachricht läuft über die „+“-Knöpfe der Kanalliste. Der Hinweis „Nicht Ende-zu-Ende verschlüsselt“ steht hier (und während eines Gesprächs in der Anrufleiste), nicht mehr in einer app-weiten Fußzeile.
- **Mitgliederliste** (rechts, nur bei Räumen, nicht bei Direktnachrichten): wer den Raum lesen darf, getrennt nach **Online** und **Offline**, mit Avatar (Initialen auf farbigem Grund) und Anwesenheitspunkt. Ein **Klick (oder Enter)** auf einen Eintrag öffnet die **Nutzerkarte** daneben: Name, Kennung, Anwesenheit und **Nachricht senden** (öffnet die Direktnachricht); bist du Besitzer, zusätzlich **Anrufen** (sofern dein Server das anbietet) und ein Bereich **Verwaltung** mit denselben Aktionen wie auf der [Verwaltungsseite](#verwaltung-nur-besitzer). Über dein **eigenes** Konto zeigt die Karte stattdessen die Ziele des Zahnrad-Menüs (Geräte, Passwort, Abmelden). **Escape** oder ein Klick daneben schließt die Karte.

In einem schmalen Fenster (Smartphone-Breite) wird die Mitgliederliste ausgeblendet, damit Verlauf und Eingabe nutzbar bleiben; die übrige Bedienung ändert sich nicht.

Anmeldung, Registrierung, Geräte, Einladungen und Passwort stehen in eigenen, einfachen Karten ohne diese vier Bereiche.

### Räume und Nachrichten

**Räume** sind entweder *offen* (jedes Konto auf diesem Server darf lesen und schreiben) oder *privat* (nur eingetragene Mitglieder). Sie stehen in der Kanalliste links. Ein Klick öffnet den Raum.

- **Schreiben:** Text ins Feld „Nachricht“ eingeben. **Enter** sendet, **Umschalt+Enter** macht eine neue Zeile. Zeilenumbrüche und Einrückungen bleiben erhalten. Eine Nachricht darf höchstens 16 384 Bytes lang sein und nicht leer sein.
- **Lesen:** Neue Nachrichten erscheinen in allen offenen Fenstern sofort, ohne dass du neu laden musst. Beim Öffnen siehst du die jüngsten 50 Nachrichten; **Ältere Nachrichten laden** holt die davor, bis zum Anfang des Raums.
- **Anzeige:** Nachrichten werden **immer als Text** gezeigt. HTML und Skripte darin werden nie ausgeführt (Browser-Test mit `<script>`, `<img onerror>`, `javascript:`-Adressen sowie HTML in Codeblöcken und in Bearbeitungen). Adressen im Text werden **nicht** zu Links.
- **Verbindung:** Reißt die Verbindung ab, zeigt der Raum „Keine Verbindung, wird erneut versucht“ und verbindet sich selbstständig neu (nach 1 s, dann 2 s, 4 s … höchstens 15 s Wartezeit). Danach werden verpasste Nachrichten nachgeholt, ohne Lücke und ohne Doppelte.
- **Nicht gesendet:** Scheitert das Senden, bleibt die Nachricht grau markiert mit „Erneut senden“. Sie geht mit derselben Kennung hinaus: Kam die erste Sendung doch an, entsteht trotzdem nur **eine** Nachricht.
- **Bearbeiten:** Unter **deiner eigenen** Nachricht steht **Bearbeiten**. Du siehst ein Eingabefeld mit dem bisherigen Text; **Speichern** ersetzt die Anzeige für alle durch den neuen Text und setzt den Vermerk „bearbeitet“. **Abbrechen** verwirft die Eingabe, ein leerer Text lässt sich nicht speichern. **Achtung:** Der alte Text bleibt gespeichert und über die Schnittstelle abrufbar, bis die Nachricht gelöscht wird. Bearbeiten ist kein Weg, ein Geheimnis zu entfernen; das Eingabefeld weist darauf hin.
- **Löschen:** Unter deiner eigenen Nachricht steht **Löschen**. Es kommt zuerst eine Rückfrage („Endgültig löschen“ oder „Abbrechen“). Danach steht bei allen „Diese Nachricht wurde gelöscht.“, auch nach dem Neuladen. Der Text wird **auf dem Server entfernt, einschließlich aller früheren Fassungen**; die Platzhalterzeile bleibt, damit der Verlauf lückenlos bleibt. Wer den Text vorher gelesen hat, behält ihn, und Datenbanksicherungen von vor der Löschung enthalten ihn weiter.
- **Nur der Verfasser:** Bearbeiten und Löschen sieht und darf nur, wer die Nachricht geschrieben hat. **Auch ein Besitzer** kann fremde Nachrichten nicht ändern oder löschen (Server antwortet 403, im Browser-Test über die Schnittstelle geprüft). Moderation folgt mit M4.
- **Ausnahme eigene Agenten:** Die Nachrichten **deiner eigenen** [Agenten](../anleitungen/agenten.md) kannst du löschen (nicht bearbeiten), etwa Testnachrichten. Bei fremden Agenten siehst du keinen Löschknopf.
- **Fäden (Antworten):** Unter jeder Nachricht steht **Antworten** (oder „1 Antwort“, „N Antworten“). Ein Klick öffnet rechts den **Faden** mit der Ursprungsnachricht, den Antworten und einem eigenen Feld „Antwort“. Antworten erscheinen **nicht im Hauptverlauf**; am Ursprung steht der Zähler, und er zählt gelöschte Antworten nicht mit. Auf eine Antwort lässt sich nicht antworten (keine Fäden in Fäden). Wird die Ursprungsnachricht gelöscht, bleiben die Antworten sichtbar, neue sind nicht mehr möglich. Der Faden lässt sich mit **Faden schließen** schließen.
- **Codeblöcke:** Text zwischen zwei Zeilen mit je drei Gravis-Zeichen (```) ist ein Codeblock; hinter dem öffnenden Zaun steht optional die Sprache (zum Beispiel ```go). Die Darstellung hat feste Schrift, **Hervorhebung** (Schlüsselwörter, Zeichenketten, Zahlen, Kommentare) für Go, JavaScript/TypeScript, Python, Shell, JSON, SQL und Rust und eine Schaltfläche **Kopieren**. Kopieren liefert **genau den Quelltext** (Zeilenumbrüche, Tabs und Leerzeichen am Zeilenende bleiben, im Browser-Test geprüft). Unbekannte Sprachen werden ohne Färbung gezeigt. Fehlt der schließende Zaun, reicht der Block bis zum Ende der Nachricht. Code im Text steht zwischen einzelnen Gravis-Zeichen (`so`). Die Hervorhebung ist **einfach** und kein Ersatz für die Farben eines Editors; bei Sonderfällen kann sie falsch färben, der Text selbst bleibt unverändert.
- **Diff:** Ein Block mit der Sprache `diff` oder `patch` färbt hinzugefügte Zeilen (`+`), entfernte (`-`), Kopfzeilen und Abschnittsmarken. Der Text bleibt unverändert und lässt sich kopieren.
- **Direktnachrichten:** Ohne offenen Raum (Begrüßungsseite) suchst du unter **Direktnachricht beginnen** mit **Suchen** ein Konto (Anfang des Benutzernamens oder Teil des Anzeigenamens; leer lassen zeigt die ersten Konten). **Direktnachricht** neben einem Treffer öffnet die Unterhaltung; es gibt für zwei Konten **genau eine**, auch wenn beide sie gleichzeitig beginnen. Der andere sieht sie sofort in seiner Kanalliste, ohne Neuladen. Dort steht der Name des Gegenübers mit Anwesenheitspunkt. **Niemand sonst kann sie lesen, auch kein Besitzer.** Sie lässt sich nicht löschen und die Teilnehmer lassen sich nicht ändern. Nachrichten darin lassen sich wie anderswo bearbeiten, löschen und in Fäden beantworten. Eine **neue** Direktnachricht ist seitdem, siehe [Verschlüsselte Direktnachrichten](#verschlüsselte-direktnachrichten) weiter unten, meist **Ende-zu-Ende verschlüsselt**.
- **Ungelesen:** Neben jedem Raum und jeder Direktnachricht steht die **Zahl der ungelesenen Nachrichten** anderer, bei Erwähnungen von dir zusätzlich eine rote **@-Zahl**. Der Titel des Browser-Tabs zeigt die Summe: „(3) OpenSpeakeasy“ (ab 100: „99+“). Öffnest du einen Raum, gilt er als gelesen, **auf allen deinen Geräten und Tabs gleichzeitig**. Ein Raum, der in einem **verdeckten Tab** offen ist, gilt **nicht** als gelesen; erst wenn der Tab wieder sichtbar ist. Gelöschte Nachrichten, Bearbeitungen und deine eigenen Nachrichten zählen nicht. Ein neues Konto beginnt nicht mit den alten Nachrichten als „ungelesen“; bei einem privaten Raum zählt, was nach deiner Aufnahme geschrieben wurde.
- **Erwähnen:** Tippst du in einem Eingabefeld **@**, erscheint eine Auswahl der Personen, die **diesen Raum lesen dürfen** (nicht du selbst). Mit **Pfeil auf/ab** wählst du, **Enter** oder **Tab** übernimmt (Enter sendet dabei nicht), **Escape** schließt die Auswahl. Die erwähnte Person bekommt eine @-Zahl, ihr Name ist in der Nachricht hervorgehoben, bei ihr selbst stärker. Ein von Hand getippter Name wirkt ebenso, wenn es das Konto gibt; ein unbekannter Name bleibt gewöhnlicher Text. In einem **privaten Raum** lassen sich nur Mitglieder erwähnen. Höchstens 20 Personen je Nachricht. Eine **Bearbeitung** kann niemanden nachträglich erwähnen.
- **Dateien anhängen:** Neben dem Eingabefeld steht **+** („Datei anhängen“). Du kannst auch Dateien in das Feld **hineinziehen** oder ein Bild aus der Zwischenablage **einfügen**. Jede Datei wird sofort hochgeladen (Fortschrittsbalken), steht dann mit **bereit** unter dem Feld und geht mit der nächsten Nachricht hinaus. **Entfernen** nimmt eine Datei wieder weg. Eine Nachricht darf **nur aus Dateien** bestehen. Höchstens **25 MB** je Datei (26 214 400 Bytes) und **10 Dateien** je Nachricht; eine zu große oder leere Datei wird abgelehnt, **bevor** etwas hochgeladen wird, mit einer verständlichen Meldung. Solange eine Datei noch hochgeladen wird, lässt sich nicht senden. Dateien gibt es nur im Hauptfeld, nicht in Antworten im Faden. **In verschlüsselten Räumen und Direktnachrichten gibt es noch keine Anhänge:** Dort fehlt der Knopf, und eine hineingezogene oder eingefügte Datei wird **nicht** hochgeladen, stattdessen erscheint ein Hinweis (der Server lehnt solche Uploads ebenfalls ab). Grund: Anhänge lägen sonst unverschlüsselt auf dem Server; verschlüsselte Anhänge folgen später.
- **Dateien ansehen:** Bilder (PNG, JPEG, GIF, WebP) erscheinen unter der Nachricht als Vorschau; ein Klick öffnet sie in voller Größe in einem neuen Tab. Alle anderen Dateien erscheinen mit Name und Größe und **Herunterladen**. **HTML- und SVG-Dateien werden nie angezeigt, sondern nur heruntergeladen**, weil sie Skripte enthalten können (Browser-Test mit einer HTML-Datei und einem Dateinamen voller HTML). Der Dateiname wird immer als Text gezeigt. Löscht der Verfasser die Nachricht, ist die Datei auf dem Server weg: Ein schon geholter Link liefert nichts mehr (Browser-Test: 404). Bei den anderen im Raum ersetzt „Diese Nachricht wurde gelöscht.“ die Nachricht samt Bild sofort (Browser-Test). Wer die Datei schon heruntergeladen hat, behält sie.
- **Anwesenheit:** Bei jeder **Direktnachricht** (in der Kanalliste und über dem Raum) und in der **Mitgliederliste** eines Raums steht ein Punkt: gefüllt grün heißt **online**, ein leerer Ring **offline**; Bildschirmleser lesen „online“ oder „offline“. Die Mitgliederliste rechts neben einem Raum gruppiert die Konten, die ihn lesen dürfen, nach **Online** und **Offline**. Online ist, wer mindestens einen Tab oder ein Gerät offen hat. Schließt jemand den Tab hart, steht er bei dir nach wenigen Sekunden auf offline (im Browser-Test **3,3 Sekunden**; der Plan erlaubt höchstens 15). Hat jemand zwei Tabs offen, bleibt er online, bis der letzte zu ist. **Du kannst dich nicht unsichtbar machen.**
- **Hinweis:** Über jedem Raum steht ein Schloss-Symbol mit Tooltip: ein **offenes** Schloss heißt, dass der Betreiber die Nachrichten technisch lesen kann; ein **geschlossenes** Schloss heißt „Ende-zu-Ende verschlüsselt“ (siehe unten, nur bei Direktnachrichten möglich).

### Verschlüsselte Direktnachrichten

Eine **neue** Direktnachricht ist **Ende-zu-Ende verschlüsselt**, wenn zum Zeitpunkt des Anlegens **beide** Beteiligten sich schon mindestens einmal mit diesem Browser angemeldet haben — das passiert automatisch im Hintergrund direkt nach der Anmeldung, du musst nichts einstellen oder einschalten. Fehlt das bei einer der beiden Seiten (zum Beispiel beim allerersten Login überhaupt, oder weil die Registrierung aus irgendeinem Grund noch läuft), bleibt genau diese Direktnachricht dauerhaft **unverschlüsselt** — auch wenn beide Seiten später bereit sind. Eine **bestehende**, schon vor dieser Funktion angelegte Direktnachricht bleibt ebenfalls für immer unverschlüsselt; es gibt keine nachträgliche Umstellung.

- **Woran du es erkennst:** Im Raumkopf einer Direktnachricht steht statt des offenen Schlosses ein **geschlossenes** Schloss mit dem Tooltip „Ende-zu-Ende verschlüsselt“. Fehlt es und steht dort weiterhin das offene Schloss mit „Diese Unterhaltung ist nicht Ende-zu-Ende verschlüsselt“, ist genau diese Unterhaltung Klartext — unabhängig davon, ob andere deine Direktnachrichten verschlüsselt sind.
- **Was das bedeutet:** Bei einer verschlüsselten Direktnachricht kann **nur noch ihr auf euren eigenen Geräten** die Nachrichten lesen. Der Betreiber dieses Servers (und jeder, der seine Datenbank einsehen könnte) sieht nur noch, **dass** und **wann** ihr beide miteinander schreibt, nicht mehr **was** darin steht. Unverändert sichtbar bleiben für den Betreiber: wer mit wem eine Direktnachricht führt, wann welche Nachricht geschickt wurde, und — bei einer unverschlüsselten Direktnachricht — weiterhin ihr Inhalt.
- **Was fehlt:** In einer verschlüsselten Direktnachricht werden **Erwähnungen mit @ nicht gezählt** (die @-Zahl bleibt immer 0, auch wenn du jemanden mit @ anschreibst) — der Server kann den Namen im verschlüsselten Text nicht lesen, um ihn zu prüfen und zu zählen. Erwähnen selbst (als Text in der Nachricht) funktioniert weiterhin, nur ohne die Hervorhebung und die @-Zahl beim Empfänger.
- **„Konnte nicht entschlüsselt werden.“:** Erscheint diese Zeile statt einer Nachricht, konnte dieses Gerät sie nicht lesen. Der häufigste Grund: Die Nachricht wurde **geschrieben, bevor dieses Gerät gekoppelt** (oder in die Unterhaltung aufgenommen) war, und **keines** deiner Geräte hat sie in die [Verlaufssicherung](#verlaufssicherung) gelegt (zum Beispiel weil sie älter ist als die Sicherung). Seltener wurde sie auf dem Weg verändert. Die Nachricht ist **nicht verloren** — sie steht weiterhin an ihrer Stelle im Verlauf, nur eben ohne lesbaren Inhalt auf diesem Gerät. Andere Nachrichten in derselben Unterhaltung bleiben davon unberührt.
- **Noch nicht möglich:** Ein **zweites Gerät** für dasselbe Konto (du kannst dich zwar auf mehreren Geräten anmelden, aber nur das **erste** nimmt an verschlüsselten Direktnachrichten teil; ein zweites bekommt beim Versuch, ein eigenes Schlüsselgerät anzulegen, im Hintergrund einen Fehler und bleibt für Verschlüsselung außen vor). Löschst du die Browserdaten dieses Geräts oder wechselst du das Gerät, **kannst du den Verlauf verschlüsselter Direktnachrichten von vorher nicht mehr lesen** — es gibt noch keine Sicherung oder Übertragung des dafür nötigen Schlüsselmaterials. Beides ist für eine kommende Version vorgesehen.

### Ein Sprachgespräch führen

Ein Gespräch gibt es nur **zu zweit** und nur mit jemandem, der gerade online ist.

1. **Anrufen:** Öffne die Direktnachricht mit der Person (oder suche sie über „Konto suchen“) und wähle **Anrufen**. Die Schaltfläche steht auch in der Liste der Direktnachrichten und bei den Suchergebnissen. Sie erscheint nur, wenn dein Server Anrufe anbietet.
2. **Klingeln:** Bei dir (dem Anrufer) läuft hörbar ein **Freizeichen**, in der Anrufleiste steht **„Ruft an …“**. Bei der angerufenen Person erscheint auf **jedem ihrer offenen Tabs und Geräte** ein Fenster **„Eingehender Anruf“** mit **Annehmen** und **Ablehnen**, dazu ein **hörbarer Klingelton** (Zweiklang) und, wo vorhanden, eine Vibration. Beide Töne entstehen direkt im Browser (keine Audiodatei) und brauchen vorher eine Interaktion mit der Seite (Klick, Tipp, Taste) — sonst klingelt es nur sichtbar, und der Tab-Titel blinkt zusätzlich mit „📞 Anruf von …“, bis du reagierst. Es gibt **keine Systembenachrichtigung** außerhalb des Tabs.
3. **Annehmen:** Nimmt die Person auf einem Tab an, verschwindet das Klingeln auf ihren anderen Tabs sofort. Der Browser fragt beim ersten Mal nach dem **Mikrofon**; du musst es erlauben. Danach zeigt die Anrufleiste **„Verbunden“**, die **Dauer** und die **Route** („direkt (UDP)“, „direkt (TCP)“ oder „Relay“). Nimmst du an einem Gerät an, bleibt das Gespräch dort — andere Geräte oder Tabs desselben Kontos können es nicht übernehmen; ein Neuladen derselben Seite ist dagegen unproblematisch.
4. **Während des Gesprächs:** Die Anrufleiste bleibt oben sichtbar. Sie hat **Stummschalten**, die Auswahl **Mikrofon** und **Auflegen**. Ist die Gegenseite stumm, steht dort „… ist stumm“.
5. **Beenden:** **Auflegen** beendet das Gespräch für beide. Danach steht kurz ein Hinweis mit dem Grund („Anruf beendet.“, „Anruf abgelehnt.“, „Anruf nicht angenommen.“, „Anruf zurückgenommen.“ oder „Verbindung zur Gegenseite verloren.“), den du mit **Verstanden** schließt.

Was die Zeiten angeht: Nimmt niemand innerhalb von **30 Sekunden** an, endet das Klingeln („nicht angenommen“). Reißt während des Gesprächs bei jemandem die Verbindung ab, wartet der Server **10 Sekunden** und beendet das Gespräch dann.

Ruft dich jemand an, während du selbst gerade bei ihm anklingelst, gilt das als **Annehmen**: Ihr seid sofort verbunden. Du kannst immer nur **ein** Gespräch gleichzeitig führen.

### Sprachkanäle

Ein Sprachkanal ist ein offener Raum zum Reden, wie bei TeamSpeak oder Discord: Wer drin ist, hört alle anderen. Er steht in der Kanalliste unter **Sprachkanäle**; darunter siehst du, wer gerade drin ist (ein grüner Rand zeigt, wer spricht, ein Mikrofon-Symbol, wer stumm ist) — auch, wenn du selbst nicht drin bist.

1. **Anlegen (nur Besitzer):** „+“ neben **Sprachkanäle**, Namen eingeben und die **Sichtbarkeit** wählen:
   - **Offen:** Jedes Konto des Servers sieht den Kanal und kann hinein.
   - **Privat:** Nur eingetragene Mitglieder sehen den Kanal, seine Teilnehmer und können hinein (Schloss-Symbol in der Kanalliste). Wer ihn anlegt, ist Mitglied. Mitglieder verwaltet der Besitzer über das **Zahnrad** neben dem Kanal (**Mitglieder verwalten** → Benutzername → **Hinzufügen** bzw. **Entfernen**). Wer entfernt wird, während er im Kanal ist, fliegt **sofort** aus dem Gespräch und sieht „Du wurdest aus dem Kanal entfernt.“
2. **Betreten:** Klick auf den Kanal. Der Browser fragt beim ersten Mal nach dem **Mikrofon**. Unten erscheint die **Sprachleiste** mit dem Kanalnamen und „Verbunden“. Bist du gerade in einem 1:1-Gespräch, wird es dabei beendet (immer nur ein Gespräch). Ein Klick auf einen anderen Kanal wechselt dorthin.
3. **Sprechen:** Voreinstellung ist **Sprachaktivierung**: Dein Mikrofon sendet nur, solange du sprichst. Ist es zu empfindlich oder schneidet es dich ab, stell unter **Einstellungen** die **Schwelle** ein; der Pegelbalken daneben zeigt live, wie laut dein Mikrofon gerade ist. Alternativ **Push-to-Talk**: Du sendest nur, solange du die Taste hältst (Voreinstellung **Leertaste**, unter „Taste“ frei wählbar). Die Taste wirkt nur, solange das OpenSpeakeasy-Fenster bzw. der Tab vorn ist und nicht gerade in einem Eingabefeld getippt wird — global (z. B. im Spiel) geht das im Browser nicht.
4. **Stummschalten** schaltet dein Mikrofon ganz ab, egal welcher Modus; die anderen sehen das Symbol. Unter **Einstellungen** wählst du auch das **Mikrofon**. Die Einstellungen merkt sich dieser Browser.
5. **Verlassen** beendet deine Teilnahme. Schließt du den Tab oder reißt die Verbindung ab, bleibst du noch **15 Sekunden** in der Liste stehen, dann gilt das als Verlassen.

Grenzen: höchstens **25** Personen je Kanal; der Ton ist wie beim Anruf **nicht Ende-zu-Ende verschlüsselt** (Hinweis an der Sprachleiste) und läuft über den Medienserver deines Servers.

### Räume anlegen und Mitglieder verwalten (nur Besitzer)

Mit dem **„+“ neben der Kategorie „Räume“** in der Kanalliste (nur Besitzer) öffnest du den Dialog **Raum anlegen** (Name 1 bis 64 Zeichen, offen oder privat). Wer einen privaten Raum anlegt, ist dessen Mitglied. In einem privaten Raum steht **Mitglieder verwalten**: Benutzername eingeben und **Hinzufügen** oder **Entfernen**. Das wirkt sofort: Ein entfernter Nutzer verliert in seinem offenen Fenster den Zugriff und bekommt nichts Neues mehr. **Ein Besitzer ist nicht automatisch Mitglied privater Räume**, die er nicht selbst angelegt hat; er muss sich eintragen, um dort zu lesen.

### Verschlüsselte private Räume

Ein **privater** Raum (nicht offen, nicht Direktnachricht) lässt sich zusätzlich **Ende-zu-Ende verschlüsselt** anlegen — wie eine verschlüsselte Direktnachricht (siehe oben), hier mit **beliebig vielen Mitgliedern** statt genau zwei, und mit Mitgliederwechsel über die Zeit.

- **Anlegen:** Im Dialog **Raum anlegen** erscheint bei Sichtbarkeit **„Privat“** zusätzlich der Schalter **„Ende-zu-Ende verschlüsselt“**. Er lässt sich nur einschalten, solange die Ende-zu-Ende-Verschlüsselung dieses Geräts bereit ist (das passiert automatisch kurz nach der Anmeldung); ist sie es noch nicht, ist der Schalter ausgegraut mit einem kurzen Hinweis. Ein verschlüsselter Raum lässt sich **nicht nachträglich** ver- oder entschlüsseln, wie bei Direktnachrichten.
- **Hinzufügen/Entfernen:** Läuft wie bei jedem privaten Raum über **Mitglieder verwalten**. Hat das neue Mitglied **noch kein Gerät** registriert (es hat sich noch nie angemeldet), bleibt es zwar in der Mitgliederliste, kann den Raum aber **noch nicht lesen** — eine Meldung macht das sichtbar: „… kann den Raum erst lesen, wenn … sich einmal angemeldet hat.“ Sobald das Konto sich anmeldet, nimmt ein anderes Gerät es automatisch mit auf, ohne dass jemand etwas tun muss.
- **„Du kannst diesen Raum noch nicht lesen (kein Gerät)“:** Steht das bei dir selbst anstelle des Eingabefelds, bist du zwar Mitglied, aber dein eigenes Gerät ist noch nicht in der verschlüsselten Gruppe — das löst sich von selbst, sobald ein anderes Mitgliedsgerät es nachzieht (kann einen Moment dauern).
- **Wer kam/ging:** Im Verlauf erscheint dezent „… wurde hinzugefügt.“, „… wurde entfernt.“ oder „… ist ausgetreten.“ — als eigene Zeile, nicht als Nachricht von irgendjemandem.
- **„Mitgliederliste und Verschlüsselung stimmen nicht überein“:** Dieser Warnbalken ist selten und bedeutet, dass eine Entfernung nicht richtig nachvollzogen wurde. Er verschwindet nicht von selbst; wende dich an den Betreiber.
- **„Senden nicht möglich, bis die Mitgliederliste abgeglichen ist“:** Erscheint diese Meldung statt einer gesendeten Nachricht, enthält deine Gruppe noch ein Konto, das laut der Mitgliederliste schon entfernt ist. Dein Gerät versucht automatisch, das zu beheben; klappt das, lässt sich kurz danach wieder normal senden.
- **Raum verlassen:** In einem privaten Raum (nicht in einer Direktnachricht, nicht in einem offenen Raum) steht unten **„Raum verlassen“** — für jede Rolle, auch für einen Besitzer. Nach Bestätigung bist du sofort kein Mitglied mehr und siehst den Raum nicht mehr in deiner Kanalliste.
- **Grenze:** Höchstens **50 Mitglieder** in einem Ende-zu-Ende-verschlüsselten Raum; ein 51. Hinzufügen wird abgelehnt.

### Mehrere Geräte

Seit dieser Version kannst du ein **zweites (oder weiteres) Gerät koppeln** und darauf dieselben verschlüsselten Direktnachrichten und privaten Räume lesen und schreiben wie auf deinem ersten Gerät.

- **Erkennen:** Meldest du dich auf einem neuen Gerät an, dessen Konto schon einen Kontoschlüssel hat, zeigt dieses Gerät oben einen dezenten Balken: „Dieses Gerät ist noch nicht gekoppelt – verschlüsselte Unterhaltungen sind hier nicht lesbar. [Koppeln]“. In einer verschlüsselten Direktnachricht oder einem verschlüsselten Raum steht derselbe Hinweis statt des Eingabefelds.
- **Koppeln — auf dem NEUEN Gerät (N):** Klicke im Balken auf **Koppeln** (oder öffne **Meine Geräte → Gerät koppeln**). Es erscheint ein großer, sechsstelliger **Kopplungscode** mit Ablaufzeit.
- **Koppeln — auf einem bereits gekoppelten Gerät (A):** Öffne **Meine Geräte → Gerät koppeln**, gib den Code von N ein und bestätige **Weiter**. Es erscheint der **Gerätename** von N; nach **Koppeln** ist N beglaubigt.
- **Fertig:** N zeigt kurz darauf „Gekoppelt“, der Balken verschwindet. Ab jetzt nimmt jede verschlüsselte Unterhaltung N automatisch als weiteres Mitglied auf — spätestens mit der **nächsten Nachricht**, die jemand darin schreibt (egal von welchem Gerät oder welcher Seite). Lesbar ist auf N alles ab diesem Moment; du musst dafür nichts tun.
- **Entfernen:** Unter **Meine Geräte → Verschlüsselte Geräte** steht neben jedem Gerät **Entfernen** (mit Rückfrage). Ein entferntes Gerät wird sofort abgemeldet und kann danach keine neuen verschlüsselten Nachrichten mehr lesen. Ob es den schon gelesenen Verlauf weiter anzeigt, ist nicht zugesichert — entferne ein verlorenes Gerät deshalb trotzdem sofort.
- **Kein gekoppeltes Gerät mehr?** Hast du alle Browserdaten verloren und kein anderes gekoppeltes Gerät zur Hand, bietet **Meine Geräte** statt der Geräteliste den Knopf **Verschlüsselung zurücksetzen** (Passwort-Bestätigung Pflicht). **Achtung:** Das macht alle bisherigen verschlüsselten Verläufe auf **allen** Geräten dieses Kontos unlesbar — nutze es nur als letzten Ausweg.
- **Grenzen:** Alter Verlauf von **vor** der Kopplung kommt auf das neue Gerät **aus der [Verlaufssicherung](#verlaufssicherung)**, soweit ein anderes deiner Geräte ihn dort abgelegt hat. Was nie gesichert wurde, bleibt auf dem neuen Gerät unlesbar. Beim Koppeln vertraust du dem **Server**, dass er bei der Code-Abfrage das richtige Gerät zeigt — eine Prüfsumme/Sicherheitsnummer zum Gegenlesen gibt es noch nicht, kommt mit einer späteren Version.


### Verlaufssicherung

Damit du deinen verschlüsselten Verlauf nicht verlierst, legt jedes deiner Geräte jede verschlüsselte Nachricht, die es lesen konnte, **verschlüsselt** auf dem Server ab. Den Schlüssel dafür öffnet **dein Passwort**; du musst nichts einrichten. Ein neu gekoppeltes Gerät zeigt dadurch auch Nachrichten von **vor** der Kopplung.

- **Einrichtung:** passiert beim nächsten **Anmelden** automatisch (das Passwort wird dafür kurz verwendet und nirgends gespeichert). Ein Gerät, das seit dem Update durchgehend angemeldet war, sichert erst nach dem nächsten Anmelden.
- **Passwort ändern:** Die Sicherung zieht automatisch mit.
- **Löschen:** Löschst du eine Nachricht, löscht der Server sie auch aus der Sicherung, bei allen.
- **Ehrliche Grenze:** Die Sicherung schützt dich, wenn die Datenbank des Servers gestohlen oder versehentlich veröffentlicht wird. Sie schützt dich **nicht** vor einem Betreiber, der absichtlich Schadcode ausliefert oder dein Passwort beim Anmelden mitschneidet; das kann er bei einem Web-Client ohnehin. Näheres im [Vertrag M2 S5](../../entwicklung/m2-s5-vertrag.md), Abschnitt 10.
- **Stand der Sicherung:** **Kontomenü → Sicherung** zeigt „Gesichert, zuletzt am …“, während des Einrichtens den Fortschritt („x von y Räumen“) und „Unvollständig … Erneut versuchen“, wenn ein Raum nicht gesichert werden konnte. Eine abgebrochene Sicherung setzt die App bei jedem Start und beim Öffnen dieser Seite selbst fort.
- **Wiederherstellungsschlüssel (empfohlen):** Unter **Kontomenü → Sicherung** erzeugst du (nach Eingabe deines Passworts) einen Schlüssel, der die Sicherung auch **ohne** dein Passwort öffnet. Er wird **nur einmal** angezeigt; bewahre ihn im Passwort-Manager oder ausgedruckt auf, nicht auf diesem Server. Du kannst ihn dort jederzeit widerrufen oder neu erzeugen (beides nur mit deinem aktuellen Passwort, damit eine fremde, offene Sitzung ihn nicht ändern kann); der alte gilt dann nicht mehr.
- **Ganz neues Gerät, kein altes mehr da:** Nach dem Anmelden öffnet dein Passwort die Sicherung automatisch, der alte Verlauf ist wieder lesbar. Klappt das nicht (zum Beispiel nach einem Passwort-Reset durch die Verwaltung), bietet der Balken „nicht gekoppelt“ **Verlauf wiederherstellen** an: mit dem Wiederherstellungsschlüssel oder deinem **alten** Passwort. **Neue** verschlüsselte Nachrichten liest das Gerät erst, wenn du es koppelst oder die Verschlüsselung neu einrichtest.
- **Wann der Verlauf wirklich weg ist:** nur wenn **alle** deine Geräte weg sind, die Verwaltung dein Passwort zurückgesetzt hat, du **keinen** Wiederherstellungsschlüssel hast und dein altes Passwort nicht mehr weißt. Die Verwaltung warnt vor dem Zurücksetzen, wenn ein Konto keinen Wiederherstellungsschlüssel hat.

### Geräte ansehen und abmelden

Im Menü der Nutzerleiste (Zahnrad) unter **Geräte** siehst du alle Geräte, auf denen du angemeldet bist, mit Anmelde- und letzter Aktivitätszeit. Das aktuelle Gerät ist mit „dieses Gerät“ markiert. Darunter, im Abschnitt **Verschlüsselte Geräte**, verwaltest du die Kopplung (siehe [Mehrere Geräte](#mehrere-geräte) oben).

- **Abmelden** bei einem anderen Gerät beendet dessen Anmeldung **sofort**; das Gerät muss sich neu anmelden.
- **Hier abmelden** beendet die Anmeldung auf dem Gerät, an dem du sitzt, und führt zur Anmeldeseite.

Kennst du ein Gerät nicht, melde es ab und ändere danach dein Passwort.

### Passwort ändern

Im Menü der Nutzerleiste unter **Passwort**: aktuelles Passwort, neues Passwort, Wiederholung. Bei Erfolg erscheint „Dein Passwort wurde geändert.“ **Alle anderen Geräte werden abgemeldet**, das aktuelle bleibt angemeldet. Ein falsches aktuelles Passwort wird am Feld gemeldet; dann ändert sich nichts.

Hast du dein Passwort vergessen, kann der Betreiber ein neues setzen ([Server betreiben](../server/betrieb.md)); dabei werden alle deine Geräte abgemeldet. Eine Funktion „Passwort per E-Mail zurücksetzen“ gibt es nicht.

### Hinweise bei neuen Nachrichten

Bei einer Erwähnung (`@deinname`) oder einer neuen Direktnachricht spielt der Client einen kurzen Ton. Ist der Tab im Hintergrund, erscheint zusätzlich eine Systembenachrichtigung. Sie nennt nur den Raum bzw. die Person, **nie den Text**. Ein Klick darauf öffnet den Raum. Für den gerade offenen und sichtbaren Raum gibt es keinen Hinweis. Was schon beim Anmelden ungelesen war, löst ebenfalls keinen aus.

Im Menü der Nutzerleiste unter **Hinweise** stellst du ein, wann es Hinweise gibt (**Jede neue Nachricht**, **Nur Erwähnungen und Direktnachrichten** (Voreinstellung) oder **Keine Hinweise**) und ob Ton und Systembenachrichtigung kommen. Systembenachrichtigungen muss der Browser einmal erlauben: Dafür gibt es dort die Schaltfläche **Systembenachrichtigungen erlauben**. Die Einstellungen gelten nur für diesen Browser. Den Ton spielt der Browser erst ab, wenn du einmal in die Seite geklickt oder getippt hast. Während eines Anrufs bleibt er still.

### Agenten

Ein **Agent** ist ein Konto für ein Programm (KI-Assistent, Bot), das in deinem Namen liest und schreibt. Im Menü der Nutzerleiste unter **Agenten**:

1. **Agent anlegen:** Name (2–16 Zeichen, Kleinbuchstaben, Ziffern, Bindestrich) und optional Anzeigename. Das Konto heißt dann `<name>_von_<dein Benutzername>`, z. B. `helfer_von_anna`.
2. **Schlüssel anlegen:** Bezeichnung (z. B. der Rechner, auf dem das Programm läuft), optional Ablauf in Tagen. Der Schlüssel (`ose_…`) erscheint **genau einmal** mit **Kopieren** — danach zeigt die Seite nur noch Bezeichnung, Anlagedatum, letzte Benutzung und Ablauf.
3. **Widerrufen** macht einen Schlüssel sofort ungültig, auch für ein gerade verbundenes Programm. **Agent löschen** (mit Rückfrage) entfernt den Agenten samt Schlüsseln; seine Nachrichten bleiben stehen.

Agenten tragen in Nachrichten, Mitgliederliste, Erwähnungsauswahl und Nutzerkarte das Abzeichen **Agent** (in der Nutzerkarte: „Agent von …“). Ein Agent darf nie mehr als du: offene Räume lesen und schreiben, private nur als Mitglied; keine Verwaltung, keine Einladungen, keine Direktnachrichten beginnen, keine Anrufe oder Sprachkanäle, keine verschlüsselten Räume. Wird dein Konto gesperrt, sind auch deine Agenten gesperrt. Wie ein Programm den Schlüssel benutzt, steht in [Agenten anbinden](../anleitungen/agenten.md).

### Einladungen erstellen (nur Besitzer)

Im Menü der Nutzerleiste unter **Einladungen** legst du fest, **wie oft** die Einladung verwendbar ist, **wie viele Tage** sie gilt und optional eine **Notiz** (nur für dich sichtbar). Nach **Einladung erstellen** erscheint der Einladungslink **genau einmal**; kopiere ihn sofort. Der Server speichert nur einen Hash, deshalb lässt sich der Link später nicht mehr anzeigen. In der Liste siehst du den Zustand jeder Einladung (offen, verbraucht, abgelaufen, zurückgezogen). **Zurückziehen** macht eine offene Einladung unbrauchbar; schon angelegte Konten bleiben bestehen. Mitglieder (keine Besitzer) sehen diesen Menüpunkt nicht und werden beim Aufruf der Seite abgewiesen („Kein Zugriff“).

### Verwaltung (nur Besitzer)

Im Menü der Nutzerleiste unter **Verwaltung** (Adresse `#/verwaltung`) siehst du eine Tabelle aller Konten dieses Servers: Name, Rolle, Status (**aktiv**, **gesperrt** oder **Anmeldesperre bis …**), letzte Anmeldung und Zahl aktiver Sitzungen. Je Konto stehen Aktionen zur Verfügung:

- **Sperren** (mit Rückfrage „Wirklich sperren“) meldet sofort alle Geräte des Kontos ab; es kann sich danach nicht mehr anmelden. **Entsperren** hebt das wieder auf.
- **Anmeldesperre aufheben** erscheint nur, solange eine ansteht (10 Fehlversuche in 10 Minuten), und löscht sie, ohne Passwort oder Sitzungen zu ändern.
- **Passwort zurücksetzen** vergibt ein neues Zufallspasswort und meldet alle Geräte ab. Das neue Passwort erscheint **einmalig** in der Tabelle mit einer Schaltfläche **Passwort kopieren**; der Server zeigt es danach nie wieder.
- **Sitzungen beenden** (mit Rückfrage) meldet alle Geräte eines Kontos ab, ohne es zu sperren oder das Passwort zu ändern.

Ein Besitzer kann **sich selbst nicht sperren**, und der **letzte aktive Besitzer** lässt sich nicht sperren (Meldung erklärt den Grund). Über der Tabelle steht ein kurzer **Serverstatus** (Version, ob die Datenbank erreichbar ist, Zahl der Konten und Räume, freier Speicher, laufende Gespräche). Dieselben Sperren/Entsperren-Aktionen stehen auch direkt in der [Nutzerkarte](#aufbau-der-seite) eines fremden Kontos, mit einem Verweis zurück auf diese Seite. Mitglieder (keine Besitzer) sehen den Menüpunkt nicht und werden beim Aufruf der Seite abgewiesen („Kein Zugriff“).

- **Agenten:** Eine eigene Tabelle zeigt alle Agenten des Servers mit ihrem Menschen. **Sperren** macht alle Schlüssel des Agenten sofort ungültig, **Entsperren** hebt das auf.

### Noch nicht gebaut (geplant)

Kamera (M3); Bildschirmfreigabe und Markierungen (M4); gemeinsamer Editor (M5). Der Stand je Funktion steht in der Funktionsmatrix des [Entwicklungsplans](../../plan/entwicklungsplan.md).

## Einstellungen

Im Menü der Nutzerleiste gibt es die Seite **Hinweise** (siehe [Hinweise bei neuen Nachrichten](#hinweise-bei-neuen-nachrichten)). Das **Mikrofon** wählst du in der Anrufleiste während eines Gesprächs; die Wahl merkt sich der Browser auf diesem Gerät. Für Sprachkanäle stehen Modus (Sprachaktivierung oder Push-to-Talk), Taste, Schwelle und Mikrofon unter **Einstellungen** in der Sprachleiste (siehe [Sprachkanäle](#sprachkanäle)). Eine Lautsprecher-Auswahl gibt es noch nicht.

## Berechtigungen und Datenschutz

- **Räume und Gespräche sind nicht Ende-zu-Ende verschlüsselt:** Der Hinweis (offenes Schloss) steht in jedem Raum über der Eingabe und während eines Gesprächs in der Anrufleiste: Der Betreiber dieses Servers kann Inhalte technisch lesen. Im Browser vertraust du außerdem dem Betreiber, dass er ehrlichen Client-Code ausliefert.
- **Direktnachrichten sind oft Ende-zu-Ende verschlüsselt (M2 Scheibe 2):** Siehe [Verschlüsselte Direktnachrichten](#verschlüsselte-direktnachrichten) oben. Dafür registriert der Client nach der Anmeldung für dieses Gerät still einen Signaturschlüssel beim Server, zusammen mit einem Vorrat an Schlüsselpaketen (MLS, [ADR 0016](../../adr/0016-gruppenverschluesselung-mls.md)); das läuft im Hintergrund, ohne dass du etwas tust. Schlägt die Registrierung fehl (zum Beispiel bei einem zweiten Gerät desselben Kontos, siehe oben „Noch nicht möglich“), merkst du nichts davon; der Rest der App funktioniert unverändert, nur bleiben neue Direktnachrichten dieses Geräts unverschlüsselt.
- **Anmeldung:** Der Browser bekommt ein Cookie, das für Skripte der Seite **nicht lesbar** ist (`HttpOnly`, im Test geprüft: `document.cookie` ist leer), nur über `https` gesendet wird und nicht an fremde Seiten mitgeschickt wird (`SameSite=Strict`). Es gilt standardmäßig 30 Tage (`SPEAKEASY_SESSION_DAYS`).
- **Was der Server speichert:** dein Passwort nur als Argon2id-Hash, Anmelde- und Einladungscodes nur als SHA-256-Hash. Ein Abzug der Datenbank enthält keine nutzbaren Codes. **Nachrichten in Räumen und in unverschlüsselten Direktnachrichten stehen im Klartext in der Datenbank**; eine verschlüsselte Direktnachricht steht dort nur als Chiffrat, das der Server nicht lesen kann (automatisiert geprüft: ein Datenbankabzug nach dem Senden enthält den Text nicht). Löschst du eine Nachricht, entfernt der Server ihren Text (bzw. das Chiffrat) und den aller Bearbeitungen aus der Datenbank (am laufenden Server geprüft); Datenbanksicherungen von vorher behalten ihn. Jede Nachricht trägt die Signatur des Servers; sie macht nachträgliche Änderungen an gespeicherten Nachrichten sichtbar (Näheres im [Protokoll](../konzepte/protokoll.md)). Zu jedem Gerät speichert er einen Namen wie „Chrome auf Linux“ (aus der Browserkennung geraten) und die Zeiten.
- **Schutz der Seite:** Der Server sendet strenge Sicherheits-Kopfzeilen (u. a. Content-Security-Policy ohne eingebettete Skripte, keine Einbettung in fremde Seiten). Im Browser-Test gab es keine Verstöße.
- **Dateien:** Eine Datei kann jeder lesen, der den Raum lesen darf, und nur solange er das darf. Der Server prüft das bei **jedem** Abruf neu; wer aus einem privaten Raum entfernt wurde, bekommt auch mit einem schon geholten Link nichts mehr. Dateien liegen **unverschlüsselt** auf dem Server, der Betreiber kann sie lesen; darum sind sie in verschlüsselten Räumen gesperrt. Der Server prüft Dateien **nicht auf Schadsoftware**; öffne heruntergeladene Dateien mit Vorsicht.
- **Anwesenheit:** Jedes angemeldete Konto sieht, welche Konten dieses Servers online sind.
- **Berechtigungen des Browsers:** Für ein Gespräch verlangt der Client das **Mikrofon**, und zwar erst, wenn ein Gespräch zustande kommt. Kamera und Bildschirm verlangt er nicht.
- **Gespräche sind nicht Ende-zu-Ende verschlüsselt:** Der Ton läuft über den Medienserver deines Servers (Verschlüsselung zwischen Browser und Server, aber der Betreiber ist die Gegenstelle). Der Betreiber kann technisch mithören. Ende-zu-Ende für Medien kommt später.
- **Wer dich anrufen kann:** Jedes Konto dieses Servers, das dich findet, kann dich anrufen, solange du online bist. Eine Sperrliste oder „Bitte nicht stören“ gibt es noch nicht.

## Fehlerbehebung

| Meldung oder Verhalten | Ursache | Abhilfe |
|---|---|---|
| „Benutzername oder Passwort falsch.“ | Eingabe stimmt nicht (oder das Konto gibt es nicht) | Eingabe prüfen; Groß-/Kleinschreibung beim Passwort zählt |
| „zu viele Fehlversuche, bitte in N Minuten erneut versuchen“ | 10 Fehlversuche in 10 Minuten | Warten; danach richtig eingeben |
| „abgelaufen, schon verbraucht oder zurückgezogen“ | Einladung nicht mehr nutzbar | Neue Einladung beim Besitzer anfragen |
| „Ohne gültige Einladung ist keine Registrierung möglich“ | Der Server kennt das Token nicht | Den Link vollständig kopieren oder eine neue Einladung anfragen |
| „Dieser Benutzername ist schon vergeben.“ | Name existiert | Anderen Namen wählen; die Einladung bleibt gültig |
| Nach dem Öffnen des Links erscheint die Anmeldeseite statt „Konto anlegen“ | Der Teil ab `#` fehlt; ohne ihn öffnet der Server seine Startseite (laut Quelltext die Anmeldeseite, nicht eigens getestet) | Den ganzen Link inklusive `#/einladung/…` verwenden |
| „Die Datei ist mit … zu groß“ | Datei über 25 MB | Kleinere Datei oder Archiv teilen |
| „Es sind höchstens 10 Dateien pro Nachricht möglich.“ | Zu viele Dateien | In mehreren Nachrichten senden |
| „Du hast schon 20 Dateien hochgeladen, die noch an keiner Nachricht hängen.“ | Zu viele ungesendete Uploads | Nachricht senden oder Dateien entfernen |
| „Diese Datei gibt es nicht mehr.“ | Nachricht gelöscht oder Datei aufgeräumt | Beim Absender neu erfragen |
| „… ist gerade nicht online.“ | Die Person hat keinen offenen Tab oder ist gerade erst weg | Später erneut versuchen oder per Nachricht erreichen |
| „… ist gerade in einem Gespräch.“ | Die Person spricht schon mit jemandem | Später erneut versuchen |
| „Ein Anruf an dich selbst ist nicht möglich.“ | Du hast dein eigenes Konto gewählt | Eine andere Person wählen |
| „Der Zugriff auf das Mikrofon wurde verweigert …“ | Der Browser hat das Mikrofon für diese Seite gesperrt | Im Browser über das Symbol in der Adressleiste erlauben und erneut anrufen; das Gespräch wird beendet |
| „Es wurde kein Mikrofon gefunden …“ | Kein Eingabegerät angeschlossen | Gerät anschließen und erneut anrufen |
| „Auf das Mikrofon kann nicht zugegriffen werden …“ | Ein anderes Programm belegt das Mikrofon | Das andere Programm schließen |
| „Medienserver nicht verfügbar.“ | Der Server hat den Medienserver nicht gestartet | Den Betreiber fragen ([Server betreiben](../server/betrieb.md)) |
| „Medienverbindung fehlgeschlagen.“ | Der Medienport des Servers ist von deinem Netz aus nicht erreichbar (zum Beispiel durch eine Firewall) | Anderes Netz versuchen; den Betreiber nach der Freigabe des Medienports fragen |
| „Verbindung wird wiederhergestellt …“ | Dein Netz wechselt oder ruckelt | Warten; der Browser versucht es selbst neu |
| „Verbindung zur Gegenseite verloren.“ | Eine Seite war länger als 10 Sekunden nicht erreichbar | Erneut anrufen |
| Du wirst plötzlich abgemeldet | Gerät von dir oder vom Betreiber abgemeldet, Passwort geändert oder Gültigkeit abgelaufen | Neu anmelden |
| „Kein Zugriff“ | Die Seite ist nur für Besitzer | Einen Besitzer um Hilfe bitten |
| „Raum nicht verfügbar“ | Den Raum gibt es nicht, oder er ist privat und du bist kein Mitglied | Einen Besitzer bitten, dich einzutragen |
| „Keine Verbindung, wird erneut versucht“ | Verbindung zum Server unterbrochen | Warten; der Client verbindet sich selbst neu. Bleibt es, Netzwerk und Server prüfen |
| „Du bist in diesem Raum nicht mehr Mitglied.“ | Ein Besitzer hat dich entfernt | Einen Besitzer fragen |
| „Diese Nachricht wurde schon gelöscht.“ beim Bearbeiten | Die Nachricht wurde inzwischen (auch in einem anderen Fenster) gelöscht | Nichts; sie lässt sich nicht wiederherstellen |
| „Auf eine Antwort lässt sich nicht antworten …“ | Antworten gehen nur an die Ursprungsnachricht eines Fadens | Im Faden der Ursprungsnachricht antworten |
| „@name darf diesen Raum nicht lesen und wird nicht erwähnt.“ | Die Person ist in diesem privaten Raum kein Mitglied | Einen Besitzer bitten, sie einzutragen, oder den Namen ohne @ schreiben |
| Die Auswahl nach @ zeigt niemanden | In diesem Raum darf sonst niemand lesen, oder es gibt keinen Treffer | Mehr Buchstaben tippen; in privaten Räumen Mitglieder eintragen |
| Ein Raum zeigt eine Zahl, obwohl du ihn gelesen hast | Der Raum war in einem verdeckten Tab offen | Den Tab nach vorn holen; die Zahl verschwindet |
| „Nicht gesendet: …“ | Der Server hat die Nachricht abgelehnt (z. B. fehlende Berechtigung) oder die Verbindung riss | „Erneut senden“ oder Text kopieren |
| „Der Server hat weniger Verlauf als du“ | Der Server wurde aus einer älteren Sicherung wiederhergestellt | Seite neu laden |
| „Nicht gesendet … unknown_device … steht nicht in der geprüften Geräteliste“ | Fehler bis zu dieser Version: Das Gegenüber (oder du selbst) hatte ein angemeldetes, aber **nicht gekoppeltes** Gerät; dessen Schlüsselpakete brachen das Senden ab | Behoben: Ein ungekoppeltes Gerät wird jetzt übersprungen (es kann bis zur Kopplung nichts lesen). Seite neu laden, erneut senden |
| „Konnte nicht entschlüsselt werden.“ (verschlüsselte Direktnachricht) | Meist: vor der Kopplung dieses Geräts geschrieben und nie gesichert (dann auf älteren Geräten lesbar). Selten: unterwegs verändert | Neue Nachrichten ab der Kopplung sind lesbar; alte auf einem älteren Gerät lesen. Bleibt auch eine **neue** Nachricht unlesbar, ist das ein Fehler — bitte melden |

## Bekannte Grenzen

- **Chromium geprüft, andere Browser nicht.**
- Der Browser kann **keine globalen Tastenkürzel** (Push-to-Talk bei fokussierter IDE braucht später den Desktop-Client) und **keine Fernsteuerung** (dafür braucht der freigebende Rechner den [Fernhilfe-Helfer](fernhilfe-helfer.md)). Mobile Browser können keinen Bildschirm teilen. Diese Grenzen stammen aus der Plattformrecherche des Plans und sind noch nicht an fertiger Software geprüft, weil es die Funktionen noch nicht gibt.
- **Keine Begrenzung der Sendehäufigkeit:** Ein Konto kann beliebig schnell Nachrichten senden. Das ist vor einem öffentlichen Betrieb zu ergänzen.
- **Gelöschtes lässt sich nicht wiederherstellen**, und der **alte Text einer Bearbeitung bleibt abrufbar**, bis die Nachricht gelöscht wird. Fremde Nachrichten kann niemand löschen, auch kein Besitzer (bis M4).
- Fäden sind **eine Ebene tief**; es gibt keinen Zähler für ungelesene Antworten je Faden. Die Zahl und der Hinweis (Ton, Systembenachrichtigung) gehören zum Raum, nicht zum Faden.
- **Alle Konten sind für alle auffindbar:** Jedes angemeldete Konto kann die Konten des Servers suchen.
- Die Zähler werden nicht für sehr viele Konten gemessen (siehe [Protokoll](../konzepte/protokoll.md)).
- Die **Hervorhebung** von Code deckt nur die genannten Sprachen ab und ist bewusst einfach.
- **Sprachgespräch nur auf einem Rechner geprüft.** Die automatischen Browser-Tests lassen zwei Chromium-Fenster mit simuliertem Mikrofon über denselben Rechner sprechen. Das belegt, dass Ton über den Medienserver fließt und das Auflegen alles aufräumt. **Nicht geprüft** sind: getrennte Netze, Firewalls und NAT, der Wechsel des Netzes während des Gesprächs, die Tonqualität und die Verzögerung in echten Netzen, andere Browser als Chromium, und die Stummschaltung und der Mikrofonwechsel im echten Betrieb.
- **Kein Relay hinter strengen Firewalls.** Der Medienserver ist selbst die Gegenstelle auf **einem** Port (UDP und TCP). Erlaubt ein Netz ausgehend nur Port 443, kommt kein Gespräch zustande. Ein Relay dafür ist noch nicht entschieden.
- **Gespräche nur zu zweit**, ohne Video, ohne Halten, ohne Weiterleiten und ohne Liste verpasster Anrufe.
- Es gibt **keine Passwort-Wiederherstellung per E-Mail**, keine Zwei-Faktor-Anmeldung und keine Anmeldung ohne Einladung.
- Der Gerätename wird aus der Browserkennung geraten und kann ungenau sein.
- **Mehrere Geräte (siehe [Mehrere Geräte](#mehrere-geräte) oben):** Alter Verlauf von vor der Kopplung kommt nur aus der Verlaufssicherung; was nie gesichert wurde, bleibt auf dem neuen Gerät unlesbar. Beim Koppeln vertraust du dem Server, dass er bei der Code-Abfrage das richtige Gerät zeigt; eine Sicherheitsnummer zum Gegenlesen gibt es noch nicht. War ein Gerät offline, während ein anderes gekoppelt **und** wieder entfernt wurde, kann seine verschlüsselte Gruppe vorübergehend hängen bleiben, bis es die Mitgliederliste neu abgleicht. Abmelden und wieder Anmelden im **selben Browser** ist unschädlich. **Lösche aber nicht die Websitedaten:** Verlust der Browserdaten ohne ein zweites gekoppeltes Gerät bedeutet Verlust des Zugriffs auf den bisherigen verschlüsselten Verlauf (Ausweg: **Verschlüsselung zurücksetzen**, macht ihn aber auch auf allen anderen Geräten unlesbar).

## Änderungen

Noch keine Version veröffentlicht. Der Stand steht im [Änderungsprotokoll](../../../CHANGELOG.md).
