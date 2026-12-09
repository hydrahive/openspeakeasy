import { useState } from "react";
import { api, type Peer, type User } from "../../api";
import { Avatar, Button, ErrorBox, errorText, Field, Form } from "../../components/ui";
import { navigate } from "../../route";
import { countFor, type UnreadApi } from "../../unread";
import { isOnline, type Online } from "../../presence";
import { IconDirectMessage, IconGear, IconLock, IconMic, IconPlus, IconRoom, IconVoiceChannel } from "../../icons/Icons";
import { CallButton, Counts, Dot, EmptyState, type StartCall, useRoomsState, useVoiceParticipants } from "./shared";
import type { Realtime } from "../../realtime";
import { Members } from "./Members";
// Reiner Typ-Import (verschwindet beim Kompilieren): Sidebar.tsx referenziert ts-mls dadurch NICHT, der
// dynamische import() bleibt allein in e2eDevice.ts (Vertrag "Nur src/e2e/ importiert ts-mls").
import type { E2E } from "../../e2e";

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

/** Formular „Raum anlegen“ im Dialog hinter dem „+“ neben der Kategorie „Räume“. M2 S3 Abschnitt 1: Bei
 * `visibility: "private"` ein zusätzlicher Schalter „Ende-zu-Ende verschlüsselt“, nur aktiv, wenn die
 * eigene E2E-Sitzung bereit ist (`e2e !== null`) — ohne registriertes Gerät lehnt der Server `e2e: true`
 * ohnehin mit `403 device_required` ab (Abschnitt 4: "ohne ein Gerät gäbe es niemanden, der die MLS-Gruppe
 * gründen kann"), der Schalter zeigt das schon vorher an statt den Fehlversuch abzuwarten. */
