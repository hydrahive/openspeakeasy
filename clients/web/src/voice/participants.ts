// Reine Logik für die Teilnehmerliste eines Sprachkanals (M3 S1 Vertrag Abschnitt 2/3): wie der
// beim Laden gelieferte Stand (RoomInfo.voice.participants) und spätere `voice_participants`-
// Nachrichten zusammenlaufen, und wie sich der eigene lokale Zustand (muted/speaking, der schneller
// reagiert als die Server-Rundreise) mit dem zeigt, was der Server gerade bestätigt hat.
//
// Getrennt von useVoiceChannel.ts (DOM/WebRTC), damit diese Zusammenführung ohne Browser testbar ist.

import type { VoiceParticipant } from "../api";

/**
 * Ersetzt die Teilnehmerliste eines Sprachkanals durch die neueste vom Server gemeldete
 * (`voice_participants` ist immer die VOLLSTÄNDIGE Liste, kein Patch — Vertrag Abschnitt 2: "an
 * alle … bei jeder Änderung"). Reine Funktion, nur zur Lesbarkeit an der Aufrufstelle benannt.
 */
export function applyVoiceParticipants(_prev: VoiceParticipant[], next: VoiceParticipant[]): VoiceParticipant[] {
  return next;
}

/**
 * Überschreibt im eigenen Eintrag (falls vorhanden) `muted`/`speaking` mit dem lokal schon
 * bekannten Zustand, BEVOR der Server seine Bestätigung über `voice_participants` zurückgemeldet
 * hat (vermeidet ein kurzes optisches Zurückspringen zwischen eigenem Klick und Server-Echo). Ist
 * `me` (noch) nicht in der Liste, ändert sich nichts.
 */
export function withLocalSelfState(
  participants: VoiceParticipant[],
  me: string,
  local: { muted: boolean; speaking: boolean },
): VoiceParticipant[] {
  let changed = false;
  const out = participants.map((p) => {
    if (p.username !== me) return p;
    if (p.muted === local.muted && p.speaking === local.speaking) return p;
    changed = true;
    return { ...p, muted: local.muted, speaking: local.speaking };
  });
  return changed ? out : participants;
}

/** Findet den eigenen Eintrag in der Teilnehmerliste (oder `undefined`, wenn (noch) nicht drin). */
export function findSelf(participants: VoiceParticipant[], me: string): VoiceParticipant | undefined {
  return participants.find((p) => p.username === me);
}

/** Bin ich (laut Teilnehmerliste) gerade in diesem Kanal? Für die Seitenleiste (fremde Sicht via
 * `voice_participants`, ohne selbst beigetreten zu sein, reicht ein einfacher `.some`-Aufruf — diese
 * Funktion ist nur für den eigenen Verbindungszustand gedacht, wo `me` bekannt ist). */
export function amIIn(participants: VoiceParticipant[], me: string): boolean {
  return participants.some((p) => p.username === me);
}

/**
 * Rauswurf-Erkennung (Sprachkanäle S2, Vertrag Abschnitt B): Kommt ein `voice_participants` für den
 * Kanal, in dem wir SELBST gerade sind (`messageRoomId === ownRoomId`), ohne dass wir in der
 * (neuen, vom Server gemeldeten) Liste stehen, hat der Server uns entfernt (Mitglied entfernt oder
 * selbst verlassen, während wir im Gespräch waren — `kickFromVoice` auf dem Server). Reine
 * Funktion, damit useVoiceChannel.ts sie ohne DOM/WebRTC-Aufbau testen kann.
 */
export function isKicked(messageRoomId: string, ownRoomId: string, newParticipants: VoiceParticipant[], me: string): boolean {
  if (messageRoomId !== ownRoomId) return false;
  return !amIIn(newParticipants, me);
}

/** Teilnehmerstand je Sprachkanal (room_id -> Teilnehmerliste), für die Seitenleiste: zeigt, wer in
 * JEDEM sichtbaren Kanal drin ist, auch ohne selbst Mitglied zu sein (Vertrag Abschnitt 2). */
export type VoiceParticipantsByRoom = Record<string, VoiceParticipant[]>;

/** Baut die Ausgangskarte aus den beim Laden gelieferten Räumen (`RoomInfo.voice.participants`). */
export function initialVoiceParticipantsByRoom(rooms: { room_id: string; kind: string; voice?: { participants: VoiceParticipant[] } }[]): VoiceParticipantsByRoom {
  const out: VoiceParticipantsByRoom = {};
  for (const r of rooms) {
    if (r.kind === "voice") out[r.room_id] = r.voice?.participants ?? [];
  }
  return out;
}

/** Wendet eine `voice_participants`-Nachricht auf die Karte an (reine Funktion, für `setState`). */
export function withUpdatedRoom(map: VoiceParticipantsByRoom, roomId: string, participants: VoiceParticipant[]): VoiceParticipantsByRoom {
  return { ...map, [roomId]: participants };
}
