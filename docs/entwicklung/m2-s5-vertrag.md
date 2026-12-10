---
titel: "Vertrag M2, Scheibe 5: Verlaufssicherung"
zielgruppe: Entwickler
stand: entwurf
seit: M2
---

# Vertrag M2, Scheibe 5: Verlaufssicherung

> **Status: Entwurf** – Vertrag vor dem Bau. Tills Ziel: „Niemand verliert seinen verschlüsselten Verlauf, solange
> er sein Passwort kennt. Bei Discord können keine Schlüssel verloren gehen, das ist Irrsinn.“

Grundlage: [ADR 0016](../adr/0016-gruppenverschluesselung-mls.md), [S1](m2-s1-vertrag.md) (Geräte, Kontoschlüssel,
Geräteliste), [S2](m2-s2-vertrag.md) (DMs), [S3](m2-s3-vertrag.md) (private Räume, Heilen), [S6](m2-s6-vertrag.md)
(mehrere Geräte, Kopplung, Kontoschlüssel-Weitergabe — **gebaut**, Grundlage für diese Scheibe). Plan Abschnitt 6.2
(„Geräte, Verlust, Wiederherstellung, Entzug“) nennt einen zufälligen Wiederherstellungsschlüssel als Standard;
Abschnitt 4 unten erklärt, warum diese Scheibe davon bewusst abweicht.

**Gilt für jeden Client.** Alle Abläufe hier sind Server-Endpunkte plus feste, Byte-genau beschriebene Formate mit
Prüfwerten. Web, Desktop und Mobil bauen dasselbe; nichts davon hängt am Browser.

## 0. Das Problem heute (Ist-Stand)

- Kontoschlüssel und Geräteschlüssel liegen nur in IndexedDB (`clients/web/src/e2e/storage.ts`), verschlüsselt mit
  einem nicht exportierbaren, gerätegebundenen AES-GCM-Schlüssel. Löscht der Nutzer die Browserdaten oder geht das
  Gerät verloren, sind sie weg.
- S6 löst die Weitergabe des Kontoschlüssels an ein **neues, gekoppeltes** Gerät — aber nur, wenn **mindestens ein
  altes Gerät noch da ist** und online koppelt. Alter Verlauf von **vor** der Kopplung bleibt auf dem neuen Gerät
  unlesbar (S6 Abschnitt 1.3: „das löst erst S5“), weil MLS alte Epochenschlüssel grundsätzlich wegwirft
  (Post-Compromise-Security, ADR 0016) — ein neues Blatt bekommt beim Hinzufügen nur den **aktuellen**
  Gruppenschlüssel, keinen der Vorgänger.
- Sind **alle** Geräte weg, bleibt nur `POST /api/v1/e2e/account/reset` (S6 Abschnitt 7): Es vernichtet
  Kontoschlüssel und Geräteliste, jeder vorhandene Verlauf wird **für immer** unlesbar — auf allen Geräten, auch
  auf denen, die noch da gewesen wären.
- Normale (unverschlüsselte) Räume sind davon nicht betroffen: Ihr Verlauf steht im Klartext in der Datenbank und
  ist immer lesbar.

## 1. Was S5 liefert / nicht liefert

- **Ja:** Ein Sicherungsschlüssel je Konto (Abschnitt 2), eine serverseitige, verschlüsselte Sicherung jeder
  entschlüsselten Nachricht (Abschnitt 3), zwei Wege, an den Sicherungsschlüssel zu kommen — Passwort (Standard)
  und optionaler Wiederherstellungsschlüssel (Abschnitt 4) —, und ein überarbeitetes „Konto zurücksetzen“, das die
  Sicherung **erhält** statt sie zu vernichten (Abschnitt 7).
- **Nein (später):** Sicherung von Medien-Metadaten über die Nachricht hinaus (Dateien selbst liegen schon
  unverschlüsselt im Blob-Store referenziert, Abschnitt 3.3), lokale Volltextsuche über die Sicherung (Plan 6.3,
  eigene Scheibe), Export/Mitnahme der Sicherung in ein anderes Konto, Sicherung von MLS-Kommentaren/Reaktionen
  (gibt es noch nicht).
- **Unverändert:** Der MLS-Gruppenzustand selbst (Blätter, Epochen, Exporter-Schlüssel) wird **nicht** gesichert —
  das widerspräche Post-Compromise-Security (ADR 0016) und ist auch nicht nötig: Ein neues Gerät nimmt über S6 am
  **aktuellen** Gruppenzustand teil und bekommt zusätzlich über diese Scheibe den **Inhalt** der alten Nachrichten.

## 2. Der Sicherungsschlüssel

- **Form:** 32 zufällige Byte, AES-256-GCM (dieselbe Primitive wie der IndexedDB-Wickelschlüssel in
  `storage.ts`, aber exportierbar — sie muss ja gesichert werden).
- **Entstehung:** Das **erste Gerät** eines Kontos erzeugt ihn beim ersten Aufsetzen der Verschlüsselung
  (zusammen mit dem Kontoschlüssel, S1). Ein Konto hat **genau einen** Sicherungsschlüssel, solange es nicht
  `account/reset` durchläuft (Abschnitt 7).
- **Weitergabe an neue Geräte:** Beim Koppeln (S6 Endpunkt 2d) versiegelt das alte Gerät zusätzlich zum
  Kontoschlüssel den Sicherungsschlüssel, mit **derselben** HPKE-Versiegelung (`sealAccountKey`/`openAccountKey`
  in `pairing.ts`, Vertrag S6 Abschnitt 3) — ein zweiter Klartext-Block, kein zweiter Mechanismus. Siehe Abschnitt
  2a für das genaue Format.
- **Speicherung auf dem Gerät:** wie der Kontoschlüssel, als Geheimnis `backup_key` im `secrets`-Store von
  `storage.ts` (`DeviceStorage.putSecret("backup_key", …)`), verschlüsselt mit dem nicht exportierbaren
  Gerätewickelschlüssel. Er verlässt das Gerät nur verpackt (Abschnitt 4) oder versiegelt (S6-Kopplung).
- **Niemals im Klartext zum Server:** Der Server sieht nur die beiden Einpackungen aus Abschnitt 4 und die
  Chiffrate der Sicherungsdatensätze aus Abschnitt 3 — nie den Schlüssel selbst.

### 2a. Erweiterung der Kopplungs-Versiegelung (S6 Abschnitt 3)

S6 versiegelt `account_key` als 32-Byte-Ed25519-Seed. S5 erweitert den **Klartext** vor dem Versiegeln auf:

```
klartext = account_key_seed (32 Byte) ‖ backup_key (32 Byte)
```

64 Byte statt 32. Versiegelt mit derselben HPKE-Suite ergibt das `enc (32 Byte) ‖ Chiffrat (64 + 16 Byte)` = 112
Byte statt 80 (AES-128-GCM hat ein 16-Byte-Tag, die Länge wächst linear mit dem Klartext). `sealed_account_key` in
Endpunkt 2d/2e (S6) heißt unverändert so, ist jetzt aber 112 Byte lang. Ein **altes** Gerät (vor S5), das nur 80
Byte versiegelt, liefert kein `backup_key` — das neue Gerät verfährt dann wie in Abschnitt 3.4 (erst vorhandene
Einpackung holen; nur wenn es **keine** gibt, einen neuen Schlüssel erzeugen und **nur anlegend** einpacken,
Abschnitt 5f). Ein vorhandener Sicherungsschlüssel wird **nie** durch einen neuen ersetzt (sonst wäre der
bisherige Verlauf unlesbar). Das ist eine stille, rückwärtskompatible Weiche, kein Fehler.

