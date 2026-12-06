import { useCallback, useEffect, useMemo, useRef, useState, type ComponentType } from "react";
import { api, ApiError, uploadFile, type Member, type Peer, type RoomInfo, type User, type WireEvent } from "../api";
import { Avatar, Button, ErrorBox, errorText, Field, Form } from "../components/ui";
import { navigate } from "../route";
import type { ConnState, Realtime } from "../realtime";
import { RealtimeError } from "../realtime";
import { Rich } from "../components/Rich";
import { Attachments } from "../components/Attachments";
import { canSend as canSendNow, checkFile, formatSize, readyRefs, type AttachmentRef, type Pending } from "../attachments";
import { derive, type Message } from "../timeline";
import { activeToken, applyPick, resolveMentions, type Token } from "../mentions";
import { countFor, formatCount, nextMark, type UnreadApi } from "../unread";
import { isOnline, presenceLabel, type Online } from "../presence";
import { plannedHint, PLANNED_CHANNELS, type PlannedChannel, type PlannedIcon } from "../planned";
import {
  IconAssist,
  IconClip,
  IconClock,
  IconDirectMessage,
  IconEditor,
  IconForum,
  IconGear,
  IconModeration,
  IconPhone,
  IconPlus,
  IconRoom,
  IconScreen,
  IconSend,
  IconVoiceChannel,
  type IconProps,
} from "../icons/Icons";

/** Zustand der Raumliste (Scheibe 1): lädt einmal und holt sich neu, wenn ein neuer Raum über die
 * Zähler sichtbar wird (z. B. eine Direktnachricht, die jemand mit dir beginnt). Von der Kanalliste
 * (Sidebar, immer sichtbar) und der Startseite gemeinsam genutzt. */
export function useRoomsState(unread: UnreadApi): { rooms: RoomInfo[] | null; error: string | null; reload: () => Promise<void> } {
  const [rooms, setRooms] = useState<RoomInfo[] | null>(null);
  const [error, setError] = useState<string | null>(null);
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
  const known = rooms?.length ?? -1;
  const live = unread.map.size;
  useEffect(() => {
    if (known >= 0 && live > known) void load();
  }, [known, live, load]);
  return { rooms, error, reload: load };
}

const PAGE = 50;

/** Startet einen Anruf; zeigt den Fehler als Text, bis der Nutzer ihn bestätigt (einfachstes Muster: window.alert
 * wäre unpassend, darum ein kurzlebiger Zustand direkt an der Schaltfläche). */
export type StartCall = (username: string, displayName?: string) => Promise<void>;

function CallButton({ username, displayName, me, onCall, busy }: { username: string; displayName: string; me: string; onCall?: StartCall; busy: boolean }) {
  const [error, setError] = useState<string | null>(null);
  if (!onCall || username === me) return null;
  const call = onCall;
  async function go() {
    setError(null);
    try {
      await call(username, displayName);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Anruf konnte nicht gestartet werden.");
    }
  }
  return (
    <span className="call-btn-wrap">
      <button type="button" className="linklike" onClick={() => void go()} disabled={busy} aria-label={`${displayName} anrufen`}>
        <IconPhone aria-hidden="true" /> Anrufen
      </button>
      {error && (
        <span className="error-box" role="alert">
          {error}
        </span>
      )}
    </span>
  );
}

function shortName(id: string): string {
  const i = id.indexOf(":");
  return i > 0 ? id.slice(0, i) : id;
}

function timeOf(ts: number): string {
  return new Date(ts).toLocaleTimeString("de-DE", { hour: "2-digit", minute: "2-digit" });
}

function Counts({ unread, mentions }: { unread: number; mentions: number }) {
  if (unread === 0 && mentions === 0) return null;
  return (
    <>
      {mentions > 0 && (
        <span className="count mention-count" title="Erwähnungen von dir" aria-label={`${mentions} Erwähnungen`}>
          @{formatCount(mentions)}
        </span>
      )}
      {unread > 0 && (
        <span className="count" title="Ungelesene Nachrichten" aria-label={`${unread} ungelesen`}>
          {formatCount(unread)}
        </span>
      )}
    </>
  );
}

/** Bildet den Symbol-Schlüssel aus src/planned.ts auf das gezeichnete Symbol ab. */
const PLANNED_ICONS: Record<PlannedIcon, ComponentType<IconProps>> = {
  forum: IconForum,
  voice: IconVoiceChannel,
  screen: IconScreen,
  editor: IconEditor,
  assist: IconAssist,
  moderation: IconModeration,
};

