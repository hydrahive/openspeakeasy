import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { api, type RoomInfo, type User, type WireEvent } from "../api";
import { Button, ErrorBox, errorText, Field, Form } from "../components/ui";
import { navigate } from "../route";
import type { ConnState, Realtime } from "../realtime";
import { RealtimeError } from "../realtime";
import { Rich } from "../components/Rich";
import { derive, type Message } from "../timeline";

const PAGE = 50;

function shortName(id: string): string {
  const i = id.indexOf(":");
  return i > 0 ? id.slice(0, i) : id;
}

function timeOf(ts: number): string {
  return new Date(ts).toLocaleTimeString("de-DE", { hour: "2-digit", minute: "2-digit" });
}

export function RoomList({ user }: { user: User }) {
  const [rooms, setRooms] = useState<RoomInfo[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [name, setName] = useState("");
  const [vis, setVis] = useState<"community" | "private">("community");
  const [busy, setBusy] = useState(false);

  const load = useCallback(async () => {
    try {
      setRooms((await api.rooms()).rooms);
    } catch (e) {
      setError(errorText(e));
    }
  }, []);
  useEffect(() => {
    void load();
  }, [load]);

  async function create() {
    setBusy(true);
    setError(null);
    try {
      const { room } = await api.createRoom(name, vis);
      setName("");
      navigate("/raum/" + encodeURIComponent(room.room_id));
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="card">
      <h1>Hallo {user.display_name}</h1>
      <p className="lead">
        Du bist angemeldet als <code>{user.id}</code>.
      </p>
      <h2>Räume</h2>
      <ErrorBox error={error} />
      {rooms === null ? (
        <p>Lade …</p>
      ) : rooms.length === 0 ? (
        <p className="hint">{user.role === "owner" ? "Noch kein Raum. Lege unten den ersten an." : "Es gibt noch keinen Raum, den du sehen kannst."}</p>
      ) : (
        <ul className="list" aria-label="Räume">
          {rooms.map((r) => (
            <li key={r.room_id}>
              <a href={"#/raum/" + encodeURIComponent(r.room_id)}>{r.name}</a>
              <span className="badge">{r.visibility === "private" ? "privat" : "offen"}</span>
            </li>
          ))}
        </ul>
      )}
      {user.role === "owner" && (
        <Form label="Raum anlegen" onSubmit={() => void create()}>
          <h2>Raum anlegen</h2>
          <Field name="room_name" label="Raumname" value={name} onChange={setName} />
          <div className="field">
            <label htmlFor="room_vis">Sichtbarkeit</label>
            <select id="room_vis" value={vis} onChange={(ev) => setVis(ev.target.value as "community" | "private")}>
              <option value="community">Offen: jedes Konto auf diesem Server</option>
              <option value="private">Privat: nur eingetragene Mitglieder</option>
            </select>
          </div>
          <Button type="submit" kind="primary" busy={busy}>
            Raum anlegen
          </Button>
        </Form>
      )}
    </section>
  );
}

interface Outgoing {
  txn: string;
  body: string;
  /** Antwort im Faden: Kennung der Ursprungsnachricht */
  thread?: string;
  state: "sending" | "failed";
  error?: string;
}

function newTxn(): string {
  const b = new Uint8Array(12);
  crypto.getRandomValues(b);
  return Array.from(b, (x) => x.toString(16).padStart(2, "0")).join("");
}

export function RoomView({ roomId, user, rt, conn }: { roomId: string; user: User; rt: Realtime; conn: ConnState }) {
  const [room, setRoom] = useState<RoomInfo | null>(null);
  const [missing, setMissing] = useState<string | null>(null);
  const [evs, setEvs] = useState<WireEvent[]>([]);
  const [openThread, setOpenThread] = useState<string | null>(null);
  const [out, setOut] = useState<Outgoing[]>([]);
  const [text, setText] = useState("");
  const [replyText, setReplyText] = useState("");
  const [older, setOlder] = useState(false);
  const [loadingOlder, setLoadingOlder] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [ended, setEnded] = useState<string | null>(null);
  const view = useMemo(() => derive(evs), [evs]);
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
      const ack = await rt.send(roomId, content, o.txn);
      add(ack.event); // falls der Kanal es noch nicht geliefert hat; doppelte Positionen werden ignoriert
      setOut((cur) => cur.filter((x) => x.txn !== o.txn));
    } catch (e) {
      const msg = e instanceof RealtimeError ? e.message : "Senden hat nicht geklappt.";
      setOut((cur) => cur.map((x) => (x.txn === o.txn ? { ...x, state: "failed", error: msg } : x)));
    }
  }

  function submit(thread?: string) {
    const body = thread ? replyText : text;
    if (!body.trim()) return;
    const o: Outgoing = { txn: newTxn(), body, thread, state: "sending" };
    setOut((cur) => [...cur, o]);
    if (thread) setReplyText("");
    else setText("");
    void deliver(o);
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

  return (
    <section className="card room">
      <header className="room-head">
        <h1>{room.name}</h1>
        <span className="badge">{room.visibility === "private" ? "privat" : "offen"}</span>
        {conn !== "online" && (
          <span className="badge warn" role="status">
            {conn === "connecting" ? "Verbinde …" : "Keine Verbindung, wird erneut versucht"}
          </span>
        )}
      </header>
      <p className="hint e2e-note">Nicht Ende-zu-Ende verschlüsselt: Der Betreiber dieses Servers kann diese Nachrichten technisch lesen.</p>
      <ErrorBox error={error} />
      {ended && (
        <p className="error-box" role="alert">
          {ended}
        </p>
      )}
      {room.capabilities["room.manage"] && room.visibility === "private" && <Members roomId={roomId} />}
      <div className="room-body">
        <div className="main-col">
          <div className="log" role="log" aria-label="Nachrichten" aria-live="polite">
            {older && (
              <Button onClick={() => void loadOlder()} busy={loadingOlder}>
                Ältere Nachrichten laden
              </Button>
            )}
            {view.main.map((it) =>
              it.kind === "system" ? (
                <p key={"s" + it.seq} className="sys" data-seq={it.seq}>
                  {it.text}
                </p>
              ) : (
                <MessageView key={it.msg.root.seq} msg={it.msg} me={user.username} change={change} onThread={() => setOpenThread(it.msg.root.event_id)} />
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
            <Composer label="Nachricht schreiben" boxId="msg" boxLabel="Nachricht" value={text} onChange={setText} onSend={() => submit()} />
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
            <MessageView msg={threadRoot} me={user.username} change={change} onThread={undefined} inThread />
            <div className="replies" role="log" aria-label="Antworten">
              {(view.threads.get(threadRoot.root.event_id) ?? []).map((m) => (
                <MessageView key={m.root.seq} msg={m} me={user.username} change={change} onThread={undefined} inThread />
              ))}
              {out
                .filter((o) => o.thread === threadRoot.root.event_id)
                .map((o) => (
                  <OutgoingView key={o.txn} o={o} retry={retry} />
                ))}
            </div>
            {canSend && !threadRoot.deleted ? (
              <Composer label="Antwort schreiben" boxId="reply" boxLabel="Antwort" value={replyText} onChange={setReplyText} onSend={() => submit(threadRoot.root.event_id)} />
            ) : (
              <p className="hint">{threadRoot.deleted ? "Die Ursprungsnachricht wurde gelöscht. Antworten sind nicht mehr möglich." : ""}</p>
            )}
          </aside>
        )}
      </div>
    </section>
  );
}

function Composer(props: { label: string; boxId: string; boxLabel: string; value: string; onChange: (v: string) => void; onSend: () => void }) {
  return (
    <form
      aria-label={props.label}
      className="composer"
      onSubmit={(event) => {
        event.preventDefault();
        props.onSend();
      }}
    >
      <label htmlFor={props.boxId} className="sr-only">
        {props.boxLabel}
      </label>
      <textarea
        id={props.boxId}
        value={props.value}
        rows={2}
        maxLength={16000}
        placeholder={props.boxLabel + " schreiben (Enter sendet, Umschalt+Enter macht eine neue Zeile)"}
        onChange={(event) => props.onChange(event.target.value)}
        onKeyDown={(event) => {
          if (event.code === "Enter" && !event.shiftKey) {
            event.preventDefault();
            props.onSend();
          }
        }}
      />
      <Button type="submit" kind="primary" disabled={!props.value.trim()}>
        Senden
      </Button>
    </form>
  );
}

function OutgoingView({ o, retry }: { o: Outgoing; retry: (o: Outgoing) => void }) {
  return (
    <article className={"msg mine " + o.state} aria-label="Wird gesendet">
      <div className="body">
        <span className="txt">{o.body}</span>
      </div>
      <p className="hint">
        {o.state === "sending" ? (
          "Wird gesendet …"
        ) : (
          <>
            Nicht gesendet: {o.error}{" "}
            <button className="linklike" onClick={() => retry(o)}>
              Erneut senden
            </button>
          </>
        )}
      </p>
    </article>
  );
}

function MessageView(props: {
  msg: Message;
  me: string;
  change: (type: "chat.edit.v1" | "chat.delete.v1", target: string, body?: string) => Promise<string | null>;
  onThread: (() => void) | undefined;
  inThread?: boolean;
}) {
  const { msg, me } = props;
  const root = msg.root;
  const mine = root.sender.startsWith("@" + me + ":");
  const [mode, setMode] = useState<"view" | "edit" | "confirm">("view");
  const [draft, setDraft] = useState(msg.body);
  const [err, setErr] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  async function run(type: "chat.edit.v1" | "chat.delete.v1", body?: string) {
    setBusy(true);
    setErr(null);
    const problem = await props.change(type, root.event_id, body);
    setBusy(false);
    if (problem) setErr(problem);
    else setMode("view");
  }

  return (
    <article className={"msg" + (mine ? " mine" : "") + (msg.deleted ? " deleted" : "")} data-seq={root.seq} data-event={root.event_id}>
      <header>
        <strong>{shortName(root.sender)}</strong> <time dateTime={new Date(root.ts).toISOString()}>{timeOf(root.ts)}</time>
        {msg.edited && !msg.deleted && <span className="badge">bearbeitet</span>}
      </header>
      {msg.deleted ? (
        <p className="body gone">Diese Nachricht wurde gelöscht.</p>
      ) : mode === "edit" ? (
        <form
          aria-label="Nachricht bearbeiten"
          className="editor"
          onSubmit={(event) => {
            event.preventDefault();
            if (draft.trim()) void run("chat.edit.v1", draft);
          }}
        >
          <label htmlFor={"edit-" + root.seq} className="sr-only">
            Neuer Text
          </label>
          <textarea id={"edit-" + root.seq} value={draft} rows={3} maxLength={16000} onChange={(event) => setDraft(event.target.value)} />
          <p className="hint">Der bisherige Text bleibt gespeichert und abrufbar, bis die Nachricht gelöscht wird. Zum Entfernen eines Geheimnisses: Nachricht löschen.</p>
          <div className="row">
            <Button type="submit" kind="primary" busy={busy} disabled={!draft.trim()}>
              Speichern
            </Button>
            <Button
              onClick={() => {
                setMode("view");
                setDraft(msg.body);
                setErr(null);
              }}
            >
              Abbrechen
            </Button>
          </div>
        </form>
      ) : (
        <Rich body={msg.body} />
      )}
      {err && (
        <p className="error-box" role="alert">
          {err}
        </p>
      )}
      {!msg.deleted && mode === "confirm" && (
        <div className="confirm" role="alertdialog" aria-label="Löschen bestätigen">
          <p>Diese Nachricht wirklich löschen? Der Text wird endgültig entfernt, auch frühere Fassungen. Wer ihn schon gelesen hat, behält ihn.</p>
          <div className="row">
            <Button kind="danger" busy={busy} onClick={() => void run("chat.delete.v1")}>
              Endgültig löschen
            </Button>
            <Button onClick={() => setMode("view")}>Abbrechen</Button>
          </div>
        </div>
      )}
      {mode === "view" && (
        <footer className="actions">
          {props.onThread && !props.inThread && (!msg.deleted || msg.replyCount > 0) && (
            <button type="button" className="linklike" onClick={props.onThread}>
              {msg.replyCount === 0 ? "Antworten" : msg.replyCount === 1 ? "1 Antwort" : `${msg.replyCount} Antworten`}
            </button>
          )}
          {mine && !msg.deleted && (
            <>
              <button
                type="button"
                className="linklike"
                onClick={() => {
                  setDraft(msg.body);
                  setMode("edit");
                }}
              >
                Bearbeiten
              </button>
              <button type="button" className="linklike" onClick={() => setMode("confirm")}>
                Löschen
              </button>
            </>
          )}
        </footer>
      )}
    </article>
  );
}

function Members({ roomId }: { roomId: string }) {
  const [name, setName] = useState("");
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);
  async function act(add: boolean) {
    setMsg(null);
    const n = name.trim().toLowerCase();
    try {
      if (add) await api.addMember(roomId, name);
      else await api.removeMember(roomId, name);
      setMsg({ ok: true, text: add ? `${n} ist jetzt Mitglied.` : `${n} ist kein Mitglied mehr.` });
      setName("");
    } catch (e) {
      setMsg({ ok: false, text: errorText(e) });
    }
  }
  return (
    <details className="members">
      <summary>Mitglieder verwalten</summary>
      <Form label="Mitglied ändern" onSubmit={() => void act(true)}>
        <Field name="member_name" label="Benutzername" value={name} onChange={setName} />
        <div className="row">
          <Button type="submit" kind="primary" disabled={!name.trim()}>
            Hinzufügen
          </Button>
          <Button kind="danger" disabled={!name.trim()} onClick={() => void act(false)}>
            Entfernen
          </Button>
        </div>
        {msg && (
          <p className={msg.ok ? "ok-box" : "error-box"} role={msg.ok ? "status" : "alert"}>
            {msg.text}
          </p>
        )}
      </Form>
    </details>
  );
}