`pairingInfo` (S6 Abschnitt 3) bleibt unverändert: Der Domänentrenner bindet sich an `device_id` und `user_id`,
nicht an die Klartextlänge; HPKE prüft die Chiffratlänge selbst über das AEAD-Tag.

## 3. Verlaufssicherung

### 3.1 Wann gesichert wird

Jedes Gerät, das eine Nachricht **erfolgreich entschlüsselt** (also `chat.message.v1`/`chat.edit.v1` mit
`enc=mls`, nach `mlsRoom.ts`/`group.ts`), legt **sofort danach** einen Sicherungsdatensatz dafür an (Endpunkt 3a).
Mehrere Geräte desselben Kontos sichern unabhängig dieselbe Nachricht — der Server verwirft Duplikate über
`(user_id, event_id)` (Abschnitt 5, eindeutiger Index), kein Fehler, kein Konflikt. Nachrichten in
**unverschlüsselten** Räumen werden **nicht** gesichert (ihr Klartext steht ohnehin in der Ereigniskette,
Abschnitt 3.3 unten begründet das näher). Nachrichten, die **nicht** entschlüsselt werden konnten
(`_e2e_failed`, Vertrag S2 Abschnitt 5), werden **nicht** gesichert — ein Gerät sichert nur, was es selbst mit
Sicherheit gelesen hat.

### 3.2 Byte-genaues Format des Sicherungsdatensatzes

Klartext vor der Verschlüsselung, kanonisches JSON (RFC 8785 JCS wie bei der Geräteliste, S1):

```json
{"attachments":[{"id":"…","name":"…","size":1234,"type":"image/png"}],
 "body":"Text der Nachricht (jüngster Stand, nach Bearbeitung)",
 "edited":true,
 "event_id":"$…",
 "room_id":"!…",
 "sender":"@anna:example.org",
 "thread_root":"",
 "ts":1733600000000,
 "type":"openspeakeasy.backup_record.v1"}
```

- `body`: der **jüngste** Text (nach allen bis zum Sicherungszeitpunkt bekannten `chat.edit.v1`). Bearbeitet das
  Gerät später eine schon gesicherte Nachricht erneut oder bekommt es eine fremde Bearbeitung zu sehen, **ersetzt**
  es den Datensatz vollständig (Endpunkt 3a ist ein Upsert über `event_id`, Abschnitt 3.3).
- `attachments`: dieselben vier Felder wie `content.attachments` im Klartext-Protokoll (`id`, `name`, `size`,
  `type` — **kein** Dateiinhalt, der Blob-Store speichert Dateien selbst schon unverschlüsselt referenziert
  liegend, Abschnitt 3.3 unten). Fehlt, wenn keine Anhänge.
- `edited`: `true`, wenn mindestens eine Bearbeitung eingerechnet ist.
- `thread_root`: wie im Protokoll, leer wenn keine Antwort im Faden.
- `ts`: Millisekunden, wie `events.Event.TS`.
- `type`: fester Domänenbezeichner, für künftige Versionen (vgl. `chat.message.v1`).

**Verschlüsselung:** AES-256-GCM mit dem Sicherungsschlüssel aus Abschnitt 2.
- `iv`: 12 zufällige Byte je Datensatz (wie `storage.ts`, nie wiederverwendet).
- `aad` (additional authenticated data): UTF-8 von `"openspeakeasy-backup-v1\x00" ‖ room_id ‖ "\x00" ‖ event_id`
  — bindet das Chiffrat an Raum und Ereignis, damit der Server es nicht unter einer anderen `event_id` oder in
  einem anderen Raum ausliefern kann (Nachtrag Buddy-Prüfung). Zusätzlich prüft der Client nach dem Öffnen, dass
  `event_id` und `room_id` im Klartext mit denen der Anfrage übereinstimmen; sonst wird der Datensatz verworfen.
- Ausgabe zum Server: `iv (12 Byte) ‖ Chiffrat (inkl. 16-Byte-Tag)`, als base64url ohne Auffüllung in der
  HTTP-Anfrage (wie überall, S1 „Binärfelder in JSON“).

### 3.3 Löschen und Bearbeiten ziehen die Sicherung mit

- **Löschen** (`chat.delete.v1`): **Der Server** löscht in **derselben Transaktion** wie die Löschung die
  Sicherungsdatensätze **aller Konten** für `target` in diesem Raum (`DELETE FROM e2e_backup_records WHERE
  room_pk = $1 AND event_id = $2`). Das geht, weil `chat.delete.v1` auch in MLS-Räumen unverschlüsselt mit
  `content.target` gesendet wird (S2). Nachtrag Buddy-Prüfung: Würden das nur die Geräte erledigen, bliebe der
  Text bei jedem liegen, dessen Geräte die Löschung nie mitbekommen (offline, entfernt). Das widerspräche
  „Löschen entfernt den Inhalt wirklich“ (Protokoll, ADR 0005). Endpunkt 5c bleibt für den Client, zum Beispiel
  für einen Datensatz, den er selbst als falsch erkennt. Ein Gerät, das danach noch versucht, einen Datensatz
  für eine gelöschte Nachricht anzulegen, bekommt `409 target_deleted` (5a). (Agenten-Löschungen, Nachtrag
  „agent-loeschen“, betreffen nur unverschlüsselte Räume und damit nie eine Sicherung.)
- **Bearbeiten** (`chat.edit.v1`): Jedes Gerät, das die Bearbeitung entschlüsselt, schreibt den Sicherungsdatensatz
  der **Ursprungsnachricht** (nicht der Bearbeitung selbst — die hat keine eigene Sicherung, genau wie
  Bearbeitungen keinen eigenen Platz im Verlauf haben) mit dem neuen `body`/`edited:true` über Endpunkt 3a neu.
- **Warum Inhalte und keine Schlüssel gesichert werden:** MLS wirft alte Epochenschlüssel bewusst weg
  (Post-Compromise-Security, ADR 0016 Begründung). Würden wir sie sichern, höbe das genau diese Eigenschaft auf —
  ein entferntes Mitglied oder gestohlenes Gerät könnte dann doch wieder an alte Schlüssel kommen, wenn es an die
  Sicherung käme. Inhalte zu sichern ist dagegen unabhängig von der Gruppen-Kryptografie: Ein neues Gerät nimmt
  ganz normal über S6 am aktuellen Gruppenzustand teil (künftige Nachrichten) und liest zusätzlich die Sicherung
  (vergangene Nachrichten) — zwei getrennte, orthogonale Mechanismen.
- **Warum Anhänge nicht mitgesichert werden:** Der Blob-Store (ADR 0009) speichert Dateien bereits serverseitig,
  referenziert über `id`; eine Löschung der Nachricht löscht auch die Datei (Protokoll-Dokument). Eine zusätzliche
  verschlüsselte Kopie in der Sicherung wäre entweder redundant (Datei lebt noch) oder widersprüchlich (Datei ist
  weg, Sicherung zeigt sie noch). Die Sicherung trägt nur die **Verweise**; ist die Datei weg, zeigt der Client
  „Datei nicht mehr verfügbar“ wie heute schon bei einem toten Link.
- **Warum unverschlüsselte Räume nicht gesichert werden:** Ihr Klartext steht unverändert in der normalen
  Ereigniskette der Datenbank (Protokoll-Dokument) und ist über die bestehende Schnittstelle (`GET
  …/rooms/{room}/events`) jederzeit lesbar, unabhängig von Geräten oder Schlüsseln. Eine zusätzliche Sicherung
  wäre reine Verdopplung ohne Nutzen.

