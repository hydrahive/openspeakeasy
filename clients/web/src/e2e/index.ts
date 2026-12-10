// Client-Schnittstelle `E2E`/`createE2E` nach dem Vertrag M2 Scheibe 1 (Abschnitt „Client-Schnittstelle“).
// Der übrige Client importiert NUR dieses Modul (und die hier exportierten Typen), nie `ts-mls` direkt.

import { decode, encode, keyPackageEncoder, makeKeyPackageRef, mlsMessageDecoder, privateKeyPackageEncoder, wireformats, type KeyPackage, type SignatureKeyPair } from "ts-mls";
import { createE2EApi, DeviceListVersionConflictError, NoDeviceListError, type E2EApi } from "./api";
import { fromBase64Url, toBase64Url } from "./base64url";
import { generateAccountKey, generateDeviceKey, generateOwnKeyPackage, randomDeviceId, suite, SUITE_ID, type GeneratedKeyPackage } from "./device";
import { deviceListCanonicalBytes, signDeviceList, verifyDeviceList, type DeviceInfo, type DeviceId, type VerifiedDeviceList } from "./deviceList";
import { E2EError } from "./errors";
import { createAuthenticationService } from "./auth";
import {
  currentEpoch as groupCurrentEpoch,
  decryptForGroup,
  encryptForGroup,
  ensureGroup as groupEnsureGroup,
  joinFromWelcomes as groupJoinFromWelcomes,
  processCommitEvent as groupProcessCommitEvent,
  rotateOwnLeafForTests as groupRotateOwnLeafForTests,
  sendWithEpochRetry as groupSendWithEpochRetry,
  type DecryptResult,
  type MLSCiphertext,
  type MLSCommitEvent,
  type ProcessCommitResult,
} from "./group";
import { healRoom as doHealRoom, type HealResult, type MemberEvent } from "./heal";
import {
  addDevices as membersAddDevices,
  addMembers as membersAddMembers,
  foundGroup as membersFoundGroup,
  groupMemberDevices as membersGroupMemberDevices,
  groupMemberUserIds as membersGroupMemberUserIds,
  removeDevices as membersRemoveDevices,
  removeMembers as membersRemoveMembers,
} from "./members";
import { generatePairingKeyPair, openAccountAndBackupKeyChecked, pairingInfo, sealAccountAndBackupKey, sealAccountKey } from "./pairing";
import { DeviceStorage } from "./storage";
import {
  createBackupApi,
  encryptBackupRecord,
  ensureBackupKey,
  migrateRoomsResumable,
  readBackupProgress,
  readRoomBackupPage,
  BackupWrapStaleError,
  type BackupApi,
  type BackupRecordPlaintext,
  type BackupSourceEvent,
  type OpenedBackupPage,
  type ServerBackupWrap,
} from "./backup";
import { unwrapWithPassword, unwrapWithRecoveryKey, wrapWithPassword, wrapWithRecoveryKey, generateSalt, generateRecoveryKey, formatRecoveryKey, parseRecoveryKey, type BackupWrap } from "./backupKey";

export type { BackupRecordPlaintext, BackupSourceEvent, OpenedBackupPage };
export { BackupWrapStaleError };

/** Sicherheitsreview Befund C7: Gesamtstand der Verlaufssicherung (`E2E.backupStatus`, drei Zustände —
 * siehe dort ausführlich). */
export interface BackupStatus {
  hasBackupKey: boolean;
  pendingRoomIds: string[];
  lastDoneAt: number | undefined;
}

export type { DeviceId, DeviceInfo, VerifiedDeviceList };
export type { DecryptResult, MLSCiphertext, MLSCommitEvent, ProcessCommitResult };
export type { HealResult, MemberEvent };
export { E2EError };

/** Wie viele normale KeyPackages `init` zu Beginn erzeugt und ab wann `replenishKeyPackages` nachlädt
 * (Vertrag: „25 KeyPackages + 1 Last-Resort“ bzw. „weniger als 10 Pakete übrig“). */
const INITIAL_KEY_PACKAGES = 25;
const REPLENISH_COUNT = 25;

/** Domänentrenner der Signatur über die Bindungs-Challenge (Server: `internal/e2e/bind.go`,
 * `BindChallengeContext`), inklusive abschließendem Null-Byte wie bei der Geräteliste. */
const BIND_CONTEXT = new TextEncoder().encode("openspeakeasy-device-bind-v1\x00");

/** Die Bytes, die beim Umbinden mit dem Geräteschlüssel signiert werden (Vertrag M2 S1, Abschnitt 1b):
 * `"openspeakeasy-device-bind-v1\0" ‖ device_id (16 Byte) ‖ challenge (32 Byte)`. Prüfwert: bind.test.ts. */
export function bindSignedBytes(deviceId: Uint8Array, challenge: Uint8Array): Uint8Array {
  const out = new Uint8Array(BIND_CONTEXT.length + deviceId.length + challenge.length);
  out.set(BIND_CONTEXT, 0);
  out.set(deviceId, BIND_CONTEXT.length);
  out.set(challenge, BIND_CONTEXT.length + deviceId.length);
  return out;
}

export interface E2E {
  /** Die Kennung (`@name:server`), mit der `init` zuletzt aufgerufen wurde ("" davor). M2 S6 Vertrag
   * Abschnitt 5: `healRoom` braucht das eigene Konto, um es dem Soll hinzuzufügen ("PLUS die eigenen
   * Geräte", unabhängig von `room.member.v1`). */
  readonly userId: string;
  /** Öffnet bzw. legt den Gerätespeicher an. Beim ersten Mal: Geräte-, ggf. Kontoschlüssel, Registrierung (1),
   *  erste Geräteliste (5), 25 KeyPackages + 1 Last-Resort (2). Idempotent.
   *
   * M2 S6 (Kern), Vertrag Abschnitt 1/2a: Hat das KONTO (nicht dieses Gerät) schon einen Kontoschlüssel —
   * ein zweites oder weiteres Gerät desselben Kontos —, registriert `init` dieses Gerät trotzdem OHNE
   * eigenen Kontoschlüssel (kein `409 account_key_mismatch` mehr) und lädt KeyPackages hoch; `paired` ist
   * dann `false` — DIESES Gerät hat noch keinen Kontoschlüssel und kann nicht verschlüsseln, bis es gekoppelt
   * wurde (`finishPairing`). Hat das Konto noch KEINEN Kontoschlüssel (erstes Gerät) oder ist dieses Gerät
   * schon gekoppelt (Kontoschlüssel lokal vorhanden), ist `paired` `true`. */
  init(opts: { userId: string; displayName: string }): Promise<{ deviceId: DeviceId; isNewDevice: boolean; paired: boolean }>;
  /** Lädt nach, wenn weniger als 10 Pakete übrig sind (auf e2e.key_packages_low). */
  replenishKeyPackages(): Promise<number>;
  /** Holt und prüft die Geräteliste (Signatur, Rollback, Kontoschlüssel gemerkt). Wirft E2EError. */
  fetchDeviceList(userId: string): Promise<VerifiedDeviceList>;
  /** Holt je Gerät eines Kontos ein KeyPackage (3); prüft jedes gegen die Geräteliste. Für S2. */
  claimKeyPackages(userId: string): Promise<{ deviceId: DeviceId; keyPackage: Uint8Array; lastResort: boolean }[]>;
  /** Löscht den lokalen Gerätespeicher (Abmelden mit „Gerät vergessen“). */
  wipe(): Promise<void>;

  // ---- M2 Scheibe 2: DM-Gruppen (Vertrag docs/entwicklung/m2-s2-vertrag.md) ----

  /** Legt die Gruppe für `roomId` an, wenn lokal noch keine besteht (Vertrag Abschnitt 1): claimt ein
   * KeyPackage je Gerät von `peerUserId` (S1 Endpunkt 3), erzeugt die Gruppe lokal, fügt alle Peer-Geräte in
   * einem Commit hinzu und meldet Commit+Welcomes dem Server (`epoch: 0`). Bei `409 epoch_conflict`
   * (gleichzeitiges Anlegen, Vertrag Abschnitt 1) verwirft sie die eigene Gruppe und tritt über das Welcome
   * des Peers bei; `result.createdHere` sagt, welcher Fall eingetreten ist. Besteht die Gruppe lokal schon,
   * wird nichts neu angelegt (kein Netzwerkzugriff). */
  ensureGroup(roomId: string, peerUserId: string): Promise<{ createdHere: boolean }>;
  /** Holt alle noch nicht abgeholten Welcomes dieses Geräts über ALLE Räume (`GET /api/v1/e2e/welcomes`,
   * Vertrag Abschnitt 2: "init ruft nur diesen Endpunkt auf") und tritt jeder noch unbekannten Gruppe bei.
   * Gibt die Anzahl neu beigetretener Gruppen zurück. */
  joinFromWelcomes(): Promise<number>;
  /** Verschlüsselt `plaintextJSON` für die Gruppe `roomId` als MLS-Application-Nachricht (Vertrag
   * Abschnitt 3: `{"ciphertext":"<base64url>"}`). Die Gruppe muss lokal schon bestehen. */
  encrypt(roomId: string, plaintextJSON: Uint8Array): Promise<MLSCiphertext>;
  /** Entschlüsselt ein `chat.message.v1`/`chat.edit.v1`-Ereignis mit `enc="mls"`. Liefert bei einem
   * Entschlüsselungsfehler `{ok:false, reason}` statt eine Exception zu werfen (Vertrag Abschnitt 5). */
  decrypt(roomId: string, event: MLSCiphertext): Promise<DecryptResult>;
  /** Wendet ein Ereignis `mls.commit.v1` auf den lokalen Gruppenzustand an (Vertrag Abschnitt 2, normale
   * `seq`-Reihenfolge der Ereigniskette). Ein schon angewendeter eigener Commit wird übersprungen.
   * Liefert `acksMemberSeq`, wenn der Commit eine Entfernung quittiert (M2 S3 Abschnitt 3) — der Aufrufer
   * (mlsRoom.ts) prüft danach selbst, ob das gemeldete Konto wirklich draußen ist (Mismatch-Prüfung). */
  processCommit(roomId: string, event: MLSCommitEvent): Promise<ProcessCommitResult>;
  /** Aktuelle Epoche der lokalen Gruppe, oder `undefined`, wenn es lokal keine gibt (Diagnose/Tests). */
  currentGroupEpoch(roomId: string): Promise<bigint | undefined>;
  /** Sendet eine verschlüsselte Nachricht über `sendFn`; bei `409 epoch_conflict` ruft sie zuerst `catchUp`
   * auf (Nachholen fehlender Commits ist Sache des Aufrufers, der die Ereigniskette kennt), verschlüsselt
   * dann mit dem jetzt aktuellen Gruppenzustand neu und versucht `sendFn` ein zweites, letztes Mal (Vertrag
   * Auftrag Punkt 5). */
  sendWithEpochRetry(roomId: string, plaintextJSON: Uint8Array, sendFn: (ciphertext: MLSCiphertext) => Promise<void>, catchUp: () => Promise<void>): Promise<void>;

