import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { api, ApiError, uploadFile, type RoomInfo, type User, type WireEvent } from "../../api";
import { Button, ErrorBox, errorText } from "../../components/ui";
import type { ConnState, Realtime } from "../../realtime";
import { RealtimeError } from "../../realtime";
import { canSend as canSendNow, checkFile, readyRefs, type Pending } from "../../attachments";
import { derive } from "../../timeline";
import { resolveMentions } from "../../mentions";
import { nextMark, type UnreadApi } from "../../unread";
import { isOnline, type Online } from "../../presence";
import { IconDirectMessage, IconLock, IconLockOpen, IconRoom } from "../../icons/Icons";
import type { E2E } from "../../e2e";
import { createInbox, sendEncrypted, type Inbox } from "../../mlsRoom";
import { CallButton, Dot, EmptyState, newTxn, type StartCall, useSenderNames } from "./shared";
import { Composer } from "./Composer";
import { MessageView, OutgoingView, type Outgoing } from "./MessageView";
import { Members } from "./Members";

const PAGE = 50;

/** M2 S2 Vertrag Abschnitt 4 ("kein stilles Zurückfallen"): Senden in einem `mls_enabled`-Raum ohne
 * bereite eigene E2E-Sitzung (init() noch nicht fertig oder fehlgeschlagen) wird klar abgelehnt statt
 * versehentlich unverschlüsselt zu senden (das lehnt der Server ohnehin mit encryption_required ab,
 * aber der Client soll es gar nicht erst versuchen). */
class E2EUnavailable extends Error {
  constructor() {
    super("Die Ende-zu-Ende-Verschlüsselung ist noch nicht bereit. Bitte kurz warten und erneut versuchen.");
  }
}