/** Ein geplanter, noch nicht gebauter Kanal (siehe src/planned.ts): gedämpfte Schrift, Meilenstein-Schild,
 * kein Link. Ein Klick zeigt nur einen kurzen Hinweis direkt darunter, ohne Navigation und ohne jede
 * Attrappe der eigentlichen Funktion. Kein `<a href>`, damit nichts davon versehentlich für navigierbar
 * gehalten oder von Tests als Link gefunden wird. */
function PlannedRow({ c }: { c: PlannedChannel }) {
  const [showHint, setShowHint] = useState(false);
  const hint = plannedHint(c.milestone, c.hint);
  const Icon = PLANNED_ICONS[c.icon];
  return (
    <li className="ch-item ch-item-plan">
      <button type="button" className="ch plan" aria-pressed={showHint} title={hint} onClick={() => setShowHint((v) => !v)}>
        <span className="ic">
          <Icon aria-hidden="true" />
        </span>
        <span className="label">{c.name}</span>
      </button>
      <span className="badge plan" aria-label={`Geplant, Meilenstein M${c.milestone}`}>
        <IconClock aria-hidden="true" size={11} /> M{c.milestone}
      </span>
      {showHint && <p className="hint plan-hint">{hint}</p>}
    </li>
  );
}

/** Leerzustand mit kleiner Illustration (freigegebener Grafik-Entwurf, Punkt 4): ein Kreis mit dem
 * passenden Symbol in der Mitte, darunter Überschrift und kurzer Text. Rein dekorativ (aria-hidden); der
 * Inhalt für Bildschirmleser ist die Überschrift (h3) und der Text (p). */
const EMPTY_ICONS: Record<"room" | "send" | "dm", ComponentType<IconProps>> = {
  room: IconRoom,
  send: IconSend,
  dm: IconDirectMessage,
};
function EmptyState({ icon, title, text }: { icon: "room" | "send" | "dm"; title: string; text: string }) {
  const Icon = EMPTY_ICONS[icon];
  return (
    <div className="empty">
      <span className="empty-ring" aria-hidden="true">
        <svg viewBox="0 0 96 96" width="96" height="96">
          <circle cx="48" cy="48" r="40" fill="none" stroke="var(--line)" strokeWidth="1.6" />
        </svg>
        <Icon size={36} className="empty-icon" />
      </span>
      <h3>{title}</h3>
      <p>{text}</p>
    </div>
  );
}

/** Punkt mit Text für Bildschirmleser: Farbe allein sagt nichts. `asIcon` legt ihn wie in der
 * Vorschau unten rechts über einen Avatar statt daneben zu stehen. */
function Dot({ online, asIcon }: { online: boolean; asIcon?: boolean }) {
  return (
    <span
      className={(asIcon ? "dot " : "presence ") + (online ? "on" : "off")}
      role="img"
      aria-label={presenceLabel(online)}
      title={presenceLabel(online)}
    />
  );
}

/** Startseite ohne gewählten Raum: im Rahmen der abgenommenen Vorschau (leerer Hauptbereich statt
 * Formularseite). Raum anlegen und Direktnachricht beginnen laufen über die „+“-Knöpfe der Kanalliste
 * (Sidebar), nicht mehr über Formulare auf dieser Seite. */
export function RoomList({ user, unread }: { user: User; unread: UnreadApi }) {
  const { rooms, error } = useRoomsState(unread);
  return (
    <section className="welcome">
      <div className="room-head">
        <h1>Willkommen</h1>
      </div>
      <div className="welcome-content">
        <ErrorBox error={error} />
        {/* Leerzustand „noch kein Raum gewählt“ (freigegebener Grafik-Entwurf, Punkt 4): immer sichtbar,
            solange keine Seite mit Raum offen ist, unabhängig davon, ob es schon Räume/DMs gibt. */}
        <EmptyState icon="room" title="Noch kein Raum gewählt" text="Wähle links einen Raum oder eine Direktnachricht aus, um loszulegen." />
        <p className="hint">
          Angemeldet als <code>{user.id}</code>.
        </p>
        {rooms === null ? (
          <p>Lade …</p>
        ) : (
          <>
            {rooms.filter((r) => r.kind !== "dm").length === 0 && (
              <p className="hint">
                <IconRoom aria-hidden="true" size={16} /> {user.role === "owner" ? "Noch kein Raum. Lege links bei „Räume“ mit + den ersten an." : "Es gibt noch keinen Raum, den du sehen kannst."}
              </p>
            )}
            {rooms.filter((r) => r.kind === "dm").length === 0 && (
              <p className="hint">
                <IconDirectMessage aria-hidden="true" size={16} /> Noch keine Direktnachricht. Beginne links bei „Direktnachrichten“ mit + eine Unterhaltung.
              </p>
            )}
          </>
        )}
        <p className="hint">Nicht Ende-zu-Ende verschlüsselt: Der Betreiber dieses Servers kann Inhalte technisch lesen.</p>
      </div>
    </section>
  );
}