  // ---- M2 Scheibe 3: Mitgliederwechsel in privaten Räumen (Vertrag docs/entwicklung/m2-s3-vertrag.md) ----

  /** Legt die Gruppe für `roomId` NUR LOKAL an, ohne Commit an den Server (Vertrag Abschnitt 4: "Der
   * Ersteller legt die Gruppe nur lokal an (Epoche 0)"). Für den Ersteller eines neuen `e2e`-Raums direkt
   * nach `POST /api/v1/rooms`; besteht lokal schon ein Zustand für diesen Raum, passiert nichts. */
  foundGroup(roomId: string): Promise<void>;
  /** Konten, die laut der lokalen MLS-Gruppe aktuell Mitglied sind (Vertrag Abschnitt 2, Grundlage für
   * Heilen/Anzeige in Teil B dieses Auftrags). Leer, wenn lokal keine Gruppe besteht. */
  groupMemberUserIds(roomId: string): Promise<string[]>;
  /** Fügt `userIds` der Gruppe per einem Commit hinzu (Vertrag Abschnitt 2): claimt KeyPackages je Konto
   * (S1 Endpunkt 3, geprüft gegen die Geräteliste wie `ensureGroup`), Konten ohne abholbares KeyPackage
   * werden übersprungen (`skipped`, Abschnitt 4: "bleibt in room_members, aber nicht in der MLS-Gruppe").
   * Bei `409 epoch_conflict` holt `catchUp` nach, höchstens ein weiterer Versuch. */
  addMembers(roomId: string, userIds: string[], catchUp: () => Promise<void>): Promise<{ added: string[]; skipped: string[] }>;
  /** Entfernt alle Leafs von `userIds` aus der Gruppe per einem Commit, mit `acksMemberSeq` als Quittung
   * (Vertrag Abschnitt 3: "die seq des aufgelösten room.member.v1-Ereignisses"). Bei `409 epoch_conflict`
   * holt `catchUp` nach, höchstens ein weiterer Versuch. */
  removeMembers(roomId: string, userIds: string[], acksMemberSeq: number, catchUp: () => Promise<void>): Promise<{ removed: string[] }>;
  /** Vergleicht die gesehenen `room.member.v1`-Ereignisse (`memberEvents`) mit der lokalen MLS-Gruppe und
   * zieht fehlende Adds/Removes nach (Vertrag Abschnitt 2: "erzeugt selbst den fehlenden Commit"). Für
   * Mitglieder ohne Gerät (Abschnitt 4) genauso gebraucht wie für das Heilen eines ausgefallenen eigenen
   * Commits — der Aufrufer entscheidet, WANN er `healRoom` ruft (hier nur das WAS). M2 S6 Abschnitt 5:
   * zieht danach zusätzlich die GERÄTE-Ebene nach (fehlende/widerrufene Geräte bestehender Mitglieder). */
  healRoom(roomId: string, memberEvents: readonly MemberEvent[], catchUp: () => Promise<void>): Promise<HealResult>;

  // ---- M2 Scheibe 6 (Teil B): Gruppen auf Geräte-Ebene (Vertrag Abschnitt 5) ----

  /** Alle Blätter der Gruppe, aufgeschlüsselt nach Konto und Gerät (Grundlage des Geräte-Ebene-Soll-Ist-
   * Vergleichs in `healRoom`). Leer, wenn lokal keine Gruppe besteht. */
  groupMemberDevices(roomId: string): Promise<{ userId: string; deviceId: string }[]>;
  /** Fügt gezielt Geräte bestehender Mitglieder hinzu (Endpunkt 2g, `device_ids` je Konto), NICHT neue
   * Konten (dafür weiterhin `addMembers`). Ein Gerät ohne abholbares KeyPackage wird übersprungen
   * (`skipped`, wie bei `addMembers`). Bei `409 epoch_conflict` holt `catchUp` nach, höchstens ein
   * weiterer Versuch. */
  addDevices(roomId: string, requests: { userId: string; deviceIds: string[] }[], catchUp: () => Promise<void>): Promise<{ added: string[]; skipped: string[] }>;
  /** Entfernt gezielt Geräte (volle Identität `"<user_id>/<device_id>"`) aus der Gruppe per einem Commit,
   * OHNE `acksMemberSeq` (Abschnitt 5: "bei reinem Geräte-Widerruf ohne acks" — anders als `removeMembers`
   * für ein per `room.member.v1` entferntes Konto). Bei `409 epoch_conflict` holt `catchUp` nach, höchstens
   * ein weiterer Versuch. */
  removeDevices(roomId: string, deviceIds: string[], catchUp: () => Promise<void>): Promise<{ removed: string[] }>;

  // ---- M2 Scheibe 6 (Kern): mehrere Geräte je Konto (Vertrag docs/entwicklung/m2-s6-vertrag.md) ----

  /** Stellt eine Kopplungsanfrage (auf N, Endpunkt 2b): erzeugt den Kopplungsschlüssel (X25519), hält den
   * privaten Teil NUR im Speicher dieser `E2E`-Instanz (Vertrag: "hält den privaten Teil nur im Speicher
   * bis zur Abholung" — nicht in `storage`, überlebt also keinen Neustart/Neuladen der Seite), schickt den
   * öffentlichen Teil an den Server. Gibt den Kopplungscode zurück, den der Nutzer auf A eintippt. */
  startPairing(): Promise<{ pairingId: string; code: string; expiresAt: string }>;
  /** Schließt die Kopplung aus Sicht von N ab (Endpunkt 2e): holt den versiegelten Kontoschlüssel ab,
   * öffnet ihn mit dem in `startPairing` erzeugten privaten Kopplungsschlüssel, prüft ihn gegen den
   * `account_key` dieses Kontos (Vertrag Abschnitt 3: "MUSS gleich … sein, sonst verwerfen") und speichert
   * den Seed lokal wie beim ersten Gerät. Wirft, solange `status !== "completed"` ist (der Aufrufer, die
   * Oberfläche, fragt erneut — Vertrag: "nach dem WS-Weckruf … ohne Weckruf alle 3 Sekunden"). */
  finishPairing(pairingId: string): Promise<void>;
  /** Schlägt einen 6-stelligen Kopplungscode nach (auf A, Endpunkt 2c): liefert alles, was `approvePairing`
   * braucht (Gerätedaten von N, Ns öffentlicher Kopplungsschlüssel), plus den Anzeigenamen für die
   * Bestätigungsfrage ("N koppeln?"). */
  lookupPairing(code: string): Promise<PairingLookup>;
  /** Beglaubigt N (auf A, Endpunkt 2d): baut die neue Geräteliste MIT N, signiert sie mit dem eigenen
   * Kontoschlüssel, versiegelt den Kontoschlüssel für N (`sealAccountKey`) und schickt beides in einer
   * Anfrage. Bei `409 version_conflict` (Vertrag Abschnitt 4) liest sie die Liste neu, baut neu, GENAU EIN
   * weiterer Versuch. `info` kommt aus `lookupPairing` (Ns `deviceId`) und dem eigenen `userId`. */
  approvePairing(info: PairingLookup): Promise<void>;
  /** Widerruft ein Gerät (Endpunkt 2f): baut die neue Geräteliste OHNE `deviceId`, signiert mit dem
   * eigenen Kontoschlüssel. Bei `409 version_conflict` wie `approvePairing`: neu lesen, neu bauen, genau
   * ein weiterer Versuch. Das eigene Gerät widerrufen ist erlaubt (Vertrag: "Abmelden mit Gerät vergessen"). */
  revokeDevice(deviceId: DeviceId): Promise<void>;
  /** Endpunkt 7 (Vertrag Abschnitt 7, "Kein gekoppeltes Gerät mehr"): widerruft ALLE Geräte des Kontos,
   * löscht Kontoschlüssel und Geräteliste serverseitig (Sitzung mit Passwort-Bestätigung). Dieses Gerät
   * startet danach wie ein ERSTES Gerät: lokaler Speicher wird geleert (`wipe`) und sofort neu `init`et,
   * mit frischem Kontoschlüssel (wie beim allerersten Gerät eines neuen Kontos). `displayName` kommt vom
   * Aufrufer (Oberfläche, z. B. `guessDeviceName()` aus `../api`) — diese Datei errät ihn nicht selbst
   * (Bundle-Trennung: `e2e/` importiert nichts aus dem übrigen Client). Nach erfolgreichem Rückgabewert
   * ist diese `E2E`-Instanz wieder normal nutzbar (`paired: true`), OHNE dass der Aufrufer eine neue
   * Instanz erzeugen muss. */
  resetAccount(password: string, displayName: string): Promise<{ deviceId: DeviceId; paired: boolean }>;
  /** Wie `init()`s `paired`-Rückgabewert, aber OHNE Netzwerkzugriff (nur ein lokaler Blick in den
   * Gerätespeicher) — für die Oberfläche (M2 S6 Vertrag Abschnitt 8): nach einem `e2e.pairing_completed`-
   * Weckruf bzw. alle 3 s, solange die Code-Anzeige offen ist, `finishPairing` versuchen und DANACH mit
   * `isPaired()` prüfen, ob es wirklich geklappt hat (statt den ganzen `init`-Ablauf zu wiederholen). */
  isPaired(): Promise<boolean>;