### 3.4 Erstkontakt eines Geräts mit S5 (Migration am laufenden Konto)

Ein Gerät, das **vor** S5 schon mit einem Konto verbunden war (hat Kontoschlüssel, aber keinen
`backup_key`-Eintrag in `storage.ts`), geht beim ersten Start nach dem Update so vor:
0. **Das Passwort ist nötig.** Ein schon angemeldetes Gerät hat es nicht (der Client speichert es nie, auch nicht
   in IndexedDB). Darum geschieht dieser Ablauf entweder direkt bei der nächsten Anmeldung (das Passwort ist dann
   kurz im Speicher) oder, wenn das Gerät eingeloggt bleibt, über eine **einmalige** Aufforderung: „Gib einmal
   dein Passwort ein, um deine Sicherung einzurichten.“ (Oberfläche, Abschnitt 9). Bis dahin sichert das Gerät
   **nicht**.
1. `GET /api/v1/e2e/backup/wrap?kind=password` (5e). Gibt es eine Einpackung, öffnet das Gerät sie und übernimmt
   den Sicherungsschlüssel.
2. Gibt es **keine** (`404`), erzeugt das Gerät einen neuen Schlüssel und legt die Einpackung **nur anlegend** an
   (`PUT …/wrap` mit `"create_only": true`, 5f). Antwortet der Server `409 wrap_exists` (ein anderes Gerät war
   schneller), verwirft es seinen Schlüssel und macht mit Schritt 1 weiter. **Erst nach erfolgreichem Anlegen
   oder Übernehmen wird gesichert.** So entsteht nie ein zweiter Schlüssel je Konto (Nachtrag Buddy-Prüfung).
3. Danach lädt das Gerät **nach**, was es lokal schon entschlüsselt hat. Der lokale Klartext-Zwischenspeicher
   (`group.ts`, Name `pt:<SHA-256 des Chiffrats>`) kennt keine `event_id`. Darum holt das Gerät je MLS-Raum die
   Ereignisse vom Server (`GET …/rooms/{room}/events`, Seite für Seite), sucht je Chiffrat den Zwischenspeicher
   und sichert die Treffer über den Massen-Endpunkt 5b. Es entschlüsselt nichts neu (das ginge wegen Forward
   Secrecy auch nicht).

Ein Gerät, das **nach** S5 gekoppelt wird, bekommt den `backup_key` direkt über die erweiterte
Kopplungs-Versiegelung (Abschnitt 2a) und beginnt sofort zu sichern — kein Nachladen seinerseits nötig außer dem
Lesen der Sicherung (Abschnitt 6).

## 4. Den Sicherungsschlüssel einpacken

Zwei unabhängige Einpackungen, beide dürfen gleichzeitig existieren; jede öffnet unabhängig denselben
Sicherungsschlüssel.

### 4a. Mit dem Passwort (Standard, ohne Zutun des Nutzers)

- **Schlüsselableitung:** Argon2id, **eigenes** Salz (16 zufällige Byte, je Konto, nicht das Salz des
  Login-Hashs — die beiden Ableitungen dürfen nichts miteinander zu tun haben, sonst verriete eine
  Kompromittierung des einen Schlüssels Hinweise auf den anderen). Die Parameter werden **mit der
  Einpackung gespeichert** (`kdf_m`, `kdf_t`, `kdf_p`), damit sie sich später ändern lassen, ohne alte
  Einpackungen unlesbar zu machen. Startwert: `m=65536` (64 MiB), `t=3`, `p=1` (JavaScript rechnet ohnehin nicht
  parallel). **Nachtrag Buddy-Prüfung:** Argon2id in reinem JavaScript kann bei 64 MiB mehrere Sekunden dauern.
  Der Bauauftrag Frontend misst die Zeit in Chromium. Liegt sie über 3 s, gilt das OWASP-Minimum `m=19456`,
  `t=2`, `p=1`, und der Wert wird hier nachgetragen. Der Server lehnt Parameter unter diesem Minimum ab
  (`400 invalid_input`). Ausgabe: 32 Byte.
- **Das Passwort verlässt nie den Speicher:** Der Client hält es nur während Anmeldung, Passwortänderung oder der
  einmaligen Aufforderung (3.4 Schritt 0) im Arbeitsspeicher und speichert es nirgends.
- **Einpacken:** AES-256-GCM, abgeleiteter Schlüssel als Schlüssel, 12 zufällige Byte `iv`, `aad` = UTF-8 von
  `"openspeakeasy-backup-wrap-v1\x00password"`. Klartext = der 32-Byte-Sicherungsschlüssel. Ausgabe: `iv (12) ‖
  Chiffrat (32+16)` = 60 Byte.
- **Was auf dem Server liegt** (Tabelle `e2e_backup_wraps`, Abschnitt 8): `kind='password'`, das Salz (16 Byte)
  und die 60 Byte Einpackung. **Nicht** das Passwort, nicht der abgeleitete Schlüssel — nur Salz und Chiffrat.
- **Bei einer Passwortänderung** (`POST /api/v1/password`, bestehender Endpunkt): Der Client kennt in diesem Moment
  das alte und das neue Passwort. Hat er den Sicherungsschlüssel nicht lokal, öffnet er die Einpackung erst mit
  dem alten. Dann packt er mit dem neuen Passwort neu ein (neues Salz) und schickt die Einpackung **in derselben
  Anfrage** mit (optionales Feld `backup_wrap: {salt, wrapped, kdf_m, kdf_t, kdf_p}`). Der Server schreibt
  Passwort und Einpackung in **einer** Transaktion. So gibt es kein Zeitfenster, in dem beide nicht
  zusammenpassen (Nachtrag Buddy-Prüfung). Ab dann öffnet das alte Passwort die Sicherung nicht mehr.
- **Setzt ein Admin das Passwort zurück** (`POST /api/v1/admin/users/{username}/reset-password`, bestehender
  Endpunkt): Die **password**-Einpackung wird **nicht** mehr mit dem alten Passwort geöffnet werden können (der
  Nutzer kennt das neue, zufällige Passwort aus der Verwaltung nicht im Voraus). Das **nächste schon gekoppelte
  Gerät**, das sich mit dem neuen Passwort anmeldet, merkt beim Versuch, die `password`-Einpackung zu öffnen,
  dass sie nicht mehr passt (Endpunkt 4a liefert `410 wrap_stale`, Abschnitt 4c), hat den Sicherungsschlüssel aber
  noch **lokal** in `storage.ts` (es war ja schon gekoppelt) — und packt automatisch **neu** ein, ohne Rückfrage.
  Ein Gerät, das **nicht** mehr da ist, kann das nicht übernehmen; siehe Abschnitt 4d für die Grenzfälle.

### 4b. Mit einem Wiederherstellungsschlüssel (freiwillig, empfohlen)

- **Form:** 32 zufällige Byte, angezeigt als 24 Wörter (BIP-39-Wortliste, wie im Plan 6.2 vorgesehen) **oder**
  als einzelne base64url-Zeichenfolge mit Bindestrichen alle 6 Zeichen zur Lesbarkeit — die Oberflächen-Entscheidung
  trifft der Bauauftrag Frontend; dieser Vertrag legt nur die **Bytefolge** fest (32 Byte, nicht die Textdarstellung).
- **Erzeugung:** auf Wunsch des Nutzers, jederzeit über die Oberfläche (Meine Geräte oder Konto-Einstellungen,
  Abschnitt 9). Der Server weiß **nie**, ob und wann ein Nutzer einen Wiederherstellungsschlüssel erzeugt hat,
  außer dass eine `kind='recovery'`-Zeile existiert (Abschnitt 8) — er sieht nicht, ob der Nutzer ihn tatsächlich
  aufbewahrt hat.
