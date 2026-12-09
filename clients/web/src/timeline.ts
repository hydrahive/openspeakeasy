// Aus den Ereignissen eines Raums wird die Ansicht abgeleitet: Nachrichten, jeweils mit dem jüngsten Text,
// dem Vermerk „bearbeitet“ oder „gelöscht“ und der Zahl ihrer Antworten. Die Funktion ist rein und
// hängt nur vom Bestand an Ereignissen ab, nicht von der Reihenfolge, in der sie ankamen (ADR 0005).
//
// Voraussetzung: Der Bestand ist ein zusammenhängendes Ende des Verlaufs (die jüngsten Ereignisse, beim
// Nachladen weiter zurück). Dann liegen Antworten, Bearbeitungen und Löschungen einer geladenen Nachricht
// stets mit im Bestand, denn sie kommen nach ihr.

import type { WireEvent } from "./api";
import { attachmentsOf, type AttachmentRef } from "./attachments";
import { agentOwnerFromUsername } from "./agents";

export const TYPE_MESSAGE = "chat.message.v1";
export const TYPE_EDIT = "chat.edit.v1";
export const TYPE_DELETE = "chat.delete.v1";
export const TYPE_ROOM_CREATED = "room.created.v1";
/** M2 S2: Ein angenommener MLS-Commit, läuft über dieselbe Ereigniskette wie Nachrichten (Vertrag
 * Abschnitt 2), gehört aber nicht in den Verlauf (RoomView wendet ihn über `e2e.processCommit` an und
 * zeigt ihn nicht an — kein "Ereignis", das zwei Menschen je zu sehen bekommen). */
export const TYPE_MLS_COMMIT = "mls.commit.v1";

export interface Message {
  /** Das Ursprungsereignis. */
  root: WireEvent;
  /** Aktueller Text; leer, wenn gelöscht. */
  body: string;
  edited: boolean;
  deleted: boolean;
  /** Kennung des Fadens, in dem diese Nachricht eine Antwort ist (leer: Hauptverlauf). */
  threadRoot: string;
  /** Benutzernamen (Kleinbuchstaben) der Personen, die der Verfasser erwähnt hat. Eine Bearbeitung ändert das nicht. */
  mentions: string[];
  /** Angehängte Dateien. Eine Bearbeitung ändert sie nicht; mit der Nachricht verschwinden sie. */
  attachments: AttachmentRef[];
  /** Nur bei Ursprungsnachrichten: Zahl der nicht gelöschten Antworten. */
  replyCount: number;
  /** Gelöschte Nachricht, die nirgends mehr gezeigt wird (reserviert). */
  hidden: boolean;
  /** M2 S2 Vertrag Abschnitt 5: `enc="mls"`, aber die Entschlüsselung ist fehlgeschlagen (Manipulation,
   * falsche Epoche, o. ä.) — RoomView setzt dafür `content._e2e_failed` VOR `derive()`, damit diese reine
   * Funktion ohne eigenen Netzwerk-/Krypto-Zugriff bleibt. Wird mit sichtbarem Platzhalter angezeigt
   * (MessageView), nicht verworfen. */
  decryptFailed: boolean;
}

export interface View {
  /** Nachrichten des Hauptverlaufs und Systemereignisse in Reihenfolge der Position. */
  main: Item[];
  /** Antworten je Ursprungsnachricht, in Reihenfolge der Position. */
  threads: Map<string, Message[]>;
  /** Alle Nachrichten nach event_id (auch Antworten). */
  byId: Map<string, Message>;
}

export type Item = { kind: "message"; msg: Message } | { kind: "system"; text: string; seq: number };

function bodyOf(e: WireEvent): string {
  const b = e.content.body;
  return typeof b === "string" ? b : "";
}

/** Benutzernamen aus content.mentions („@name:server“); alles andere wird übergangen. */
export function mentionsOf(e: WireEvent): string[] {
  const m = e.content.mentions;
  if (!Array.isArray(m)) return [];
  const out: string[] = [];
  for (const id of m) {
    const hit = typeof id === "string" ? /^@([a-z0-9][a-z0-9._-]{2,31}):/.exec(id) : null;
    if (hit && !out.includes(hit[1]!)) out.push(hit[1]!);
  }
  return out;
}

/** Löscht hier der Mensch die Nachricht SEINES Agenten? (Vertrag docs/entwicklung/agenten-s1-vertrag.md, Rechte:
 * `message.delete` auch für den Menschen des Agenten.) Kennungen `@name:server`; Agentennamen haben die Form
 * `<agent>_von_<mensch>` (der Server sperrt `_von_` für Menschen), Mensch und Agent auf demselben Server. */