  // ---- M2 Scheibe 5: Verlaufssicherung (Vertrag docs/entwicklung/m2-s5-vertrag.md) ----

  /** Hat DIESES Gerät lokal einen Sicherungsschlüssel (Vertrag Abschnitt 2, `storage.ts`-Geheimnis
   * `backup_key`)? Ohne Netzwerkzugriff — reiner Blick in den Gerätespeicher, wie `isPaired()`. Ein neu
   * gekoppeltes Gerät (nach S5) hat ihn direkt aus der Kopplungs-Versiegelung (Abschnitt 2a); ein Gerät von
   * vor S5 erst nach `setupBackup`. */
  hasBackupKey(): Promise<boolean>;
  /** Vertrag Abschnitt 3.4 ("Erstkontakt eines Geräts mit S5"): Holt bzw. legt den Sicherungsschlüssel
   * dieses Kontos an (Schritte 1–2, `ensureBackupKey`) und lädt danach nach, was dieses Gerät schon
   * entschlüsselt, aber noch nicht gesichert hat (Schritt 3, `migrateRoomFromCache` je `roomId`). Hat
   * dieses Gerät schon einen Sicherungsschlüssel (`hasBackupKey()` wahr), braucht es KEIN Passwort mehr —
   * ruft stattdessen direkt `resumeBackup` auf (Sicherheitsreview Befund C7: ein Gerät mit Schlüssel, aber
   * unvollständigem Fortschritt, muss nicht auf das nächste Login mit Passwort warten). `roomIds`/
   * `fetchRoomEvents` kommen vom Aufrufer (RoomView/App kennt die Räume und die Seiten-für-Seite-Abfrage
   * `GET …/rooms/{room}/events`, Vertrag Schritt 3) — dieses Modul holt nie selbst Räume, nur Ereignisse
   * EINES schon bekannten Raums. Wirft `BackupWrapStaleError`/sonstige Fehler unverändert durch (Vertrag
   * 4c: die Oberfläche entscheidet, was sie dem Nutzer zeigt) — NUR beim Einrichten selbst (`ensureBackupKey`);
   * ein Fehler beim Nachladen EINES Raums wird protokolliert und in `failedRoomIds` gemeldet, nicht geworfen
   * (Befund C7: "ein Fehler bei einem Raum darf die anderen nicht aufhalten"). */
  setupBackup(password: string, roomIds: readonly string[], fetchRoomEvents: (roomId: string) => Promise<readonly BackupSourceEvent[]>): Promise<{ migratedRooms: number; uploaded: number; failedRoomIds: string[] }>;
  /** Sicherheitsreview Befund C7 ("Ehrlicher Sicherungsstatus"): macht Räume aus `roomIds` fertig, die
   * laut dem gespeicherten Fortschritt noch fehlen — OHNE Passwort (der Sicherungsschlüssel liegt schon
   * lokal, `hasBackupKey()` muss vorher wahr sein, sonst No-op mit `{migratedRooms: 0, uploaded: 0,
   * failedRoomIds: []}` — kein Fehler: ohne Schlüssel gibt es nichts fortzusetzen, das macht erst ein
   * Login mit Passwort über `setupBackup`). Gedacht für JEDEN App-Start im Hintergrund (Vertrag-Auftrag:
   * "das passiert bei jedem App-Start, sobald ein Schlüssel da ist"), idempotent und gefahrlos mehrfach
   * aufrufbar — schon fertige Räume werden nie erneut hochgeladen. */
  resumeBackup(roomIds: readonly string[], fetchRoomEvents: (roomId: string) => Promise<readonly BackupSourceEvent[]>): Promise<{ migratedRooms: number; uploaded: number; failedRoomIds: string[] }>;
  /** Sicherheitsreview Befund C7: der ehrliche Gesamtstand für die Seite „Sicherung“ (drei Zustände,
   * Auftrag): kein `backupKey` → noch nicht eingerichtet; `pendingRoomIds` nicht leer → "wird eingerichtet"
   * ODER "unvollständig" (der AUFRUFER unterscheidet das: läuft gerade ein `setupBackup`/`resumeBackup`,
   * ist es "wird eingerichtet", sonst "unvollständig" — diese Methode selbst weiß nicht, ob ein Lauf
   * gerade unterwegs ist, das hält nur die Oberfläche/der Hook fest); sonst "gesichert, zuletzt am
   * lastDoneAt". `roomIds` ist die aktuell bekannte Raumliste (wie bei setupBackup/resumeBackup) — ein
   * Raum, den dieses Gerät gar nicht (mehr) kennt, zählt nicht als "pending". */
  backupStatus(roomIds: readonly string[]): Promise<BackupStatus>;
  /** Vertrag Abschnitt 3.1/3.3 ("Automatisch sichern"): verschlüsselt `record` und legt ihn serverseitig an
   * (Endpunkt 5a, Upsert über `event_id`). No-op, wenn dieses Gerät (noch) keinen Sicherungsschlüssel hat
   * (`hasBackupKey()` falsch) — kein Fehler, der Aufrufer (`mlsRoom.ts`) muss das nicht selbst prüfen. */
  backupRecord(roomId: string, eventId: string, record: BackupRecordPlaintext): Promise<void>;
  /** Vertrag Abschnitt 6 Punkt 2/3 ("Verlauf aus der Sicherung anzeigen"): liest und öffnet EINE Seite der
   * Sicherung eines Raums (5d). Liefert eine leere Seite (`records: []`, `hasMore: false`), wenn dieses
   * Gerät (noch) keinen Sicherungsschlüssel hat — kein Fehler. */
  readBackup(roomId: string, opts?: { beforeSeq?: number; limit?: number }): Promise<OpenedBackupPage>;
  /** Vertrag Abschnitt 4a ("Bei einer Passwortänderung"): Öffnet (falls dieses Gerät den Sicherungsschlüssel
   * nicht schon lokal hat) die `password`-Einpackung mit `oldPassword`, packt mit `newPassword` neu ein
   * (neues Salz) und liefert die neue Einpackung roh für `POST /api/v1/password` (`backup_wrap`-Feld) — der
   * AUFRUFER schickt Passwortänderung und Einpackung "in derselben Anfrage" (Vertrag), diese Methode selbst
   * schreibt nichts zum Server. `undefined`, wenn dieses Gerät weder lokal einen Sicherungsschlüssel hat
   * NOCH die alte Einpackung mit `oldPassword` öffnen kann (z. B. `wrap_stale`/`404`, kein Sicherungsschlüssel
   * eingerichtet) — dann ändert der Aufrufer nur das Passwort, ohne Sicherung (Vertrag: kein Blocker für die
   * eigentliche Passwortänderung). */
  rewrapForPasswordChange(oldPassword: string, newPassword: string): Promise<{ salt: string; wrapped: string; kdf_m: number; kdf_t: number; kdf_p: number } | undefined>;

  /** Vertrag Abschnitt 4b ("Mit einem Wiederherstellungsschlüssel"): erzeugt einen neuen 32-Byte-
   * Wiederherstellungsschlüssel, packt den (schon vorhandenen, über `hasBackupKey()` geprüften)
   * Sicherungsschlüssel damit ein und schreibt die `recovery`-Einpackung (5f, ERSETZT eine vorhandene
   * vollständig — "ersetzt die alte Einpackung vollständig, der alte Schlüssel öffnet danach nichts
   * mehr"). Liefert den Wiederherstellungsschlüssel als lesbaren Text (`formatRecoveryKey`) — EINMAL,
   * wie der Vertrag verlangt ("einmalige Anzeige … wird nicht erneut angezeigt"); diese Methode selbst
   * hält ihn nicht vor, der Aufrufer (Oberfläche) muss ihn sofort zeigen. Wirft `E2EError("storage", …)`,
   * wenn dieses Gerät (noch) keinen Sicherungsschlüssel hat (`hasBackupKey()` falsch) — ohne
   * Sicherungsschlüssel gibt es nichts einzupacken. Sicherheitsreview Befund C3: `currentPassword` ist
   * Pflicht (der Server verlangt es jetzt bei `PUT …/wrap`, `400 invalid_input`/`field: current_password`
   * bei Falscheingabe — wirft dann `WrongCurrentPasswordError`, kein `E2EError`). */
  createRecoveryKey(currentPassword: string): Promise<string>;
  /** Vertrag Abschnitt 4b ("Widerrufen"): löscht die `recovery`-Einpackung (5g), idempotent. Die
   * `password`-Einpackung bleibt unberührt (5g: "Nur recovery löschbar"). Befund C3: `currentPassword`
   * Pflicht, wirft `WrongCurrentPasswordError` bei Falscheingabe (wie `createRecoveryKey`). */
  deleteRecoveryKey(currentPassword: string): Promise<void>;
  /** Hat dieses KONTO (nicht nur dieses Gerät) eine `recovery`-Einpackung? Für die Statusanzeige
   * (Vertrag Abschnitt 9: "falls vorhanden: Erzeugt am … [Widerrufen]") — ein Netzwerkzugriff (5e), weil
   * eine andere Einrichtung (ein anderes Gerät) den Wiederherstellungsschlüssel erzeugt haben könnte.
   * Liefert zusätzlich `updatedAt`, falls vorhanden. */
  hasRecoveryKey(): Promise<{ has: boolean; updatedAt?: string }>;
  /** Vertrag Abschnitt 6 Punkt 3 ("Alle Geräte weg"): Für ein Gerät OHNE Kontoschlüssel/Kopplung — holt
   * die `password`- bzw. `recovery`-Einpackung (5e), öffnet sie mit dem übergebenen Geheimnis und
   * speichert den Sicherungsschlüssel lokal (`putBackupKey`). Danach liefert `hasBackupKey()` `true` und
   * `readBackup` funktioniert, OHNE dass dieses Gerät an neuen Gruppennachrichten teilnehmen kann (das
   * bleibt S6-Kopplung bzw. Abschnitt 7 vorbehalten — diese Methode fasst `account`/den Kontoschlüssel
   * nicht an). Wirft `BackupWrapStaleError` unverändert durch (Vertrag 4c: "Kennst du dein ALTES Passwort
   * noch?" — der Aufrufer fragt dann erneut, dieses Mal mit `{password: <altes Passwort>}`), `E2EError`
   * bei falschem Geheimnis oder `404 not_found` (keine Einpackung dieser Art). */
  restoreFromBackup(secret: { password: string } | { recoveryKey: string }): Promise<void>;
}

