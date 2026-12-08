// Mitgliederwechsel in verschlüsselten privaten Räumen (M2 Scheibe 3, Vertrag
// docs/entwicklung/m2-s3-vertrag.md Abschnitt 2–4): Gruppe lokal gründen (ohne Commit, Abschnitt 4),
// Mitglieder hinzufügen/entfernen (Abschnitt 2, Add-/Remove-Commit), Quittung für eine Entfernung
// (`acks_member_seq`, Abschnitt 3). Heilen und die Mismatch-Prüfung beim Anwenden sind Teil B dieses
// Auftrags (eigene Datei/Erweiterung von group.ts) und bewusst NICHT hier.
//
// Diese Datei ergänzt group.ts um die S3-spezifischen Operationen, nutzt aber dieselben internen Helfer
// (Gruppenzustand in `secrets`, `group:<room_id>`) über die von group.ts exportierten/lokal benötigten
// Bausteine. Wie group.ts: nur dieser Ordner importiert ts-mls, der übrige Client sieht nur index.ts.

import {
  clientStateDecoder,
  clientStateEncoder,
  createCommit,
  createGroup,
  decode,
  defaultCredentialTypes,
  defaultProposalTypes,
  encode,
  isDefaultCredential,
  mlsMessageDecoder,
  mlsMessageEncoder,
  nodeTypes,
  wireformats,
  type AuthenticationService,
  type ClientState,
  type Proposal,
} from "ts-mls";
import type { E2EApi } from "./api";
import { EpochConflictError } from "./api";
import { toBase64Url } from "./base64url";
import { suite } from "./device";
import { E2EError } from "./errors";
import type { OwnKeyPackage } from "./group";
import type { DeviceStorage } from "./storage";

/** Dieselbe Ablage wie group.ts (`secrets`, `group:<room_id>`) — eigene, kleine Kopie der zwei Helfer
 * statt eines Exports aus group.ts: group.ts hält den Namen bewusst intern (Vertrag Scheibe 2: "kein
 * Zustand nach außen"); zwei Dateien im selben Ordner greifen trotzdem auf denselben IndexedDB-Schlüssel
 * zu, das ist beabsichtigt (eine Gruppe, ein Zustand, unabhängig davon, welche Datei ihn gerade ändert). */
async function loadGroupState(store: DeviceStorage, roomId: string): Promise<ClientState | undefined> {
  const bytes = await store.getSecret("group:" + roomId);
  if (!bytes) return undefined;
  const state = decode(clientStateDecoder, bytes);
  if (!state) throw new E2EError("storage", `Gruppenzustand von ${roomId} ist beschädigt.`);
  return state;
}

async function saveGroupState(store: DeviceStorage, roomId: string, state: ClientState): Promise<void> {
  await store.putSecret("group:" + roomId, encode(clientStateEncoder, state));
}

async function makeContext(authService: AuthenticationService) {
  return { cipherSuite: await suite(), authService };
}

/** Zerlegt eine Credential-Identity `"<user_id>/<device_id>"` (S1 auth.ts/Vertrag). `null`, wenn die Form
 * nicht passt (z. B. ein Testdatensatz ohne Schrägstrich) — kommt bei echten MLS-Mitgliedern dieses
 * Clients nicht vor, die Form wird beim Anlegen jedes KeyPackages erzwungen (device.ts). */
function parseIdentity(identity: Uint8Array): { userId: string; deviceId: string } | null {
  const text = new TextDecoder().decode(identity);
  const i = text.lastIndexOf("/");
  if (i <= 0 || i === text.length - 1) return null;
  return { userId: text.slice(0, i), deviceId: text.slice(i + 1) };
}

/**
 * Legt die Gruppe für `roomId` NUR LOKAL an (Vertrag Abschnitt 4: "Der Ersteller legt die Gruppe nur
 * lokal an (Epoche 0, ohne Commit an den Server); der erste Add-Commit baut auf Epoche 0 auf und legt
 * dabei die Zeile in `mls_groups` an") — anders als `ensureGroup` (S2/group.ts), das sofort einen
 * Add-Commit samt Server-Meldung erzeugt: Bei der Anlage eines privaten Raums gibt es noch kein zweites
 * Mitglied, das hinzugefügt werden könnte, also auch keinen sinnvollen ersten Commit.
 *
 * Existiert lokal schon ein Gruppenzustand für diesen Raum, tut diese Funktion nichts (Wiederholungssicherheit,
 * wie `ensureGroup`) — z. B. wenn `addMembers` selbst schon eine Gruppe über das Add-Proposal angelegt hat.
 */
