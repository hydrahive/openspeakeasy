import { useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import { api, type RoomInfo, type User, type WireEvent } from "../api";
import { Button, ErrorBox, errorText, Field, Form } from "../components/ui";
import { navigate } from "../route";
import type { ConnState, Realtime } from "../realtime";
import { RealtimeError } from "../realtime";

const PAGE = 50;

/** Der Text einer Nachricht. Er wird immer als Text angezeigt, nie als HTML. */
export function messageBody(e: WireEvent): string {
  const b = e.content.body;
  return typeof b === "string" ? b : "";
}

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

interface Line {
  e: WireEvent;
}
interface Outgoing {
  txn: string;
  body: string;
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
  const [lines, setLines] = useState<Line[]>([]);
  const [out, setOut] = useState<Outgoing[]>([]);
  const [text, setText] = useState("");
  const [older, setOlder] = useState(false);
  const [loadingOlder, setLoadingOlder] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [ended, setEnded] = useState<string | null>(null);
  const bottom = useRef<HTMLDivElement>(null);
  const seen = useRef(new Set<number>());

  const add = useCallback((e: WireEvent) => {
    if (seen.current.has(e.seq)) return;
    seen.current.add(e.seq);
    setLines((cur) => [...cur, { e }].sort((a, b) => a.e.seq - b.e.seq));
  }, []);

  useEffect(() => {
    let off = () => {};
    let alive = true;
    seen.current = new Set();
    setLines([]);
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
  }, [lines.length, out.length]);

  async function loadOlder() {
    const first = lines[0]?.e.seq;
    if (!first) return;
    setLoadingOlder(true);
    try {
      const r = await api.eventsBefore(roomId, first, PAGE);
      r.events.forEach((e) => seen.current.add(e.seq));
      setLines((cur) => {
        const have = new Set(cur.map((l) => l.e.seq));
        return [...r.events.filter((e) => !have.has(e.seq)).map((e) => ({ e })), ...cur].sort((a, b) => a.e.seq - b.e.seq);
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
      const ack = await rt.send(roomId, { body: o.body }, o.txn);
      add(ack.event); // falls der Kanal es noch nicht geliefert hat; doppelte Positionen werden ignoriert
      setOut((cur) => cur.filter((x) => x.txn !== o.txn));
    } catch (e) {
      const msg = e instanceof RealtimeError ? e.message : "Senden hat nicht geklappt.";
      setOut((cur) => cur.map((x) => (x.txn === o.txn ? { ...x, state: "failed", error: msg } : x)));
    }
  }

  function submit(ev?: FormEvent) {
    ev?.preventDefault();
    const body = text;
    if (!body.trim()) return;
    const o: Outgoing = { txn: newTxn(), body, state: "sending" };
    setOut((cur) => [...cur, o]);
    setText("");
    void deliver(o);
  }

  function retry(o: Outgoing) {
    const again: Outgoing = { ...o, state: "sending", error: undefined };
    setOut((cur) => cur.map((x) => (x.txn === o.txn ? again : x)));
    void deliver(again); // dieselbe txn_id: Kam die erste Sendung an, entsteht trotzdem nur ein Ereignis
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
      <div className="log" role="log" aria-label="Nachrichten" aria-live="polite">
        {older && (
          <Button onClick={() => void loadOlder()} busy={loadingOlder}>
            Ältere Nachrichten laden
          </Button>
        )}
        {lines.map(({ e }) =>
          e.type === "chat.message.v1" ? (
            <article key={e.seq} className={"msg" + (e.sender.startsWith("@" + user.username + ":") ? " mine" : "")} data-seq={e.seq}>
              <header>
                <strong>{shortName(e.sender)}</strong> <time dateTime={new Date(e.ts).toISOString()}>{timeOf(e.ts)}</time>
              </header>
              <p className="body">{messageBody(e)}</p>
            </article>
          ) : (
            <p key={e.seq} className="sys" data-seq={e.seq}>
              {e.type === "room.created.v1" ? "Raum angelegt." : "Ereignis " + e.type}
            </p>
          ),
        )}
        {out.map((o) => (
          <article key={o.txn} className={"msg mine " + o.state} aria-label="Wird gesendet">
            <p className="body">{o.body}</p>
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
        ))}
        <div ref={bottom} />
      </div>
      {canSend ? (
        <form aria-label="Nachricht schreiben" className="composer" onSubmit={submit}>
          <label htmlFor="msg" className="sr-only">
            Nachricht
          </label>
          <textarea
            id="msg"
            value={text}
            rows={2}
            maxLength={16000}
            placeholder="Nachricht schreiben (Enter sendet, Umschalt+Enter macht eine neue Zeile)"
            onChange={(ev) => setText(ev.target.value)}
            onKeyDown={(ev) => {
              if (ev.key === "Enter" && !ev.shiftKey) {
                ev.preventDefault();
                submit();
              }
            }}
          />
          <Button type="submit" kind="primary" disabled={!text.trim()}>
            Senden
          </Button>
        </form>
      ) : (
        <p className="hint">{ended ? "" : "In diesem Raum darfst du nicht schreiben."}</p>
      )}
    </section>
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