/** Ergebnis von `lookupPairing` (Endpunkt 2c) — alles, was `approvePairing` ohne weiteren Netzwerkzugriff
 * braucht, plus `displayName` für die Bestätigungsfrage der Oberfläche. */
export interface PairingLookup {
  pairingId: string;
  deviceId: DeviceId;
  deviceKey: Uint8Array;
  displayName: string;
  /** X25519 öffentlich von N, 32 Byte (Vertrag Abschnitt 3: `pairing_key`). */
  pairingKey: Uint8Array;
}

/** Unverschlüsselte Metadaten je Konto: die höchste gesehene `version` und der gemerkte `account_key`
 * (Vertrag: Rollback-Schutz, „Kontoschlüssel gewechselt“). Beides als base64url-Text in `meta`. */
interface SeenMeta {
  accountKey: string;
  maxVersion: number;
}

/** Serverkennung für den Datenbanknamen (Vertrag: `openspeakeasy-e2e-<serverkennung>-<user_id>`). In Tests
 * ohne echten Browserkontext (`location` undefiniert) ein fester Platzhalter. */
function serverId(): string {
  try {
    return location.host || "local";
  } catch {
    return "local";
  }
}

function bytesEqual(a: Uint8Array, b: Uint8Array): boolean {
  if (a.length !== b.length) return false;
  for (let i = 0; i < a.length; i++) if (a[i] !== b[i]) return false;
  return true;
}

class E2EImpl implements E2E {
  private storage: DeviceStorage | null = null;
  /** Nicht `private`: `E2E.userId` ist Teil des öffentlichen Interface (M2 S6, `healRoom`-Aufrufer über
   * `HealE2E`), bleibt aber nur über `init` änderbar (kein öffentlicher Setter). */
  userId = "";
  private deviceId = "";
  // M2 S6: der private Kopplungsschlüssel (Endpunkt 2b, `startPairing`) lebt NUR hier im Speicher dieser
  // Instanz (Vertrag Abschnitt 3: "hält den privaten Teil nur im Speicher bis zur Abholung") — ein
  // Neuladen der Seite verwirft ihn bewusst, dann muss `startPairing` erneut gerufen werden (neuer Code).
  private pendingPairing: { pairingId: string; privateKey: Uint8Array } | null = null;

  // M2 S5: eigene Api-Instanz für die Backup-Endpunkte (5a–5g), gegen dieselbe `fetch`-Funktion wie `api`
  // (createE2E reicht beide aus derselben `{fetch}` auf) — eigener Baustein (backup.ts), kein Teil von
  // E2EApi/api.ts (Vertrag Auftragsschnitt: "pairing.ts/storage.ts erweitert, backup.ts NEU").
  constructor(
    private api: E2EApi,
    private backupApi: BackupApi,
  ) {}

  private store(): DeviceStorage {
    if (!this.storage) throw new E2EError("storage", "init() wurde nicht aufgerufen.");
    return this.storage;
  }

  async init(opts: { userId: string; displayName: string }): Promise<{ deviceId: DeviceId; isNewDevice: boolean; paired: boolean }> {
    this.userId = opts.userId;
    this.storage = await DeviceStorage.open(serverId(), opts.userId);

    const existingDeviceId = await this.storage.getMeta<string>("deviceId");
    if (existingDeviceId) {
      this.deviceId = existingDeviceId;
      // Nachtrag: Ein Gerät hängt serverseitig an genau EINER Sitzung (gesetzt nur bei der
      // Registrierung). Nach Abmelden/erneutem Anmelden (oder abgelaufener Sitzung) kennt die neue
      // Sitzung dieses Gerät nicht mehr (device_required bei allem, was ein Gerät braucht). Deshalb
      // bei jedem init() einmal die Bindung herstellen/erneuern — ist die aktuelle Sitzung schon
      // gebunden, ist das ein no-op (Server: 200, idempotent). Scheitert das, ist init() wie ein
      // fehlgeschlagenes init zu behandeln: kein "bereit" (Fehler weiterwerfen, nicht verschlucken).
      await this.bindDeviceToCurrentSession(existingDeviceId);
      // M2 S6: `paired` richtet sich danach, ob DIESES Gerät lokal einen Kontoschlüssel hat — ein Gerät,
      // das ohne Kontoschlüssel registriert wurde (Endpunkt 2a) und noch nicht gekoppelt ist, hat ihn
      // weiterhin nicht, auch nach vielen weiteren init()-Aufrufen (bis finishPairing ihn speichert).
      const hasAccountKey = (await this.storage.getSecret("account")) !== undefined;
      return { deviceId: existingDeviceId, isNewDevice: false, paired: hasAccountKey };
    }

    // Neues Gerät: immer ein eigener Geräteschlüssel. Kontoschlüssel NUR, wenn das Konto noch keinen hat
    // (Vertrag M2 S6 Abschnitt 1/Endpunkt 2a: "account_key jetzt weggelassen werden MUSS, wenn das Konto
    // schon einen hat") — dafür erst nachschauen, ob es für dieses Konto schon eine Geräteliste gibt.
    const deviceKey = await generateDeviceKey();
    const deviceIdStr = toBase64Url(randomDeviceId());
    await this.storage.putSecret("device", new Uint8Array(deviceKey.signKey));
    await this.storage.putMeta("devicePublicKey", toBase64Url(deviceKey.publicKey));

    const accountAlreadyExists = await this.accountHasDeviceList(opts.userId);

    if (!accountAlreadyExists) {
      // Erstes Gerät dieses Kontos: wie bisher (S1) einen Kontoschlüssel erzeugen und die erste
      // Geräteliste (Version 1) schreiben.
      const accountKey = await generateAccountKey();
      await this.storage.putSecret("account", new Uint8Array(accountKey.signKey));
      await this.storage.putMeta("accountPublicKey", toBase64Url(accountKey.publicKey));

      try {
        await this.api.registerDevice({
          device_id: deviceIdStr,
          device_key: toBase64Url(deviceKey.publicKey),
          display_name: opts.displayName,
          account_key: toBase64Url(accountKey.publicKey),
        });
      } catch (e) {
        throw e instanceof E2EError ? e : new E2EError("server", String(e));
      }

      await this.storage.putMeta("deviceId", deviceIdStr);
      this.deviceId = deviceIdStr;

      const deviceInfo: DeviceInfo = { deviceId: deviceIdStr, deviceKey: deviceKey.publicKey, displayName: opts.displayName, addedAt: new Date().toISOString() };
      const canonicalBytes = deviceListCanonicalBytes({ userId: opts.userId, accountKey: accountKey.publicKey, version: 1, devices: [deviceInfo] });
      const signature = await signDeviceList(accountKey.signKey, canonicalBytes);
      await this.api.putDeviceList({ version: 1, list: toBase64Url(canonicalBytes), signature: toBase64Url(signature) });
      await this.storage.putMeta<SeenMeta>("seen:" + opts.userId, { accountKey: toBase64Url(accountKey.publicKey), maxVersion: 1 });

      // KeyPackages + Last-Resort (Endpunkt 2). identity = "<user_id>/<device_id>" (Auth-Regel, auth.ts).
      await this.generateAndUpload(deviceKey, INITIAL_KEY_PACKAGES);

      return { deviceId: deviceIdStr, isNewDevice: true, paired: true };
    }

    // Weiteres Gerät eines Kontos mit schon vorhandenem Kontoschlüssel (Vertrag Abschnitt 1, "Neues Gerät"
    // N): KEIN account_key in der Anfrage, steht noch in keiner Liste, lädt aber schon KeyPackages hoch
    // (Endpunkt 2a: "Es lädt trotzdem schon KeyPackages hoch"). `paired` ist `false`, bis `finishPairing`
    // den Kontoschlüssel speichert.
    try {
      await this.api.registerDevice({ device_id: deviceIdStr, device_key: toBase64Url(deviceKey.publicKey), display_name: opts.displayName });
    } catch (e) {
      throw e instanceof E2EError ? e : new E2EError("server", String(e));
    }
    await this.storage.putMeta("deviceId", deviceIdStr);
    this.deviceId = deviceIdStr;
    await this.generateAndUpload(deviceKey, INITIAL_KEY_PACKAGES);
    return { deviceId: deviceIdStr, isNewDevice: true, paired: false };
  }

  /** Prüft, ob für `userId` schon eine Geräteliste besteht (Vertrag Abschnitt 1/2a: Grundlage für die
   * Entscheidung "erstes Gerät erzeugt den Kontoschlüssel" vs. "weiteres Gerät lässt ihn weg"). Nutzt
   * `getDeviceList` roh (NICHT `fetchDeviceList`/`verifyDeviceList`: Für dieses EIGENE, noch unregistrierte
   * Gerät gibt es noch keinen gemerkten Zustand, und eine fehlerhafte/fremde Signatur wäre hier ohnehin
   * irrelevant — es geht nur um "existiert die Liste", nicht um ihren Inhalt). */
  private async accountHasDeviceList(userId: string): Promise<boolean> {
    try {
      await this.api.getDeviceList(userId);
      return true;
    } catch (e) {
      if (e instanceof NoDeviceListError) return false;
      throw e instanceof E2EError ? e : new E2EError("server", String(e));
    }
  }

