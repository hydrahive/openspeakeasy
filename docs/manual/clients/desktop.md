---
titel: Desktop-Client (Windows, Linux)
zielgruppe: Nutzer
stand: aktuell
geprüft: 2026-12-09
seit: M3
vorlage: client
---

# Desktop-Client (Windows, Linux)

Der Desktop-Client ist eine Electron-Hülle: Er bringt **keinen eigenen Code der Weboberfläche mit**,
sondern lädt sie – wie ein Browser – von deinem Server. Beim ersten Start trägst du die Adresse
deines Servers ein (Schema https); danach verhält sich der Client wie der [Web-Client](web.md) in
einem eigenen Fenster, mit Zugriff auf Mikrofon und Desktop-Benachrichtigungen. Dieselbe
Vertrauensannahme wie im Browser gilt weiter: Du vertraust dem Server, dessen Adresse du eingibst,
und allem, was dieser Server an Oberfläche ausliefert.

> **Erster Stand (M3, Bahn A).** Gebaut sind Windows und Linux, **unsigniert** (noch keine
> Code-Signatur) – dein Betriebssystem warnt deshalb beim ersten Start. macOS, ein Startmenü-Symbol
> (Tray) und globales Push-to-Talk (außerhalb des Fensters) sind **noch nicht** da, siehe
> [Bekannte Grenzen](#bekannte-grenzen).

## Voraussetzungen

- Windows 10/11 oder Linux (x86_64). macOS ist noch nicht gebaut.
- Die Adresse deines Servers (Schema https) oder ein Einladungslink auf diesem Server.
- Der Server muss über `https` erreichbar sein (für lokale Entwicklung erlaubt der Client zusätzlich
  einen `http`-Loopback-Ursprung, siehe [Erste Schritte](#erste-schritte)).

## Installation

Die Pakete liegen als Anhänge am GitHub-Release **`desktop-nightly`** des Projekts (automatisch aus
dem jeweils neuesten Stand von `main` gebaut, bei jeder Änderung überschrieben – kein fester
Versionszähler, kein Verlauf alter Stände).

- **Windows:** `OpenSpeakeasy.Setup.<version>.exe` herunterladen und ausführen. Windows SmartScreen
  zeigt eine Warnung ("Unbekannter Herausgeber"), weil das Paket **nicht signiert** ist: Über
  "Weitere Informationen" → "Trotzdem ausführen" fortfahren. Das Installationsprogramm fragt nach
  einem Zielordner (kein automatischer, unsichtbarer Installer).
- **Linux (AppImage, empfohlen):** `OpenSpeakeasy-<version>.AppImage` herunterladen, ausführbar
  machen (`chmod +x OpenSpeakeasy-*.AppImage`) und starten. Für AppImages braucht dein System FUSE
  (auf den meisten Distributionen vorinstalliert).
- **Linux (.deb, Debian/Ubuntu):** `openspeakeasy-desktop_<version>_amd64.deb` herunterladen und mit
  dem Paketwerkzeug deiner Distribution installieren (z. B. `sudo apt install ./openspeakeasy-desktop_*.deb`).

## Erste Schritte

Beim ersten Start öffnet sich ein kleines Fenster "Serveradresse". Trag die Adresse deines Servers
ein (Schema https). Der Client prüft die Adresse, bevor er sie speichert (`GET <adresse>/healthz`);
ist der Server nicht erreichbar oder antwortet er nicht mit Erfolg, bleibst du im Eingabefenster mit
einer Fehlermeldung. Nur für die **Entwicklung gegen einen selbst gestarteten Server** erlaubt das
Eingabefeld zusätzlich `http` mit dem lokalen Entwicklungs-Ursprung (nicht für echte Server gedacht).
Nach erfolgreicher Prüfung merkt sich der Client die Adresse (in einer Konfigurationsdatei im
Profilordner des Betriebssystems) und öffnet das Hauptfenster mit der Weboberfläche deines Servers.

Einen Server wechseln: Menü **Datei → Server wechseln…** öffnet dasselbe Eingabefenster erneut.

Ein Einladungslink deines Servers (`…/#/einladung/…`) funktioniert im Hauptfenster normal, wie im
Browser, solange er zum eingetragenen Server gehört.

## Bedienung

Dieselbe Oberfläche wie der [Web-Client](web.md), in einem eigenen Fenster statt im Browser-Tab. Das
Fenster merkt sich seine zuletzt genutzte Größe. Links innerhalb deines Servers (z. B. zwischen
Räumen) öffnen im selben Fenster; Links zu fremden Adressen (z. B. in einer geteilten Nachricht)
öffnen in deinem normalen Browser, nicht im App-Fenster.

## Einstellungen

Es gibt bisher keinen eigenen Einstellungsdialog des Desktop-Clients außer "Server wechseln…" (siehe
[Erste Schritte](#erste-schritte)). Alle Einstellungen der Weboberfläche selbst (z. B.
Sprachkanal-Einstellungen) stehen wie im Browser in der Oberfläche deines Servers.

## Berechtigungen und Datenschutz

Der Client gewährt deinem Server-Ursprung nur zwei Browser-Rechte: **Mikrofon** (für
Sprachgespräche/-kanäle) und **Desktop-Benachrichtigungen**. Alle anderen Anfragen (Kamera,
Standort, Bildschirmfreigabe, …) lehnt er grundsätzlich ab, unabhängig davon, was dein Server
anfordert – diese Funktionen gibt es im Client noch nicht. Rechteanfragen von einem anderen Ursprung
als deinem eingetragenen Server werden immer abgelehnt. Das Betriebssystem fragt zusätzlich einmalig
nach Mikrofonzugriff für die App selbst (Windows/Linux-übliche Berechtigungsabfrage).

## Fehlerbehebung

- **Windows warnt "Unbekannter Herausgeber" / SmartScreen blockiert den Start.** Erwartet: Das Paket
  ist (noch) nicht signiert, siehe [Installation](#installation). Über "Weitere Informationen" →
  "Trotzdem ausführen" fortfahren.
- **Linux: Die AppImage-Datei lässt sich nicht ausführen.** Ausführrecht fehlt oder FUSE ist nicht
  installiert: `chmod +x OpenSpeakeasy-*.AppImage` ausführen; fehlt FUSE, installiere das
  `.deb`-Paket stattdessen.
- **"Server nicht erreichbar" beim Eintragen der Adresse.** Die Adresse muss mit `https://`
  beginnen und unter `<adresse>/healthz` antworten; prüfe Tippfehler und ob der Server erreichbar
  ist (z. B. im Browser aufrufen).
- **Mikrofon funktioniert nicht.** Prüfe die Mikrofonberechtigung deines Betriebssystems für die
  App; der Client selbst gewährt das Recht nur für den eingetragenen Server-Ursprung.

## Bekannte Grenzen

- **Unsigniert:** Windows zeigt eine SmartScreen-Warnung, es gibt (noch) kein Vertrauens-Zertifikat.
  Signatur ist geplant, aber noch nicht gebaut.
- **Kein macOS.** Nur Windows und Linux sind bisher gebaut.
- **Kein globales Push-to-Talk.** Push-to-Talk (und Sprachaktivierung) funktionieren nur, solange
  das App-Fenster den Tastaturfokus hat – wie im Browser. Eine globale Taste außerhalb des Fensters
  braucht einen systemweiten Tastatur-Hook und ist für später geplant.
- **Kein Tray-Symbol, kein Autostart.** Die App läuft nur, solange ihr Fenster offen ist.
- **Kein eigener Programmcode der Oberfläche.** Der Client lädt die Weboberfläche bei jedem Start
  vom eingetragenen Server; ohne Internetverbindung zu diesem Server startet nur das leere
  Grundfenster.

## Änderungen

- **M3 (Bahn A):** Erste Grundapp. Windows (nsis) und Linux (AppImage, .deb), unsigniert. Lädt den
  Web-Client des eingetragenen Servers in einem gehärteten Fenster (Mikrofon, Benachrichtigungen).
  Veröffentlicht als GitHub-Release `desktop-nightly`.