- **Einpacken:** derselbe Weg wie 4a, aber **ohne** Argon2id (der Wiederherstellungsschlüssel ist schon 32 Byte
  mit voller Entropie, eine Schlüsselableitungsfunktion wäre hier unnötig und würde nur Zeit kosten): AES-256-GCM
  direkt mit dem Wiederherstellungsschlüssel, 12 zufällige Byte `iv`, `aad` = UTF-8 von
  `"openspeakeasy-backup-wrap-v1\x00recovery"`. Ausgabe wie 4a: 60 Byte.
- **Anzeige:** **einmal**, direkt nach der Erzeugung, mit deutlicher Warnung „Dieser Schlüssel wird nicht erneut
  angezeigt. Bewahre ihn sicher auf (Passwort-Manager, Ausdruck).“ — derselbe Umgang wie ein Einladungslink
  (Vertrag M1) oder der Agenten-Schlüssel (Vertrag Agenten S1 A2: „Antwort beim Anlegen enthält ihn einmal“).
- **Widerrufen/erneuern:** Der Nutzer kann die `recovery`-Einpackung jederzeit löschen (dann gibt es keinen Weg
  mehr über einen Wiederherstellungsschlüssel, bis ein neuer erzeugt wird) oder einen neuen erzeugen (ersetzt die
  alte Einpackung vollständig, der alte Schlüssel öffnet danach nichts mehr).

### 4c. Fehler beim Öffnen

- Falsches Passwort bzw. falscher Wiederherstellungsschlüssel: Das AES-GCM-Tag passt nicht, das Öffnen scheitert
  **clientseitig** (kein Unterschied für den Server, der liefert nur Rohdaten aus). Fehlermeldung „Dieser
  Schlüssel öffnet die Sicherung nicht.“
- `wrap_stale` (siehe 4a): Die Einpackung existiert, aber ihr `updated_at` liegt **vor** dem letzten
  Admin-Passwort-Reset dieses Kontos (Spalte `password_reset_at` auf `users`, siehe Abschnitt 8 Migration) — der
  Client weiß dann, dass ein Öffnen mit dem *neuen* Passwort ohnehin nicht die *alte* Einpackung treffen wird,
  und zeigt sofort den passenden Hinweis statt eines rätselhaften Entschlüsselungsfehlers. **Nachtrag
  Buddy-Prüfung:** Die alte Einpackung bleibt erhalten. Der Client bietet an: „Kennst du dein **altes** Passwort
  noch? Damit lässt sich der Verlauf öffnen.“ Die Antwort `410` enthält dafür trotzdem `salt`, `wrapped` und die
  `kdf_*`-Parameter.
- Keine Einpackung vorhanden (`404`): Entweder ein ganz neues Konto (noch kein Sicherungsschlüssel, Abschnitt 3.4
  Fall 2) oder der Grenzfall aus 4d.

### 4d. Wann der Verlauf wirklich verloren ist

Nur wenn **alle drei** zutreffen:
1. Kein Gerät mit dem Sicherungsschlüssel im lokalen Speicher ist mehr erreichbar (alle Browserdaten/Geräte weg).
2. Das Passwort wurde **von einem Admin** zurückgesetzt (ein selbst gewähltes neues Passwort über `POST
   /api/v1/password` ändert nichts, weil der Client dabei selbst neu einpackt, Abschnitt 4a).
3. Es gibt **keine** `recovery`-Einpackung (Abschnitt 4b), und der Nutzer kennt auch sein **altes** Passwort nicht
   mehr (4c).

Die **Verwaltung muss das beim Zurücksetzen anzeigen** (Abschnitt 9: Admin-Oberfläche warnt vor
`reset-password`, wenn alle drei zuträfen — sie kann (1) nicht wirklich wissen, ob ein Gerät noch „erreichbar“
ist im Sinne von „wird sich nochmal anmelden“, zeigt also die Warnung, wenn (2) eintritt und (3) zum
Zeitpunkt des Resets zutrifft: „Dieses Konto hat keinen Wiederherstellungsschlüssel. Setzt du das Passwort
zurück, kann der verschlüsselte Verlauf verloren gehen, falls sich kein bereits gekoppeltes Gerät dieses Kontos
mehr anmeldet.“). Das ist eine Warnung, kein Verbot — der Admin kann trotzdem fortfahren, wie heute bei
`account/reset`.

## 5. Neue Endpunkte

Alle mit Sitzung **oder** gekoppeltem Gerät wie die übrigen `/api/v1/e2e/*`-Endpunkte (S1 „Eigen“: das Gerät
gehört zum Konto der Sitzung). Fehlerform wie überall. `{event_id}` wie im Protokoll (`$` + 43 Zeichen
base64url).

### 5a. Sicherungsdatensatz anlegen/ersetzen: `POST /api/v1/e2e/backup/records`
Anfrage:
```json
{"event_id": "$…", "room_id": "!…", "ciphertext": "<base64url, iv‖Chiffrat>"}
```
- `event_id`/`room_id` unverschlüsselt (Index, Löschen nach `event_id`, Begrenzung je Raum) — sie verraten dem
  Server nicht mehr, als er ohnehin schon weiß (er liefert selbst die Ereignisse aus). Der **Inhalt** ist
  verschlüsselt.
- Ciphertext höchstens **32 KiB** (eine Textnachricht ist auf 16 KiB begrenzt, Protokoll-Dokument; mit
  Anhangs-Metadaten, JSON-Hülle und AEAD-Tag bleibt reichlich Luft, ohne beliebig große Datensätze zuzulassen).
- `event_id` muss zu einem Ereignis gehören, das es in diesem Raum **gibt** und das `room.read` für den
  Handelnden erlaubt (sonst `403 forbidden`/`404 not_found` wie bei anderen raumbezogenen Endpunkten) — ein
  Gerät kann nicht beliebige Phantomdaten unter einer falschen `event_id` unterbringen.
- **Upsert** über `(user_id, event_id)`: ein zweiter Aufruf (Bearbeitung, oder ein zweites Gerät sichert
  dieselbe Nachricht) **ersetzt** den vorherigen Datensatz vollständig, kein Fehler, keine Dopplung.
- Antwort: `201` (neu) oder `200` (ersetzt).
- Das Ereignis muss eine `chat.message.v1` mit `enc=mls` sein, die nicht gelöscht ist; sonst `400 invalid_input`
  bzw. `409 target_deleted`.
- Fehler: `400 invalid_input` (zu groß, falsches Format), `403 forbidden`/`404 not_found` (Ereignis unbekannt
  oder nicht lesbar), `409 target_deleted`, `429 rate_limited` (Begrenzer je Konto wie beim Senden, Massen-Endpunkt
  zählt als eine Anfrage).

### 5b. Massen-Anlage (Migration/Nachladen): `POST /api/v1/e2e/backup/records/batch`
Wie 5a, aber `records` ist eine Liste (höchstens **200** je Anfrage, wie KeyPackages S1 Endpunkt 2 als Vorbild
für eine Mengenbegrenzung). Antwort: `{"created": n, "replaced": n}`. Dieselben Einzelfehler wie 5a, aber je
Eintrag: Ein ungültiger Eintrag in der Liste lässt die **anderen** nicht scheitern (Antwort enthält zusätzlich
`"errors": [{"event_id":"…","code":"…"}]` für die fehlgeschlagenen). Für Abschnitt 3.4 Schritt 3 (Nachladen
nach Update).