  /** Holt die Challenge für `deviceId` (GET), signiert sie mit dem gespeicherten Geräteschlüssel
   * (Besitznachweis: `BindChallengeContext || device_id || challenge`) und bindet das Gerät damit an
   * die aktuelle Sitzung (POST). Wirft E2EError bei jedem Fehler (storage: Geräteschlüssel fehlt;
   * server/unknown_device/bad_signature: Antwort des Servers) — der Aufrufer (init) wirft das 1:1
   * weiter, statt ein kaputtes "bereit" zu melden. */
  private async bindDeviceToCurrentSession(deviceId: DeviceId): Promise<void> {
    const store = this.store();
    const signKey = await store.getSecret("device");
    if (!signKey) throw new E2EError("storage", "Geräteschlüssel fehlt im lokalen Speicher.");

    let challengeStr: string;
    try {
      ({ challenge: challengeStr } = await this.api.getBindChallenge(deviceId));
    } catch (e) {
      throw e instanceof E2EError ? e : new E2EError("server", String(e));
    }
    const challenge = fromBase64Url(challengeStr);

    const s = await suite();
    const signature = await s.signature.sign(signKey, bindSignedBytes(fromBase64Url(deviceId), challenge));

    try {
      await this.api.bindDevice(deviceId, { challenge: challengeStr, signature: toBase64Url(signature) });
    } catch (e) {
      throw e instanceof E2EError ? e : new E2EError("server", String(e));
    }
  }

  /** Erzeugt `count` normale KeyPackages plus ein Last-Resort-Paket, speichert die privaten Teile lokal und
   * lädt die öffentlichen hoch (Endpunkt 2).
   *
   * Nötige Änderung an S1 (Bericht Scheibe 2, Teil 1): Der lokale Name des privaten Teils war in S1 ein
   * reiner Zufallswert (`kp:<zufällig>`), weil S1 nie wieder ein einzelnes Paket herausgreifen musste. S2
   * braucht beim Beitreten über ein Welcome (`joinFromWelcomes`) genau das private KeyPackage, dessen
   * öffentlicher `KeyPackageRef` im Welcome als `newMember` steht (RFC 9420 §16.8) — ein Zufallswert ließe
   * sich dafür nicht wiederfinden. Der lokale Name ist deshalb jetzt der echte `KeyPackageRef`
   * (`makeKeyPackageRef`, base64url), identisch zu dem, den der Server aus demselben öffentlichen Paket
   * berechnet (`internal/httpapi/schnittstellen.md`, Endpunkt 2: „berechnet ref (KeyPackageRef, RFC 9420
   * §5.2, SHA-256)“) — kein neuer Zustand, nur ein sprechender statt zufälliger Schlüssel. */
  private async generateAndUpload(deviceKey: SignatureKeyPair, count: number): Promise<number> {
    const store = this.store();
    const identity = `${this.userId}/${this.deviceId}`;
    const packages: GeneratedKeyPackage[] = [];
    for (let i = 0; i < count; i++) packages.push(await generateOwnKeyPackage(deviceKey, identity));
    const lastResort = await generateOwnKeyPackage(deviceKey, identity);

    const impl = await suite();
    for (const pkg of [...packages, lastResort]) {
      const ref = await makeKeyPackageRef(pkg.publicPackage, impl.hash);
      const refStr = toBase64Url(ref);
      const encoded = encode(privateKeyPackageEncoder, pkg.privatePackage);
      await store.putSecret("kp:" + refStr, encoded);
      // Die öffentliche Hälfte steht daneben (eigener Name, gleicher Ref): group.ts (S2) braucht sie beim
      // Beitritt über ein Welcome als `keyPackage`-Argument von `joinGroup` (ts-mls verlangt öffentlich UND
      // privat getrennt, auch wenn beide zusammengehören). Kein Geheimnis an sich (die öffentliche Hälfte
      // steht ohnehin auf dem Server), aber im selben verschlüsselten Store abgelegt: einfacher als ein
      // zweiter, unverschlüsselter Store nur für diesen einen Zweck.
      await store.putSecret("kp-pub:" + refStr, encode(keyPackageEncoder, pkg.publicPackage));
    }
    await this.api.uploadKeyPackages(this.deviceId, {
      key_packages: packages.map((p) => toBase64Url(p.wire)),
      last_resort: toBase64Url(lastResort.wire),
    });
    return packages.length;
  }

  async replenishKeyPackages(): Promise<number> {
    const store = this.store();
    const deviceKeyBytes = await store.getSecret("device");
    const devicePublicKeyStr = await store.getMeta<string>("devicePublicKey");
    if (!deviceKeyBytes || !devicePublicKeyStr) throw new E2EError("storage", "Kein Geräteschlüssel gespeichert.");
    const deviceKey: SignatureKeyPair = { signKey: deviceKeyBytes, publicKey: fromBase64Url(devicePublicKeyStr) };
    return this.generateAndUpload(deviceKey, REPLENISH_COUNT);
  }

  async fetchDeviceList(userId: string): Promise<VerifiedDeviceList> {
    const store = this.store();
    const res = await this.api.getDeviceList(userId);
    const seenMeta = await store.getMeta<SeenMeta>("seen:" + userId);
    const accountKey = fromBase64Url(res.account_key);
    // Bugfix (Playwright-Test gegen den echten Server, siehe Bericht): GET liefert `list` WÖRTLICH als
    // UTF-8-Text der kanonischen Bytes (Vertrag: "Die Bytes werden wörtlich geliefert"; Server-Test
    // internal/httpapi/e2e_test.go prüft `m["list"] != string(canon)`), NICHT base64url — anders als beim
    // PUT-Endpunkt, der `list` base64url-kodiert erwartet. Nur UTF-8-Kodierung, kein fromBase64Url hier.
    const listBytes = new TextEncoder().encode(res.list);
    const verified = await verifyDeviceList(
      { userId: res.user_id, accountKey, version: res.version, list: listBytes, signature: fromBase64Url(res.signature) },
      { version: seenMeta?.maxVersion ?? null, accountKey: seenMeta ? fromBase64Url(seenMeta.accountKey) : null },
    );
    await store.putMeta<SeenMeta>("seen:" + userId, { accountKey: res.account_key, maxVersion: Math.max(seenMeta?.maxVersion ?? 0, res.version) });
    return verified;
  }

  async claimKeyPackages(userId: string): Promise<{ deviceId: DeviceId; keyPackage: Uint8Array; lastResort: boolean }[]> {
    return this.claimKeyPackagesChecked(userId, undefined);
  }

  /** Wie `claimKeyPackages`, aber mit optionaler gezielter Geräteliste (M2 S6 Endpunkt 2g: "die anderen
   * eigenen Geräte" beim Anlegen/Heilen, Vertrag Abschnitt 5) — für das EIGENE Konto ist `deviceIds`
   * Pflicht (sonst `400 self_claim` vom Server, `claimOwnOtherDevices` reicht immer eine Liste). */
  private async claimKeyPackagesChecked(userId: string, deviceIds: string[] | undefined): Promise<{ deviceId: DeviceId; keyPackage: Uint8Array; lastResort: boolean }[]> {
    // Gegen die geprüfte Geräteliste validieren (Vertrag: „prüft jedes gegen die Geräteliste“, Grundlage für S2).
    const list = await this.fetchDeviceList(userId);
    const res = await this.api.claimKeyPackages(userId, deviceIds);
    const out: { deviceId: DeviceId; keyPackage: Uint8Array; lastResort: boolean }[] = [];
    for (const item of res.key_packages) {
      const device = list.devices.find((d) => d.deviceId === item.device_id);
      // Kein Fehler, sondern überspringen: Ein weiteres Gerät lädt seine KeyPackages schon VOR der Kopplung hoch
      // (Vertrag M2 S6 Abschnitt 2a), steht aber erst danach in der signierten Liste. Der Server liefert dessen
      // Pakete trotzdem aus. Früher brach das jedes Senden in Unterhaltungen mit einem solchen Konto ab
      // („unknown_device … steht nicht in der geprüften Geräteliste“). Sicherheit bleibt: Was nicht in der
      // geprüften Liste steht, kommt nie in eine Gruppe — die Auth-Regel (auth.ts) würde es ohnehin ablehnen.
      if (!device) {
        console.warn(`KeyPackage von Gerät ${item.device_id} übersprungen: steht (noch) nicht in der geprüften Geräteliste.`);
        continue;
      }
      const wireBytes = fromBase64Url(item.key_package);
      const msg = decode(mlsMessageDecoder, wireBytes);
      if (!msg) throw new E2EError("key_mismatch", "KeyPackage konnte nicht gelesen werden.");
      if (msg.wireformat !== wireformats.mls_key_package) throw new E2EError("key_mismatch", "Antwort ist kein KeyPackage.");
      const kp: KeyPackage = msg.keyPackage;
      if (kp.cipherSuite !== SUITE_ID) throw new E2EError("key_mismatch", "Falsche Ciphersuite im KeyPackage.");
      if (!bytesEqual(kp.leafNode.signaturePublicKey, device.deviceKey)) throw new E2EError("key_mismatch", "signature_key des KeyPackages stimmt nicht mit dem device_key überein.");
      out.push({ deviceId: item.device_id, keyPackage: wireBytes, lastResort: item.last_resort });
    }
    return out;
  }

  /** M2 S6 Vertrag Abschnitt 5 ("Anlegen … ZUSÄTZLICH für die anderen eigenen Geräte, Endpunkt 2g"): holt
   * KeyPackages für alle Geräte des EIGENEN Kontos außer diesem hier — leer, wenn es (noch) keine weiteren
   * gibt (einzelnes Gerät) oder keine geprüfte Liste besteht (noch nie `fetchDeviceList` fürs eigene Konto,
   * z. B. ein druckfrisches erstes Gerät: dann ist "andere eigene Geräte" ohnehin leer). Nie ein Fehler —
   * ein Problem beim eigenen Claim darf das Anlegen/Heilen der Gruppe für die ANDEREN Mitglieder nicht
   * verhindern (anders als `ensureGroup`s harte Prüfung beim Peer, der die Gruppe ohne Sinn hätte). */
  private async claimOwnOtherDevices(): Promise<{ deviceId: string; keyPackage: Uint8Array }[]> {
    let list: VerifiedDeviceList;
    try {
      list = await this.fetchDeviceList(this.userId);
    } catch {
      return [];
    }
    const otherDeviceIds = list.devices.map((d) => d.deviceId).filter((id) => id !== this.deviceId);
    if (otherDeviceIds.length === 0) return [];
    try {
      const claimed = await this.claimKeyPackagesChecked(this.userId, otherDeviceIds);
      return claimed.map((c) => ({ deviceId: c.deviceId, keyPackage: c.keyPackage }));
    } catch (e) {
      console.warn("Claim der anderen eigenen Geräte fehlgeschlagen (Gruppe entsteht trotzdem):", e);
      return [];
    }
  }