function deletesOwnAgent(deleter: string, author: string): boolean {
  const split = (id: string): [string, string] => {
    const s = id.replace(/^@/, "");
    const i = s.indexOf(":");
    return i < 0 ? [s, ""] : [s.slice(0, i), s.slice(i + 1)];
  };
  const [dLocal, dServer] = split(deleter);
  const [aLocal, aServer] = split(author);
  if (!dLocal || !aLocal || dServer !== aServer) return false;
  return agentOwnerFromUsername(aLocal) === dLocal;
}

export function derive(events: readonly WireEvent[]): View {
  const sorted = [...events].sort((a, b) => a.seq - b.seq);
  const byId = new Map<string, Message>();
  const order: Message[] = [];

  // Zuerst die Ursprungsnachrichten (Reihenfolge nach Position)
  for (const e of sorted) {
    if (e.type !== TYPE_MESSAGE) continue;
    const gone = e.content_salt === "";
    // M2 S2 Vertrag Abschnitt 5: mlsRoom.ts (createInbox) setzt bei einem Entschlüsselungsfehler
    // content = {_e2e_failed: true} statt das Ereignis zu verwerfen — hier nur noch das Flag lesen,
    // kein eigener Krypto-/Netzwerkzugriff (diese Funktion bleibt rein).
    const failed = !gone && e.content._e2e_failed === true;
    const m: Message = {
      root: e,
      body: gone || failed ? "" : bodyOf(e),
      edited: false,
      deleted: gone,
      threadRoot: e.thread_root,
      mentions: gone || failed ? [] : mentionsOf(e),
      attachments: gone || failed ? [] : attachmentsOf(e.content),
      replyCount: 0,
      hidden: false,
      decryptFailed: failed,
    };
    byId.set(e.event_id, m);
    order.push(m);
  }
  // Danach Bearbeitungen und Löschungen in Reihenfolge der Position: Die jüngste Bearbeitung gilt.
  // Nur der Verfasser darf ändern (Ausnahme: der Mensch löscht die Nachricht seines Agenten); der Server
  // erzwingt das, der Client prüft es zur Sicherheit erneut.
  for (const e of sorted) {
    if (e.type !== TYPE_EDIT && e.type !== TYPE_DELETE) continue;
    if (e.content_salt === "") continue; // eine geschwärzte Änderung gehört zu einer gelöschten Nachricht
    const target = byId.get(e.target);
    if (!target || e.seq <= target.root.seq) continue;
    if (target.root.sender !== e.sender && !(e.type === TYPE_DELETE && deletesOwnAgent(e.sender, target.root.sender))) continue;
    if (e.content._e2e_failed === true) {
      // Die Bearbeitung/Löschung selbst konnte nicht entschlüsselt werden: nicht blind als Löschung
      // oder neuen Text übernehmen (Vertrag Abschnitt 5: Manipulation sichtbar machen, nicht verwerfen
      // UND nicht unbemerkt wirken lassen). Die Ursprungsnachricht bleibt wie zuvor, zusätzlich markiert.
      target.decryptFailed = true;
      continue;
    }
    if (e.type === TYPE_DELETE) {
      target.deleted = true;
      target.body = "";
      target.decryptFailed = false;
    } else if (!target.deleted) {
      target.body = bodyOf(e);
      target.edited = true;
      target.decryptFailed = false;
    }
  }
  // Fäden. Die Zugehörigkeit steht in der Hülle (thread_root) und bleibt beim Löschen erhalten (ADR 0005);
  // eine gelöschte Antwort bleibt also in ihrem Faden und erscheint nie im Hauptverlauf.
  const threads = new Map<string, Message[]>();
  for (const m of order) {
    if (!m.threadRoot) continue;
    const list = threads.get(m.threadRoot) ?? [];
    list.push(m);
    threads.set(m.threadRoot, list);
  }
  for (const [rootId, list] of threads) {
    const root = byId.get(rootId);
    if (root) root.replyCount = list.filter((x) => !x.deleted).length; // gelöschte Antworten zählen nicht mit
  }

  const main: Item[] = [];
  for (const e of sorted) {
    if (e.type === TYPE_MESSAGE) {
      const m = byId.get(e.event_id)!;
      if (m.threadRoot || m.hidden) continue; // Antworten erscheinen nicht im Hauptverlauf
      main.push({ kind: "message", msg: m });
    } else if (e.type === TYPE_ROOM_CREATED) {
      main.push({ kind: "system", text: "Raum angelegt.", seq: e.seq });
    }
  }
  return { main, threads, byId };
}
