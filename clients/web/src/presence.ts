// Anwesenheit (ADR 0008): Wer online ist, meldet der Server über den Echtzeit-Kanal (`presence`), immer als
// vollständige Liste. Hier wird sie für die Oberfläche bereitgehalten.

import { useEffect, useState } from "react";
import type { Realtime } from "./realtime";

export type Online = ReadonlySet<string>;

/** Ist das Konto laut letzter Meldung online? Ohne Meldung (noch nicht verbunden) gilt: nicht bekannt, also offline. */
export function isOnline(set: Online, username: string | undefined): boolean {
  return username !== undefined && set.has(username);
}

/** Text für Bildschirmleser und Tooltip. */
export function presenceLabel(online: boolean): string {
  return online ? "online" : "offline";
}

/** Hält die Liste der Konten, die online sind, aktuell. Ohne Verbindung ist sie leer. */
export function useOnline(rt: Realtime | null): Online {
  const [set, setSet] = useState<Online>(new Set());
  useEffect(() => {
    setSet(new Set());
    if (!rt) return;
    return rt.watchPresence((names) => setSet(new Set(names)));
  }, [rt]);
  return set;
}
