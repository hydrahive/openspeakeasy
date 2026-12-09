// M2 Scheibe 2 Teil 2: bindet die Krypto-Schicht (src/e2e/) an die normale Ereigniskette eines Raums,
// ohne React — reine Logik, einzeln mit Fake-E2E testbar (mlsRoom.test.ts). RoomView (Teil 2 UI) ruft
// nur createInbox/sendEncrypted auf, nie src/e2e/ direkt (Vertrag: "Nur dieser Ordner importiert ts-mls" —
// dieses Modul tut das nicht, es kennt nur das E2E-Interface).
//
// Zwei Aufgaben:
// - createInbox: Ereignisse eines mls_enabled-Raums, wie sie über die normale Ereigniskette ankommen
//   (erste Seite, ältere Seiten, live), bevor sie in die Verlaufsansicht (timeline.ts/derive) gehen:
//   mls.commit.v1 wird angewendet und verschwindet aus der Rückgabe; chat.*-Ereignisse mit enc="mls"
//   werden entschlüsselt (Vertrag Abschnitt 3/5).
// - sendEncrypted: eine Nachricht/Bearbeitung/Löschung verschlüsselt senden, inklusive 409-Nachholen
//   (Vertrag Abschnitt 1/2, Auftrag Punkt 5 der Krypto-Schicht).

import type { WireEvent } from "./api";
import { TYPE_MLS_COMMIT } from "./timeline";
import type { DecryptResult, E2E, MLSCiphertext } from "./e2e";
// WICHTIG (Bundle-Aufteilung, e2eDevice.ts lädt ./e2e dynamisch nach, Vertrag M2 S1: "ca. 25 KB gzip
// nicht im Startbundle"): `EpochConflictError`/`MembershipPendingError` kommen bewusst aus `./e2e/api`,
// `removedAccountsStillInGroup`/`MemberEvent` aus `./e2e/heal` statt aus `./e2e` (index.ts) — Letzteres
// importiert `ts-mls` direkt; ein WERT-Import von dort würde Vite zwingen, index.ts (und damit ts-mls)
// ins Startbundle zu ziehen, weil es dann sowohl statisch (hier) als auch dynamisch (e2eDevice.ts)
// gebraucht würde. Weder `./e2e/api` noch `./e2e/heal` importieren ts-mls (siehe dort).
import { EpochConflictError, MembershipPendingError } from "./e2e/api";
import { addedAccountsMissingFromGroup, removedAccountsStillInGroup, revokedDevicesStillInGroup, userIdFromUsername, usernameForRemovalSeq, type MemberEvent } from "./e2e/heal";

/** `room.member.v1` (M2 S3 Vertrag Abschnitt 2) hat in timeline.ts keine eigene Konstante — anders als
 * `mls.commit.v1` steht es nicht in den von timeline.ts verarbeiteten Nachrichtentypen, sondern wird hier
 * schon vor der Verlaufsansicht herausgefiltert (wie ein Commit, Auftrag Punkt 4: "nicht als Nachricht
 * anzeigen"). */
const TYPE_ROOM_MEMBER = "room.member.v1";

/** Eigener Fehlertyp (Vertrag Abschnitt 3, Buddy-Entscheidung "Sendesperre im Client"): `sendEncrypted`
 * wirft diesen, wenn die Gruppe nach einem Heilversuch WEITERHIN ein laut den gesehenen `room.member.v1`
 * entferntes Konto enthält — die Nachricht wird dann NICHT verschlüsselt/gesendet. Anders als
 * `EpochConflictError`/`MembershipPendingError` kein Server-Fehler, deshalb hier definiert statt in
 * `./e2e/api`. */
export class MembershipNotHealedError extends Error {
  constructor(public roomId: string) {
    super(`Raum ${roomId}: Heilen konnte ein entferntes Konto nicht aus der Gruppe entfernen, kein Senden.`);
    this.name = "MembershipNotHealedError";
  }
}

/** Minimale Teilmenge von `E2E`, die dieses Modul braucht (erleichtert Fake-Objekte in Tests: kein
 * echtes `createE2E`/`ts-mls` nötig, siehe mlsRoom.test.ts). `fetchDeviceList` ist hier bewusst NICHT aus
 * `E2E` gepickt (der echte Rückgabetyp `VerifiedDeviceList` hat mehr Felder, als `revokedDevicesIn`
 * braucht — ein Fake müsste sie trotzdem alle vortäuschen); nur `devices` zählt für die Sendesperre. */