export async function foundGroup(store: DeviceStorage, authService: AuthenticationService, roomId: string, own: OwnKeyPackage): Promise<void> {
  const existing = await loadGroupState(store, roomId);
  if (existing) return;
  const context = await makeContext(authService);
  const groupId = new TextEncoder().encode(roomId);
  const state = await createGroup({ context, groupId, keyPackage: own.publicPackage, privateKeyPackage: own.privatePackage });
  await saveGroupState(store, roomId, state);
}

/** Alle Leafs der lokalen Gruppe, deren Credential-Identity (`"<user_id>/<device_id>"`) zu `userIds`
 * gehört — als MLS-`LeafIndex`-Zahl (`nodeIndex / 2`, RatchetTree-Array-Indizes sind NodeIndex, ein Leaf
 * steht immer an einer geraden Position, Abschnitt 2: "Remove-Proposals für alle Leaf-Indizes, deren
 * Credential-Identity … zu diesen Konten gehört"). Gebraucht von `removeMembers` UND von Teil B
 * (Mismatch-Prüfung: "an dieser seq entfernte Konto mit keinem Leaf mehr in der Gruppe"). */
function leafIndicesForUsers(state: ClientState, userIds: ReadonlySet<string>): number[] {
  return leafIndicesMatching(state, (parsed) => userIds.has(parsed.userId));
}

/** Wie `leafIndicesForUsers`, aber auf Geräte-Ebene (M2 S6 Vertrag Abschnitt 5: "kein Blatt gehört zu
 * einem Gerät, das nicht in der Liste steht") — `deviceIds` sind volle `"<user_id>/<device_id>"`-Paare,
 * nicht nur `device_id` (dieselbe `device_id` könnte theoretisch bei zwei Konten vorkommen; die Identity
 * macht sie eindeutig). */
function leafIndicesForDevices(state: ClientState, devices: ReadonlySet<string>): number[] {
  return leafIndicesMatching(state, (parsed) => devices.has(`${parsed.userId}/${parsed.deviceId}`));
}

function leafIndicesMatching(state: ClientState, matches: (parsed: { userId: string; deviceId: string }) => boolean): number[] {
  const out: number[] = [];
  for (let nodeIndex = 0; nodeIndex < state.ratchetTree.length; nodeIndex += 2) {
    const node = state.ratchetTree[nodeIndex];
    if (node?.nodeType !== nodeTypes.leaf) continue;
    const credential = node.leaf.credential;
    if (!isDefaultCredential(credential) || credential.credentialType !== defaultCredentialTypes.basic) continue;
    const parsed = parseIdentity(credential.identity);
    if (parsed && matches(parsed)) out.push(nodeIndex / 2);
  }
  return out;
}

/** Ergebnis von `addMembers` (Vertrag Abschnitt 2): welche Konten wirklich per Commit hinzugefügt wurden
 * und welche übersprungen wurden, weil `claimForUser` kein einziges KeyPackage liefern konnte (Abschnitt 4:
 * "Hat das neue Mitglied kein Gerät, bleibt es in room_members, aber nicht in der MLS-Gruppe"). Ein
 * übersprungenes Konto ist kein Fehler dieser Funktion — der Aufrufer zeigt es laut Vertrag als eigenen
 * Hinweis an ("Du kannst diesen Raum noch nicht lesen (kein Gerät)"). */
export interface AddMembersResult {
  added: string[];
  skipped: string[];
}

/**
 * Fügt `userIds` der lokalen MLS-Gruppe von `roomId` per EINEM Commit hinzu (Vertrag Abschnitt 2: "Das
 * Gerät des Besitzers … erzeugt direkt danach lokal den passenden Commit … fügt beim Hinzufügen
 * KeyPackage-Claim und Welcome bei, wie bei der Gruppenanlage einer DM"). `claimForUser` holt die
 * KeyPackages je Gerät eines Kontos (vom Aufrufer, der die Geräteliste geprüft claimt — `E2EImpl.claimKeyPackages`
 * in index.ts, dieselbe Validierung wie bei `ensureGroup`/S2); liefert sie leer, wird das Konto übersprungen
 * (Abschnitt 4: "kein KeyPackage zu claimen"), kein Fehler.
 *
 * Bei `409 epoch_conflict` holt `catchUp` (vom Aufrufer, kennt die Ereigniskette) die fehlenden Commits
 * nach; ist die Änderung danach schon vollständig drin (ein anderes Gerät war schneller mit demselben oder
 * einem überlappenden Add), ist diese Funktion fertig, ohne einen zweiten Commit zu versuchen (Vertrag
 * Abschnitt 2: "Heilen … prüft danach erneut, ob die Änderung jetzt schon drin ist … kein zweiter Versuch").
 * Andernfalls genau ein weiterer Versuch mit den dann noch fehlenden Mitgliedern.
 */
