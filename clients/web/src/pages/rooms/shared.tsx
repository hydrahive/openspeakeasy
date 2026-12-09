import { useCallback, useEffect, useState, type ComponentType } from "react";
import { api, type RoomInfo } from "../../api";
import { errorText } from "../../components/ui";
import { formatCount, type UnreadApi } from "../../unread";
import { presenceLabel } from "../../presence";
import { IconDirectMessage, IconPhone, IconRoom, IconSend, type IconProps } from "../../icons/Icons";
import type { Realtime } from "../../realtime";
import { initialVoiceParticipantsByRoom, withUpdatedRoom, type VoiceParticipantsByRoom } from "../../voice/participants";
import { agentOwnerFromUsername, isAgentUsername } from "../../agents";

/** Für eine Konto-Kennung: Anzeigename UND ob es ein Agent ist (Vertrag A5: Abzeichen in
 * Nachrichten). Rückfall `isAgentUsername` (Muster `_von_`), falls die Mitgliederliste (noch) kein
 * `kind` kennt (z. B. ältere Server-Antwort). */
export interface SenderInfo {
  name: (sender: string) => string;
  isAgent: (sender: string) => boolean;
  /** Benutzername des Menschen, dem der Agent gehört, sonst null (Rückfall: Muster `_von_`). */
  agentOwner: (sender: string) => string | null;
}

/** Lädt die Mitgliederliste eines Raums (dieselbe Schnittstelle wie die Mitgliederspalte), um aus einer
 * Konto-Kennung („@name:server“) den Anzeigenamen (Fallback: Benutzername) und die Agenten-Kennzeichnung
 * für die Nachrichtenliste abzuleiten. Nur lesend, kein neuer Endpunkt. */
export function useSenderNames(roomId: string): SenderInfo {
  const [names, setNames] = useState<Map<string, string>>(new Map());
  const [agents, setAgents] = useState<Set<string>>(new Set());
  const [owners, setOwners] = useState<Map<string, string>>(new Map());
  useEffect(() => {
    let alive = true;
    api
      .members(roomId)
      .then((r) => {
        if (!alive) return;
        const m = new Map<string, string>();
        const a = new Set<string>();
        const o = new Map<string, string>();
        for (const mem of r.members) {
          m.set(mem.id, mem.display_name || mem.username);
          if (mem.kind === "agent") a.add(mem.id);
          if (mem.kind === "agent" && mem.agent_owner) o.set(mem.id, mem.agent_owner);
        }
        setNames(m);
        setAgents(a);
        setOwners(o);
      })
      .catch(() => {
        if (!alive) return;
        setNames(new Map());
        setAgents(new Set());
        setOwners(new Map());
      });
    return () => {
      alive = false;
    };
  }, [roomId]);
  const name = useCallback((sender: string) => names.get(sender) ?? shortName(sender), [names]);
  const isAgent = useCallback((sender: string) => agents.has(sender) || isAgentUsername(sender), [agents]);
  const agentOwner = useCallback((sender: string) => owners.get(sender) ?? agentOwnerFromUsername(sender), [owners]);
  return { name, isAgent, agentOwner };
}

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

/** Teilnehmerstand ALLER sichtbaren Sprachkanäle (M3 S1 Vertrag Abschnitt 2/3), für die Seitenleiste:
 * Ausgangsstand aus den geladenen Räumen (`voice.participants`), danach laufend über
 * `voice_participants` aktuell gehalten — auch für Kanäle, in denen man selbst nicht drin ist. */
export function useVoiceParticipants(rt: Realtime | null, rooms: RoomInfo[] | null): VoiceParticipantsByRoom {
  const [map, setMap] = useState<VoiceParticipantsByRoom>({});
  useEffect(() => {
    if (rooms) setMap(initialVoiceParticipantsByRoom(rooms));
  }, [rooms]);
  useEffect(() => {
    if (!rt) return;
    return rt.watchVoiceParticipants((m) => setMap((cur) => withUpdatedRoom(cur, m.roomId, m.participants)));
  }, [rt]);
  return map;
}

/** Startet einen Anruf; zeigt den Fehler als Text, bis der Nutzer ihn bestätigt (einfachstes Muster: window.alert
 * wäre unpassend, darum ein kurzlebiger Zustand direkt an der Schaltfläche). */
export type StartCall = (username: string, displayName?: string) => Promise<void>;

export function CallButton({ username, displayName, me, onCall, busy }: { username: string; displayName: string; me: string; onCall?: StartCall; busy: boolean }) {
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

export function shortName(id: string): string {
  const i = id.indexOf(":");
  return i > 0 ? id.slice(0, i) : id;
}

export function timeOf(ts: number): string {
  return new Date(ts).toLocaleTimeString("de-DE", { hour: "2-digit", minute: "2-digit" });
}

export function Counts({ unread, mentions }: { unread: number; mentions: number }) {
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

/** Leerzustand mit kleiner Illustration (freigegebener Grafik-Entwurf, Punkt 4): ein Kreis mit dem
 * passenden Symbol in der Mitte, darunter Überschrift und kurzer Text. Rein dekorativ (aria-hidden); der
 * Inhalt für Bildschirmleser ist die Überschrift (h3) und der Text (p). */
const EMPTY_ICONS: Record<"room" | "send" | "dm", ComponentType<IconProps>> = {
  room: IconRoom,
  send: IconSend,
  dm: IconDirectMessage,
};
export function EmptyState({ icon, title, text }: { icon: "room" | "send" | "dm"; title: string; text: string }) {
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
export function Dot({ online, asIcon }: { online: boolean; asIcon?: boolean }) {
  return (
    <span
      className={(asIcon ? "dot " : "presence ") + (online ? "on" : "off")}
      role="img"
      aria-label={presenceLabel(online)}
      title={presenceLabel(online)}
    />
  );
}

export function newTxn(): string {
  const b = new Uint8Array(12);
  crypto.getRandomValues(b);
  return Array.from(b, (x) => x.toString(16).padStart(2, "0")).join("");
}