### 5c. Sicherungsdatensatz löschen: `DELETE /api/v1/e2e/backup/records/{event_id}`
Idempotent: `204` auch wenn es keinen gab. Löscht **nur** den eigenen (Kontos) Datensatz — jedes Gerät des
Kontos sieht/löscht dieselbe Zeile, es gibt nur eine je `(user_id, event_id)`.

### 5d. Sicherung eines Raums lesen: `GET /api/v1/e2e/backup/records?room_id=…&before_seq=…&limit=…`
- `room_id` Pflicht, `before_seq` optional (Vorgabe: alles), `limit` 1–200, Vorgabe 100 (wie Ereignisse, S1-Stil).
  Liefert **nur Metadaten + Chiffrat**, der Client öffnet selbst. `room.read` nötig (403/404 wie 5a).
- Antwort: `{"records": [{"event_id","room_id","seq","ciphertext"}], "has_more": bool}` (`seq` des Ereignisses, Nachtrag beim Bau: ohne sie kann der Client nicht über `before_seq` weiterblättern), älteste zuerst (Muster
  `EventsBefore`, Protokoll-Dokument) — ein Client baut daraus seine lokale Anzeige auf, dieselbe Reihenfolge wie
  beim normalen Nachladen des Verlaufs.
- **Kein eigener seq-Raum:** `before_seq` bezieht sich auf die `seq` des **zugrundeliegenden Ereignisses** (über
  einen Verweis in der Backup-Zeile, Abschnitt 8), nicht auf eine eigene Zählung der Sicherung — ein Client, der
  schon weiß, ab welcher `seq` er den normalen Verlauf hat, fragt dieselbe Grenze für die Sicherung ab.

### 5e. Sicherungsschlüssel-Einpackung lesen: `GET /api/v1/e2e/backup/wrap?kind=password|recovery`
Liefert `{"salt": "…" (nur kind=password), "wrapped": "…", "updated_at": "…"}` oder `404 not_found` (es gibt
keine dieser Art) oder `410 wrap_stale` (siehe 4c, nur `kind=password`).

### 5f. Sicherungsschlüssel-Einpackung schreiben: `PUT /api/v1/e2e/backup/wrap`
```json
{"kind": "password", "salt": "<16 Byte base64url>", "wrapped": "<60 Byte base64url>",
 "kdf_m": 65536, "kdf_t": 3, "kdf_p": 1, "create_only": false}
```
`create_only: true` legt nur an, wenn es für dieses Konto **noch keine** Einpackung irgendeiner Art gibt, sonst
`409 wrap_exists` (Abschnitt 3.4). `kdf_*` nur bei `kind=password`, Untergrenze siehe 4a.
(`salt` nur bei `kind=password`, sonst `400 invalid_input`). Ersetzt die vorhandene Einpackung dieser Art
vollständig (ein Konto hat höchstens eine Zeile je `kind`). Setzt `password_reset_at`-Vergleich zurück
(Abschnitt 4a/4c: nach dem Neu-Einpacken ist die Einpackung wieder „frisch“).

### 5g. Wiederherstellungsschlüssel-Einpackung löschen: `DELETE /api/v1/e2e/backup/wrap?kind=recovery`
Nur `recovery` löschbar; `password` nicht (ein Konto braucht immer einen funktionierenden Standardweg, solange
es Sicherungsdaten hat — sonst könnte sich ein Nutzer versehentlich aussperren, ohne es zu merken). `204`
idempotent.

## 6. Ablauf für den Nutzer

1. **Normaler Alltag:** nichts zu tun. Jedes Gerät sichert im Hintergrund, nach jeder erfolgreich entschlüsselten
   Nachricht. Kein Hinweis, keine Wartezeit — das läuft asynchron zum eigentlichen Lesen/Senden.
2. **Neues/zurückgesetztes Gerät, schon gekoppelt über S6:** Nach der Kopplung hat das Gerät den
   Sicherungsschlüssel (Abschnitt 2a) automatisch. Es lädt die Sicherung aller Räume, die es betritt (Abschnitt
   5d), und zeigt **sofort auch den Verlauf von vor der Kopplung** — der Unterschied zu S6 ohne S5 ist genau
   dieser Punkt. Die Oberfläche markiert aus der Sicherung geladene Nachrichten **nicht** anders als normale
   (für den Nutzer ist es einfach „der Verlauf“); ein Klick auf eine zu alte Nachricht, die der Server-Verlauf
   selbst (unverschlüsselt in der Ereigniskette, nur die Hülle) noch zeigt, aber die Sicherung nicht (sehr alte
   Nachricht, vor S5 entstanden und nie entschlüsselt gesehen), bleibt als „nicht entschlüsselbar“ markiert wie
   heute (S2 Abschnitt 5) — S5 sichert nur, was ein Gerät **tatsächlich gesehen** hat, keine rückwirkende
   Entschlüsselung alter Epochen (die Schlüssel dafür gibt es serverseitig gar nicht, ADR 0016).
3. **Alle Geräte weg:** Bei der Anmeldung auf einem **komplett neuen** Gerät erzeugt der Client ein neues
   Geräteschlüsselpaar wie immer (S1), zeigt „noch nicht gekoppelt“ (S6 Abschnitt 1), **und gleichzeitig**: Weil
   kein altes Gerät mehr da ist, um zu koppeln, bietet die Oberfläche „Verlauf wiederherstellen“ an: Passwort
   erneut eingeben (öffnet die `password`-Einpackung automatisch, da der Nutzer sich ja schon mit ihm angemeldet
   hat — **kein zweites Mal eintippen** nötig, Abschnitt 4a „ohne Zutun“) **oder** Wiederherstellungsschlüssel
   eingeben, falls vorhanden. Danach hat das Gerät den Sicherungsschlüssel, **ohne** den Kontoschlüssel zu haben
   — es kann also die Sicherung lesen (alte Inhalte), aber noch nicht an **neuen** Gruppennachrichten teilnehmen,
   bis es regulär gekoppelt wird (S6) oder — wenn wirklich kein Gerät mehr existiert — über `account/reset`
   (Abschnitt 7) einen neuen Kontoschlüssel bekommt. Die Oberfläche erklärt diesen Unterschied kurz: „Dein alter
   Verlauf ist jetzt lesbar. Für neue verschlüsselte Nachrichten koppele dieses Gerät mit einem anderen, oder
   richte die Verschlüsselung neu ein (Abschnitt 7).“
4. **Passwort geändert (selbst):** nichts zu merken, der Client packt in derselben Anfrage neu ein (Abschnitt 4a).
5. **Passwort vom Admin zurückgesetzt:** Meldet sich ein **schon gekoppeltes** Gerät mit dem neuen Passwort an,
   packt es automatisch neu ein (Abschnitt 4a) — unsichtbar für den Nutzer. Meldet sich **nur** ein ganz neues
   Gerät an (kein altes mehr da), bleibt Weg 3 oben (Wiederherstellungsschlüssel) oder der Verlust tritt ein
   (Abschnitt 4d).
6. **Wiederherstellungsschlüssel erzeugen:** Konto-Einstellungen → „Wiederherstellungsschlüssel erzeugen“,
   einmalige Anzeige mit Kopieren-Knopf, danach „Hast du ihn dir gemerkt?“ als Bestätigung bevor der Dialog
   schließt (kein zweites Mal abrufbar, wie der Agenten-Schlüssel, A2).

## 7. „Verschlüsselung zurücksetzen“ erhält die Sicherung