export function CreateRoomDialogContent({ onDone, e2e }: { onDone: () => void; e2e: E2E | null }) {
  const [name, setName] = useState("");
  const [vis, setVis] = useState<"community" | "private">("community");
  const [encrypted, setEncrypted] = useState(false);
  const [busy, setBusy] = useState(false);
  const [createErr, setCreateErr] = useState<string | null>(null);

  async function create() {
    setBusy(true);
    setCreateErr(null);
    try {
      const wantsE2E = vis === "private" && encrypted && e2e !== null;
      const { room } = await api.createRoom(name, vis, wantsE2E);
      // Vertrag Abschnitt 4: Der Ersteller legt die MLS-Gruppe nur LOKAL an (kein Commit) — erst das
      // Hinzufügen eines weiteren Mitglieds committet (Auftrag Punkt 1: "Nach dem Anlegen foundGroup(roomId)").
      if (wantsE2E && e2e) await e2e.foundGroup(room.room_id).catch((err: unknown) => console.warn("foundGroup fehlgeschlagen:", err));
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
        {vis === "private" && (
          <div className="field">
            <label>
              <input type="checkbox" checked={encrypted} disabled={e2e === null} onChange={(ev) => setEncrypted(ev.target.checked)} />
              {" Ende-zu-Ende verschlüsselt"}
            </label>
            {e2e === null && <p className="hint">Erst möglich, sobald die Ende-zu-Ende-Verschlüsselung dieses Geräts bereit ist.</p>}
          </div>
        )}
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

/** Formular „Sprachkanal anlegen“ im Dialog hinter dem „+“ neben der Kategorie „Sprachkanäle“
 * (Sprachkanäle S2, Vertrag Abschnitt B): Name und Sichtbarkeit offen/privat (wie bei Räumen). Bei
 * `visibility: "private"` ist der Ersteller automatisch Mitglied (Server, rooms.go CreateRoom); e2e
 * wird bei Sprachkanälen nie angeboten (Ton läuft immer über den Medienserver). */
function CreateVoiceChannelDialogContent({ onDone }: { onDone: () => void }) {
  const [name, setName] = useState("");
  const [vis, setVis] = useState<"community" | "private">("community");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);

  async function create() {
    setBusy(true);
    setErr(null);
    try {
      const { room } = await api.createRoom(name, vis, false, "voice");
      setName("");
      onDone();
      navigate("/raum/" + encodeURIComponent(room.room_id));
    } catch (e) {
      setErr(errorText(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <h2>Sprachkanal anlegen</h2>
      <Form label="Sprachkanal anlegen" onSubmit={() => void create()}>
        <Field name="voice_name" label="Name" value={name} onChange={setName} />
        <div className="field">
          <label htmlFor="voice_vis">Sichtbarkeit</label>
          <select id="voice_vis" value={vis} onChange={(ev) => setVis(ev.target.value as "community" | "private")}>
            <option value="community">Offen: jedes Konto auf diesem Server</option>
            <option value="private">Privat: nur eingetragene Mitglieder</option>
          </select>
        </div>
        <ErrorBox error={err} />
        <div className="row end">
          <Button type="submit" kind="primary" busy={busy}>
            Sprachkanal anlegen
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
  e2eReady,
  e2e,
  rt,
  activeVoiceRoomId,
  onJoinVoice,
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
  /** `true`, wenn die eigene E2E-Sitzung bereit ist (M2 S2): eine neue Direktnachricht wird dann mit
   * `?e2e=1` angefordert (Vertrag Abschnitt 4). Ohne eigenes Gerät entsteht sie als Klartext. */
  e2eReady: boolean;
  /** Dieselbe Sitzung wie `e2eReady` (`null` genau dann, wenn `e2eReady` falsch ist) — für `foundGroup`
   * nach dem Anlegen eines verschlüsselten Raums (M2 S3 Auftrag Punkt 1). */
  e2e: E2E | null;
  /** Für `voice_participants` (M3 S1 Vertrag Abschnitt 3): die Seitenleiste zeigt Teilnehmer auch
   * für Kanäle, in denen man selbst nicht drin ist, also unabhängig von `useVoiceChannel`. */
  rt: Realtime | null;
  /** room_id des Sprachkanals, dem dieser Tab gerade beigetreten ist, oder `null`. */
  activeVoiceRoomId: string | null;
  /** Klick auf einen Sprachkanal: beitreten (App.tsx hält den eigentlichen `useVoiceChannel`-Zustand). */
  onJoinVoice: (roomId: string, roomName: string) => Promise<void>;
}) {
  const { rooms } = useRoomsState(unread);
  const voiceParticipants = useVoiceParticipants(rt, rooms);
  const roomsOnly = (rooms ?? []).filter((r) => r.kind === "room");
  const voiceChannels = (rooms ?? []).filter((r) => r.kind === "voice");
  const dms = (rooms ?? []).filter((r) => r.kind === "dm");
  const [dialog, setDialog] = useState<"room" | "dm" | "voice" | null>(null);
  const [menuOpen, setMenuOpen] = useState(false);
  const [voiceJoinError, setVoiceJoinError] = useState<string | null>(null);
  const [manageVoiceRoom, setManageVoiceRoom] = useState<string | null>(null);
  async function joinVoice(roomId: string, roomName: string) {
    setVoiceJoinError(null);
    try {
      await onJoinVoice(roomId, roomName);
    } catch (e) {
      setVoiceJoinError(e instanceof Error ? e.message : "Beitritt fehlgeschlagen.");
    }
  }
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
        </ul>
        <div className="cat">
          <span>Sprachkanäle</span>
          {user.role === "owner" && (
            <button type="button" className="linklike add" aria-label="Sprachkanal anlegen" title="Sprachkanal anlegen" onClick={() => setDialog("voice")}>
              <IconPlus aria-hidden="true" size={16} />
            </button>
          )}
        </div>
        <ul className="ch-list voice-list" aria-label="Sprachkanäle">
          {voiceChannels.map((r) => {
            const parts = voiceParticipants[r.room_id] ?? r.voice?.participants ?? [];
            const isPrivate = r.visibility === "private";
            return (
              <li key={r.room_id} className="ch-item voice-item">
                <button
                  type="button"
                  className={"ch linklike" + (activeVoiceRoomId === r.room_id ? " act" : "")}
                  onClick={() => void joinVoice(r.room_id, r.name)}
                  aria-pressed={activeVoiceRoomId === r.room_id}
                  title={isPrivate ? "Privater Sprachkanal" : "Offener Sprachkanal"}
                >
                  <span className="ic">
                    <IconVoiceChannel aria-hidden="true" />
                  </span>
                  <span className="label">{r.name}</span>
                  {isPrivate && (
                    <span role="img" aria-label="Privat" title="Privater Sprachkanal">
                      <IconLock aria-hidden="true" size={13} />
                    </span>
                  )}
                </button>
                {isPrivate && user.role === "owner" && (
                  <button
                    type="button"
                    className="linklike manage-voice"
                    aria-label={`Mitglieder von ${r.name} verwalten`}
                    title="Mitglieder verwalten"
                    onClick={() => setManageVoiceRoom(r.room_id)}
                  >
                    <IconGear aria-hidden="true" size={14} />
                  </button>
                )}
                {parts.length > 0 && (
                  <ul className="voice-participants" aria-label={`Teilnehmer in ${r.name}`}>
                    {parts.map((p) => (
                      <li key={p.username} className={"voice-participant" + (p.speaking ? " speaking" : "")}>
                        <span className="label">{p.username}</span>
                        {p.muted && (
                          <span role="img" aria-label="Stumm" title="Stumm">
                            <IconMic aria-hidden="true" size={13} />
                          </span>
                        )}
                      </li>
                    ))}
                  </ul>
                )}
              </li>
            );
          })}
        </ul>
        {voiceJoinError && (
          <p className="hint warn" role="alert">
            {voiceJoinError}
          </p>
        )}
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
            <a href="#/agenten" onClick={() => setMenuOpen(false)}>
              Agenten
            </a>
            {user.role === "owner" && (
              <a href="#/einladungen" onClick={() => setMenuOpen(false)}>
                Einladungen
              </a>
            )}
            {user.role === "owner" && (
              <a href="#/verwaltung" onClick={() => setMenuOpen(false)}>
                Verwaltung
              </a>
            )}
            <a href="#/hinweise" onClick={() => setMenuOpen(false)}>
              Hinweise
            </a>
            <a href="#/passwort" onClick={() => setMenuOpen(false)}>
              Passwort
            </a>
            <a href="#/sicherung" onClick={() => setMenuOpen(false)}>
              Sicherung
            </a>
            <button type="button" className="linklike" onClick={onSignOut}>
              Abmelden
            </button>
            <div className="me-version">Serverversion {serverVersion}</div>
          </nav>
        )}
      </div>
      {dialog === "room" && (
        <dialog open aria-label="Raum anlegen">
          <CreateRoomDialogContent onDone={() => setDialog(null)} e2e={e2e} />
        </dialog>
      )}
      {dialog === "dm" && (
        <dialog open aria-label="Direktnachricht beginnen">
          <h2>Direktnachricht beginnen</h2>
          <DirectSearch me={user.username} onCall={onCall} callBusy={callBusy} onDone={() => setDialog(null)} e2eReady={e2eReady} />
          <div className="row end">
            <Button onClick={() => setDialog(null)}>Schließen</Button>
          </div>
        </dialog>
      )}
      {dialog === "voice" && (
        <dialog open aria-label="Sprachkanal anlegen">
          <CreateVoiceChannelDialogContent onDone={() => setDialog(null)} />
        </dialog>
      )}
      {manageVoiceRoom && (
        <dialog open aria-label="Mitglieder verwalten">
          <h2>Mitglieder verwalten</h2>
          {/* Sprachkanäle sind nie mls_enabled (e2e wird beim Anlegen immer abgelehnt): catchUp/
              getMemberEvents werden darum nie wirklich aufgerufen, Members.tsx braucht sie aber
              als Parameter (dieselbe Komponente wie bei privaten Räumen, WIEDERVERWENDET). */}
          <Members roomId={manageVoiceRoom} mlsEnabled={false} e2e={null} catchUp={async () => {}} getMemberEvents={() => []} />
          <div className="row end">
            <Button onClick={() => setManageVoiceRoom(null)}>Schließen</Button>
          </div>
        </dialog>
      )}
    </nav>
  );
}

/** Sucht ein Konto und öffnet die Direktnachricht mit ihm. Dies ist zugleich die Mitgliederliste des
 * Plans (Abschnitt M1 Nr. 7: „aus DM oder Mitgliederliste“ anrufen). Läuft im Dialog hinter dem „+“ der
 * Kategorie „Direktnachrichten“. */
function DirectSearch({ me, onCall, callBusy, onDone, e2eReady }: { me: string; onCall?: StartCall; callBusy: boolean; onDone?: () => void; e2eReady: boolean }) {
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
      // M2 S2 Abschnitt 4: nur mit bereiter eigener E2E-Sitzung verschlüsselt anfordern; der Server
      // entscheidet unabhängig danach, ob auch das andere Konto ein Gerät hat (sonst bleibt es Klartext).
      const { room } = await api.openDM(p.username, e2eReady);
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