  async wipe(): Promise<void> {
    if (this.storage) this.storage.close();
    this.storage = null;
    await DeviceStorage.wipe(serverId(), this.userId);
  }

  /** Der Authentifizierungsdienst (auth.ts, S1-Regel) für jede ts-mls-Operation dieser Instanz: prüft Add-
   * Proposals beim Anlegen/Nachholen eines Commits und Mitgliedschaften beim Beitreten, immer gegen die
   * echte, signierte Geräteliste (`fetchDeviceList`, Rollback-Schutz inklusive). */
  private authService() {
    return createAuthenticationService((userId) => this.fetchDeviceList(userId));
  }

  async ensureGroup(roomId: string, peerUserId: string): Promise<{ createdHere: boolean }> {
    const store = this.store();
    // Besteht die Gruppe lokal schon, ist nichts zu tun — vorher holte jedes Senden trotzdem erst ein
    // KeyPackage JEDES Geräts des Gegenübers ab (verbraucht dessen Vorrat, Abholung ist endgültig) und
    // erzeugte ein eigenes, das dann verworfen wurde. Fehlende Geräte nimmt sendEncrypted über healRoom auf.
    if ((await groupCurrentEpoch(store, roomId)) !== undefined) return { createdHere: false };
    const deviceKeyBytes = await store.getSecret("device");
    const devicePublicKeyStr = await store.getMeta<string>("devicePublicKey");
    if (!deviceKeyBytes || !devicePublicKeyStr) throw new E2EError("storage", "Kein Geräteschlüssel gespeichert.");
    const deviceKey: SignatureKeyPair = { signKey: deviceKeyBytes, publicKey: fromBase64Url(devicePublicKeyStr) };
    const identity = `${this.userId}/${this.deviceId}`;
    // Ein frisches, eigenes KeyPackage nur für die eigene Mitgliedschaft in dieser Gruppe (createGroup
    // verlangt eins; es wird NICHT an den KeyPackage-Vorrat des Geräts (Endpunkt 2) angehängt, das ist für
    // fremde Claims gedacht, nicht für die eigene erste Gruppenmitgliedschaft).
    const own = await generateOwnKeyPackage(deviceKey, identity);

    const peerKeyPackages = await this.claimKeyPackages(peerUserId);
    // Vertrag Abschnitt 1: "Liefert claimKeyPackages für ein Konto KEIN einziges KeyPackage, bleibt die DM
    // Klartext; es entsteht keine leere Gruppe." Diese Funktion wird vom Aufrufer nur gerufen, wenn der Raum
    // mls_enabled ist (das setzt der Server schon beim Anlegen der DM, PUT …/dm/{username}?e2e=1, voraus,
    // dass beide Konten ein Gerät hatten) — bleibt peerKeyPackages hier trotzdem leer, ist das ein
    // Server-Client-Widerspruch, kein Fall, den diese Funktion heilen kann.
    if (peerKeyPackages.length === 0) throw new E2EError("unknown_device", `${peerUserId} hat kein abholbares KeyPackage (Gerät fehlt oder Vorrat leer).`);

    // M2 S6 Vertrag Abschnitt 5 ("Anlegen … ZUSÄTZLICH die anderen eigenen Geräte aufnehmen"): nur
    // relevant, wenn diese Gruppe hier WIRKLICH neu entsteht (createGroup oben hat die lokale Gruppe schon
    // in Epoche 0 erzeugt, bevor `groupEnsureGroup` ggf. feststellt, dass sie lokal schon bestand — das
    // claimt also auch dann unnötig, wenn `ensureGroup` am Ende gar nicht committet; harmlos, weil
    // `claimOwnOtherDevices` selbst nie wirft, nur etwas unnötige Arbeit beim allerersten Aufruf).
    const ownOtherDevices = await this.claimOwnOtherDevices();

    const result = await groupEnsureGroup(
      store,
      this.api,
      this.authService(),
      roomId,
      { publicPackage: own.publicPackage, privatePackage: own.privatePackage },
      [...peerKeyPackages.map((p) => ({ deviceId: p.deviceId, keyPackage: p.keyPackage })), ...ownOtherDevices],
    );
    return { createdHere: result.createdHere };
  }

  async joinFromWelcomes(): Promise<number> {
    return groupJoinFromWelcomes(this.store(), this.api, this.authService());
  }

  async encrypt(roomId: string, plaintextJSON: Uint8Array): Promise<MLSCiphertext> {
    return encryptForGroup(this.store(), this.authService(), roomId, plaintextJSON);
  }

  async decrypt(roomId: string, event: MLSCiphertext): Promise<DecryptResult> {
    return decryptForGroup(this.store(), this.authService(), roomId, event);
  }

  async processCommit(roomId: string, event: MLSCommitEvent): Promise<ProcessCommitResult> {
    return groupProcessCommitEvent(this.store(), this.authService(), roomId, event);
  }

  async currentGroupEpoch(roomId: string): Promise<bigint | undefined> {
    return groupCurrentEpoch(this.store(), roomId);
  }

  async sendWithEpochRetry(
    roomId: string,
    plaintextJSON: Uint8Array,
    sendFn: (ciphertext: MLSCiphertext) => Promise<void>,
    catchUp: () => Promise<void>,
  ): Promise<void> {
    return groupSendWithEpochRetry(this.store(), this.authService(), roomId, plaintextJSON, sendFn, catchUp);
  }

  /** NUR für Tests (group.test.ts): siehe group.ts, `rotateOwnLeafForTests`. Kein Teil des `E2E`-Interface. */
  async rotateOwnLeafForTests(roomId: string): Promise<void> {
    return groupRotateOwnLeafForTests(this.store(), this.api, this.authService(), roomId);
  }

  // ---- M2 Scheibe 3 ----

  async foundGroup(roomId: string): Promise<void> {
    const store = this.store();
    const deviceKeyBytes = await store.getSecret("device");
    const devicePublicKeyStr = await store.getMeta<string>("devicePublicKey");
    if (!deviceKeyBytes || !devicePublicKeyStr) throw new E2EError("storage", "Kein Geräteschlüssel gespeichert.");
    const deviceKey: SignatureKeyPair = { signKey: deviceKeyBytes, publicKey: fromBase64Url(devicePublicKeyStr) };
    const identity = `${this.userId}/${this.deviceId}`;
    const own = await generateOwnKeyPackage(deviceKey, identity);
    await membersFoundGroup(store, this.authService(), roomId, { publicPackage: own.publicPackage, privatePackage: own.privatePackage });
  }

  async groupMemberUserIds(roomId: string): Promise<string[]> {
    return membersGroupMemberUserIds(this.store(), roomId);
  }

  async addMembers(roomId: string, userIds: string[], catchUp: () => Promise<void>): Promise<{ added: string[]; skipped: string[] }> {
    return membersAddMembers(
      this.store(),
      this.api,
      this.authService(),
      roomId,
      userIds,
      // Vertrag Abschnitt 4: "Hat das neue Mitglied kein Gerät, bleibt es in room_members, aber nicht in
      // der MLS-Gruppe (kein KeyPackage zu claimen)." Ein Konto ganz ohne Geräteliste (claimKeyPackages
      // wirft dann, S1/S2 kennen diesen Fall nicht als "leeres Ergebnis") ist derselbe Fall aus Sicht von
      // addMembers — überspringen statt die ganze Operation abzubrechen.
      async (userId) => {
        try {
          return await this.claimKeyPackages(userId);
        } catch {
          return [];
        }
      },
      catchUp,
    );
  }

  async removeMembers(roomId: string, userIds: string[], acksMemberSeq: number, catchUp: () => Promise<void>): Promise<{ removed: string[] }> {
    return membersRemoveMembers(this.store(), this.api, this.authService(), roomId, userIds, acksMemberSeq, catchUp);
  }

  // ---- M2 Scheibe 6 (Teil B) ----

  async groupMemberDevices(roomId: string): Promise<{ userId: string; deviceId: string }[]> {
    return membersGroupMemberDevices(this.store(), roomId);
  }

  async addDevices(roomId: string, requests: { userId: string; deviceIds: string[] }[], catchUp: () => Promise<void>): Promise<{ added: string[]; skipped: string[] }> {
    return membersAddDevices(
      this.store(),
      this.api,
      this.authService(),
      roomId,
      requests,
      // Für FREMDE Konten: normaler gezielter Claim (Endpunkt 2g). Für das EIGENE Konto reicht derselbe Weg
      // genauso (claimKeyPackagesChecked erzwingt dann nur, dass der Server mit device_ids antwortet — das
      // eigene Gerät dieser Sitzung steht nie in `deviceIds`, healRoom filtert sich selbst nie als "fehlend"
      // heraus, weil groupMemberDevices das eigene Blatt immer schon zeigt).
      async (userId, deviceIds) => {
        try {
          return await this.claimKeyPackagesChecked(userId, deviceIds);
        } catch {
          return [];
        }
      },
      catchUp,
    );
  }

  async removeDevices(roomId: string, deviceIds: string[], catchUp: () => Promise<void>): Promise<{ removed: string[] }> {
    return membersRemoveDevices(this.store(), this.api, this.authService(), roomId, deviceIds, catchUp);
  }

  // Heilen je Raum NACHEINANDER: mehrere gleichzeitige healRoom-Aufrufe desselben Geräts (je ein
  // room.member.v1, „Mitglieder verwalten“, Senden) würden gegeneinander committen — lauter 409 und
  // im Abnahmetest sogar „HPKE seal failed“. Der zweite Aufruf rechnet danach neu und hat meist nichts mehr zu tun.
  private healChains = new Map<string, Promise<unknown>>();

  async healRoom(roomId: string, memberEvents: readonly MemberEvent[], catchUp: () => Promise<void>): Promise<HealResult> {
    const prev = this.healChains.get(roomId) ?? Promise.resolve();
    const run = prev.then(() => doHealRoom(this, roomId, memberEvents, catchUp));
    const tail = run.catch(() => undefined);
    this.healChains.set(roomId, tail);
    void tail.then(() => {
      if (this.healChains.get(roomId) === tail) this.healChains.delete(roomId);
    });
    return run;
  }