export type MLSRoomE2E = Pick<E2E, "ensureGroup" | "encrypt" | "decrypt" | "processCommit" | "sendWithEpochRetry" | "groupMemberUserIds" | "addMembers" | "removeMembers" | "healRoom" | "groupMemberDevices"> & {
  fetchDeviceList(userId: string): Promise<{ devices: { deviceId: string }[] }>;
};

/** Eine Inbox verarbeitet Ereignisse eines einzelnen Raums streng in der Reihenfolge, in der `push`
 * aufgerufen wird — JEDER Aufruf wartet intern auf den vorigen (eine Promise-Kette), damit z. B. eine
 * live über `rt.subscribe` ankommende Nachricht nie vor einem noch laufenden `push` der ersten Seite
 * verarbeitet wird (sonst könnte `e2e.decrypt` auf eine Epoche treffen, für die der zugehörige Commit
 * noch nicht angewendet ist — Vertrag Abschnitt 2: "Commits laufen in der normalen seq-Reihenfolge"). */
export interface Inbox {
  /** Verarbeitet `events` (muss nach `seq` aufsteigend sortiert sein) und gibt die Ereignisse zurück,
   * die in den Verlauf gehören: `mls.commit.v1` ist herausgefiltert (angewendet, nicht angezeigt);
   * `chat.*` mit `enc="mls"` ist entschlüsselt (`content` ist dann das entschlüsselte JSON, oder bei
   * einem Fehler `{_e2e_failed: true}`, Vertrag Abschnitt 5); alles andere unverändert. */
  push(events: readonly WireEvent[]): Promise<WireEvent[]>;
  /** Alle über diese Inbox bisher gesehenen `room.member.v1` (Vertrag Abschnitt 3: Grundlage der
   * Sendesperre im Client in `sendEncrypted`, Auftrag Punkt 3 — `RoomView` reicht dieselbe Liste an
   * `sendEncrypted` weiter, die auch an `onMember` ging). */
  memberEvents(): readonly MemberEvent[];
}

/** Wendet EIN `mls.commit.v1`-Ereignis an. Fehler werden protokolliert, nicht geworfen (Auftrag: "Fehler
 * loggen, nicht werfen") — ein einzelnes kaputtes/schon bekanntes Commit-Ereignis darf nicht die ganze
 * restliche Seite blockieren; `e2e.processCommit` selbst überspringt ohnehin schon angewendete Commits
 * (group.ts: "eigener oder schon bekannter Commit einer vergangenen Epoche: nichts zu tun").
 *
 * M2 S3 Abschnitt 3 (Mismatch-Prüfung): Trägt der Commit `acks_member_seq`, wird NACH dem Anwenden
 * geprüft, ob das an dieser `seq` gemeldete Konto (`memberEvents`, bisher über diese Inbox gesehen)
 * wirklich mit keinem Leaf mehr in der Gruppe ist. Trifft das nicht zu, ruft diese Funktion `onMismatch`
 * mit dem betroffenen `username` — der Commit bleibt trotzdem angewendet (Vertrag: "eine Warnung, kein
 * stilles Weiterlaufen", nicht "kein Abbruch der ganzen Verarbeitung"). Ohne ein passendes
 * `room.member.v1` in `memberEvents` (noch nicht gesehen, z. B. bei einer Seite ohne das zugehörige
 * Ereignis) lässt sich die Behauptung nicht prüfen — dann KEIN Mismatch (nicht das Gegenteil annehmen). */
async function applyCommit(e2e: MLSRoomE2E, roomId: string, e: WireEvent, memberEvents: readonly MemberEvent[], onMismatch: (username: string) => void): Promise<void> {
  const commit = e.content.commit;
  if (typeof commit !== "string") {
    console.warn(`mls.commit.v1 (seq ${e.seq}) in ${roomId} ohne lesbares content.commit, übersprungen.`);
    return;
  }
  const acksMemberSeqRaw = e.content.acks_member_seq;
  const acksMemberSeq = typeof acksMemberSeqRaw === "number" ? acksMemberSeqRaw : undefined;
  try {
    await e2e.processCommit(roomId, { seq: e.seq, content: { commit, acks_member_seq: acksMemberSeq } });
  } catch (err) {
    console.warn(`mls.commit.v1 (seq ${e.seq}) in ${roomId} konnte nicht angewendet werden:`, err);
    return;
  }
  if (acksMemberSeq === undefined) return;
  const username = usernameForRemovalSeq(memberEvents, acksMemberSeq);
  if (!username) return; // das zugehörige room.member.v1 ist (noch) nicht gesehen, nicht prüfbar
  const userId = userIdFromUsername(roomId, username);
  const stillIn = await e2e.groupMemberUserIds(roomId);
  if (stillIn.includes(userId)) onMismatch(username);
}

