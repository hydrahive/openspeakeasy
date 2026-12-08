---
titel: "Vertrag M2, Scheibe 3: Verschlüsselte private Räume"
zielgruppe: Entwickler
stand: aktuell
geprüft: 2026-12-08
seit: M2
---

# Vertrag M2, Scheibe 3: Verschlüsselte private Räume

> **Status: Umgesetzt** – Backend, Frontend-Krypto (Teil A/B) und Oberfläche sind gebaut und gegen den
> echten Server abgenommen (Abschnitt 6, Playwright `zz-m2-raum-verschluesselt.spec.ts`). Handbuch:
> [docs/manual/clients/web.md](../manual/clients/web.md#verschlüsselte-private-räume).

Grundlage: [ADR 0016](../adr/0016-gruppenverschluesselung-mls.md), [Vertrag M2 Scheibe 1](m2-s1-vertrag.md)
(Geräte, KeyPackages), [Vertrag M2 Scheibe 2](m2-s2-vertrag.md) (Epochen, Commits, Welcomes, Durchsetzung
`enc`, Manipulationsanzeige — alles hier **wiederverwendet**, nicht neu gebaut). Kein neues ADR: S3 ändert
nur, **wer** Mitglied einer MLS-Gruppe ist, nicht das MLS-Modell selbst. Eine verschlüsselte DM (S2) ist
bereits ein privater Raum mit zwei Mitgliedern; S3 verallgemeinert auf private Räume mit beliebig vielen
Mitgliedern und Mitgliederwechsel. Kein eigener Umstellungsweg für Community-Räume: Die bleiben immer
Klartext, weil der Server sie für jedes Konto lesbar halten muss (ADR 0004), was einer Gruppe widerspricht.

## 1. Modus bei Erstellung

**Entscheidung:** `POST /api/v1/rooms` bekommt ein optionales Feld `"e2e": true`. Nur zusammen mit
`"visibility": "private"`; bei `"visibility": "community"` mit `e2e: true` antwortet der Server
`400 invalid_input` (Feld `e2e`). `e2e: true` setzt `rooms.mls_enabled = true` beim Anlegen — dieselbe
Spalte, derselbe Mechanismus wie bei einer verschlüsselten DM (S2 Abschnitt 4), hier nur über einen
eigenen Weg gesetzt statt über `PUT /api/v1/dm/{username}?e2e=1`. **Nicht rückwirkend:** Ein bestehender
Raum lässt sich nicht nachträglich verschlüsseln oder entschlüsseln (wie bei DMs); kein Endpunkt dafür.

Anders als bei einer DM gibt es bei der Anlage noch keine zwei Mitglieder mit Geräten, die der Server
prüfen könnte (der Ersteller ist das einzige Mitglied) — die Prüfung „mindestens ein Gerät“ verschiebt sich
auf das Hinzufügen jedes weiteren Mitglieds (Abschnitt 4). Ein `e2e`-Raum ohne jedes andere Mitglied mit
Gerät ist einfach eine Einzelgruppe mit dem Ersteller — zulässig, nicht sinnvoll, keine Sonderbehandlung.

Die komplette S2-Logik (`mls_groups`, `mls_welcomes`, `POST …/mls/commits`, `GET …/mls/welcomes`,
`GET /api/v1/e2e/welcomes`, WS `mls.welcome`, Durchsetzung von `enc` beim Senden inkl. Epochenprüfung,
Manipulationsanzeige) gilt unverändert für jeden `mls_enabled`-Raum, ob DM oder privater Raum — nichts davon
unterscheidet nach `rooms.kind`. S3 fügt nur hinzu, was Mitgliederwechsel zusätzlich braucht (Abschnitt 2–5).

## 2. Mitgliederwechsel: Ereignis, Commit, Heilen

**Entscheidung:** Der Server ändert die Mitgliederliste weiterhin über die bestehenden Endpunkte
`PUT`/`DELETE /api/v1/rooms/{room}/members/{username}` (Recht: Besitzer) und schreibt dabei **zusätzlich**
ein Klartext-Ereignis `room.member.v1` in die Kette (`enc = "clear"`, auch in einem verschlüsselten Raum —
wer Mitglied ist, ist keine vertrauliche Information gegenüber den Mitgliedern selbst):
```json
{"username": "anna", "change": "added"}
{"username": "anna", "change": "removed"}
```
Nur in `mls_enabled`-Räumen; ein normaler privater Raum bekommt dieses Ereignis nicht (unnötig, kein
MLS-Zustand zu pflegen). Dasselbe Ereignis trägt `POST /api/v1/rooms/{room}/leave` (Abschnitt 5).

**Wer committet:** Der Server selbst macht **keinen** MLS-Commit (er hat keinen privaten Schlüssel, wie
überall in diesem Vertrag). Das Gerät des Besitzers, der die Änderung auslöst, erzeugt direkt danach lokal
den passenden Commit (`Add`-Proposal beim Hinzufügen, `Remove`-Proposal beim Entfernen) und schickt ihn wie
jeden anderen Commit an `POST …/mls/commits` (S2 Abschnitt 2) — fügt beim Hinzufügen KeyPackage-Claim und
Welcome bei, wie bei der Gruppenanlage einer DM (S2 Abschnitt 1).

**Heilen:** Fällt dieser Commit aus (Tab zu, Absturz, vor dem Senden abgebrochen), bleibt die
Mitgliederliste (`room_members`) und die MLS-Gruppe **auseinander**: `room.member.v1` steht in der Kette,
aber kein passender Commit ist angekommen. **Entscheidung:** Jedes Mitgliedsgerät, das `room.member.v1`
beim Nachholen über die normale `since`-Fortsetzung sieht (keine eigene Benachrichtigung nötig, derselbe
Kanal wie jede Nachricht) und bei dem die Änderung lokal noch nicht angewendet ist, erzeugt selbst den
fehlenden Commit und sendet ihn. **Gleichzeitige Heiler:** Mehrere Geräte versuchen gleichzeitig zu heilen;
der Server löst das wie jeden gleichzeitigen Commit über die Epochenprüfung (S2 Abschnitt 2) auf — genau
eines bekommt `200`, die anderen `409 epoch_conflict`. Ein Verlierer holt die fehlenden Commits nach, prüft
danach erneut, ob die Änderung jetzt schon drin ist (ja, vom Gewinner), und lässt es dabei — kein zweiter
Versuch, kein sichtbarer Fehler.

## 3. Sicherheit beim Entfernen: Sperre und Quittung

**Problem:** Zwischen dem `room.member.v1`-Ereignis einer Entfernung und dem zugehörigen `Remove`-Commit ist
das entfernte Konto noch MLS-Mitglied — könnte also noch mitlesen, wenn in diesem Zeitfenster jemand
schreibt.

**Entscheidung — Sperre:** Der Server lehnt `chat.*` mit `enc = "mls"` in einem Raum ab, solange die
**letzte** `room.member.v1`-Entfernung dieses Raums noch nicht durch einen Commit quittiert ist:
`409 membership_pending`. Hinzufügen braucht **keine** Sperre — ein neues Mitglied kann vor seinem eigenen
`Add` ohnehin nichts lesen, eine Sperre schützt dort niemanden.

**Quittung:** Ein Commit trägt im Klartext-JSON der Anfrage an `POST …/mls/commits` zusätzlich
`"acks_member_seq": <seq>`, die `seq` des aufgelösten `room.member.v1`-Ereignisses (nur bei einem
Remove-Commit gesetzt; entfernt ein Commit mehrere Konten, die höchste). **Entscheidung (Buddy):** Der Server
nimmt den Wert nur an, wenn an dieser `seq` in diesem Raum wirklich ein `room.member.v1` mit
`change: "removed"` steht (sonst `400 invalid_input`), und `acked_member_seq` steigt nur
(`GREATEST`). Er speichert den Wert in `mls_groups.acked_member_seq` und hebt die Sperre auf, sobald er
**mindestens** die `seq` der letzten Entfernung erreicht.

**Entscheidung (Buddy) – Quittung für alle sichtbar:** `acks_member_seq` steht zusätzlich im gespeicherten
Ereignisinhalt des Commits (`{"commit":"…","acks_member_seq":n}`), damit jedes Mitglied die Behauptung beim
Anwenden prüfen kann (nächster Absatz). Ohne das wüssten die Clients nicht, welcher Commit eine Entfernung
quittieren will. **Keine kryptografische Prüfung:** Der Server kann nicht prüfen, ob der Commit tatsächlich das
gemeldete `Remove`-Proposal enthält (kein privater Schlüssel) — er vertraut `acks_member_seq` strukturell,
wie er auch `group_id`/`content_type` nur strukturell prüft (S2 Abschnitt 2). Diese Lücke schließt der
Client, zweifach:
- Ein Gerät, das einen Commit mit `acks_member_seq` **anwendet**, prüft danach, dass das an dieser `seq`
  entfernte Konto mit keinem Gerät mehr in der Gruppe ist. Sonst markiert es den Raum sichtbar als
  „Mitgliederliste und Verschlüsselung stimmen nicht überein“ — eine Warnung, kein stilles Weiterlaufen.
- **Entscheidung (Buddy) – Sendesperre im Client:** Unabhängig vom Server verschlüsselt ein Gerät keine
  Nachricht, solange seine MLS-Gruppe ein Konto enthält, das laut den gesehenen `room.member.v1` nicht mehr
  Mitglied ist. Es heilt zuerst (Abschnitt 2) und sendet danach. So schützt die Regel auch dann, wenn der
  Server die Sperre fälschlich aufhebt.

Fehler: `409 membership_pending` gibt es nur beim **Senden** von `chat.*` (Sperre noch offen). Commits selbst
dürfen immer durch, sonst ließe sich die Sperre nie auflösen. `POST …/mls/commits` lehnt nur ein ungültiges
`acks_member_seq` ab (`400 invalid_input`, siehe oben).

## 4. Erstes Gerät, Gruppengröße, Mitglieder ohne Gerät

**Gruppenanlage:** wie bei einer DM (S2 Abschnitt 1). **Entscheidung (Buddy):** Der Ersteller legt die Gruppe
nur **lokal** an (Epoche 0, ohne Commit an den Server); der erste `Add`-Commit baut auf Epoche 0 auf und legt
dabei die Zeile in `mls_groups` an (wie in S2). `POST /api/v1/rooms` mit `e2e: true` verlangt deshalb eine
Sitzung mit registriertem Gerät (sonst `403 device_required`), sonst gäbe es niemanden, der die Gruppe
gründen kann. Hat der Ersteller seinen lokalen Zustand verloren, bevor jemand hinzugefügt wurde, gründet beim
ersten Hinzufügen ein anderes Mitgliedsgerät neu (Epoche 0 ist noch frei). Mehrere gleichzeitige erste Commits lösen
sich wie in S2 über `INSERT … ON CONFLICT DO NOTHING` plus Epochenprüfung.

**Entscheidung — Mitglied ohne Gerät:** `PUT /api/v1/rooms/{room}/members/{username}` prüft **nicht**, ob
das neue Mitglied ein Gerät hat (anders als bei der DM-Anlage in S2, wo das Fehlen eines Geräts die ganze
DM Klartext lässt) — Mitgliederliste (`room_members`) und MLS-Gruppe sind getrennte Dinge. Hat das neue
Mitglied kein Gerät, bleibt es in `room_members`, aber **nicht** in der MLS-Gruppe (kein KeyPackage zu
claimen); die Oberfläche zeigt ihm „Du kannst diesen Raum noch nicht lesen (kein Gerät)“. Sobald es ein
Gerät registriert (`e2e.device_list_changed`, S1), heilt jedes Mitgliedsgerät, das dieses Ereignis für ein
Konto sieht, das schon Mitglied, aber noch nicht in seiner lokalen Gruppe ist, es mit einem `Add`-Commit
hinein — dieselbe Heilen-Regel wie Abschnitt 2, ausgelöst durch `e2e.device_list_changed` statt
`room.member.v1`.

**Entscheidung — Größe:** Höchstens 50 Mitglieder in einem `mls_enabled`-Raum. `PUT …/members/{username}`
lehnt ein 51. Mitglied mit `400 too_many_members` ab. Begründung: Ein `Add`-Commit und seine Welcomes
wachsen mit der Mitgliederzahl (ein Welcome je neuem Gerät, ein `Add`-Proposal je neuem Mitglied im Commit);
50 ist ein großzügiger, aber endlicher Rahmen für S3, keine MLS-Grenze (RFC 9420 kennt keine feste
Obergrenze). Eine spätere Scheibe kann die Grenze anheben, ohne dass sich an diesem Vertrag etwas ändert.

## 5. Austritt

**Entscheidung:** `POST /api/v1/rooms/{room}/leave` (neu, Recht: Mitglied, jede Rolle). Wirkt wie
`DELETE …/members/{username}` mit dem eigenen Benutzernamen: entfernt aus `room_members`, schreibt
`room.member.v1` mit `change: "removed"`. Nur in privaten Räumen; bei einer DM `400 invalid_input` (eine
DM verlässt man nicht, man löscht sie — nicht Teil dieses Vertrags).

Ein Gerät kann sich in MLS nicht selbst per Commit entfernen (ein `Remove`-Proposal braucht ein Mitglied,
das sich dabei nicht selbst aus dem eigenen Schreibvorgang nehmen kann) — das austretende Gerät sendet
**keinen** Commit, sondern verlässt sich auf die Heilen-Regel (Abschnitt 2): ein anderes Mitgliedsgerät
sieht `room.member.v1` und committet das `Remove`. Bis dahin gilt dieselbe Sperre wie bei einer Entfernung
durch den Besitzer (Abschnitt 3).

## 6. Abnahme Scheibe 3

**Backend (Go-Tests gegen echtes PostgreSQL, mit Gegenprobe):**
- `e2e: true` bei `visibility: community` → `400 invalid_input`; bei `private` → `mls_enabled = true`.
- Hinzufügen/Entfernen schreibt `room.member.v1` mit korrektem `change`, nur in `mls_enabled`-Räumen.
- Solange die letzte Entfernung unquittiert ist: `chat.*` mit `enc = "mls"` → `409 membership_pending`;
  ein Commit mit passendem `acks_member_seq` hebt die Sperre auf, danach geht Senden wieder. Gegenproben:
  `acks_member_seq` auf eine `seq` ohne Entfernung → `400`; eine kleinere Quittung senkt `acked_member_seq`
  nicht; zwei Entfernungen, nur die erste quittiert → weiter gesperrt.
- `e2e: true` ohne registriertes Gerät → `403 device_required`.
- `POST …/rooms/{room}/leave`: entfernt aus `room_members`, schreibt `room.member.v1 removed`; bei einer DM
  `400 invalid_input`.
- 51. Mitglied: `400 too_many_members`.
- Nicht-Mitglied liest/schreibt einen `e2e`-Raum: `403` (wie jeden privaten Raum, T3-Muster aus S1/S2).

**Frontend Krypto (Vitest, Fake-Server wie S2):**
- `Add`-Commit (neues Mitglied kann danach lesen) und `Remove`-Commit (entferntes Mitglied nicht mehr).
- Heilen: Ein Client sieht `room.member.v1`, hat die Änderung lokal noch nicht angewendet, erzeugt und
  sendet den fehlenden Commit; ein zweiter Client, der `409 epoch_conflict` bekommt, holt nach und
  unternimmt keinen zweiten Versuch.
- Warnung: Ein angewendeter Commit mit `acks_member_seq`, der das gemeldete `Remove` nicht enthält, markiert
  den Raum als nicht übereinstimmend.
- Sendesperre im Client: Enthält die Gruppe ein laut `room.member.v1` entferntes Konto, wird vor dem
  Verschlüsseln geheilt; ohne erfolgreiches Heilen wird nicht gesendet.

**Frontend Oberfläche + genau ein Playwright mit drei Browserprofilen A (Besitzer), B, C gegen den echten
Server:**
- A legt einen `e2e`-Raum an, fügt B und C hinzu; alle drei lesen „geheimer Text 4711“.
- A entfernt C; A schreibt „nach dem Entfernen 0815“; C kann die Nachricht **nicht** lesen — weder zeigt
  die Oberfläche sie entschlüsselt, noch kommt sie überhaupt bei C an (beides einzeln geprüft: Cs
  WebSocket-Verkehr enthält das Ereignis nicht, weil C nach dem `Remove`-Commit kein Mitglied mehr ist und
  der Raum ihm nichts mehr zustellt).
- DB-Dump nach dem Testlauf enthält weder „geheimer Text 4711“ noch „nach dem Entfernen 0815“ (wie S2
  Abschnitt 7, hier mit zwei Nachrichten statt einer).
- E1 Schritt 2 (A erstellt, lädt B/C ein) und Schritt 8, erster Teil (ein Dritter, der nicht Mitglied des
  Raums ist, bekommt `403`) sind mit diesem Spec abgedeckt.

## Abnahme-Ergebnis (Scheibe 3, Teil ABSCHLUSS)

Playwright `clients/web/e2e/zz-m2-raum-verschluesselt.spec.ts`, drei echte Browserprofile (A Besitzer, B,
C) plus zwei weitere Konten (D: Nichtmitglied, E/F: Gegenprobe) gegen den echten Server (Chromium, lokal,
Muster `m2-dm-verschluesselt.spec.ts`). Eigener Dateiname mit `zz-` Präfix, damit das Spec alphabetisch
NACH `raeume.spec.ts` läuft (das erwartet beim ersten Test einen Server ohne Räume).

- **(a) Anlegen + Mitglieder:** A legt über den Schalter „Ende-zu-Ende verschlüsselt“ im Dialog „Raum
  anlegen“ einen privaten verschlüsselten Raum an (Schloss sichtbar), trägt B und C über „Mitglieder
  verwalten“ ein.
- **(b) Senden/Empfangen:** A schreibt „geheimer Text 4711“; B liest ihn entschlüsselt nach **~150 ms**, C
  nach **~55 ms** (beide < 2 s, Vertrag Abschnitt 6).
- **(c) Entfernen:** A entfernt C über „Mitglieder verwalten“. Die Systemzeile „raum3c wurde entfernt.“
  erscheint bei A und bei B (letzteres über die normale Ereigniskette, ohne Neuladen). A schreibt „nach
  dem Entfernen 0815“; B liest sie; C sieht sie **nicht** — weder als Text auf der Seite noch als Rahmen im
  WebSocket-Verkehr (`page.on("websocket")`/`framereceived`, auf das Vorkommen des Nachrichtentexts
  geprüft).
- **(d) DB-Prüfung:** `pg_dump` des Testschemas nach dem Testlauf enthält weder „geheimer Text 4711“ noch
  „nach dem Entfernen 0815“ noch „nach Bs Austritt 2206“ (Fall f); Gegenprobe im selben Testlauf (Klartext-
  DM mit eigenem Marker, Geräteregistrierung per `route.abort` blockiert, wie im S2-Spec) steht im Dump.
- **(e) Nichtmitglied:** Konto D (nie Mitglied des Raums) bekommt `GET /api/v1/rooms/{room}/events` über
  die eigene Sitzung mit `403` beantwortet; die Antwort enthält den Klartext nicht.
- **(f) Austritt:** B verlässt den Raum über „Raum verlassen“ (mit Bestätigung); die Raumliste zeigt ihn
  danach nicht mehr (nach einem Neuladen — die Sidebar-Raumliste lädt nur bei neuen Ungelesen-Zählern
  automatisch nach, nicht bei einer reinen Mitgliedschaftsänderung, siehe Fund unten). A schreibt danach;
  B bekommt beim erneuten Öffnen „Raum nicht verfügbar“ und sieht die Nachricht nicht.

**Beim Bau des Abnahme-Specs gefunden, nicht behoben (kein Krypto-/Sicherheitsfehler, nur eine
Testerwartung):** Die Sidebar-Raumliste (`useRoomsState`, `pages/rooms/shared.tsx`) aktualisiert sich nur,
wenn ein neuer Ungelesen-Zähler eintrifft, nicht automatisch nach einer reinen Mitgliedschaftsänderung ohne
neue Nachricht — nach einem Austritt bleibt der verlassene Raum bis zum nächsten Neuladen oder einer neuen
Nachricht in der eigenen Liste sichtbar (der Zugriff selbst ist sofort weg, nur die Liste hinkt nach). Das
Spec reagiert mit einem `reload()`, wie `raeume.spec.ts` es bei ähnlichen Fällen auch tut; eine
automatische Aktualisierung der Raumliste bei `room.member.v1`/Austritt ist für eine spätere Scheibe
vorzumerken, kein S3-Blocker.

Bestehende Browsertests bleiben grün (komplette Suite, 60 Specs). Ein früher gemeldetes `ENOBUFS` beim
`pg_dump`-Aufruf war kein Ressourcenproblem, sondern der 1-MB-Standardpuffer von `execFileSync`: Das Schema
wächst über die ganze Suite. Behoben mit `maxBuffer`.

**Bei wiederholten Abnahmeläufen (Chromium und WebKit) gefunden und behoben:**

1. Ein offener verschlüsselter Raum blieb unlesbar („kein Gerät“, „Konnte nicht entschlüsselt werden“),
   wenn das Welcome erst nach dem Öffnen ankam. RoomView holt Welcomes jetzt beim Öffnen selbst ab und lädt
   den Raum nach einem neuen Beitritt neu; Welcome-Abholungen laufen nacheinander.
2. Wer direkt nach dem Hinzufügen schrieb, verschlüsselte für eine Gruppe ohne die neuen Mitglieder. Jetzt
   nimmt `sendEncrypted` fehlende Hinzugefügte vorher auf (keine Sperre; scheitert es, wird trotzdem gesendet).
3. Gleichzeitige `healRoom`-Aufrufe desselben Geräts committeten gegeneinander (409-Kaskade, einmal
   „HPKE seal failed“). `healRoom` läuft je Raum nacheinander.

## 7. Schnitt in Aufträge

| Teil | Umfang | Anhaltspunkt Agenten-Schritte |
|---|---|---|
| **Backend** | Migration `0009_raum_mitgliederwechsel.sql` (unten), `e2e`-Feld bei `POST /api/v1/rooms`, `room.member.v1` bei `PUT`/`DELETE …/members/{username}` und neuem `POST …/leave`, `mls_groups.acked_member_seq` + `membership_pending`-Sperre + `acks_member_seq` bei `POST …/mls/commits`, 50er-Grenze | ≤ 90 |
| **Frontend Krypto** | `clients/web/src/e2e/`: Add/Remove-Commit, Heilen nach `room.member.v1`/`e2e.device_list_changed`, Warnung bei fehlendem Remove, `acks_member_seq` setzen | ≤ 120 |
| **Frontend Oberfläche + Playwright** | Raum-mit-E2E anlegen, Mitglieder verwalten mit sichtbarem Verschlüsselungszustand, „kein Gerät“-Hinweis, Warnung bei Nichtübereinstimmung, Austreten-Knopf, das Dreiparteien-Spec aus Abschnitt 6 | ≤ 120 |

Reihenfolge: Backend zuerst (Voraussetzung), Frontend-Krypto kann gegen einen Fake-Server parallel zum
Ende des Backend-Teils laufen, Oberfläche zuletzt gegen den echten Server.

## Datenbank: Migration im Entwurf (`0009_raum_mitgliederwechsel.sql`)

```sql
-- M2 Scheibe 3: Mitgliederwechsel in verschlüsselten privaten Räumen (ADR 0016).
ALTER TABLE mls_groups ADD COLUMN acked_member_seq bigint NOT NULL DEFAULT 0;
```

Kein neues Ereignis braucht eine eigene Tabelle: `room.member.v1` liegt wie jedes Ereignis in `events`
(`type = "room.member.v1"`, `enc = "clear"`). `acks_member_seq` steht in der Commit-Anfrage **und** im
gespeicherten Ereignisinhalt `{"commit":"…","acks_member_seq":n}` (Schema `content-mls-commit.v1` um das
optionale Feld erweitern), damit Clients die Quittung prüfen können (Abschnitt 3).
