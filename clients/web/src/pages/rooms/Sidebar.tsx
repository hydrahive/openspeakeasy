import { useState, type ComponentType } from "react";
import { api, type Peer, type User } from "../../api";
import { Avatar, Button, ErrorBox, errorText, Field, Form } from "../../components/ui";
import { navigate } from "../../route";
import { countFor, type UnreadApi } from "../../unread";
import { isOnline, type Online } from "../../presence";
import { plannedHint, PLANNED_CHANNELS, type PlannedChannel, type PlannedIcon } from "../../planned";
import {
  IconAssist,
  IconClock,
  IconDirectMessage,
  IconEditor,
  IconForum,
  IconGear,
  IconModeration,
  IconPlus,
  IconRoom,
  IconScreen,
  IconVoiceChannel,
  type IconProps,
} from "../../icons/Icons";
import { CallButton, Counts, Dot, EmptyState, type StartCall, useRoomsState } from "./shared";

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