export async function addMembers(
  store: DeviceStorage,
  api: E2EApi,
  authService: AuthenticationService,
  roomId: string,
  userIds: string[],
  claimForUser: (userId: string) => Promise<{ deviceId: string; keyPackage: Uint8Array }[]>,
  catchUp: () => Promise<void>,
): Promise<AddMembersResult> {
  let remaining = userIds;
  // Höchstens zwei Versuche (Vertrag: "ein Verlierer … kein zweiter Versuch" — hier: kein DRITTER Commit-
  // Versuch; der zweite darf nach catchUp aber durchaus nichts mehr zu tun haben, siehe unten).
  for (let attemptNo = 0; attemptNo < 2; attemptNo++) {
    const state = await loadGroupState(store, roomId);
    if (!state) throw new E2EError("storage", `Keine lokale Gruppe für ${roomId} (foundGroup/ensureGroup zuerst).`);

    const alreadyIn = new Set(await groupMemberUserIds(store, roomId));
    const toAdd = remaining.filter((u) => !alreadyIn.has(u)); // vom Gewinner eines Wettlaufs ggf. schon hinzugefügt
    const added: string[] = [];
    const skipped: string[] = [];
    const extraProposals: Proposal[] = [];
    const deviceIds: string[] = [];
    for (const userId of toAdd) {
      const peerKeyPackages = await claimForUser(userId);
      if (peerKeyPackages.length === 0) {
        skipped.push(userId);
        continue;
      }
      for (const peer of peerKeyPackages) {
        const decoded = decode(mlsMessageDecoder, peer.keyPackage);
        if (!decoded || decoded.wireformat !== wireformats.mls_key_package) {
          throw new E2EError("key_mismatch", `KeyPackage von Gerät ${peer.deviceId} ist nicht lesbar.`);
        }
        deviceIds.push(peer.deviceId);
        extraProposals.push({ proposalType: defaultProposalTypes.add, add: { keyPackage: decoded.keyPackage } });
      }
      added.push(userId);
    }
    if (added.length === 0) return { added, skipped }; // nichts mehr zu tun (ggf. schon alles vom Gewinner erledigt)

    const context = await makeContext(authService);
    const { newState, commit, welcome } = await createCommit({ context, state, extraProposals, ratchetTreeExtension: true });
    if (!welcome) throw new E2EError("server", "createCommit hat kein Welcome erzeugt (Add-Proposal fehlt?).");
    const welcomeWire = toBase64Url(encode(mlsMessageEncoder, welcome));
    const welcomesOut = deviceIds.map((deviceId) => ({ device_id: deviceId, welcome: welcomeWire }));

    try {
      await api.sendMLSCommit(roomId, { epoch: Number(state.groupContext.epoch), commit: toBase64Url(encode(mlsMessageEncoder, commit)), welcomes: welcomesOut });
    } catch (e) {
      if (e instanceof EpochConflictError) {
        await catchUp();
        remaining = toAdd; // skipped-Konten im nächsten Versuch nicht erneut claimen, nur noch nicht geschaffte Adds
        continue;
      }
      throw e;
    }
    await saveGroupState(store, roomId, newState);
    return { added, skipped };
  }
  // Nach dem zweiten Versuch: bereits drin (vom Gewinner) oder weiterhin ohne Gerät — in beiden Fällen
  // kein Fehler, nur eine leere added-Liste für das, was schon erledigt war.
  const alreadyIn = new Set(await groupMemberUserIds(store, roomId));
  return { added: remaining.filter((u) => alreadyIn.has(u)), skipped: remaining.filter((u) => !alreadyIn.has(u)) };
}

/** Ein Wunsch nach GEZIELTEN Geräten eines Kontos (M2 S6 Vertrag Abschnitt 5), anders als `addMembers`
 * (das immer ALLE Geräte eines Kontos claimt): für das Nachziehen einzelner neuer/anderer eigener Geräte,
 * ohne das ganze Konto neu zu claimen. */