/** Entschlüsselt EIN `chat.*`-Ereignis mit `enc="mls"`. `target` (bei edit/delete) steht schon im
 * Klartext der Hülle (`e.target`, Vertrag Abschnitt 3: "target bleibt im Klartext der Hülle") und bleibt
 * dort unverändert — nur `content` wird ersetzt: bei Erfolg durch das entschlüsselte JSON (muss ein
 * Objekt sein, sonst wie ein Fehler behandelt), bei `{ok:false}` durch `{_e2e_failed: true}` (Vertrag
 * Abschnitt 5: sichtbarer Platzhalter, nicht verwerfen — das Ereignis bleibt an seiner `seq` in der
 * Rückgabe, timeline.ts liest `decryptFailed` daraus). */
async function decryptEvent(e2e: MLSRoomE2E, roomId: string, e: WireEvent): Promise<WireEvent> {
  const ciphertext = e.content.ciphertext;
  if (typeof ciphertext !== "string") return { ...e, content: { _e2e_failed: true } };
  let result: DecryptResult;
  try {
    result = await e2e.decrypt(roomId, { ciphertext } satisfies MLSCiphertext);
  } catch (err) {
    console.warn(`Entschlüsseln von ${e.event_id} (seq ${e.seq}) in ${roomId} fehlgeschlagen:`, err);
    return { ...e, content: { _e2e_failed: true } };
  }
  if (!result.ok) return { ...e, content: { _e2e_failed: true } };
  let parsed: unknown;
  try {
    parsed = JSON.parse(new TextDecoder().decode(result.plaintext));
  } catch {
    return { ...e, content: { _e2e_failed: true } };
  }
  if (typeof parsed !== "object" || parsed === null || Array.isArray(parsed)) return { ...e, content: { _e2e_failed: true } };
  return { ...e, content: parsed as Record<string, unknown> };
}

/** Optionen von `createInbox` (M2 S3 Auftrag Punkt 4): `onMember` bekommt JEDES `room.member.v1`, bevor
 * es aus der Rückgabe herausgefiltert wird (für Heilen und Anzeige — die Oberfläche kann z. B. "X wurde
 * hinzugefügt" zeigen, ohne dass es als Chat-Nachricht erscheint); `onMismatch` bei einer falschen
 * `acks_member_seq`-Behauptung (Abschnitt 3). Beide optional: mlsRoom.test.ts/ältere Aufrufer brauchen sie
 * nicht. */
export interface InboxOptions {
  /** `sender` ist die Kennung (`@name:server`), die das `room.member.v1` geschrieben hat (Backend
   * `appendMemberEventTx`: der Handelnde) — bei `change: "removed"` und `sender` gleich dem betroffenen
   * Konto war es ein Austritt (`POST …/leave`, Vertrag Abschnitt 5), sonst eine Entfernung durch den
   * Besitzer; die Oberfläche unterscheidet danach den Systemtext (Auftrag Punkt 4). */
  onMember?: (ev: MemberEvent, sender: string) => void;
  onMismatch?: (username: string) => void;
}

/** Baut eine Inbox für `roomId`. Keine eigene Zustandshaltung über `e2e`/IndexedDB hinaus — ruft bei
 * jedem `push` genau einmal pro Ereignis `processCommit`/`decrypt` auf, in `seq`-Reihenfolge. Hält
 * intern NUR die gesehenen `room.member.v1` (für die Mismatch-Prüfung in `applyCommit`, Abschnitt 3) —
 * das ist Beobachtungszustand dieser einen Inbox-Instanz, keine eigene IndexedDB-Ablage (die hat `heal.ts`/
 * `members.ts` über die Gruppe selbst). */
