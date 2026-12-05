// Erwähnungen beim Schreiben (ADR 0006): Auswahl nach „@“ und Auflösung der Namen im Text zu Kennungen.
// Der Server prüft alles erneut; dieser Teil sorgt nur dafür, dass eine Erwähnung entsteht, wenn jemand
// einen vorhandenen Namen schreibt, gleich ob er ihn aus der Liste gewählt oder von Hand getippt hat.

import type { Peer } from "./api";
import { splitMentions } from "./richtext";

/** Die größte Zahl von Erwähnungen, die der Server annimmt. */
export const MAX_MENTIONS = 20;

const NAME = "[a-z0-9][a-z0-9._-]{2,31}";

/** Das „@…“ unter dem Cursor, falls der Nutzer gerade einen Namen beginnt. */
export interface Token {
  /** Position des „@“ im Text. */
  start: number;
  /** Bisher getippter Teil nach dem „@“ (Kleinbuchstaben). */
  query: string;
}

/**
 * Findet das angefangene „@name“ direkt vor dem Cursor. Davor muss ein Zeilenanfang, Leerraum oder eine
 * öffnende Klammer stehen: In „mail@anna“ beginnt keine Erwähnung.
 */
export function activeToken(text: string, caret: number): Token | null {
  const before = text.slice(0, caret);
  const m = /(^|[\s(\[{"'])@([a-z0-9._-]{0,32})$/i.exec(before);
  if (!m) return null;
  return { start: before.length - m[2]!.length - 1, query: m[2]!.toLowerCase() };
}

/**
 * Setzt die Wahl ein: „@ann|“ wird zu „@anna |“. Steht hinter dem Cursor schon Leerraum, wird keines
 * hinzugefügt (kein doppeltes Leerzeichen), und der Cursor springt hinter dieses.
 */
export function applyPick(text: string, caret: number, token: Token, username: string): { text: string; caret: number } {
  const rest = text.slice(caret);
  const spaced = /^\s/.test(rest);
  const insert = "@" + username + (spaced ? "" : " ");
  const next = text.slice(0, token.start) + insert + rest;
  return { text: next, caret: token.start + insert.length + (spaced ? 1 : 0) };
}

/** Alle „@name“ im Text, die wie ein Benutzername aussehen (in Reihenfolge, ohne Wiederholung, höchstens MAX). */
export function typedNames(text: string): string[] {
  const out: string[] = [];
  const re = new RegExp(`(?<![a-z0-9._@-])@(${NAME})`, "gi");
  for (const m of text.matchAll(re)) {
    const n = m[1]!.toLowerCase();
    if (!out.includes(n)) out.push(n);
    if (out.length === MAX_MENTIONS) break;
  }
  return out;
}

/**
 * Löst die Erwähnungen einer Nachricht zu Kennungen auf. Eine Erwähnung entsteht, wenn der Name im Text steht
 * und es dieses Konto gibt (im Raum lesbar). Aus der Liste gewählte Personen (picked) zählen nur, solange
 * ihr Name noch im Text steht. Namen, die zugleich Anfang eines längeren Namens sind, werden einzeln geprüft:
 * „@anna.“ am Satzende kann „anna“ meinen.
 */
export async function resolveMentions(text: string, picked: ReadonlyMap<string, string>, lookup: (q: string) => Promise<Peer[]>): Promise<string[]> {
  const ids = new Map<string, string>();
  const standing = (name: string) => splitMentions(text, [name]).some((p) => p.kind === "mention");
  for (const [name, id] of picked) if (standing(name)) ids.set(name, id);
  for (const raw of typedNames(text)) {
    if (ids.size >= MAX_MENTIONS) break;
    // Der Name kann auf „.“, „-“ oder „_“ enden, die zum Satz gehören; erst der ganze, dann der gekürzte.
    const tries = [raw];
    const trimmed = raw.replace(/[._-]+$/, "");
    if (trimmed !== raw && trimmed.length >= 3) tries.push(trimmed);
    for (const name of tries) {
      if (ids.has(name)) break;
      if (picked.has(name)) break;
      let hits: Peer[];
      try {
        hits = await lookup(name);
      } catch {
        break; // Ohne Antwort bleibt es bei den gewählten Personen; die Nachricht wird trotzdem gesendet.
      }
      const hit = hits.find((h) => h.username === name);
      if (hit && standing(name)) {
        ids.set(name, hit.id);
        break;
      }
    }
  }
  return [...ids.values()].slice(0, MAX_MENTIONS);
}