  // ---- M2 Scheibe 6 (Kern) ----

  async startPairing(): Promise<{ pairingId: string; code: string; expiresAt: string }> {
    const kp = await generatePairingKeyPair();
    let res: { pairing_id: string; code: string; expires_at: string };
    try {
      res = await this.api.startPairing({ device_id: this.deviceId, pairing_key: toBase64Url(kp.publicKey) });
    } catch (e) {
      throw e instanceof E2EError ? e : new E2EError("server", String(e));
    }
    if (!res.pairing_id) throw new E2EError("server", "Der Server hat keine pairing_id geliefert (Vertrag M2 S6, Endpunkt 2b).");
    const pairingId = res.pairing_id;
    this.pendingPairing = { pairingId, privateKey: kp.privateKey };
    return { pairingId, code: res.code, expiresAt: res.expires_at };
  }

  async finishPairing(pairingId: string): Promise<void> {
    if (!this.pendingPairing || this.pendingPairing.pairingId !== pairingId) {
      throw new E2EError("storage", "Keine laufende Kopplungsanfrage mit dieser Kennung in diesem Tab (startPairing zuerst aufrufen).");
    }
    let res: { status: "pending" | "completed" | "expired"; sealed_account_key?: string };
    try {
      res = await this.api.getPairing(pairingId);
    } catch (e) {
      throw e instanceof E2EError ? e : new E2EError("server", String(e));
    }
    if (res.status === "expired") {
      this.pendingPairing = null;
      throw new E2EError("server", "Die Kopplungsanfrage ist abgelaufen. Bitte neu starten.");
    }
    if (res.status === "pending" || !res.sealed_account_key) {
      // Vertrag Abschnitt 2e: "N fragt nach dem WS-Weckruf ab; ohne Weckruf alle 3 Sekunden, solange die
      // Kopplungsanzeige offen ist." Das Nachfragen selbst (WS-Weckruf/Zeitgeber) ist Sache der Oberfläche
      // (Teil B/Oberfläche dieses Vertrags) — diese Methode liefert nur den aktuellen Stand, kein Polling.
      throw new E2EError("server", "Die Kopplung ist noch nicht bestätigt.");
    }

    const store = this.store();
    const info = pairingInfo(fromBase64Url(this.deviceId), this.userId);
    const sealed = fromBase64Url(res.sealed_account_key);
    let accountKeyStr = await store.getMeta<string>("accountPublicKey");
    if (!accountKeyStr) {
      // Dieses Gerät kennt den erwarteten account_key noch nicht (nie `fetchDeviceList` für das eigene
      // Konto aufgerufen) — ohne ihn lässt sich die Pflichtprüfung aus Abschnitt 3 nicht durchführen.
      // Lösung: einmal die rohe Geräteliste holen, NUR um den account_key auszulesen (NICHT über
      // `fetchDeviceList`/`verifyDeviceList`, deren Rollback-/Wechsel-Schutz für ein Gerät, das noch nie
      // etwas "gesehen" hat, keinen Sinn ergibt und hier nur im Weg wäre).
      const raw = await this.api.getDeviceList(this.userId);
      await store.putMeta("accountPublicKey", raw.account_key);
      accountKeyStr = raw.account_key;
    }
    // M2 S5 Vertrag Abschnitt 2a: `sealed_account_key` ist jetzt 112 Byte (account_key_seed ‖ backup_key)
    // bei einem Gegenüber mit S5, weiterhin 80 Byte bei einem alten Gerät (ADR-rückwärtskompatible Weiche,
    // `openAccountAndBackupKeyChecked` erkennt das selbst an der Länge) — kein `backup_key` ist KEIN Fehler.
    const { accountSeed, backupKey } = await openAccountAndBackupKeyChecked(this.pendingPairing.privateKey, info, sealed, fromBase64Url(accountKeyStr));

    await store.putSecret("account", accountSeed);
    // Vertrag Abschnitt 2: "Ein vorhandener Sicherungsschlüssel wird nie durch einen neuen ersetzt" — dieses
    // Gerät ist frisch gekoppelt und hatte lokal noch keinen, also unbedingt übernehmen (falls mitgeliefert).
    if (backupKey) await store.putBackupKey(backupKey);
    this.pendingPairing = null;
  }

  async lookupPairing(code: string): Promise<PairingLookup> {
    let res: { pairing_id: string; device_id: string; device_key: string; display_name: string; pairing_key: string; created_at: string };
    try {
      res = await this.api.lookupPairing({ code: code.replace(/\s+/g, "") });
    } catch (e) {
      throw e instanceof E2EError ? e : new E2EError("server", String(e));
    }
    return {
      pairingId: res.pairing_id,
      deviceId: res.device_id,
      deviceKey: fromBase64Url(res.device_key),
      displayName: res.display_name,
      pairingKey: fromBase64Url(res.pairing_key),
    };
  }

  async approvePairing(info: PairingLookup): Promise<void> {
    const store = this.store();
    const accountKeyBytes = await store.getSecret("account");
    if (!accountKeyBytes) throw new E2EError("storage", "Dieses Gerät hat keinen Kontoschlüssel (noch nicht gekoppelt?).");

    // Höchstens zwei Versuche (Vertrag Abschnitt 4: "409 version_conflict, neu lesen, neu bauen, einmal
    // wiederholen" — wie S3 bei epoch_conflict), falls ein anderes Gerät gleichzeitig eine neue Liste schreibt.
    for (let attempt = 0; attempt < 2; attempt++) {
      const current = await this.fetchDeviceList(this.userId);
      if (current.devices.some((d) => d.deviceId === info.deviceId)) return; // schon drin (Gewinner eines Wettlaufs)

      const newDevice: DeviceInfo = { deviceId: info.deviceId, deviceKey: info.deviceKey, displayName: info.displayName, addedAt: new Date().toISOString() };
      const devices = [...current.devices, newDevice];
      const nextVersion = current.version + 1;
      const canonicalBytes = deviceListCanonicalBytes({ userId: this.userId, accountKey: current.accountKey, version: nextVersion, devices });
      const signature = await signDeviceList(accountKeyBytes, canonicalBytes);

      const pairingInfoBytes = pairingInfo(fromBase64Url(info.deviceId), this.userId);
      const seed = await this.accountSeed();
      // M2 S5 Vertrag Abschnitt 2a: Hat DIESES (sendende) Gerät selbst noch keinen Sicherungsschlüssel
      // (vor S5 gekoppelt, nie `setupBackup` gelaufen), bleibt es bei der alten 80-Byte-Form — es kann
      // nicht versiegeln, was es nicht hat. Der Normalfall nach S5 hat ihn (aus `init`/Kopplung/setupBackup).
      const backupKey = await store.getBackupKey();
      const sealed = backupKey ? await sealAccountAndBackupKey(info.pairingKey, pairingInfoBytes, seed, backupKey) : await sealAccountKey(info.pairingKey, pairingInfoBytes, seed);

      try {
        await this.api.completePairing(info.pairingId, {
          device_list: { version: nextVersion, list: toBase64Url(canonicalBytes), signature: toBase64Url(signature) },
          sealed_account_key: toBase64Url(sealed),
        });
        await store.putMeta<SeenMeta>("seen:" + this.userId, { accountKey: toBase64Url(current.accountKey), maxVersion: nextVersion });
        return;
      } catch (e) {
        if (e instanceof DeviceListVersionConflictError && attempt === 0) continue; // genau ein weiterer Versuch
        throw e instanceof E2EError || e instanceof Error ? e : new E2EError("server", String(e));
      }
    }
  }

  async revokeDevice(deviceId: DeviceId): Promise<void> {
    const store = this.store();
    const accountKeyBytes = await store.getSecret("account");
    if (!accountKeyBytes) throw new E2EError("storage", "Dieses Gerät hat keinen Kontoschlüssel (noch nicht gekoppelt?).");

    for (let attempt = 0; attempt < 2; attempt++) {
      const current = await this.fetchDeviceList(this.userId);
      if (!current.devices.some((d) => d.deviceId === deviceId)) return; // schon draußen

      const devices = current.devices.filter((d) => d.deviceId !== deviceId);
      const nextVersion = current.version + 1;
      const canonicalBytes = deviceListCanonicalBytes({ userId: this.userId, accountKey: current.accountKey, version: nextVersion, devices });
      const signature = await signDeviceList(accountKeyBytes, canonicalBytes);

      try {
        await this.api.revokeDevice(deviceId, { device_list: { version: nextVersion, list: toBase64Url(canonicalBytes), signature: toBase64Url(signature) } });
        await store.putMeta<SeenMeta>("seen:" + this.userId, { accountKey: toBase64Url(current.accountKey), maxVersion: nextVersion });
        return;
      } catch (e) {
        if (e instanceof DeviceListVersionConflictError && attempt === 0) continue;
        throw e instanceof E2EError || e instanceof Error ? e : new E2EError("server", String(e));
      }
    }
  }

  async resetAccount(password: string, displayName: string): Promise<{ deviceId: DeviceId; paired: boolean }> {
    const userId = this.userId;
    try {
      await this.api.resetAccount({ password });
    } catch (e) {
      throw e instanceof E2EError ? e : new E2EError("server", String(e));
    }
    // Vertrag Abschnitt 7: "Das aktuelle Gerät startet danach wie ein erstes Gerät (neuer Kontoschlüssel)."
    // Lokal heißt das: der ALTE (jetzt serverseitig widerrufene) Gerätespeicher muss weg, sonst würde das
    // nächste init() `existingDeviceId` wiederfinden und versuchen, ein längst gelöschtes Gerät neu an die
    // Sitzung zu binden (404 device_not_found) statt ein frisches erstes Gerät zu registrieren.
    await this.wipe();
    const result = await this.init({ userId, displayName });
    return { deviceId: result.deviceId, paired: result.paired };
  }

  async isPaired(): Promise<boolean> {
    return (await this.store().getSecret("account")) !== undefined;
  }

  // ---- M2 Scheibe 5: Verlaufssicherung ----

  async hasBackupKey(): Promise<boolean> {
    return (await this.store().getBackupKey()) !== undefined;
  }