/** Formular „Raum anlegen“ im Dialog hinter dem „+“ neben der Kategorie „Räume“. */
function CreateRoomDialogContent({ onDone }: { onDone: () => void }) {
  const [name, setName] = useState("");
  const [vis, setVis] = useState<"community" | "private">("community");
  const [busy, setBusy] = useState(false);
  const [createErr, setCreateErr] = useState<string | null>(null);

  async function create() {
    setBusy(true);
    setCreateErr(null);
    try {
      const { room } = await api.createRoom(name, vis);
      setName("");
      onDone();
      navigate("/raum/" + encodeURIComponent(room.room_id));
    } catch (e) {
      setCreateErr(errorText(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <h2>Raum anlegen</h2>
      <Form label="Raum anlegen" onSubmit={() => void create()}>
        <Field name="room_name" label="Raumname" value={name} onChange={setName} />
        <div className="field">
          <label htmlFor="room_vis">Sichtbarkeit</label>
          <select id="room_vis" value={vis} onChange={(ev) => setVis(ev.target.value as "community" | "private")}>
            <option value="community">Offen: jedes Konto auf diesem Server</option>
            <option value="private">Privat: nur eingetragene Mitglieder</option>
          </select>
        </div>
        <ErrorBox error={createErr} />
        <div className="row end">
          <Button type="submit" kind="primary" busy={busy}>
            Raum anlegen
          </Button>
          <Button onClick={onDone}>Abbrechen</Button>
        </div>
      </Form>
    </>
  );
}

/** Schmale Kanalliste links (Discord/TeamSpeak-Stil der abgenommenen Vorschau, Klasse "side"): Räume und
 * Direktnachrichten in eigenen Kategorien, mit Zähler-Abzeichen; die aktuell offene Seite ist markiert.
 * „+“ neben der Kategorie öffnet den passenden Dialog (Raum anlegen bzw. Direktnachricht beginnen). Die
 * Nutzerleiste unten (Klasse "me") trägt das Menü mit den Kontoseiten (Geräte, Einladungen, Passwort,
 * Abmelden) und der Serverversion, das früher in der Kopfleiste stand. */
export function Sidebar({
  user,
  unread,
  online,
  activeRoomId,
  serverName,
  serverVersion,
  onSignOut,
  onCall,
  callBusy,
  showPlanned,
  onTogglePlanned,
}: {
  user: User;
  unread: UnreadApi;
  online: Online;
  activeRoomId: string | null;
  serverName: string;
  serverVersion: string;
  onSignOut: () => void;
  onCall?: StartCall;
  callBusy: boolean;
  /** Schalter „Geplante Funktionen anzeigen“ (Punkt 9): Zustand kommt von App, damit Server-Leiste und
   * Seitenleiste übereinstimmen. */
  showPlanned: boolean;
  onTogglePlanned: () => void;
}) {
  const { rooms } = useRoomsState(unread);
  const roomsOnly = (rooms ?? []).filter((r) => r.kind !== "dm");
  const dms = (rooms ?? []).filter((r) => r.kind === "dm");
  const [dialog, setDialog] = useState<"room" | "dm" | null>(null);
  const [menuOpen, setMenuOpen] = useState(false);
  const plannedByCat = (cat: PlannedChannel["cat"]) => PLANNED_CHANNELS.filter((p) => p.cat === cat);
  return (
    <nav className="side" aria-label="Kanäle">
      <h2>{serverName || "Server"}</h2>
      <div className="scroll">
        <div className="cat">
          <span>Räume</span>
          {user.role === "owner" && (
            <button type="button" className="linklike add" aria-label="Raum anlegen" title="Raum anlegen" onClick={() => setDialog("room")}>
              <IconPlus aria-hidden="true" size={16} />
            </button>
          )}
        </div>
        <ul className="ch-list" aria-label="Räume">
          {roomsOnly.map((r) => {
            const c = countFor(r, unread.map);
            return (
              // Das Abzeichen bleibt bewusst AUSSERHALB des Links: Ein Link, dessen zugänglicher Name den
              // Zähler mit einschließt, wäre für Bildschirmleser und genaue Namensvergleiche unbrauchbar
              // ("allgemein 3 ungelesen" statt "allgemein"). Das Markup folgt hier dem alten RoomList.
              <li key={r.room_id} className="ch-item">
                <a className={"ch" + (activeRoomId === r.room_id ? " act" : "")} href={"#/raum/" + encodeURIComponent(r.room_id)} title={r.visibility === "private" ? "Privater Raum" : "Offener Raum"}>
                  {/* Kein eigenes Schloss-Symbol im freigegebenen Satz (18 Symbole): Raum-Symbol für offen
                      und privat gleich, die Sichtbarkeit steht im Titel und im Raumkopf (span.hint). */}
                  <span className="ic">
                    <IconRoom aria-hidden="true" />
                  </span>
                  <span className="label">{r.name}</span>
                </a>
                <span className="n">
                  <Counts {...c} />
                </span>
              </li>
            );
          })}
          {showPlanned && plannedByCat("Räume").map((p) => <PlannedRow key={p.id} c={p} />)}
        </ul>
        <div className="cat">
          <span>Direktnachrichten</span>
          <button type="button" className="linklike add" aria-label="Direktnachricht beginnen" title="Direktnachricht beginnen" onClick={() => setDialog("dm")}>
            <IconPlus aria-hidden="true" size={16} />
          </button>
        </div>
        <ul className="ch-list" aria-label="Direktnachrichten">
          {dms.map((r) => {
            const c = countFor(r, unread.map);
            const dispName = r.peer?.display_name || r.peer?.username || "Unbekannt";
            return (
              <li key={r.room_id} className="ch-item">
                <span className="av-wrap ic">
                  <Avatar name={dispName} size={20} />
                  <Dot online={isOnline(online, r.peer?.username)} asIcon />
                </span>
                <a className={"ch" + (activeRoomId === r.room_id ? " act" : "")} href={"#/raum/" + encodeURIComponent(r.room_id)}>
                  <span className="label">{dispName}</span>
                </a>
                <span className="n">
                  <Counts {...c} />
                </span>
              </li>
            );
          })}
        </ul>
        {showPlanned && (
          <>
            {(["Sprache", "Zusammenarbeit", "Verwaltung"] as const).map((cat) => {
              const items = plannedByCat(cat);
              if (items.length === 0) return null;
              return (
                <div key={cat}>
                  <div className="cat">
                    <span>{cat}</span>
                  </div>
                  <ul className="ch-list" aria-label={cat}>
                    {items.map((p) => (
                      <PlannedRow key={p.id} c={p} />
                    ))}
                  </ul>
                </div>
              );
            })}
          </>
        )}
      </div>
      <div className="me">
        <Avatar name={user.display_name} size={32} />
        <div>
          <div className="lead-name">{user.display_name}</div>
          <p className="hint">online</p>
        </div>
        <span className="sp" />
        <button type="button" aria-haspopup="menu" aria-expanded={menuOpen} aria-label="Konto-Menü" title="Konto-Menü" onClick={() => setMenuOpen((o) => !o)}>
          <IconGear aria-hidden="true" />
        </button>
        {menuOpen && (
          <nav aria-label="Hauptmenü" className="me-menu">
            <a href="#/geraete" onClick={() => setMenuOpen(false)}>
              Geräte
            </a>
            {user.role === "owner" && (
              <a href="#/einladungen" onClick={() => setMenuOpen(false)}>
                Einladungen
              </a>
            )}
            <a href="#/passwort" onClick={() => setMenuOpen(false)}>
              Passwort
            </a>
            <button type="button" className="linklike" aria-pressed={showPlanned} onClick={onTogglePlanned}>
              Geplante Funktionen anzeigen {showPlanned ? "(ein)" : "(aus)"}
            </button>
            <button type="button" className="linklike" onClick={onSignOut}>
              Abmelden
            </button>
            <div className="me-version">Serverversion {serverVersion}</div>
          </nav>
        )}
      </div>
      {dialog === "room" && (
        <dialog open aria-label="Raum anlegen">
          <CreateRoomDialogContent onDone={() => setDialog(null)} />
        </dialog>
      )}
      {dialog === "dm" && (
        <dialog open aria-label="Direktnachricht beginnen">
          <h2>Direktnachricht beginnen</h2>
          <DirectSearch me={user.username} onCall={onCall} callBusy={callBusy} onDone={() => setDialog(null)} />
          <div className="row end">
            <Button onClick={() => setDialog(null)}>Schließen</Button>
          </div>
        </dialog>
      )}
    </nav>
  );
}

/** Sucht ein Konto und öffnet die Direktnachricht mit ihm. Dies ist zugleich die Mitgliederliste des
 * Plans (Abschnitt M1 Nr. 7: „aus DM oder Mitgliederliste“ anrufen). Läuft im Dialog hinter dem „+“ der
 * Kategorie „Direktnachrichten“. */
function DirectSearch({ me, onCall, callBusy, onDone }: { me: string; onCall?: StartCall; callBusy: boolean; onDone?: () => void }) {
  const [q, setQ] = useState("");
  const [hits, setHits] = useState<Peer[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  async function search() {
    setBusy(true);
    setError(null);
    try {
      setHits((await api.users(q.trim())).users);
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  async function open(p: Peer) {
    setError(null);
    try {
      const { room } = await api.openDM(p.username);
      onDone?.();
      navigate("/raum/" + encodeURIComponent(room.room_id));
    } catch (e) {
      setError(errorText(e));
    }
  }
  return (
    <div className="dm-search">
      <Form label="Direktnachricht beginnen" onSubmit={() => void search()}>
        <Field name="dm_query" label="Konto suchen" value={q} onChange={setQ} required={false} hint="Anfang des Benutzernamens oder Teil des Anzeigenamens. Leer lassen zeigt die ersten Konten." />
        <Button type="submit" busy={busy}>
          Suchen
        </Button>
      </Form>
      <ErrorBox error={error} />
      {hits !== null &&
        (hits.length === 0 ? (
          <p className="hint">Kein Konto gefunden.</p>
        ) : (
          <ul className="hits" aria-label="Gefundene Konten">
            {hits.map((p) => (
              <li key={p.id}>
                <strong>{p.display_name}</strong> <code>{p.id}</code>{" "}
                <button type="button" className="linklike" onClick={() => void open(p)} aria-label={`Direktnachricht an ${p.display_name}`}>
                  Direktnachricht
                </button>{" "}
                <CallButton username={p.username} displayName={p.display_name} me={me} onCall={onCall} busy={callBusy} />
              </li>
            ))}
          </ul>
        ))}
    </div>
  );
}

interface Outgoing {
  txn: string;
  body: string;
  /** Erwähnte Konten (Kennungen); bei „Erneut senden“ dieselben. */
  mentions?: string[];
  /** Angehängte Dateien (schon hochgeladen); bei „Erneut senden“ dieselben. */
  attachments?: AttachmentRef[];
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
                <MessageView key={it.msg.root.seq} msg={it.msg} me={user.username} change={change} onThread={() => setOpenThread(it.msg.root.event_id)} />
              ),
            )}
            {out
              .filter((o) => !o.thread)
              .map((o) => (
                <OutgoingView key={o.txn} o={o} retry={retry} />
              ))}
            <div ref={bottom} />
            {/* Wie in der Vorschau: der E2E-Hinweis steht als letztes Element im scrollenden Nachrichtenbereich,
                direkt über der Eingabe (nicht in einer Fußzeile). */}
            <p className="hint">Nicht Ende-zu-Ende verschlüsselt: Der Betreiber dieses Servers kann diese Nachrichten technisch lesen.</p>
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

function Composer(props: {
  label: string;
  boxId: string;
  boxLabel: string;
  value: string;
  onChange: (v: string) => void;
  onSend: () => void;
  /** Raum, dessen Leser vorgeschlagen werden */
  roomId: string;
  onPick: (p: Peer) => void;
  /** Nur im Hauptfeld: Dateien, die bereitliegen, und die Funktionen dazu. Ohne sie gibt es keine Dateiauswahl. */
  files?: readonly Pending[];
  onFiles?: (list: File[]) => void;
  onDropFile?: (lid: string) => void;
}) {
  const [over, setOver] = useState(false);
  const picker = useRef<HTMLInputElement>(null);
  const [caret, setCaret] = useState(0);
  const [hits, setHits] = useState<Peer[]>([]);
  const [sel, setSel] = useState(0);
  const area = useRef<HTMLTextAreaElement>(null);
  const token: Token | null = activeToken(props.value, caret);
  const query = token?.query ?? null;
  const listId = props.boxId + "-suggest";

  useEffect(() => {
    if (query === null) {
      setHits([]);
      return;
    }
    let alive = true;
    const t = setTimeout(() => {
      api
        .users(query, props.roomId)
        .then((r) => alive && (setHits(r.users), setSel(0)))
        .catch(() => alive && setHits([]));
    }, 120);
    return () => {
      alive = false;
      clearTimeout(t);
    };
  }, [query, props.roomId]);

  function pick(p: Peer) {
    if (!token) return;
    const r = applyPick(props.value, caret, token, p.username);
    props.onChange(r.text);
    props.onPick(p);
    setHits([]);
    setCaret(r.caret);
    requestAnimationFrame(() => {
      area.current?.focus();
      area.current?.setSelectionRange(r.caret, r.caret);
    });
  }

  const open = token !== null && hits.length > 0;
  return (
    <form
      aria-label={props.label}
      className={"composer" + (over ? " dragover" : "")}
      onSubmit={(event) => {
        event.preventDefault();
        props.onSend();
      }}
      onDragOver={(event) => {
        if (props.onFiles && event.dataTransfer.types.includes("Files")) {
          event.preventDefault();
          setOver(true);
        }
      }}
      onDragLeave={(event) => {
        if (!event.currentTarget.contains(event.relatedTarget as Node | null)) setOver(false);
      }}
      onDrop={(event) => {
        setOver(false);
        if (props.onFiles && event.dataTransfer.files.length > 0) {
          event.preventDefault();
          props.onFiles(Array.from(event.dataTransfer.files));
        }
      }}
    >
      {props.files && props.files.length > 0 && (
        <ul className="pending" aria-label="Dateien für diese Nachricht">
          {props.files.map((f) => (
            <li key={f.localId} className={f.state}>
              <span className="file-name">{f.name}</span> <span className="sub">{formatSize(f.size)}</span>{" "}
              {f.state === "uploading" && <progress max={1} value={f.progress} aria-label={`${f.name} wird hochgeladen`} />}
              {f.state === "ready" && <span className="sub">bereit</span>}
              {f.state === "failed" && (
                <span className="field-error" role="alert">
                  {f.error}
                </span>
              )}{" "}
              <button type="button" className="linklike" onClick={() => props.onDropFile?.(f.localId)} aria-label={`${f.name} entfernen`}>
                Entfernen
              </button>
            </li>
          ))}
        </ul>
      )}
      {props.onFiles && (
        <>
          <input
            ref={picker}
            type="file"
            multiple
            hidden
            aria-label="Dateien auswählen"
            onChange={(event) => {
              if (event.target.files) props.onFiles?.(Array.from(event.target.files));
              event.target.value = ""; // dieselbe Datei lässt sich danach noch einmal wählen
            }}
          />
          <button type="button" className="icon-btn" onClick={() => picker.current?.click()} aria-label="Datei anhängen" title="Datei anhängen (oder hineinziehen, oder einfügen)">
            <IconClip aria-hidden="true" />
          </button>
        </>
      )}
      <label htmlFor={props.boxId} className="sr-only">
        {props.boxLabel}
      </label>
      <div className="composer-wrap" style={{ flex: 1, display: "flex" }}>
        {open && (
          <ul className="suggest" id={listId} role="listbox" aria-label="Personen erwähnen">
            {hits.map((p, i) => (
              <li
                key={p.id}
                role="option"
                aria-selected={i === sel}
                onMouseDown={(ev) => {
                  ev.preventDefault(); // das Eingabefeld behält den Fokus
                  pick(p);
                }}
              >
                <strong>@{p.username}</strong>
                <span className="sub">{p.display_name}</span>
              </li>
            ))}
          </ul>
        )}
        <textarea
          id={props.boxId}
          ref={area}
          value={props.value}
          rows={2}
          maxLength={16000}
          placeholder={props.boxLabel + " schreiben (Enter sendet, Umschalt+Enter macht eine neue Zeile, @ erwähnt jemanden)"}
          role="combobox"
          aria-expanded={open}
          aria-controls={open ? listId : undefined}
          aria-autocomplete="list"
          onChange={(event) => {
            props.onChange(event.target.value);
            setCaret(event.target.selectionStart ?? event.target.value.length);
          }}
          onSelect={(event) => setCaret(event.currentTarget.selectionStart ?? 0)}
          onPaste={(event) => {
            const fs = Array.from(event.clipboardData.files);
            if (props.onFiles && fs.length > 0) {
              event.preventDefault(); // eingefügte Bilder und Dateien werden Anhänge
              props.onFiles(fs);
            }
          }}
          onKeyDown={(event) => {
            if (open) {
              if (event.code === "ArrowDown") {
                event.preventDefault();
                setSel((sel + 1) % hits.length);
                return;
              }
              if (event.code === "ArrowUp") {
                event.preventDefault();
                setSel((sel - 1 + hits.length) % hits.length);
                return;
              }
              if (event.code === "Enter" || event.code === "Tab") {
                event.preventDefault();
                pick(hits[sel]!);
                return;
              }
              if (event.code === "Escape") {
                event.preventDefault();
                setHits([]);
                return;
              }
            }
            if (event.code === "Enter" && !event.shiftKey) {
              event.preventDefault();
              props.onSend();
            }
          }}
        />
      </div>
      <Button type="submit" kind="primary" className="send-btn" aria-label="Senden" disabled={props.files ? !canSendNow(props.value, props.files) : !props.value.trim()}>
        <IconSend aria-hidden="true" />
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
      {o.attachments && o.attachments.length > 0 && (
        <p className="sub">
          {o.attachments.length === 1 ? "1 Datei: " : `${o.attachments.length} Dateien: `}
          {o.attachments.map((a) => a.name).join(", ")}
        </p>
      )}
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
      <Avatar name={shortName(root.sender)} size={32} />
      <div className="msg-main">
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
        <>
          {msg.body.trim() !== "" && <Rich body={msg.body} mentions={msg.mentions} me={me} />}
          <Attachments items={msg.attachments} />
        </>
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
      </div>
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
    <details className="member-list-manage">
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

/** Rechte Mitgliederliste im Stil der Vorschau: Online zuerst, dann Offline, mit Avatar und Punkt.
 * Nutzt die schon vorhandene Schnittstelle GET /rooms/{room}/members; lädt beim Raumwechsel neu. */
export function MemberPanel({ roomId, online }: { roomId: string; online: Online }) {
  const [members, setMembers] = useState<Member[] | null>(null);
  useEffect(() => {
    let alive = true;
    setMembers(null);
    api
      .members(roomId)
      .then((r) => alive && setMembers(r.members))
      .catch(() => alive && setMembers([]));
    return () => {
      alive = false;
    };
  }, [roomId]);
  if (members === null) return <aside className="members" aria-label="Mitglieder" />;
  const on = members.filter((m) => isOnline(online, m.username));
  const off = members.filter((m) => !isOnline(online, m.username));
  return (
    <aside className="members" aria-label="Mitglieder">
      {on.length > 0 && <div className="cat">Online — {on.length}</div>}
      {on.map((m) => (
        <MemberRow key={m.id} m={m} online />
      ))}
      {off.length > 0 && <div className="cat">Offline — {off.length}</div>}
      {off.map((m) => (
        <MemberRow key={m.id} m={m} online={false} />
      ))}
    </aside>
  );
}

/** Eigene Grid-Spalte ganz rechts (wie `aside.members` der Vorschau, volle Höhe), nicht Teil des
 * Flex-Inhalts von `main.room-main`. Zeigt nur bei Räumen (nicht bei Direktnachrichten) etwas. */
export function MembersColumn({ roomId, unread, online }: { roomId: string | null; unread: UnreadApi; online: Online }) {
  const { rooms } = useRoomsState(unread);
  if (!roomId) return null;
  const room = (rooms ?? []).find((r) => r.room_id === roomId);
  if (!room || room.kind === "dm") return null;
  return <MemberPanel roomId={roomId} online={online} />;
}

function MemberRow({ m, online }: { m: Member; online: boolean }) {
  return (
    <div className="mem">
      <span className="av-wrap">
        <Avatar name={m.display_name || m.username} size={32} />
        <Dot online={online} asIcon />
      </span>
      <div>
        <b>{m.display_name || m.username}</b>
        {m.owner && <br />}
        {m.owner && <small>Besitzer</small>}
      </div>
    </div>
  );
}