`POST /api/v1/e2e/account/reset` (S6 Abschnitt 7, unverändert in Form und Passwort-Bestätigung) ändert sein
**Verhalten**: Es widerruft weiterhin alle Geräte, löscht Kontoschlüssel und Geräteliste — **aber nicht mehr die
Sicherungsschlüssel-Einpackungen und nicht die Sicherungsdatensätze** (Tabellen `e2e_backup_wraps`,
`e2e_backup_records`, Abschnitt 8, bleiben unberührt). Das aktuelle Gerät startet danach wie ein erstes Gerät
(neuer Kontoschlüssel, S6), **behält aber seinen Sicherungsschlüssel**, falls es ihn schon hatte (lokal in
`storage.ts`) — und kann so den alten Verlauf weiter zeigen, obwohl die Gruppen-Kryptografie komplett neu beginnt.
Ein Gerät, das sich **nach** dem Reset neu anmeldet und die `password`/`recovery`-Einpackung öffnet, bekommt
ebenfalls den **alten** Sicherungsschlüssel (der Reset erzeugt **keinen** neuen Sicherungsschlüssel) und kann so
ebenfalls den alten Verlauf lesen, auch ohne das alte Gerät gehabt zu haben — solange es Passwort oder
Wiederherstellungsschlüssel kennt. Die Warnung in der Oberfläche ändert sich entsprechend: „Alle Geräte verlieren
den Zugriff auf **neue** verschlüsselte Nachrichten, bis sie neu gekoppelt werden. Dein **bisheriger** Verlauf
bleibt über dein Passwort oder deinen Wiederherstellungsschlüssel lesbar.“ statt der bisherigen Formulierung
„Alle verschlüsselten Verläufe werden auf allen Geräten unlesbar.“

## 8. Datenbank (Migration `0014_verlaufssicherung.sql`)

```sql
-- M2 Scheibe 5: Verlaufssicherung (ADR 0016, ein Sicherungsschlüssel je Konto, zwei Einpackungen).
CREATE TABLE e2e_backup_wraps (
    user_id    bigint      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind       text        NOT NULL CHECK (kind IN ('password', 'recovery')),
    salt       bytea       CHECK (kind <> 'password' OR length(salt) = 16),
    kdf_m      integer,    -- Argon2id-Parameter, nur bei kind='password' (Abschnitt 4a)
    kdf_t      integer,
    kdf_p      integer,
    wrapped    bytea       NOT NULL CHECK (length(wrapped) = 60),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, kind)
);

CREATE TABLE e2e_backup_records (
    id         bigserial   PRIMARY KEY,
    user_id    bigint      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    room_pk    bigint      NOT NULL REFERENCES rooms (id) ON DELETE CASCADE,
    event_id   text        NOT NULL,
    event_seq  bigint      NOT NULL, -- Verweis auf die seq des Ereignisses, für before_seq (5d)
    ciphertext bytea       NOT NULL CHECK (length(ciphertext) <= 32768),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (user_id, event_id)
);
CREATE INDEX e2e_backup_records_read_idx ON e2e_backup_records (user_id, room_pk, event_seq);

-- Für Abschnitt 4c (wrap_stale): wann zuletzt ein Admin das Passwort zurückgesetzt hat.
ALTER TABLE users ADD COLUMN password_reset_at timestamptz;
```

`password_reset_at` wird von `POST /api/v1/admin/users/{username}/reset-password` (bestehender Endpunkt) auf
`now()` gesetzt; ein **selbst** gewähltes neues Passwort (`POST /api/v1/password`) ändert diese Spalte **nicht**
(der Client packt dort ja selbst sofort neu ein, kein `wrap_stale`-Zustand entsteht). `account/reset` (Abschnitt
7) lässt beide neuen Tabellen unberührt (per Definition dieser Scheibe), löscht aber wie bisher Kontoschlüssel
und Geräteliste.

### Speicherplatz, Grenzen je Konto

- Ein Sicherungsdatensatz ist höchstens 32 KiB (Abschnitt 5a). Keine eigene Obergrenze der **Zahl** der
  Datensätze je Konto — sie folgt implizit aus der Zahl der Nachrichten, die ein Konto in verschlüsselten Räumen
  tatsächlich lesen kann, genau wie der normale Verlauf selbst unbegrenzt wächst. Eine zusätzliche Deckelung wäre
  inkonsistent: Der Server begrenzt den regulären Verlauf auch nicht.
- Praktisch: Eine typische Textnachricht komprimiert sich auf unter 200 Byte Chiffrat; selbst 100.000 Nachrichten
  eines aktiven Kontos blieben unter 20 MB zusätzlichem Speicher — vernachlässigbar neben dem bestehenden
  Ereignis- und Blob-Speicher. Diese Schätzung ist **kein** harter Grenzwert, nur eine Einordnung für den
  Betrieb (`docs/manual/server/betrieb.md` kann sie bei Bedarf übernehmen).
- Eine Nachricht, die nie entschlüsselt wurde (Gerät war nicht Mitglied, zu alt, `_e2e_failed`), hat **keinen**
  Datensatz — die Sicherung wächst nur mit dem, was tatsächlich gelesen wurde, nicht mit der vollen Ereignismenge
  eines Raums.

## 9. Oberfläche (Web, dient als Vorbild für Desktop/Mobil)

- **Konto-Einstellungen → Sicherung:** Status („Dein Verlauf ist gesichert.“), Knopf **Wiederherstellungsschlüssel
  erzeugen** (Abschnitt 4b/6 Punkt 6), falls vorhanden: „Erzeugt am … [Widerrufen]“.
- **Neues Gerät ohne altes:** zusätzlich zum „nicht gekoppelt“-Balken (S6 Abschnitt 8) ein zweiter Weg „Verlauf
  wiederherstellen“ (Abschnitt 6 Punkt 3), der Passwort (automatisch) oder Wiederherstellungsschlüssel (Eingabe)
  anbietet.
- **Verwaltung (Admin), `reset-password`:** vor der Bestätigung die Warnung aus Abschnitt 4d, wenn zutreffend
  (kein `recovery`-Wrap für dieses Konto vorhanden — die Verwaltung kann das über 5e-artige interne Abfrage
  wissen, ohne den Wrap selbst zu lesen).
- Handbuch `docs/manual/clients/web.md`: eigener Absatz unter der bestehenden Ende-zu-Ende-Beschreibung,
  verweist auf Abschnitt 10 unten (ehrliche Grenze) wortgleich mit dem Vertrag.

## 10. Ehrliche Grenze (bewusste Abweichung von Plan 6.2)

Plan 6.2 nennt als Voreinstellung einen **zufälligen** Wiederherstellungsschlüssel, Passphrase (sprich: vom
Nutzer gewähltes Geheimnis) nur als Option — mit der Begründung „Zielkonflikt: Bequemlichkeit gegen Sicherheit“.
**Diese Scheibe dreht die Voreinstellung um:** Das Passwort ist der Standardweg, der Wiederherstellungsschlüssel
ist die Option. Begründung:

- Der **Server sieht das Passwort im Klartext beim Login** (`POST /api/v1/login`, unverschlüsselt über TLS zum
  Server, dort mit Argon2id geprüft, danach verworfen — aber eben **gesehen**). Ein böswilliger oder
  kompromittierter Betreiber könnte das Passwort beim Login **abgreifen** und damit den Sicherungsschlüssel
  öffnen — die passwortbasierte Einpackung schützt also **nicht** gegen einen aktiv böswilligen Betreiber.