  async setupBackup(password: string, roomIds: readonly string[], fetchRoomEvents: (roomId: string) => Promise<readonly BackupSourceEvent[]>): Promise<{ migratedRooms: number; uploaded: number; failedRoomIds: string[] }> {
    const store = this.store();
    // Befund C7: Hat dieses Gerät schon einen Schlüssel, braucht es kein Passwort mehr — resumeBackup holt
    // fehlende Räume genauso nach (idempotent). Vorher kehrte setupBackup hier einfach zurück, OHNE je
    // etwas nachzuholen, wenn ein früherer Lauf mittendrin abgebrochen war (genau der gemeldete Fehler).
    if (await store.getBackupKey()) return this.resumeBackup(roomIds, fetchRoomEvents);
    await ensureBackupKey(store, this.backupApi, password); // wirft BackupWrapStaleError unverändert durch (4c)
    return migrateRoomsResumable(store, this.backupApi, roomIds, fetchRoomEvents, () => Date.now());
  }

  async resumeBackup(roomIds: readonly string[], fetchRoomEvents: (roomId: string) => Promise<readonly BackupSourceEvent[]>): Promise<{ migratedRooms: number; uploaded: number; failedRoomIds: string[] }> {
    const store = this.store();
    if (!(await store.getBackupKey())) return { migratedRooms: 0, uploaded: 0, failedRoomIds: [] }; // kein Schlüssel: nichts fortzusetzen, kein Fehler
    return migrateRoomsResumable(store, this.backupApi, roomIds, fetchRoomEvents, () => Date.now());
  }

  async backupStatus(roomIds: readonly string[]): Promise<BackupStatus> {
    const store = this.store();
    const backupKey = await store.getBackupKey();
    if (!backupKey) return { hasBackupKey: false, pendingRoomIds: [], lastDoneAt: undefined };
    const progress = await readBackupProgress(store);
    const doneIds = new Set(progress.map((p) => p.roomId));
    const pendingRoomIds = roomIds.filter((id) => !doneIds.has(id));
    const lastDoneAt = progress.length > 0 ? Math.max(...progress.map((p) => p.doneAt)) : undefined;
    return { hasBackupKey: true, pendingRoomIds, lastDoneAt };
  }

  async backupRecord(roomId: string, eventId: string, record: BackupRecordPlaintext): Promise<void> {
    const store = this.store();
    const backupKey = await store.getBackupKey();
    if (!backupKey) return; // Vertrag: kein Sicherungsschlüssel eingerichtet, kein Fehler (3.1 gilt dann nicht)
    const ciphertext = await encryptBackupRecord(backupKey, record);
    await this.backupApi.putRecord(roomId, eventId, ciphertext);
  }

  async readBackup(roomId: string, opts?: { beforeSeq?: number; limit?: number }): Promise<OpenedBackupPage> {
    const backupKey = await this.store().getBackupKey();
    if (!backupKey) return { records: [], errors: [], hasMore: false, nextBeforeSeq: undefined };
    return readRoomBackupPage(this.backupApi, backupKey, roomId, opts);
  }

  async rewrapForPasswordChange(oldPassword: string, newPassword: string): Promise<{ salt: string; wrapped: string; kdf_m: number; kdf_t: number; kdf_p: number } | undefined> {
    const store = this.store();
    let backupKey = await store.getBackupKey();
    if (!backupKey) {
      // Vertrag Abschnitt 3.4 Schritt 1 (sinngemäß): ohne lokalen Schlüssel zuerst die vorhandene Einpackung
      // mit dem ALTEN Passwort öffnen. Scheitert das (404/410/falsches Passwort), gibt es nichts neu
      // einzupacken — der Aufrufer ändert dann nur das Passwort (Vertrag: kein Blocker).
      let wrap;
      try {
        wrap = await this.backupApi.getWrap("password");
      } catch {
        return undefined;
      }
      if (!wrap) return undefined;
      try {
        backupKey = await unwrapWithPassword(oldPassword, { kind: "password", salt: wrap.salt ? fromBase64Url(wrap.salt) : undefined, wrapped: fromBase64Url(wrap.wrapped), kdfM: wrap.kdf_m, kdfT: wrap.kdf_t, kdfP: wrap.kdf_p });
      } catch {
        return undefined;
      }
    }
    const salt = generateSalt();
    const newWrap = await wrapWithPassword(newPassword, salt, backupKey);
    return {
      salt: toBase64Url(newWrap.salt!),
      wrapped: toBase64Url(newWrap.wrapped),
      kdf_m: newWrap.kdfM!,
      kdf_t: newWrap.kdfT!,
      kdf_p: newWrap.kdfP!,
    };
  }

  async createRecoveryKey(currentPassword: string): Promise<string> {
    const backupKey = await this.store().getBackupKey();
    if (!backupKey) throw new E2EError("storage", "Dieses Gerät hat (noch) keinen Sicherungsschlüssel.");
    const recoveryKey = generateRecoveryKey();
    const wrap = await wrapWithRecoveryKey(recoveryKey, backupKey);
    // Vertrag 5f: "Ersetzt die vorhandene Einpackung dieser Art vollständig" — KEIN create_only (anders
    // als beim allerersten password-Einpacken in ensureBackupKey, Abschnitt 3.4 Schritt 2): hier erzeugt
    // der Nutzer BEWUSST einen neuen Wiederherstellungsschlüssel, ein vorhandener soll ersetzt werden.
    // Befund C3: currentPassword wirft WrongCurrentPasswordError bei Falscheingabe, unverändert durch.
    await this.backupApi.putWrap({ kind: "recovery", wrapped: toBase64Url(wrap.wrapped), createOnly: false, currentPassword });
    return formatRecoveryKey(recoveryKey);
  }

  async deleteRecoveryKey(currentPassword: string): Promise<void> {
    await this.backupApi.deleteRecoveryWrap(currentPassword);
  }

  async hasRecoveryKey(): Promise<{ has: boolean; updatedAt?: string }> {
    let wrap: ServerBackupWrap | undefined;
    try {
      wrap = await this.backupApi.getWrap("recovery");
    } catch (e) {
      // wrap_stale (410) gilt nur für kind=password (Vertrag 5e) — bei recovery kann das nicht auftreten;
      // ein anderer Fehler (Netzwerk) heißt hier vorsichtshalber "nicht vorhanden", kein Absturz der Statusanzeige.
      if (e instanceof BackupWrapStaleError) throw e;
      return { has: false };
    }
    return wrap ? { has: true, updatedAt: wrap.updated_at } : { has: false };
  }

  async restoreFromBackup(secret: { password: string } | { recoveryKey: string }): Promise<void> {
    const kind: "password" | "recovery" = "recoveryKey" in secret ? "recovery" : "password";
    const wrap = await this.backupApi.getWrap(kind); // wirft BackupWrapStaleError unverändert durch (4c), undefined bei 404
    if (!wrap) throw new E2EError("storage", `Keine ${kind === "password" ? "Passwort-" : "Wiederherstellungs-"}Einpackung für dieses Konto vorhanden.`);
    const backupWrap: BackupWrap = { kind, salt: wrap.salt ? fromBase64Url(wrap.salt) : undefined, wrapped: fromBase64Url(wrap.wrapped), kdfM: wrap.kdf_m, kdfT: wrap.kdf_t, kdfP: wrap.kdf_p };
    // Vertrag 4c ("Kennst du dein ALTES Passwort noch?"): Dieselbe Methode mit `{password: <altes Passwort>}`
    // erneut aufgerufen öffnet genauso die (weiterhin vorhandene) alte Einpackung — kein dritter Zweig nötig.
    const backupKey = "recoveryKey" in secret ? await unwrapWithRecoveryKey(parseRecoveryKey(secret.recoveryKey), backupWrap) : await unwrapWithPassword(secret.password, backupWrap);
    // Vertrag: "Ein vorhandener Sicherungsschlüssel wird nie durch einen neuen ersetzt" (Abschnitt 2) —
    // dasselbe gilt sinngemäß hier: hat dieses Gerät schon einen (z. B. zweiter Aufruf), einfach überschreiben
    // ist unbedenklich, weil es derselbe Kontoschlüssel ist (eine Einpackung öffnet immer denselben Wert).
    await this.store().putBackupKey(backupKey);
  }

  /** Liefert den 32-Byte-Ed25519-Seed des Kontoschlüssels (für `sealAccountKey`, Vertrag Abschnitt 3:
   * "Klartext = … 32-Byte-Ed25519-Seed … nicht die 64-Byte-Form"). Der lokal gespeicherte Schlüssel kann
   * je nach erzeugender Umgebung 32 Byte (roher Seed, z. B. `@noble/curves`-Signaturpfad) oder eine
   * längere PKCS8-Hülle sein (WebCrypto-Signaturpfad, in diesem Repo 48 Byte, siehe Bericht Teil A) — der
   * Seed steht in JEDEM Fall in den LETZTEN 32 Byte (PKCS8 hat den Seed als letztes Feld; ein roher
   * 32-Byte-Seed ist trivial "die letzten 32 Byte von sich selbst"). */
  private async accountSeed(): Promise<Uint8Array> {
    const accountKeyBytes = await this.store().getSecret("account");
    if (!accountKeyBytes) throw new E2EError("storage", "Dieses Gerät hat keinen Kontoschlüssel.");
    if (accountKeyBytes.length < 32) throw new E2EError("storage", `Kontoschlüssel ist zu kurz (${accountKeyBytes.length} Byte), kein gültiger Ed25519-Schlüssel.`);
    return accountKeyBytes.slice(accountKeyBytes.length - 32);
  }
}

export function createE2E(api: { fetch: typeof fetch }): E2E {
  return new E2EImpl(createE2EApi(api.fetch), createBackupApi(api.fetch));
}

/** NUR für group.test.ts ("veraltete Epoche"): wie `createE2E`, aber mit Zugriff auf
 * `rotateOwnLeafForTests` (kein Teil des `E2E`-Interface, siehe dort). */
export function createE2EForTests(api: { fetch: typeof fetch }): E2E & { rotateOwnLeafForTests(roomId: string): Promise<void> } {
  return new E2EImpl(createE2EApi(api.fetch), createBackupApi(api.fetch));
}