export function createInbox(e2e: MLSRoomE2E, roomId: string, opts: InboxOptions = {}): Inbox {
  let chain: Promise<void> = Promise.resolve();
  const memberEvents: MemberEvent[] = [];
  return {
    push(events: readonly WireEvent[]): Promise<WireEvent[]> {
      const run = chain.then(async () => {
        const out: WireEvent[] = [];
        for (const e of events) {
          if (e.type === TYPE_MLS_COMMIT) {
            await applyCommit(e2e, roomId, e, memberEvents, (username) => opts.onMismatch?.(username));
            continue;
          }
          if (e.type === TYPE_ROOM_MEMBER) {
            const username = e.content.username;
            const change = e.content.change;
            if (typeof username === "string" && (change === "added" || change === "removed")) {
              const memberEvent: MemberEvent = { seq: e.seq, username, change };
              memberEvents.push(memberEvent);
              opts.onMember?.(memberEvent, e.sender);
            }
            continue; // nie als Nachricht in der Rückgabe (Auftrag Punkt 4: "zeigt es nicht als Nachricht")
          }
          if (e.enc === "mls") {
            out.push(await decryptEvent(e2e, roomId, e));
          } else {
            out.push(e);
          }
        }
        return out;
      });
      // `chain` selbst darf nie ablehnen (sonst bricht die Kette für alle folgenden push-Aufrufe ab);
      // der tatsächliche Fehler geht trotzdem an den Aufrufer dieses einen push() zurück.
      chain = run.then(
        () => undefined,
        () => undefined,
      );
      return run;
    },
    memberEvents(): readonly MemberEvent[] {
      return memberEvents;
    },
  };
}

/** Eine zu sendende Nachricht/Bearbeitung/Löschung: `ciphertext` kommt von `e2e.encrypt`, `target` bleibt
 * Klartext der Hülle (Vertrag Abschnitt 3) und wird vom Aufrufer (`sendWire`) direkt ins WS-`content`
 * gelegt — diese Schicht kennt `target` nicht inhaltlich, nur dass es bei edit/delete dazugehört. */
export interface SendEncryptedArgs {
  e2e: MLSRoomE2E;
  roomId: string;
  /** Kennung (`@name:server`) des anderen DM-Mitglieds — für `ensureGroup`, falls die Gruppe lokal noch
   * nicht besteht. `undefined` für einen privaten Raum mit mehr als zwei Mitgliedern (M2 S3): dort gibt es
   * keinen einzelnen „Peer“, die Gruppe entsteht über `foundGroup` (Anlage) bzw. `addMembers` (erstes
   * Hinzufügen, Vertrag Abschnitt 4) statt über `ensureGroup` — `sendEncrypted` ruft `ensureGroup` dann gar
   * nicht erst auf. */
  peerUserId?: string;
  type: "chat.message.v1" | "chat.edit.v1" | "chat.delete.v1";
  /** Klartext-Inhalt (ohne `target`), wird als JSON verschlüsselt. */
  plaintext: Record<string, unknown>;
  /** Ereigniskennung des Ziels bei edit/delete, sonst `undefined` (Vertrag Abschnitt 3: Klartext der Hülle). */
  target?: string;
  txn: string;
  /** Sendet die fertige Hülle (gleiche `txn` bei Wiederholung nach 409 — Vertrag: "kein Duplikat"). */
  sendWire: (content: { ciphertext: string; target?: string }, txn: string, type: string, enc: "mls") => Promise<void>;
  /** Holt fehlende `mls.commit.v1`-Ereignisse über die normale Ereigniskette und wendet sie an (Sache des
   * Aufrufers, der roomId/die Abo-Position kennt — siehe Vertrag Auftrag Punkt 5 der Krypto-Schicht). */
  catchUp: () => Promise<void>;
  /** Alle bisher über die Inbox dieses Raums gesehenen `room.member.v1` (Vertrag Abschnitt 3,
   * `inbox.memberEvents()`) — Grundlage der Sendesperre: Enthält die Gruppe laut diesen Ereignissen ein
   * entferntes Konto, heilt `sendEncrypted` zuerst (`e2e.healRoom`), bevor es überhaupt verschlüsselt.
   * Optional (Default `[]`): Räume ohne Mitgliederwechsel (reine DMs, S2) brauchen das nie, die Oberfläche
   * reicht es erst mit der Verdrahtung in einem FOLGENDEN Auftrag durch (`inbox.memberEvents()`). */
  memberEvents?: readonly MemberEvent[];
}

/** M2 S6 Vertrag Abschnitt 5 ("Sendesperre … zusätzlich sperren, solange die Gruppe ein Gerät enthält, das
 * in der Liste seines Kontos nicht mehr steht"): holt für jedes Konto, das laut der aktuellen Blätter
 * Mitglied ist, die geprüfte Geräteliste (ein Konto ohne abrufbare Liste zählt NICHT als Grundlage für
 * einen Widerruf, siehe `revokedDevicesStillInGroup`) und liefert die widerrufenen Blätter. */