- Das ist aber **keine neue Schwäche**, die diese Scheibe einführt: Beim **Web-Client** liefert derselbe
  Betreiber ohnehin den JavaScript-Code aus, der die Schlüssel verarbeitet (Plan 6.2 „Vertrauensannahme beim
  Laden des Webclients vom VPS“) — ein böswilliger Betreiber könnte **schon heute** manipulierten Code ausliefern,
  der jeden Schlüssel abgreift, ganz unabhängig von dieser Scheibe. Das Sicherheitsniveau gegen einen aktiv
  böswilligen Betreiber ändert sich durch die passwortbasierte Einpackung also **praktisch nicht** — wer dem
  Betreiber beim Web-Client schon vertrauen muss, verliert durch diese Entscheidung nichts zusätzlich.
- Was die Sicherung **tatsächlich** schützt, und wofür ein zufälliger Schlüssel keinen Mehrwert böte: ein
  **Datenbank-Leck** oder ein **gestohlenes Backup**. Wer nur die Datenbank hat (ohne den Server selbst aktiv zu
  manipulieren und Passwörter live abzugreifen), sieht ausschließlich Argon2id-Hash plus Salz plus Chiffrat —
  ohne das Passwort im Klartext kommt er nicht an den Sicherungsschlüssel, genau wie er nicht ans Konto selbst
  kommt.
- Der **Mehrwert „ohne Zutun des Nutzers“** überwiegt für S1 den theoretischen Gewinn eines zufälligen
  Standardschlüssels: Ein Standard, den niemand einrichtet, schützt niemanden. Till: „Discord verliert keine
  Schlüssel“ — das Ziel ist in erster Linie **Ausfallsicherheit gegen Gerätverlust**, nicht Schutz vor dem
  eigenen Betreiber (den man bei einer eigenen Community ohnehin meist selbst stellt, Plan 6.2 letzter Absatz).
  Der Wiederherstellungsschlüssel bleibt der Weg für alle, die **auch** gegen einen (später: fremden) Betreiber
  robust sein wollen, und wird aktiv empfohlen (Abschnitt 6 Punkt 6, Oberfläche Abschnitt 9).
- **Für das Handbuch** (Formulierungsvorschlag, wird bei der Umsetzung übernommen): „Dein Verlauf wird mit einem
  Schlüssel gesichert, den dein Passwort öffnet. Das schützt dich, wenn die Datenbank des Servers gestohlen oder
  versehentlich veröffentlicht wird. Es schützt dich **nicht** vor einem Betreiber, der absichtlich Schadcode
  ausliefert oder dein Passwort beim Anmelden mitschneidet — das kann er bei einem Web-Client ohnehin. Willst du
  zusätzlich gegen einen solchen Betreiber geschützt sein, erzeuge einen Wiederherstellungsschlüssel und bewahre
  ihn **nicht** auf dem Server auf.“

### ADR-Nachtrag

ADR 0016 selbst entscheidet nichts über Wiederherstellungsschlüssel oder Passwort-Ableitung — das war bisher
unentschieden (Plan 6.2 „[VORSCHLAG]“). Diese Scheibe **füllt** die Lücke, ändert aber nichts an der
MLS-Entscheidung von ADR 0016 selbst (Bibliothek, Ciphersuite, Audit-Bedingung). Ein eigener ADR-Nachtrag ist
**nicht nötig**: Die Abweichung von Plan 6.2 betrifft die Sicherungsschicht (eine Ergänzung **um** MLS herum,
nicht **in** MLS), ist hier im Vertrag selbst mit Begründung dokumentiert (dieser Abschnitt), und ADR 0016 bleibt
unverändert gültig. Sollte sich später zeigen, dass auch das MLS-Modell selbst davon betroffen ist (z. B. weil
ein externes Audit, die in ADR 0016 genannte Bedingung für fremde Betreiber, die Sicherungsschicht mitprüfen
soll), kann ein eigener kurzer ADR für „Verlaufssicherung“ nachgezogen werden — für S1 reicht dieser Vertrag.

## 10a. Weitere Regeln (Nachtrag Buddy-Prüfung)

- **Aus einem Raum entfernt:** Der Server löscht in derselben Transaktion die Sicherungsdatensätze dieses Kontos
  für diesen Raum. Das passt zu `room.read` (5d verlangt es ohnehin) und hinterlässt keinen toten Speicher.
- **Widerrufenes oder gestohlenes Gerät:** Es hat den Sicherungsschlüssel lokal. Beim Widerruf (S6) beendet der
  Server deshalb auch **alle Sitzungen dieses Geräts**, damit es keine Datensätze mehr abholen kann. Der
  Schlüssel selbst wird **nicht** gewechselt: Das Gerät kannte die alten Inhalte ohnehin schon (lokaler
  Zwischenspeicher), und ein Wechsel hieße, alle Datensätze neu zu verschlüsseln. **Ehrliche Grenze:** Wer ein
  gestohlenes Gerät **und** später einen Datenbankabzug hat, kann auch Datensätze lesen, die nach dem Diebstahl
  gesichert wurden. Ein Schlüsselwechsel ist als spätere Scheibe vorgemerkt, sobald es Bedarf gibt.
- **Plan 6.2** bekommt einen Verweis auf diesen Vertrag (Abweichung bei der Voreinstellung, Abschnitt 10), damit
  Plan und Vertrag sich nicht widersprechen.

## 10b. Nachtrag Sicherheitsreview 2026-12-10

- **5f/5g brauchen das aktuelle Passwort** (`current_password` im Rumpf, auch bei DELETE). Ein Sitzungs-Token
  enthält das Passwort nicht; wer nur eine übernommene Sitzung hat, kann den Wiederherstellungsweg so weder
  ersetzen noch löschen. Fehlt es: `400 invalid_input`; falsch: `403 password_mismatch`, mit derselben
  Fehlversuch-Drosselung wie `POST /api/v1/password`. `setupBackup` hat das Passwort ohnehin (Anmeldung).
- **`create_only` ist atomar:** Die Transaktion sperrt zuerst die Kontozeile (`FOR UPDATE`) und legt mit
  `ON CONFLICT DO NOTHING` an; ein Konflikt überschreibt nie, sondern liefert `409 wrap_exists`.
- **Anhänge in MLS-Räumen sind gesperrt** (`403 encryption_attachments_unsupported`), bis verschlüsselte
  Anhänge gebaut sind; vorher lagen sie dort im Klartext auf dem Server.
- Außerhalb dieser Scheibe, aber im selben Zug: Eine Anmeldung legt ihre Sitzung nur an, wenn der geprüfte
  Passwort-Hash beim Schreiben noch gilt (`FOR SHARE` in derselben Transaktion); ein gleichzeitiger Reset
  lässt keine Sitzung mit dem alten Passwort übrig.

## 11. Abnahme

**Go (gegen PostgreSQL):**
- 5a: Datensatz anlegen, zweiter Aufruf ersetzt (kein Duplikat); `event_id` muss zu einem lesbaren Ereignis
  gehören (403/404 sonst); Ciphertext > 32 KiB → 400; fremdes Konto sieht/löscht keine Datensätze eines anderen.
- 5b: 200 Einträge gehen durch, 201. ungültiger Eintrag landet in `errors`, die anderen 200 trotzdem angelegt.
- 5c: Löschen idempotent (zweimal `204`); löscht nur die eigene Zeile.
- 5d: `before_seq`/`limit` wie bei Ereignissen; `has_more`; nur mit `room.read`.
- 5e/5f/5g: Einpackung schreiben/lesen/löschen; `recovery` löschbar, `password` nicht; `wrap_stale` nach
  `password_reset_at`-Vergleich; `PUT` setzt `password_reset_at`-Vergleich zurück (danach kein `wrap_stale` mehr
  für die neue Zeile).