export function RoomView({ roomId, user, rt, conn, unread, online, onCall, callBusy, e2e }: { roomId: string; user: User; rt: Realtime; conn: ConnState; unread: UnreadApi; online: Online; onCall?: StartCall; callBusy: boolean; e2e: E2E | null }) {
  const [room, setRoom] = useState<RoomInfo | null>(null);
  const [missing, setMissing] = useState<string | null>(null);
  const [evs, setEvs] = useState<WireEvent[]>([]);
  const [openThread, setOpenThread] = useState<string | null>(null);
  const [out, setOut] = useState<Outgoing[]>([]);
  const [text, setText] = useState("");
  const [replyText, setReplyText] = useState("");
  // Dateien, die für die nächste Nachricht (Hauptfeld) bereitliegen; im Faden gibt es in M1 keine Anhänge.
  const [files, setFiles] = useState<Pending[]>([]);
  const [older, setOlder] = useState(false);
  const [loadingOlder, setLoadingOlder] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [ended, setEnded] = useState<string | null>(null);
  const view = useMemo(() => derive(evs), [evs]);
  const nameFor = useSenderNames(roomId);
  const bottom = useRef<HTMLDivElement>(null);
  const seen = useRef(new Set<number>());
  // M2 S2: rohe seq, die schon einmal der Inbox übergeben wurden (auch mls.commit.v1, das nie in `seen`
  // landet, weil es nie angezeigt wird) — verhindert, dass ein nach Wiederverbindung erneut geliefertes
  // Commit-Ereignis processCommit ein zweites Mal aufruft (unschädlich, aber unnötige Arbeit).
  const rawSeen = useRef(new Set<number>());
  // Höchste rohe seq, die diese Ansicht je gesehen hat (auch mls.commit.v1) — Ausgangspunkt für
  // sendEncrypted/catchUp (Vertrag Auftrag Punkt 5: "fehlende Commits über die normale Ereigniskette
  // abholen"), unabhängig davon, was gerade angezeigt wird.
  const maxRawSeq = useRef(0);

  // M2 S2: In einem mls_enabled-Raum läuft jedes eingehende Ereignis zuerst durch die Inbox
  // (mlsRoom.ts) — sie wendet mls.commit.v1 an (nicht anzeigen) und entschlüsselt chat.*; eine neue
  // Inbox je Raum/e2e-Wechsel (sonst würde processCommit auf dem falschen Gruppenzustand laufen).
  const inbox = useRef<Inbox | null>(null);
  // `room` ändert sich erst nach dem Laden; addMany/add brauchen den aktuellen Wert auch aus Closures,
  // die vor diesem Render entstanden sind (Realtime-Handler), darum ein Ref statt direkt `room?.mls_enabled`.
  const mlsEnabledRef = useRef(false);
  useEffect(() => {
    mlsEnabledRef.current = room?.mls_enabled ?? false;
    inbox.current = e2e && room?.mls_enabled ? createInbox(e2e, roomId) : null;
  }, [e2e, roomId, room]);

  /** Nimmt rohe Ereignisse einer Seite/eines Live-Pushs an: in einem mls_enabled-Raum zuerst durch die
   * Inbox (seq-Reihenfolge, `await`), sonst direkt. Mehrfach ankommende seq werden ignoriert, auch
   * mls.commit.v1 (das sonst nie in `seen` landet, weil es nie angezeigt wird). */
  const addMany = useCallback(async (list: readonly WireEvent[]) => {
    const fresh = list.filter((e) => !rawSeen.current.has(e.seq));
    if (fresh.length === 0) return;
    for (const e of fresh) {
      rawSeen.current.add(e.seq);
      if (e.seq > maxRawSeq.current) maxRawSeq.current = e.seq;
    }
    const out = mlsEnabledRef.current && inbox.current ? await inbox.current.push(fresh) : fresh;
    setEvs((cur) => {
      const extra = out.filter((e) => !seen.current.has(e.seq));
      for (const e of extra) seen.current.add(e.seq);
      return extra.length > 0 ? [...cur, ...extra] : cur;
    });
  }, []);
  const add = useCallback(
    (e: WireEvent) => {
      void addMany([e]);
    },
    [addMany],
  );

  useEffect(() => {
    let off = () => {};
    let alive = true;
    seen.current = new Set();
    rawSeen.current = new Set();
    setEvs([]);
    setOpenThread(null);
    setOut([]);
    setMissing(null);
    setEnded(null);
    (async () => {
      try {
        const list = (await api.rooms()).rooms;
        const r = list.find((x) => x.room_id === roomId);
        if (!alive) return;
        if (!r) {
          setMissing("Diesen Raum gibt es nicht, oder du darfst ihn nicht sehen.");
          return;
        }
        setRoom(r);
        // M2 S2: Die Inbox für diesen Raum muss VOR der ersten Seite stehen (sonst würde addMany unten
        // noch mit dem alten Raum/e2e-Stand laufen) — mlsEnabledRef/inbox hängen an einem eigenen Effekt
        // über [e2e, roomId, room], der mit setRoom oben synchron im selben Tick nachzieht.
        mlsEnabledRef.current = r.mls_enabled;
        inbox.current = e2e && r.mls_enabled ? createInbox(e2e, roomId) : null;
        const first = await api.eventsBefore(roomId, 0, PAGE);
        if (!alive) return;
        await addMany(first.events);
        if (!alive) return;
        setOlder((first.events[0]?.seq ?? 1) > 1);
        off = rt.subscribe(roomId, first.last_seq, {
          event: (e) => alive && add(e),
          ahead: () => alive && setError("Der Server hat weniger Verlauf als du. Bitte lade die Seite neu."),
          ended: (reason) => alive && setEnded(reason === "forbidden" ? "Du bist in diesem Raum nicht mehr Mitglied." : "Der Raum ist nicht mehr verfügbar."),
        });
      } catch (e) {
        if (alive) setMissing(errorText(e));
      }
    })();
    return () => {
      alive = false;
      off();
    };
  }, [roomId, rt, add, addMany, e2e]);

  useEffect(() => {
    bottom.current?.scrollIntoView?.({ block: "end" });
  }, [evs.length, out.length]);

  // Lesemarke: Ist der Raum sichtbar und gibt es Neueres, als gemeldet wurde, wird gemeldet (die Marke steigt nur).
  // Sichtbar heißt: Tab im Vordergrund. Ein Raum im Hintergrund-Tab wird nicht als gelesen gemeldet.
  const maxSeq = evs.reduce((m, e) => Math.max(m, e.seq), 0);
  const marked = useRef(0);
  const [visible, setVisible] = useState(() => document.visibilityState !== "hidden");
  useEffect(() => {
    const f = () => setVisible(document.visibilityState !== "hidden");
    document.addEventListener("visibilitychange", f);
    return () => document.removeEventListener("visibilitychange", f);
  }, []);
  useEffect(() => {
    marked.current = 0;
  }, [roomId]);
  useEffect(() => {
    const seq = nextMark(maxSeq, marked.current, visible && !missing && room !== null);
    if (seq === null) return;
    marked.current = seq;
    unread.clear(roomId);
    api.markRead(roomId, seq).catch(() => {
      marked.current = 0; // beim nächsten Ereignis oder Sichtbarwerden erneut versuchen
    });
  }, [maxSeq, visible, roomId, missing, room, unread]);

  async function loadOlder() {
    const first = evs.reduce((m, e) => Math.min(m, e.seq), Infinity);
    if (!Number.isFinite(first)) return;
    setLoadingOlder(true);
    try {
      const r = await api.eventsBefore(roomId, first, PAGE);
      const fresh = r.events.filter((e) => !rawSeen.current.has(e.seq));
      for (const e of fresh) rawSeen.current.add(e.seq);
      // M2 S2: ältere Seiten laufen genauso durch die Inbox wie die erste (Commits einer vergangenen
      // Epoche anwenden, alte Nachrichten mit dem damaligen Schlüssel entschlüsseln).
      const out = mlsEnabledRef.current && inbox.current ? await inbox.current.push(fresh) : fresh;
      setEvs((cur) => {
        const have = new Set(cur.map((x) => x.seq));
        const extra = out.filter((e) => !have.has(e.seq));
        for (const e of extra) seen.current.add(e.seq);
        return [...extra, ...cur];
      });
      setOlder((r.events[0]?.seq ?? 1) > 1);
    } catch (e) {
      setError(errorText(e));
    } finally {
      setLoadingOlder(false);
    }
  }

  /** M2 S2: Holt fehlende `mls.commit.v1` über die normale Ereigniskette (seit der höchsten bisher
   * gesehenen rohen Position) und wendet sie an — Grundlage für `sendEncrypted`s 409-Nachholen (Vertrag
   * Auftrag Punkt 5), ohne auf den nächsten Live-Push zu warten. */
  const catchUp = useCallback(async () => {
    const r = await api.eventsAfter(roomId, maxRawSeq.current, 100);
    await addMany(r.events);
  }, [roomId, addMany]);

  async function deliver(o: Outgoing) {
    try {
      const content: Record<string, unknown> = o.thread ? { body: o.body, thread_root: o.thread } : { body: o.body };
      if (o.mentions && o.mentions.length > 0) content.mentions = o.mentions;
      if (o.attachments && o.attachments.length > 0) content.attachments = o.attachments;
      if (room?.mls_enabled) {
        // Vertrag M2 S2 Abschnitt 4: "kein stilles Zurückfallen" — ohne bereite eigene E2E-Sitzung wird
        // NICHT klartextweise gesendet, sondern klar abgelehnt (Auftrag Punkt 3).
        if (!e2e) throw new E2EUnavailable();
        const peerUserId = room.peer?.id;
        if (!peerUserId) throw new E2EUnavailable();
        await sendEncrypted({
          e2e,
          roomId,
          peerUserId,
          type: "chat.message.v1",
          plaintext: content,
          txn: o.txn,
          sendWire: async (c, txn, type, enc) => {
            const ack = await rt.send(roomId, c, txn, type, enc);
            add(ack.event);
          },
          catchUp,
        });
      } else {
        const ack = await rt.send(roomId, content, o.txn);
        add(ack.event); // falls der Kanal es noch nicht geliefert hat; doppelte Positionen werden ignoriert
      }
      setOut((cur) => cur.filter((x) => x.txn !== o.txn));
    } catch (e) {
      const msg = e instanceof RealtimeError ? e.message : e instanceof E2EUnavailable ? e.message : "Senden hat nicht geklappt.";
      setOut((cur) => cur.map((x) => (x.txn === o.txn ? { ...x, state: "failed", error: msg } : x)));
    }
  }

  // Aus der Liste gewählte Personen (Benutzername → Kennung); zählen nur, solange der Name im Text steht.
  const picked = useRef(new Map<string, string>());

  async function submit(thread?: string) {
    const body = thread ? replyText : text;
    const refs = thread ? [] : readyRefs(files);
    if (thread ? !body.trim() : !canSendNow(body, files)) return;
    if (thread) setReplyText("");
    else {
      setText("");
      setFiles([]);
    }
    // Namen mit @ im Text zu Kennungen auflösen. Die Abfrage bleibt auf die Leser dieses Raums beschränkt.
    // Vertrag M2 S2 Abschnitt 3: "keine serverseitig geprüften und gezählten Erwähnungen" in mls_enabled.
    const mentions = !room?.mls_enabled && body.includes("@") ? await resolveMentions(body, picked.current, async (q) => (await api.users(q, roomId)).users) : [];
    picked.current = new Map();
    const o: Outgoing = { txn: newTxn(), body, thread, mentions, attachments: refs, state: "sending" };
    setOut((cur) => [...cur, o]);
    void deliver(o);
  }

  // Laufende Uploads (zum Abbrechen), je lokaler Kennung.
  const uploads = useRef(new Map<string, AbortController>());
  useEffect(() => {
    const m = uploads.current;
    return () => {
      m.forEach((c) => c.abort()); // Raum gewechselt: nichts weiter hochladen
      m.clear();
    };
  }, [roomId]);
  useEffect(() => {
    setFiles([]);
  }, [roomId]);

  /** Nimmt gewählte, hineingezogene oder eingefügte Dateien an und lädt sie sofort hoch. */
  function addFiles(list: FileList | File[]) {
    const picked = Array.from(list);
    let count = files.length;
    const problems: string[] = [];
    for (const f of picked) {
      const why = checkFile(f, count);
      if (why) {
        problems.push(why);
        continue;
      }
      count++;
      const lid = newTxn();
      const ctl = new AbortController();
      uploads.current.set(lid, ctl);
      setFiles((cur) => [...cur, { localId: lid, name: f.name, size: f.size, progress: 0, state: "uploading" }]);
      uploadFile(roomId, f, (p) => setFiles((cur) => cur.map((x) => (x.localId === lid ? { ...x, progress: p } : x))), ctl.signal)
        .then((r) => setFiles((cur) => cur.map((x) => (x.localId === lid ? { ...x, state: "ready", progress: 1, ref: r } : x))))
        .catch((e) => {
          if (e instanceof ApiError && e.code === "aborted") return;
          setFiles((cur) => cur.map((x) => (x.localId === lid ? { ...x, state: "failed", error: errorText(e) } : x)));
        })
        .finally(() => uploads.current.delete(lid));
    }
    setError(problems.length > 0 ? problems.join(" ") : null);
  }

  /** Nimmt eine Datei wieder weg; eine schon hochgeladene wird auch auf dem Server entfernt. */
  function dropFile(lid: string) {
    const f = files.find((x) => x.localId === lid);
    uploads.current.get(lid)?.abort();
    setFiles((cur) => cur.filter((x) => x.localId !== lid));
    if (f?.ref) void api.deleteAttachment(f.ref.id).catch(() => undefined); // sonst räumt der Server nach einer Stunde auf
  }

  function retry(o: Outgoing) {
    const again: Outgoing = { ...o, state: "sending", error: undefined };
    setOut((cur) => cur.map((x) => (x.txn === o.txn ? again : x)));
    void deliver(again); // dieselbe txn_id: Kam die erste Sendung an, entsteht trotzdem nur ein Ereignis
  }

  /** Bearbeiten und Löschen sind Ereignisse; der Server prüft die Berechtigung. */
  async function change(type: "chat.edit.v1" | "chat.delete.v1", target: string, body?: string): Promise<string | null> {
    try {
      if (room?.mls_enabled) {
        // Vertrag M2 S2 Abschnitt 3: "target bleibt im Klartext der Hülle" — nicht Teil des Chiffrats,
        // darum ein eigenes Argument von sendEncrypted statt im plaintext-Objekt.
        if (!e2e) throw new E2EUnavailable();
        const peerUserId = room.peer?.id;
        if (!peerUserId) throw new E2EUnavailable();
        await sendEncrypted({
          e2e,
          roomId,
          peerUserId,
          type,
          plaintext: type === "chat.edit.v1" ? { body: body ?? "" } : {},
          target,
          txn: newTxn(),
          sendWire: async (c, txn, t, enc) => {
            const ack = await rt.send(roomId, { ciphertext: c.ciphertext, target: c.target }, txn, t, enc);
            add(ack.event);
          },
          catchUp,
        });
      } else {
        const content: Record<string, unknown> = type === "chat.edit.v1" ? { target, body: body ?? "" } : { target };
        const ack = await rt.send(roomId, content, newTxn(), type);
        add(ack.event);
      }
      return null;
    } catch (e) {
      return e instanceof RealtimeError ? e.message : e instanceof E2EUnavailable ? e.message : "Das hat nicht geklappt.";
    }
  }

  if (missing)
    return (
      <section className="card">
        <h1>Raum nicht verfügbar</h1>
        <p>{missing}</p>
        <p>
          <a href="#/">Zur Übersicht</a>
        </p>
      </section>
    );
  if (!room)
    return (
      <section className="card">
        <p>Lade …</p>
      </section>
    );
  const canSend = room.capabilities["room.send"] && !ended;
  const threadRoot = openThread ? (view.byId.get(openThread) ?? null) : null;

  const title = room.kind === "dm" ? (room.peer?.display_name ?? room.name) : room.name;
  return (
    <section className="room">
      <div className="head">
        <h1>
          <span className="ic">{room.kind === "dm" ? <IconDirectMessage aria-hidden="true" size={18} /> : <IconRoom aria-hidden="true" size={18} />}</span> {title}
        </h1>
        {room.kind === "dm" ? (
          <span className="hint">
            Direktnachricht{room.peer ? " · " + room.peer.id : ""} · {room.peer && <Dot online={isOnline(online, room.peer.username)} />}
            {room.peer && isOnline(online, room.peer.username) ? "online" : "offline"}
          </span>
        ) : (
          <span className="hint">{room.visibility === "private" ? "privat" : "offen"}</span>
        )}
        <span className="sp" />
        {/* M2 S2: In einer verschlüsselten DM (mls_enabled) ein GESCHLOSSENES Schloss mit eigenem Label;
            sonst wie bisher das offene Schloss mit dem Hinweis, dass der Betreiber mitlesen kann
            (Wortlaut unverändert für Räume/Klartext-DMs, Vertrag Abschnitt 4: "sichtbar … ein Gerät fehlt"
            gilt hier allgemein für jede nicht verschlüsselte Unterhaltung). */}
        {room.mls_enabled ? (
          <span className="e2e-note" role="img" aria-label="Ende-zu-Ende verschlüsselt" title="Ende-zu-Ende verschlüsselt: Nur du und die Gegenseite können diese Nachrichten lesen.">
            <IconLock aria-hidden="true" size={15} />
          </span>
        ) : (
          <span
            className="e2e-note"
            role="img"
            aria-label={room.kind === "dm" ? "Diese Unterhaltung ist nicht Ende-zu-Ende verschlüsselt: Der Betreiber dieses Servers kann diese Nachrichten technisch lesen." : "Nicht Ende-zu-Ende verschlüsselt: Der Betreiber dieses Servers kann diese Nachrichten technisch lesen."}
            title={room.kind === "dm" ? "Diese Unterhaltung ist nicht Ende-zu-Ende verschlüsselt: Der Betreiber dieses Servers kann diese Nachrichten technisch lesen." : "Nicht Ende-zu-Ende verschlüsselt: Der Betreiber dieses Servers kann diese Nachrichten technisch lesen."}
          >
            <IconLockOpen aria-hidden="true" size={15} />
          </span>
        )}
        {room.kind === "dm" && room.peer && <CallButton username={room.peer.username} displayName={room.peer.display_name || room.peer.username} me={user.username} onCall={onCall} busy={callBusy} />}
        {conn !== "online" && (
          <span className="badge warn" role="status">
            {conn === "connecting" ? "Verbinde …" : "Keine Verbindung, wird erneut versucht"}
          </span>
        )}
      </div>
      <ErrorBox error={error} />
      {ended && (
        <p className="error-box" role="alert">
          {ended}
        </p>
      )}
      {room.capabilities["room.manage"] && room.visibility === "private" && room.kind !== "dm" && <Members roomId={roomId} />}
      <div className="room-body">
        <div className="main-col">
          <div className="log" role="log" aria-label="Nachrichten" aria-live="polite">
            {older && (
              <Button onClick={() => void loadOlder()} busy={loadingOlder}>
                Ältere Nachrichten laden
              </Button>
            )}
            {!older && view.main.length === 0 && out.filter((o) => !o.thread).length === 0 && (
              <EmptyState icon="send" title="Noch keine Nachrichten" text="Hier ist es still. Schreib die erste Nachricht in diesem Raum." />
            )}
            {view.main.map((it) =>
              it.kind === "system" ? (
                <p key={"s" + it.seq} className="sys" data-seq={it.seq}>
                  {it.text}
                </p>
              ) : (
                <MessageView key={it.msg.root.seq} msg={it.msg} me={user.username} nameFor={nameFor} change={change} onThread={() => setOpenThread(it.msg.root.event_id)} />
              ),
            )}
            {out
              .filter((o) => !o.thread)
              .map((o) => (
                <OutgoingView key={o.txn} o={o} retry={retry} />
              ))}
            <div ref={bottom} />
          </div>
          {canSend ? (
            <Composer label="Nachricht schreiben" boxId="msg" boxLabel="Nachricht" value={text} onChange={setText} onSend={() => void submit()} roomId={roomId} onPick={(p) => picked.current.set(p.username, p.id)} files={files} onFiles={addFiles} onDropFile={dropFile} mentionsEnabled={!room.mls_enabled} />
          ) : (
            <p className="hint">{ended ? "" : "In diesem Raum darfst du nicht schreiben."}</p>
          )}
        </div>
        {threadRoot && (
          <aside className="thread" aria-label="Faden">
            <header>
              <h2>Faden</h2>
              <button type="button" className="linklike" onClick={() => setOpenThread(null)}>
                Faden schließen
              </button>
            </header>
            <MessageView msg={threadRoot} me={user.username} nameFor={nameFor} change={change} onThread={undefined} inThread />
            <div className="replies" role="log" aria-label="Antworten">
              {(view.threads.get(threadRoot.root.event_id) ?? []).map((m) => (
                <MessageView key={m.root.seq} msg={m} me={user.username} nameFor={nameFor} change={change} onThread={undefined} inThread />
              ))}
              {out
                .filter((o) => o.thread === threadRoot.root.event_id)
                .map((o) => (
                  <OutgoingView key={o.txn} o={o} retry={retry} />
                ))}
            </div>
            {canSend && !threadRoot.deleted ? (
              <Composer label="Antwort schreiben" boxId="reply" boxLabel="Antwort" value={replyText} onChange={setReplyText} onSend={() => void submit(threadRoot.root.event_id)} roomId={roomId} onPick={(p) => picked.current.set(p.username, p.id)} mentionsEnabled={!room.mls_enabled} />
            ) : (
              <p className="hint">{threadRoot.deleted ? "Die Ursprungsnachricht wurde gelöscht. Antworten sind nicht mehr möglich." : ""}</p>
            )}
          </aside>
        )}
      </div>
    </section>
  );
}