async function revokedDevicesIn(e2e: MLSRoomE2E, roomId: string): Promise<string[]> {
  const devices = await e2e.groupMemberDevices(roomId);
  const userIds = [...new Set(devices.map((d) => d.userId))];
  const deviceListsByUser = new Map<string, ReadonlySet<string>>();
  for (const userId of userIds) {
    try {
      const list = await e2e.fetchDeviceList(userId);
      deviceListsByUser.set(userId, new Set(list.devices.map((d) => d.deviceId)));
    } catch {
      // keine Liste abrufbar: dieses Konto bleibt außerhalb von deviceListsByUser, siehe
      // revokedDevicesStillInGroup ("kein Mismatch feststellbar" statt das Gegenteil anzunehmen).
    }
  }
  return revokedDevicesStillInGroup(devices, deviceListsByUser);
}

/** Geräte, die laut der geprüften Geräteliste ihres Kontos in die Gruppe gehören, dort aber (noch) fehlen —
 * typisch ein neu gekoppeltes Gerät (M2 S6 Abschnitt 5: „Soll = alle Geräte jedes Mitglieds“). Betrachtet
 * werden die Konten, die schon Blätter in der Gruppe haben (bei einer DM: beide). Ohne abrufbare Liste zählt
 * ein Konto nicht. Das Gegenstück zu `revokedDevicesIn`. */
export async function missingDevicesIn(e2e: MLSRoomE2E, roomId: string): Promise<string[]> {
  const devices = await e2e.groupMemberDevices(roomId);
  const missing: string[] = [];
  for (const userId of new Set(devices.map((d) => d.userId))) {
    let list: { devices: { deviceId: string }[] };
    try {
      list = await e2e.fetchDeviceList(userId);
    } catch {
      continue;
    }
    const have = new Set(devices.filter((d) => d.userId === userId).map((d) => d.deviceId));
    for (const d of list.devices) if (!have.has(d.deviceId)) missing.push(`${userId}/${d.deviceId}`);
  }
  return missing;
}

/** Reicht Fehler von `sendWire` durch, übersetzt aber einen `409 epoch_conflict`/`409 membership_pending`
 * (am `code`-Feld erkannt — RealtimeError aus realtime.ts hat genau dieses Feld, ohne dass dieses Modul
 * realtime.ts kennen muss) in `EpochConflictError` bzw. `MembershipPendingError`, die `sendWithEpochRetry`
 * (group.ts) bzw. `sendEncrypted` selbst (M2 S3 Abschnitt 3) als Signal zum Nachholen/Heilen erkennen. */
function translateSendError(e: unknown): never {
  if (typeof e === "object" && e !== null && "code" in e) {
    const code = (e as { code: unknown }).code;
    if (code === "epoch_conflict") {
      const current = "currentEpoch" in e ? (e as { currentEpoch?: number }).currentEpoch : undefined;
      throw new EpochConflictError(current ?? 0);
    }
    if (code === "membership_pending") throw new MembershipPendingError();
  }
  throw e;
}

/** Ein `sendWithEpochRetry`-Durchlauf (Vertrag Auftrag Punkt 5 der Krypto-Schicht): verschlüsselt, sendet,
 * übersetzt Serverfehler. `MembershipPendingError` geht hier unverändert nach oben weiter (group.ts'
 * `sendWithEpochRetry` kennt nur `EpochConflictError` zum Nachholen) — `sendEncrypted` fängt sie außen ab. */
async function sendOnce(args: SendEncryptedArgs, plaintextJSON: Uint8Array): Promise<void> {
  await args.e2e.sendWithEpochRetry(
    args.roomId,
    plaintextJSON,
    async (ciphertext) => {
      try {
        await args.sendWire({ ciphertext: ciphertext.ciphertext, target: args.target }, args.txn, args.type, "mls");
      } catch (e) {
        translateSendError(e);
      }
    },
    args.catchUp,
  );
}