export interface DeviceAddRequest {
  userId: string;
  deviceIds: string[];
}

/** Ergebnis von `addDevices`: volle Identitäten (`"<user_id>/<device_id>"`) der tatsächlich per Commit
 * hinzugefügten bzw. nicht geclaimten Geräte (Vertrag Abschnitt 5/2g: "unbekannte/widerrufene in missing"). */
export interface AddDevicesResult {
  added: string[];
  skipped: string[];
}

/**
 * Wie `addMembers`, aber auf GERÄTE-Ebene (M2 S6 Vertrag Abschnitt 5): fügt genau die in `requests`
 * genannten Geräte (nicht zwangsläufig alle Geräte des jeweiligen Kontos) per EINEM Commit hinzu.
 * `claimForDevices(userId, deviceIds)` claimt gezielt (Endpunkt 2g, `E2EImpl.claimKeyPackages` mit
 * `deviceIds`); liefert sie für ein Gerät nichts, bleibt es `skipped` (widerrufen/unbekannt geworden,
 * kein Fehler — derselbe Umgang wie bei einem Konto ohne Gerät in `addMembers`).
 *
 * Schon in der Gruppe stehende Geräte (volle Identität) werden vor dem Claim herausgefiltert (Gewinner
 * eines Wettlaufs); bleibt danach nichts zu tun, wird nicht committet. Bei `409 epoch_conflict`: wie
 * `addMembers`, `catchUp` und genau ein weiterer Versuch mit den dann noch fehlenden Geräten.
 */
export async function addDevices(
  store: DeviceStorage,
  api: E2EApi,
  authService: AuthenticationService,
  roomId: string,
  requests: readonly DeviceAddRequest[],
  claimForDevices: (userId: string, deviceIds: string[]) => Promise<{ deviceId: string; keyPackage: Uint8Array }[]>,
  catchUp: () => Promise<void>,
): Promise<AddDevicesResult> {
  let remaining: DeviceAddRequest[] = requests.filter((r) => r.deviceIds.length > 0);
  for (let attemptNo = 0; attemptNo < 2; attemptNo++) {
    if (remaining.length === 0) break;
    const state = await loadGroupState(store, roomId);
    if (!state) throw new E2EError("storage", `Keine lokale Gruppe für ${roomId} (foundGroup/ensureGroup zuerst).`);

    const alreadyIn = new Set((await groupMemberDevices(store, roomId)).map((d) => `${d.userId}/${d.deviceId}`));
    const toClaim = remaining.map((r) => ({ userId: r.userId, deviceIds: r.deviceIds.filter((d) => !alreadyIn.has(`${r.userId}/${d}`)) })).filter((r) => r.deviceIds.length > 0);
    const added: string[] = [];
    const skipped: string[] = [];
    const extraProposals: Proposal[] = [];
    const welcomeDeviceIds: string[] = [];
    for (const req of toClaim) {
      const keyPackages = await claimForDevices(req.userId, req.deviceIds);
      const claimedDeviceIds = new Set(keyPackages.map((k) => k.deviceId));
      for (const deviceId of req.deviceIds) if (!claimedDeviceIds.has(deviceId)) skipped.push(`${req.userId}/${deviceId}`);
      for (const kp of keyPackages) {
        const decoded = decode(mlsMessageDecoder, kp.keyPackage);
        if (!decoded || decoded.wireformat !== wireformats.mls_key_package) {
          throw new E2EError("key_mismatch", `KeyPackage von Gerät ${kp.deviceId} ist nicht lesbar.`);
        }
        welcomeDeviceIds.push(kp.deviceId);
        extraProposals.push({ proposalType: defaultProposalTypes.add, add: { keyPackage: decoded.keyPackage } });
        added.push(`${req.userId}/${kp.deviceId}`);
      }
    }
    if (added.length === 0) return { added, skipped };

    const context = await makeContext(authService);
    const { newState, commit, welcome } = await createCommit({ context, state, extraProposals, ratchetTreeExtension: true });
    if (!welcome) throw new E2EError("server", "createCommit hat kein Welcome erzeugt (Add-Proposal fehlt?).");
    const welcomeWire = toBase64Url(encode(mlsMessageEncoder, welcome));
    const welcomesOut = welcomeDeviceIds.map((deviceId) => ({ device_id: deviceId, welcome: welcomeWire }));

    try {
      await api.sendMLSCommit(roomId, { epoch: Number(state.groupContext.epoch), commit: toBase64Url(encode(mlsMessageEncoder, commit)), welcomes: welcomesOut });
    } catch (e) {
      if (e instanceof EpochConflictError) {
        await catchUp();
        remaining = toClaim;
        continue;
      }
      throw e;
    }
    await saveGroupState(store, roomId, newState);
    return { added, skipped };
  }
  const alreadyIn = new Set((await groupMemberDevices(store, roomId)).map((d) => `${d.userId}/${d.deviceId}`));
  const flatRemaining = remaining.flatMap((r) => r.deviceIds.map((d) => `${r.userId}/${d}`));
  return { added: flatRemaining.filter((id) => alreadyIn.has(id)), skipped: flatRemaining.filter((id) => !alreadyIn.has(id)) };
}

