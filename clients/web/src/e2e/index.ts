// Client-Schnittstelle `E2E`/`createE2E` nach dem Vertrag M2 Scheibe 1 (Abschnitt „Client-Schnittstelle“).
// Der übrige Client importiert NUR dieses Modul (und die hier exportierten Typen), nie `ts-mls` direkt.

import { decode, encode, keyPackageEncoder, makeKeyPackageRef, mlsMessageDecoder, privateKeyPackageEncoder, wireformats, type KeyPackage, type SignatureKeyPair } from "ts-mls";
import { createE2EApi, type E2EApi } from "./api";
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
  addMembers as membersAddMembers,
  foundGroup as membersFoundGroup,
  groupMemberUserIds as membersGroupMemberUserIds,
  removeMembers as membersRemoveMembers,
} from "./members";
import { DeviceStorage } from "./storage";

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
  /** Öffnet bzw. legt den Gerätespeicher an. Beim ersten Mal: Geräte-, ggf. Kontoschlüssel, Registrierung (1),
   *  erste Geräteliste (5), 25 KeyPackages + 1 Last-Resort (2). Idempotent. */
  init(opts: { userId: string; displayName: string }): Promise<{ deviceId: DeviceId; isNewDevice: boolean }>;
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
   * Commits — der Aufrufer entscheidet, WANN er `healRoom` ruft (hier nur das WAS). */
  healRoom(roomId: string, memberEvents: readonly MemberEvent[], catchUp: () => Promise<void>): Promise<HealResult>;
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
  private userId = "";
  private deviceId = "";

  constructor(private api: E2EApi) {}

  private store(): DeviceStorage {
    if (!this.storage) throw new E2EError("storage", "init() wurde nicht aufgerufen.");
    return this.storage;
  }

  async init(opts: { userId: string; displayName: string }): Promise<{ deviceId: DeviceId; isNewDevice: boolean }> {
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
      return { deviceId: existingDeviceId, isNewDevice: false };
    }

    // Neues Gerät: Geräteschlüssel, device_id, ggf. Kontoschlüssel (dieses Gerät erzeugt ihn nur, wenn das
    // Konto noch keinen hat — in S1 hat ohnehin nur das erste Gerät eines Kontos den privaten Kontoschlüssel).
    const deviceKey = await generateDeviceKey();
    const deviceIdStr = toBase64Url(randomDeviceId());
    await this.storage.putSecret("device", new Uint8Array(deviceKey.signKey));
    await this.storage.putMeta("devicePublicKey", toBase64Url(deviceKey.publicKey));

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

    // Erste Geräteliste (nur dieses eine Gerät), Version 1 (Endpunkt 5).
    const deviceInfo: DeviceInfo = { deviceId: deviceIdStr, deviceKey: deviceKey.publicKey, displayName: opts.displayName, addedAt: new Date().toISOString() };
    const canonicalBytes = deviceListCanonicalBytes({ userId: opts.userId, accountKey: accountKey.publicKey, version: 1, devices: [deviceInfo] });
    const signature = await signDeviceList(accountKey.signKey, canonicalBytes);
    await this.api.putDeviceList({ version: 1, list: toBase64Url(canonicalBytes), signature: toBase64Url(signature) });
    await this.storage.putMeta<SeenMeta>("seen:" + opts.userId, { accountKey: toBase64Url(accountKey.publicKey), maxVersion: 1 });

    // KeyPackages + Last-Resort (Endpunkt 2). identity = "<user_id>/<device_id>" (Auth-Regel, auth.ts).
    await this.generateAndUpload(deviceKey, INITIAL_KEY_PACKAGES);

    return { deviceId: deviceIdStr, isNewDevice: true };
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
    // Gegen die geprüfte Geräteliste validieren (Vertrag: „prüft jedes gegen die Geräteliste“, Grundlage für S2).
    const list = await this.fetchDeviceList(userId);
    const res = await this.api.claimKeyPackages(userId);
    const out: { deviceId: DeviceId; keyPackage: Uint8Array; lastResort: boolean }[] = [];
    for (const item of res.key_packages) {
      const device = list.devices.find((d) => d.deviceId === item.device_id);
      if (!device) throw new E2EError("unknown_device", `Gerät ${item.device_id} steht nicht in der geprüften Geräteliste.`);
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

    const result = await groupEnsureGroup(
      store,
      this.api,
      this.authService(),
      roomId,
      { publicPackage: own.publicPackage, privatePackage: own.privatePackage },
      peerKeyPackages.map((p) => ({ deviceId: p.deviceId, keyPackage: p.keyPackage })),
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
}

export function createE2E(api: { fetch: typeof fetch }): E2E {
  return new E2EImpl(createE2EApi(api.fetch));
}

/** NUR für group.test.ts ("veraltete Epoche"): wie `createE2E`, aber mit Zugriff auf
 * `rotateOwnLeafForTests` (kein Teil des `E2E`-Interface, siehe dort). */
export function createE2EForTests(api: { fetch: typeof fetch }): E2E & { rotateOwnLeafForTests(roomId: string): Promise<void> } {
  return new E2EImpl(createE2EApi(api.fetch));
}