- `account/reset` (Abschnitt 7): Wraps und Records bleiben nach dem Reset unverändert in der Datenbank
  (Gegenprobe: vorher/nachher-Zeilenzahl gleich); Kontoschlüssel/Geräteliste trotzdem weg wie bisher.
- Migration `0014_verlaufssicherung.sql`: Spalte `password_reset_at` nullable, bestehende Konten unberührt.
- Löschen einer MLS-Nachricht entfernt die Datensätze **aller** Konten für dieses Ereignis in derselben
  Transaktion (Gegenprobe: zwei Konten haben gesichert, danach 0 Zeilen). 5a auf eine gelöschte Nachricht →
  `409 target_deleted`.
- `create_only`: zwei gleichzeitige Anfragen → genau eine `201`, die andere `409 wrap_exists`.
- `POST /api/v1/password` mit `backup_wrap`: Passwort und Einpackung ändern sich gemeinsam oder gar nicht.
- Entfernen aus einem Raum löscht die Datensätze dieses Kontos für den Raum; Widerruf eines Geräts beendet seine
  Sitzungen.

**Vitest:**
- `backupKey.ts` (neue Datei, Bauauftrag Frontend): Argon2id-Ableitung mit Prüfwert (fester Testvektor, Salz und
  Passwort fest, erwarteter 32-Byte-Schlüssel — unabhängig nachrechenbar wie die Prüfwerte in S1/S6);
  Einpacken/Öffnen Rundlauf für beide `kind`; falsches Passwort/falscher Wiederherstellungsschlüssel → Fehler,
  kein Absturz.
- `backup.ts` (Sicherungsdatensätze): Verschlüsseln/Entschlüsseln Rundlauf mit Prüfwert; `aad` bindet an
  `room_id` und `event_id` (ein Chiffrat unter anderer `event_id` oder anderem Raum geöffnet → Fehler); Bearbeitung ersetzt `body`, Löschung
  entfernt den lokalen Eintrag vor dem Server-Aufruf (optimistisch) und nach Bestätigung endgültig.
- S6-Erweiterung: `sealAccountKey`/`openAccountKey` mit 64-Byte-Klartext (statt 32) liefert beide Seeds korrekt
  getrennt zurück; ein 80-Byte-Siegel (altes Gerät ohne S5) wird beim Öffnen erkannt und erzeugt **keinen**
  Fehler, sondern löst Abschnitt 3.4 Fall 2 aus (im Komponenten-Test: Aufrufer bekommt `undefined` für
  `backupKey`, nicht eine Exception).

**Playwright (echter Server, Vorbild: S6 Abschnitt 9, drei Browser-Kontexte):**
1. A1 (Anna, erstes Gerät) und B haben eine verschlüsselte DM mit „vorher 111“.
2. A1 erzeugt einen Wiederherstellungsschlüssel, merkt ihn sich (Testcode liest ihn aus der Anzeige).
3. **„Alle Browserdaten löschen → neu anmelden → alter Verlauf ist lesbar“:** A1-Kontext wird komplett neu
   erzeugt (neues Browser-Kontext-Objekt, keine IndexedDB, keine Cookies). Anmeldung mit Benutzername/Passwort.
   Oberfläche zeigt „Verlauf wiederherstellen“ (Abschnitt 6 Punkt 3) → Passwort automatisch probiert → öffnet
   die Sicherung → „vorher 111“ erscheint, **ohne** dass A1 koppeln musste (reiner Lesezugriff auf Altes).
4. **„Neu gekoppeltes Gerät liest Nachrichten von vor der Kopplung“:** A2 (neuer Browser-Kontext, drittes
   „Gerät“) meldet sich an, Balken „nicht gekoppelt“. A1 (das wiederhergestellte Gerät aus Schritt 3) koppelt A2
   nach S6-Ablauf. A2 zeigt **sofort** „vorher 111“ (aus der Sicherung) **und** kann an neuen Nachrichten
   teilnehmen (B schreibt „nachher 222“ → A1 und A2 lesen es, wie S6 Abschnitt 9 Schritt 3).
5. Admin setzt Annas Passwort zurück (`reset-password`). A1 (noch angemeldet, gekoppeltes Gerät) meldet sich mit
   dem neuen Passwort erneut an → packt automatisch neu ein, Sicherung bleibt lesbar, ohne dass A1 etwas tun
   musste.
6. Dump der Datenbank: `e2e_backup_records.ciphertext` enthält nirgends den Klartext „vorher 111“/„nachher 222“.
7. B löscht „vorher 111“, während A2 geschlossen ist. A2 öffnet danach neu: Die Nachricht steht als gelöscht da,
   und in der Datenbank gibt es keinen Datensatz mehr dafür.
Läuft in CI (Chromium) und im Container unter WebKit (wie S6).

## 12. Schnitt in Aufträge

Backend und Frontend fassen **keine gemeinsamen Dateien** an (Frontend-Krypto liegt vollständig unter
`clients/web/src/e2e/`, Backend unter `internal/`; die Oberfläche selbst ist ein dritter, nachgelagerter Schritt).

| Teil | Inhalt | Dateien |
|---|---|---|
| **Backend** | Migration `0014_verlaufssicherung.sql`, Endpunkte 5a–5g, `account/reset` erhält Wraps/Records, Löschen und Entfernen räumen Datensätze ab (3.3, 10a), Widerruf beendet Sitzungen (10a), `POST /api/v1/password` mit `backup_wrap` (4a), Go-Tests, Schnittstellen-Doku (erzeugt) | `internal/e2e/`, `internal/rooms/` (Löschen, Entfernen), `internal/accounts/` (Passwort), `internal/httpapi/` (nur die neuen/geänderten Routen), `internal/db/migrations/0014_verlaufssicherung.sql` |
| **Frontend Krypto** | `clients/web/src/e2e/backupKey.ts` (neu: Argon2id-Ableitung, Ein-/Auspacken beider `kind`), `clients/web/src/e2e/backup.ts` (neu: Sicherungsdatensätze verschlüsseln/senden/lesen/löschen, Auslöser nach Entschlüsseln/Bearbeiten/Löschen in `mlsRoom.ts`/`group.ts` als **Aufruf**, keine Änderung ihrer bestehenden Logik), Erweiterung `pairing.ts`/`storage.ts` für den 64-Byte-Klartext (Abschnitt 2a) und den `backup_key`-Eintrag, Vitest | `clients/web/src/e2e/backupKey.ts`, `clients/web/src/e2e/backup.ts`, `clients/web/src/e2e/pairing.ts`, `clients/web/src/e2e/storage.ts` |
| **Oberfläche + Abnahme** | Konto-Einstellungen „Sicherung“ (Abschnitt 9), „Verlauf wiederherstellen“-Weg beim neuen Gerät, Admin-Warnung bei `reset-password`, Handbuch-Absatz (Abschnitt 10 Formulierung), Playwright Abschnitt 11 | `clients/web/src/pages/` (neue Seite/Erweiterung), `clients/web/src/pages/admin/` (Warnung), `docs/manual/clients/web.md`, `docs/manual/server/betrieb.md` (Admin-Warnung erwähnen), Playwright-Testdateien |

**Reihenfolge:** Backend und Frontend-Krypto laufen **parallel** gegen diesen Vertrag (wie S1/S6). Oberfläche +
Abnahme startet erst, wenn beide gemerged sind (sie braucht echte Endpunkte und echte Krypto-Funktionen, kein
Mock-Stand wie bei reinen Komponenten-Tests).