/**
 * Verschlüsselt und sendet eine Nachricht/Bearbeitung/Löschung; holt bei `409 epoch_conflict` fehlende
 * Commits nach und sendet danach neu verschlüsselt, mit derselben `txn` (kein Duplikat auf dem Server).
 *
 * M2 S3 Abschnitt 3 (Sendesperre im Client, Buddy-Entscheidung): VOR dem Verschlüsseln wird geprüft, ob
 * die Gruppe laut `args.memberEvents` ein entferntes Konto enthält. Ist das so, heilt diese Funktion
 * zuerst (`e2e.healRoom`); bleibt das Konto danach weiterhin drin, wird NICHT verschlüsselt/gesendet,
 * sondern `MembershipNotHealedError` geworfen — "so schützt die Regel auch dann, wenn der Server die
 * Sperre fälschlich aufhebt" (Vertrag). Lehnt der Server trotz bestandener Client-Prüfung mit
 * `409 membership_pending` ab (Sperre auf dem Server noch nicht aufgehoben, obwohl der Client sie lokal
 * schon für behoben hielt — z. B. ein ZWEITES, noch nicht gesehenes `room.member.v1`), heilt diese
 * Funktion erneut und sendet GENAU EIN weiteres Mal mit derselben `txn`; ein zweiter
 * `membership_pending`-Fehler ist dann endgültig.
 */
export async function sendEncrypted(args: SendEncryptedArgs): Promise<void> {
  if (args.peerUserId) await args.e2e.ensureGroup(args.roomId, args.peerUserId);
  const memberEvents = args.memberEvents ?? [];

  const groupNow = await args.e2e.groupMemberUserIds(args.roomId);
  const stillRemoved = removedAccountsStillInGroup(args.roomId, memberEvents, groupNow);
  if (stillRemoved.length === 0 && addedAccountsMissingFromGroup(args.roomId, memberEvents, groupNow).length > 0) {
    // Neu hinzugefügte Konten erst in die Gruppe holen, sonst bekommen sie diese Nachricht nie zu lesen.
    // Anders als beim Entfernen keine Sperre: Konten ohne Gerät bleiben draußen (Vertrag Abschnitt 4),
    // und scheitert das Nachziehen, wird trotzdem gesendet (Lesbarkeit, keine Sicherheitsfrage).
    await args.e2e.healRoom(args.roomId, memberEvents, args.catchUp).catch((e: unknown) => console.warn("healRoom vor dem Senden fehlgeschlagen:", e));
  }
  if (stillRemoved.length > 0) {
    await args.e2e.healRoom(args.roomId, memberEvents, args.catchUp);
    const afterHeal = removedAccountsStillInGroup(args.roomId, memberEvents, await args.e2e.groupMemberUserIds(args.roomId));
    if (afterHeal.length > 0) throw new MembershipNotHealedError(args.roomId);
  }

  // M2 S6 Vertrag Abschnitt 5: zusätzlich sperren, solange die Gruppe ein WIDERRUFENES GERÄT enthält (auch
  // wenn das zugehörige KONTO weiterhin Mitglied ist) — erst heilen (Geräte-Ebene läuft in `healRoom` mit),
  // bleibt danach ein widerrufenes Gerät drin, derselbe Fehler wie bei einem entfernten Konto.
  const revokedBefore = await revokedDevicesIn(args.e2e, args.roomId);
  if (revokedBefore.length > 0) {
    await args.e2e.healRoom(args.roomId, memberEvents, args.catchUp);
    const revokedAfter = await revokedDevicesIn(args.e2e, args.roomId);
    if (revokedAfter.length > 0) throw new MembershipNotHealedError(args.roomId);
  }

  // Fehlende GERÄTE (z. B. ein neu gekoppeltes Gerät des Gegenübers oder ein eigenes zweites Gerät) vor dem
  // Senden aufnehmen, sonst kann genau dieses Gerät die Nachricht nie lesen. Bisher heilte der Sende-Pfad
  // nur bei fehlenden KONTEN — ein gekoppeltes Gerät kam in eine bestehende DM erst, wenn zufällig jemand
  // mit offenem Raum ein e2e.device_list_changed mitbekam (Fund: Desktop-App las eine DM nicht, Chrome schon).
  // Wie beim Hinzufügen von Konten keine Sperre: scheitert das Nachziehen, wird trotzdem gesendet.
  if ((await missingDevicesIn(args.e2e, args.roomId).catch(() => [])).length > 0) {
    await args.e2e.healRoom(args.roomId, memberEvents, args.catchUp).catch((e: unknown) => console.warn("healRoom (fehlende Geräte) vor dem Senden fehlgeschlagen:", e));
  }

  const plaintextJSON = new TextEncoder().encode(JSON.stringify(args.plaintext));
  try {
    await sendOnce(args, plaintextJSON);
  } catch (e) {
    if (!(e instanceof MembershipPendingError)) throw e;
    await args.e2e.healRoom(args.roomId, memberEvents, args.catchUp);
    await sendOnce(args, plaintextJSON); // genau ein weiterer Versuch; ein zweiter membership_pending ist endgültig
  }
}