/** Konten, die laut der lokalen MLS-Gruppe aktuell Mitglied sind (Vertrag Abschnitt 2: Grundlage für
 * Heilen/Anzeige — hier als eigenständige Abfrage, Teil B nutzt sie für den Soll-Ist-Vergleich). Ein Konto
 * mit mehreren Geräten in der Gruppe steht nur einmal in der Rückgabe; Leafs mit einer nicht lesbaren
 * Identity werden übersprungen (kommt bei Mitgliedern dieses Clients nicht vor, siehe `parseIdentity`). */
export async function groupMemberUserIds(store: DeviceStorage, roomId: string): Promise<string[]> {
  const devices = await groupMemberDevices(store, roomId);
  return [...new Set(devices.map((d) => d.userId))];
}

/** Ein Blatt der lokalen MLS-Gruppe, aufgeschlüsselt nach Konto und Gerät (M2 S6 Vertrag Abschnitt 5:
 * "Jedes nicht widerrufene Gerät aus der geprüften Geräteliste jedes Mitglieds ist ein Blatt"). Grundlage
 * des Geräte-Ebene-Soll-Ist-Vergleichs in `heal.ts`. */
export interface MemberDevice {
  userId: string;
  deviceId: string;
}

/** Alle Blätter der lokalen MLS-Gruppe von `roomId`, als `{userId, deviceId}` (Vertrag Abschnitt 5). Leafs
 * mit einer nicht lesbaren Identity werden übersprungen (siehe `groupMemberUserIds`). */
export async function groupMemberDevices(store: DeviceStorage, roomId: string): Promise<MemberDevice[]> {
  const state = await loadGroupState(store, roomId);
  if (!state) return [];
  const out: MemberDevice[] = [];
  for (let nodeIndex = 0; nodeIndex < state.ratchetTree.length; nodeIndex += 2) {
    const node = state.ratchetTree[nodeIndex];
    if (node?.nodeType !== nodeTypes.leaf) continue;
    const credential = node.leaf.credential;
    if (!isDefaultCredential(credential) || credential.credentialType !== defaultCredentialTypes.basic) continue;
    const parsed = parseIdentity(credential.identity);
    if (parsed) out.push(parsed);
  }
  return out;
}

/**
 * Entfernt alle Leafs von `userIds` aus der lokalen MLS-Gruppe von `roomId` per EINEM Commit (Vertrag
 * Abschnitt 2/3: "Remove-Proposals für alle Leaf-Indizes, deren Credential-Identity … zu diesen Konten
 * gehört"). `acksMemberSeq` ist die `seq` des aufgelösten `room.member.v1`-Ereignisses (Abschnitt 3: "die
 * höchste", wenn mehrere Konten in einem Commit entfernt werden — das zu bilden ist Sache des Aufrufers,
 * diese Funktion nimmt den fertigen Wert).
 *
 * Kein Leaf gefunden (alle Konten schon draußen, z. B. vom Gewinner eines Wettlaufs): kein Commit, kein
 * Fehler — `removed: []`. Bei `409 epoch_conflict` wie `addMembers`: `catchUp`, danach prüfen, ob noch
 * etwas zu entfernen ist, höchstens ein zweiter Versuch.
 */
