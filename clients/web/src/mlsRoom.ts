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
// nicht im Startbundle"): `EpochConflictError` kommt bewusst aus `./e2e/api` statt `./e2e` (index.ts) —
// Letzteres importiert `ts-mls` direkt; ein WERT-Import von dort würde Vite zwingen, index.ts (und damit
// ts-mls) ins Startbundle zu ziehen, weil es dann sowohl statisch (hier) als auch dynamisch (e2eDevice.ts)
// gebraucht würde. `./e2e/api` selbst importiert kein ts-mls (siehe dort), nur `./errors`.
import { EpochConflictError } from "./e2e/api";

/** Minimale Teilmenge von `E2E`, die dieses Modul braucht (erleichtert Fake-Objekte in Tests: kein
 * echtes `createE2E`/`ts-mls` nötig, siehe mlsRoom.test.ts). */
export type MLSRoomE2E = Pick<E2E, "ensureGroup" | "encrypt" | "decrypt" | "processCommit" | "sendWithEpochRetry">;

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
}

/** Wendet EIN `mls.commit.v1`-Ereignis an. Fehler werden protokolliert, nicht geworfen (Auftrag: "Fehler
 * loggen, nicht werfen") — ein einzelnes kaputtes/schon bekanntes Commit-Ereignis darf nicht die ganze
 * restliche Seite blockieren; `e2e.processCommit` selbst überspringt ohnehin schon angewendete Commits
 * (group.ts: "eigener oder schon bekannter Commit einer vergangenen Epoche: nichts zu tun"). */
async function applyCommit(e2e: MLSRoomE2E, roomId: string, e: WireEvent): Promise<void> {
  const commit = e.content.commit;
  if (typeof commit !== "string") {
    console.warn(`mls.commit.v1 (seq ${e.seq}) in ${roomId} ohne lesbares content.commit, übersprungen.`);
    return;
  }
  try {
    await e2e.processCommit(roomId, { seq: e.seq, content: { commit } });
  } catch (err) {
    console.warn(`mls.commit.v1 (seq ${e.seq}) in ${roomId} konnte nicht angewendet werden:`, err);
  }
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

/** Baut eine Inbox für `roomId`. Keine eigene Zustandshaltung über `e2e`/IndexedDB hinaus — ruft bei
 * jedem `push` genau einmal pro Ereignis `processCommit`/`decrypt` auf, in `seq`-Reihenfolge. */
export function createInbox(e2e: MLSRoomE2E, roomId: string): Inbox {
  let chain: Promise<void> = Promise.resolve();
  return {
    push(events: readonly WireEvent[]): Promise<WireEvent[]> {
      const run = chain.then(async () => {
        const out: WireEvent[] = [];
        for (const e of events) {
          if (e.type === TYPE_MLS_COMMIT) {
            await applyCommit(e2e, roomId, e);
            continue;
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
  };
}

/** Eine zu sendende Nachricht/Bearbeitung/Löschung: `ciphertext` kommt von `e2e.encrypt`, `target` bleibt
 * Klartext der Hülle (Vertrag Abschnitt 3) und wird vom Aufrufer (`sendWire`) direkt ins WS-`content`
 * gelegt — diese Schicht kennt `target` nicht inhaltlich, nur dass es bei edit/delete dazugehört. */
export interface SendEncryptedArgs {
  e2e: MLSRoomE2E;
  roomId: string;
  /** Kennung (`@name:server`) des anderen DM-Mitglieds — für `ensureGroup`, falls die Gruppe lokal noch
   * nicht besteht. */
  peerUserId: string;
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
}

/** Reicht Fehler von `sendWire` durch, übersetzt aber einen `409 epoch_conflict` (am `code`-Feld
 * erkannt — RealtimeError aus realtime.ts hat genau dieses Feld, ohne dass dieses Modul realtime.ts
 * kennen muss) in `EpochConflictError`, die `sendWithEpochRetry` (group.ts) als Signal zum Nachholen
 * erkennt (`instanceof EpochConflictError`, Vertrag Auftrag Punkt 5 der Krypto-Schicht). */
function asEpochConflict(e: unknown): never {
  if (typeof e === "object" && e !== null && "code" in e && (e as { code: unknown }).code === "epoch_conflict") {
    const current = "currentEpoch" in e ? (e as { currentEpoch?: number }).currentEpoch : undefined;
    throw new EpochConflictError(current ?? 0);
  }
  throw e;
}

/** Verschlüsselt und sendet eine Nachricht/Bearbeitung/Löschung; holt bei `409 epoch_conflict` fehlende
 * Commits nach und sendet danach neu verschlüsselt, mit derselben `txn` (kein Duplikat auf dem Server). */
export async function sendEncrypted(args: SendEncryptedArgs): Promise<void> {
  await args.e2e.ensureGroup(args.roomId, args.peerUserId);
  const plaintextJSON = new TextEncoder().encode(JSON.stringify(args.plaintext));
  await args.e2e.sendWithEpochRetry(
    args.roomId,
    plaintextJSON,
    async (ciphertext) => {
      try {
        await args.sendWire({ ciphertext: ciphertext.ciphertext, target: args.target }, args.txn, args.type, "mls");
      } catch (e) {
        asEpochConflict(e);
      }
    },
    args.catchUp,
  );
}
