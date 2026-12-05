// Ungelesen-Zähler (ADR 0006). Der Server zählt und meldet über den Echtzeit-Kanal (`unread`); dieser Teil
// führt die Meldungen zusammen und entscheidet, wann ein Raum als gelesen gilt. Alles hier ist rein und
// ohne Browser testbar.

import { useCallback, useEffect, useState } from "react";
import type { RoomInfo } from "./api";
import type { Realtime } from "./realtime";

export interface UnreadInfo {
  unread: number;
  mentions: number;
  last_seq: number;
}
export type UnreadMap = ReadonlyMap<string, UnreadInfo>;

/** Ein Eintrag der Server-Nachricht `unread`. */
export interface UnreadRoom {
  room_id: string;
  last_seq: number;
  unread: number;
  mentions: number;
}

/** Übernimmt gemeldete Räume. Der Server meldet Gesamtstand und danach nur Änderungen. */
export function mergeUnread(cur: UnreadMap, rooms: readonly UnreadRoom[]): UnreadMap {
  if (rooms.length === 0) return cur;
  const next = new Map(cur);
  for (const r of rooms) next.set(r.room_id, { unread: r.unread, mentions: r.mentions, last_seq: r.last_seq });
  return next;
}

/** Setzt die Zähler eines Raums auf 0 (sofort beim Lesen; der Server bestätigt gleich danach). */
export function clearUnread(cur: UnreadMap, roomId: string): UnreadMap {
  const old = cur.get(roomId);
  if (!old || (old.unread === 0 && old.mentions === 0)) return cur;
  const next = new Map(cur);
  next.set(roomId, { ...old, unread: 0, mentions: 0 });
  return next;
}

/** Summe über alle Räume. */
export function totals(map: UnreadMap): { unread: number; mentions: number } {
  let unread = 0;
  let mentions = 0;
  for (const v of map.values()) {
    unread += v.unread;
    mentions += v.mentions;
  }
  return { unread, mentions };
}

/**
 * Zahlen für einen Raum der Liste: Was der Kanal gemeldet hat, gilt vor dem Stand, den die Liste beim
 * Laden hatte (der ist dann schon veraltet).
 */
export function countFor(room: Pick<RoomInfo, "room_id" | "unread" | "mentions">, map: UnreadMap): { unread: number; mentions: number } {
  const live = map.get(room.room_id);
  return live ? { unread: live.unread, mentions: live.mentions } : { unread: room.unread, mentions: room.mentions };
}

/**
 * Bis wohin ein offener Raum als gelesen gemeldet wird: nur wenn er sichtbar ist und es etwas Neues gibt
 * (die Marke steigt nur, ein zweiter Aufruf mit demselben Stand wäre überflüssig).
 */
export function nextMark(maxSeq: number, lastMarked: number, visible: boolean): number | null {
  if (!visible || maxSeq <= 0 || maxSeq <= lastMarked) return null;
  return maxSeq;
}

/** Anzeige einer Zahl: ab 100 „99+“. */
export function formatCount(n: number): string {
  return n > 99 ? "99+" : String(n);
}

/** Titel des Browser-Tabs: „(3) shipit-connect“, wenn etwas ungelesen ist. */
export function titleFor(base: string, unread: number): string {
  return unread > 0 ? `(${formatCount(unread)}) ${base}` : base;
}

export interface UnreadApi {
  map: UnreadMap;
  /** Setzt einen Raum sofort auf 0. */
  clear(roomId: string): void;
}

/** Hält die Zähler eines angemeldeten Kontos aktuell. */
export function useUnread(rt: Realtime | null): UnreadApi {
  const [map, setMap] = useState<UnreadMap>(new Map());
  useEffect(() => {
    setMap(new Map());
    if (!rt) return;
    return rt.watchUnread((rooms) => setMap((cur) => mergeUnread(cur, rooms)));
  }, [rt]);
  const clear = useCallback((roomId: string) => setMap((cur) => clearUnread(cur, roomId)), []);
  return { map, clear };
}
