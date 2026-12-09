// Hinweise auf neue Nachrichten (Ton und Systembenachrichtigung). Grundlage sind die Zähler, die der
// Server ohnehin meldet (`unread`, ADR 0006): Steigt `unread` oder `mentions` eines Raums, ist etwas Neues
// gekommen. Der Server bleibt unverändert; verschlüsselte Inhalte verlassen den Browser nie (der Hinweis
// nennt nur Raum bzw. Person, nie den Text).
//
// Reine Entscheidungslogik oben (ohne Browser testbar), Browser-Teil (Ton, Notification) unten.

import { useEffect, useRef } from "react";
import { api, type RoomInfo } from "./api";
import { navigate } from "./route";
import { playNotifySound } from "./ringtone";
import type { UnreadMap } from "./unread";

export type NotifyLevel = "all" | "mentions" | "off";

export interface NotifySettings {
  /** Wann es einen Hinweis gibt: jede neue Nachricht, nur Erwähnungen und Direktnachrichten, nie. */
  level: NotifyLevel;
  /** Ton abspielen. */
  sound: boolean;
  /** Systembenachrichtigung zeigen (nur wenn der Browser es erlaubt hat). */
  desktop: boolean;
}

export const DEFAULT_SETTINGS: NotifySettings = { level: "mentions", sound: true, desktop: true };

const KEY = "openspeakeasy.notify.v1";

export function loadSettings(storage: Pick<Storage, "getItem"> = localStorage): NotifySettings {
  try {
    const raw = JSON.parse(storage.getItem(KEY) ?? "null") as Partial<NotifySettings> | null;
    if (!raw || typeof raw !== "object") return DEFAULT_SETTINGS;
    const level: NotifyLevel = raw.level === "all" || raw.level === "mentions" || raw.level === "off" ? raw.level : DEFAULT_SETTINGS.level;
    return {
      level,
      sound: typeof raw.sound === "boolean" ? raw.sound : DEFAULT_SETTINGS.sound,
      desktop: typeof raw.desktop === "boolean" ? raw.desktop : DEFAULT_SETTINGS.desktop,
    };
  } catch {
    return DEFAULT_SETTINGS;
  }
}

export function saveSettings(s: NotifySettings, storage: Pick<Storage, "setItem"> = localStorage): void {
  storage.setItem(KEY, JSON.stringify(s));
}

/** Was über einen Raum bekannt sein muss, um zu entscheiden. */
export interface RoomMeta {
  name: string;
  /** Direktnachricht (zählt bei „mentions“ wie eine Erwähnung). */
  dm: boolean;
}

export interface Hint {
  roomId: string;
  /** Kurzer Titel, z. B. „Neue Nachricht von anna“ oder „Erwähnung in #allgemein“. */
  title: string;
  /** Erwähnung oder Direktnachricht (lauterer Ton). */
  important: boolean;
}

/**
 * Vergleicht den alten mit dem neuen Zählerstand und liefert die Hinweise, die jetzt fällig sind.
 * - Der erste Stand nach dem Verbinden (`prev === null`) löst nichts aus: Das ist Altbestand.
 * - Der gerade offene und sichtbare Raum löst nichts aus (man sieht die Nachricht ja).
 * - „mentions“: nur Erwähnungen und Direktnachrichten; „all“: jede neue Nachricht; „off“: nichts.
 */
export function hintsFor(
  prev: UnreadMap | null,
  next: UnreadMap,
  settings: NotifySettings,
  meta: (roomId: string) => RoomMeta | undefined,
  openVisibleRoom: string | null,
): Hint[] {
  if (prev === null || settings.level === "off") return [];
  const out: Hint[] = [];
  for (const [roomId, n] of next) {
    if (roomId === openVisibleRoom) continue;
    const p = prev.get(roomId) ?? { unread: 0, mentions: 0, last_seq: 0 };
    const moreMentions = n.mentions > p.mentions;
    const moreUnread = n.unread > p.unread;
    if (!moreMentions && !moreUnread) continue;
    const m = meta(roomId);
    const dm = m?.dm ?? false;
    const important = moreMentions || (dm && moreUnread);
    if (settings.level === "mentions" && !important) continue;
    const name = m?.name ?? "einem Raum";
    const title = dm ? `Neue Nachricht von ${name}` : moreMentions ? `Erwähnung in #${name}` : `Neue Nachricht in #${name}`;
    out.push({ roomId, title, important });
  }
  return out;
}

