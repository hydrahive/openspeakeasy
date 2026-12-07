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
import { IconDirectMessage, IconLockOpen, IconRoom } from "../../icons/Icons";
import { CallButton, Dot, EmptyState, newTxn, type StartCall, useSenderNames } from "./shared";
import { Composer } from "./Composer";
import { MessageView, OutgoingView, type Outgoing } from "./MessageView";
import { Members } from "./Members";

const PAGE = 50;

export function RoomView({ roomId, user, rt, conn, unread, online, onCall, callBusy }: { roomId: string; user: User; rt: Realtime; conn: ConnState; unread: UnreadApi; online: Online; onCall?: StartCall; callBusy: boolean }) {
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

  const add = useCallback((e: WireEvent) => {
    if (seen.current.has(e.seq)) return;
    seen.current.add(e.seq);
    setEvs((cur) => [...cur, e]);
  }, []);

  useEffect(() => {
    let off = () => {};
    let alive = true;
    seen.current = new Set();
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
        const first = await api.eventsBefore(roomId, 0, PAGE);
        if (!alive) return;
        first.events.forEach(add);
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
  }, [roomId, rt, add]);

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
      r.events.forEach((e) => seen.current.add(e.seq));
      setEvs((cur) => {
        const have = new Set(cur.map((x) => x.seq));
        return [...r.events.filter((e) => !have.has(e.seq)), ...cur];
      });
      setOlder((r.events[0]?.seq ?? 1) > 1);
    } catch (e) {
      setError(errorText(e));
    } finally {
      setLoadingOlder(false);
    }
  }

  async function deliver(o: Outgoing) {
    try {
      const content: Record<string, unknown> = o.thread ? { body: o.body, thread_root: o.thread } : { body: o.body };
      if (o.mentions && o.mentions.length > 0) content.mentions = o.mentions;
      if (o.attachments && o.attachments.length > 0) content.attachments = o.attachments;
      const ack = await rt.send(roomId, content, o.txn);
      add(ack.event); // falls der Kanal es noch nicht geliefert hat; doppelte Positionen werden ignoriert
      setOut((cur) => cur.filter((x) => x.txn !== o.txn));
    } catch (e) {
      const msg = e instanceof RealtimeError ? e.message : "Senden hat nicht geklappt.";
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
    const mentions = body.includes("@") ? await resolveMentions(body, picked.current, async (q) => (await api.users(q, roomId)).users) : [];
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
      const content: Record<string, unknown> = type === "chat.edit.v1" ? { target, body: body ?? "" } : { target };
      const ack = await rt.send(roomId, content, newTxn(), type);
      add(ack.event);
      return null;
    } catch (e) {
      return e instanceof RealtimeError ? e.message : "Das hat nicht geklappt.";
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
        {/* Wie in der Vorschau: ein kurzer Hinweis, dass der Server die Nachrichten technisch lesen kann,
            jetzt als OFFENES Schloss-Symbol mit Tooltip (nicht geschlossen: es ist ja nicht Ende-zu-Ende
            verschlüsselt) statt als lose Zeile unter dem Verlauf. */}
        <span
          className="e2e-note"
          role="img"
          aria-label="Nicht Ende-zu-Ende verschlüsselt: Der Betreiber dieses Servers kann diese Nachrichten technisch lesen."
          title="Nicht Ende-zu-Ende verschlüsselt: Der Betreiber dieses Servers kann diese Nachrichten technisch lesen."
        >
          <IconLockOpen aria-hidden="true" size={15} />
        </span>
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
            <Composer label="Nachricht schreiben" boxId="msg" boxLabel="Nachricht" value={text} onChange={setText} onSend={() => void submit()} roomId={roomId} onPick={(p) => picked.current.set(p.username, p.id)} files={files} onFiles={addFiles} onDropFile={dropFile} />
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
              <Composer label="Antwort schreiben" boxId="reply" boxLabel="Antwort" value={replyText} onChange={setReplyText} onSend={() => void submit(threadRoot.root.event_id)} roomId={roomId} onPick={(p) => picked.current.set(p.username, p.id)} />
            ) : (
              <p className="hint">{threadRoot.deleted ? "Die Ursprungsnachricht wurde gelöscht. Antworten sind nicht mehr möglich." : ""}</p>
            )}
          </aside>
        )}
      </div>
    </section>
  );
}