export async function removeMembers(
  store: DeviceStorage,
  api: E2EApi,
  authService: AuthenticationService,
  roomId: string,
  userIds: string[],
  acksMemberSeq: number,
  catchUp: () => Promise<void>,
): Promise<{ removed: string[] }> {
  const userIdSet = new Set(userIds);
  for (let attemptNo = 0; attemptNo < 2; attemptNo++) {
    const state = await loadGroupState(store, roomId);
    if (!state) throw new E2EError("storage", `Keine lokale Gruppe für ${roomId} (foundGroup/ensureGroup zuerst).`);

    const leafIndices = leafIndicesForUsers(state, userIdSet);
    if (leafIndices.length === 0) return { removed: [] }; // schon draußen (Gewinner eines Wettlaufs) oder nie Mitglied

    const extraProposals: Proposal[] = leafIndices.map((removed) => ({ proposalType: defaultProposalTypes.remove, remove: { removed } }));
    const context = await makeContext(authService);
    const { newState, commit } = await createCommit({ context, state, extraProposals });

    try {
      await api.sendMLSCommit(roomId, {
        epoch: Number(state.groupContext.epoch),
        commit: toBase64Url(encode(mlsMessageEncoder, commit)),
        welcomes: [],
        acks_member_seq: acksMemberSeq,
      });
    } catch (e) {
      if (e instanceof EpochConflictError) {
        await catchUp();
        continue; // höchstens ein zweiter Versuch; die Schleifenbedingung prüft leafIndices erneut
      }
      throw e;
    }
    await saveGroupState(store, roomId, newState);
    const stillInAfter = new Set(await groupMemberUserIds(store, roomId));
    return { removed: userIds.filter((u) => !stillInAfter.has(u)) };
  }
  // Nach dem zweiten Versuch (weiterhin 409): Soll-Ist-Vergleich anhand des dann aktuellen Zustands, kein
  // dritter Commit-Versuch (Vertrag: "kein zweiter Versuch" bei einem Verlierer).
  const stillIn = new Set(await groupMemberUserIds(store, roomId));
  return { removed: userIds.filter((u) => !stillIn.has(u)) };
}

/**
 * Entfernt genau die in `deviceIds` genannten Geräte (volle Identität `"<user_id>/<device_id>"`) aus der
 * lokalen MLS-Gruppe von `roomId` per EINEM Commit — anders als `removeMembers` OHNE `acks_member_seq`
 * (M2 S6 Vertrag Abschnitt 5: "bei reinem Geräte-Widerruf ohne acks", weil es sich um ein widerrufenes
 * GERÄT handelt, nicht um ein aus `room.member.v1` entferntes KONTO, das Abschnitt 3 meint). Sonst
 * dasselbe Verhalten wie `removeMembers`: kein Leaf gefunden → kein Commit; bei `409 epoch_conflict`
 * `catchUp` und genau ein weiterer Versuch.
 */
export async function removeDevices(
  store: DeviceStorage,
  api: E2EApi,
  authService: AuthenticationService,
  roomId: string,
  deviceIds: readonly string[],
  catchUp: () => Promise<void>,
): Promise<{ removed: string[] }> {
  const deviceIdSet = new Set(deviceIds);
  for (let attemptNo = 0; attemptNo < 2; attemptNo++) {
    const state = await loadGroupState(store, roomId);
    if (!state) throw new E2EError("storage", `Keine lokale Gruppe für ${roomId} (foundGroup/ensureGroup zuerst).`);

    const leafIndices = leafIndicesForDevices(state, deviceIdSet);
    if (leafIndices.length === 0) return { removed: [] };

    const extraProposals: Proposal[] = leafIndices.map((removed) => ({ proposalType: defaultProposalTypes.remove, remove: { removed } }));
    const context = await makeContext(authService);
    const { newState, commit } = await createCommit({ context, state, extraProposals });

    try {
      await api.sendMLSCommit(roomId, { epoch: Number(state.groupContext.epoch), commit: toBase64Url(encode(mlsMessageEncoder, commit)), welcomes: [] });
    } catch (e) {
      if (e instanceof EpochConflictError) {
        await catchUp();
        continue;
      }
      throw e;
    }
    await saveGroupState(store, roomId, newState);
    const stillInAfter = new Set((await groupMemberDevices(store, roomId)).map((d) => `${d.userId}/${d.deviceId}`));
    return { removed: deviceIds.filter((id) => !stillInAfter.has(id)) };
  }
  const stillIn = new Set((await groupMemberDevices(store, roomId)).map((d) => `${d.userId}/${d.deviceId}`));
  return { removed: deviceIds.filter((id) => !stillIn.has(id)) };
}