// ---- Browser-Teil ----


/** Darf der Browser Systembenachrichtigungen zeigen? Fragt NICHT nach (das passiert nur auf Klick). */
export function desktopPermission(): NotificationPermission | "unsupported" {
  return typeof Notification === "undefined" ? "unsupported" : Notification.permission;
}

/** Fragt einmal nach der Erlaubnis (nur aus einem Klick heraus aufrufen, sonst blockt der Browser). */
export async function requestDesktopPermission(): Promise<NotificationPermission | "unsupported"> {
  if (typeof Notification === "undefined") return "unsupported";
  return Notification.requestPermission();
}

function showDesktop(h: Hint): void {
  if (desktopPermission() !== "granted") return;
  // Kein Nachrichtentext: Der Hinweis nennt nur Raum/Person (verschlüsselte Inhalte bleiben im Tab).
  const n = new Notification(h.title, { tag: "openspeakeasy-" + h.roomId, body: "OpenSpeakeasy", silent: true });
  n.onclick = () => {
    window.focus();
    navigate("/raum/" + encodeURIComponent(h.roomId));
    n.close();
  };
}

/**
 * Beobachtet die Zähler und gibt Hinweise. `rt` ist die Echtzeit-Verbindung (null = abgemeldet),
 * `openRoom` der gerade offene Raum. Ausgangslage ist die Raumliste beim Verbinden (Altbestand löst
 * nichts aus); bis sie da ist, gibt es keine Hinweise.
 */
export function useNotifications(rt: unknown, map: UnreadMap, openRoom: string | null): void {
  const prev = useRef<UnreadMap | null>(null);
  const live = useRef(map);
  live.current = map;
  const metas = useRef(new Map<string, RoomMeta>());
  const openRef = useRef(openRoom);
  openRef.current = openRoom;

  useEffect(() => {
    prev.current = null;
    if (!rt) return;
    let stop = false;
    void api.rooms().then(({ rooms }) => {
      if (stop) return;
      rememberRooms(metas.current, rooms);
      const base = new Map(rooms.map((r) => [r.room_id, { unread: r.unread, mentions: r.mentions, last_seq: r.last_seq }]));
      for (const [k, v] of live.current) base.set(k, v); // was der Kanal schon gemeldet hat, gilt vor der Liste
      prev.current = base;
    }, () => undefined);
    return () => {
      stop = true;
    };
  }, [rt]);

  useEffect(() => {
    const before = prev.current;
    if (before === null) return; // Ausgangslage noch nicht bekannt
    prev.current = map;
    const settings = loadSettings();
    if (settings.level === "off") return;
    const visible = document.visibilityState !== "hidden";
    const open = visible ? openRef.current : null;
    const fire = () => {
      const hints = hintsFor(before, map, settings, (id) => metas.current.get(id), open);
      if (hints.length === 0) return;
      if (settings.sound) playNotifySound(hints.some((h) => h.important));
      if (settings.desktop && !visible) for (const h of hints) showDesktop(h);
    };
    // Namen kennt nur die Raumliste: bei einem noch unbekannten Raum einmal nachladen, dann entscheiden.
    if ([...map.keys()].every((id) => metas.current.has(id))) return fire();
    api.rooms().then(({ rooms }) => rememberRooms(metas.current, rooms), () => undefined).finally(fire);
  }, [map]);
}

function rememberRooms(into: Map<string, RoomMeta>, rooms: readonly RoomInfo[]): void {
  for (const r of rooms) {
    const dm = r.kind === "dm";
    into.set(r.room_id, { dm, name: dm ? r.peer?.display_name || r.peer?.username || r.name : r.name });
  }
}
