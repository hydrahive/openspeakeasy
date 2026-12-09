// Hook/Controller für einen offenen Sprachkanal (M3 S1 Vertrag Abschnitt 2/3): beitreten (Mikrofon
// öffnen, WebRTC zum Medienserver wie beim 1:1-Gespräch, siehe media.ts/Calls.tsx — hier
// WIEDERVERWENDET über MediaCall und attachRemoteAudio, nicht kopiert), mehrere eingehende Tracks
// abspielen, Sprecherkennung + Sendesteuerung aus src/voice/ an den eigenen Track koppeln,
// `voice_state` bei jeder Änderung von muted/speaking melden, verlassen räumt alles ab.
//
// Sprecherkennung UND der PTT-Tasten-Listener laufen immer beide (unabhängig vom gewählten Modus):
// `computeTrackEnabled` (transmit.ts) entscheidet je nach `settings.mode`, welcher der beiden
// Eingänge (speaking/pttActive) für `track.enabled` zählt. So wechselt der Modus live, ohne
// Listener ab- und wieder aufzubauen.
//
// Ein laufendes 1:1-Gespräch wird vom SERVER beendet, bevor der Beitritt zum Kanal bestätigt wird
// (ws_voice.go: "ein Konto führt höchstens EIN Gespräch gleichzeitig") — das kommt als normale
// `call_state`-Nachricht (reason "hangup") über den schon vorhandenen `useCallSession`-Hook an,
// braucht hier also keinen eigenen Code.

import { useCallback, useEffect, useRef, useState } from "react";
import type { IceServer, VoiceParticipant } from "../api";
import { attachRemoteAudio, MediaCall, microphoneErrorText } from "../media";
import { RealtimeError, type Realtime } from "../realtime";
import { loadVoiceSettings, type VoiceSettings } from "./settings";
import { createSpeakingDetector, type SpeakingDetector } from "./speaking";
import { computeTrackEnabled, createPushToTalk, type PushToTalkHandle } from "./transmit";
import { applyVoiceParticipants, isKicked, withLocalSelfState } from "./participants";

export type VoiceMediaStatus = "idle" | "connecting" | "connected" | "reconnecting" | "failed" | "unavailable";

/** Anzeigezustand EINES Tabs für einen Sprachkanal: `null`, solange nicht beigetreten. */
export interface VoiceChannelView {
  roomId: string;
  roomName: string;
  media: VoiceMediaStatus;
  muted: boolean;
  speaking: boolean;
  settings: VoiceSettings;
  participants: VoiceParticipant[];
  micError: string | null;
}

export interface VoiceChannelController {
  view: VoiceChannelView | null;
  /** Sprachkanal betreten. Scheitert (z. B. `voice_full`), ohne den Aufrufer-Zustand zu ändern;
   * der Fehlertext (siehe `voiceErrorText`) kommt als Promise-Ablehnung zurück. */
  join: (roomId: string, roomName: string) => Promise<void>;
  leave: () => void;
  toggleMute: () => void;
  updateSettings: (next: VoiceSettings) => void;
  dismissMicError: () => void;
  /** Aktueller Mikrofonpegel 0..1 (für den Pegelbalken in den Einstellungen), 0 ohne Verbindung. */
  level: () => number;
  /** Hinweis nach einem Rauswurf (Sprachkanäle S2, Vertrag Abschnitt B), bis bestätigt. */
  kickedNotice: string | null;
  dismissKickedNotice: () => void;
}

/** < 5x/s (Server-Drosselung `voiceState`, siehe ws_voice.go), mit etwas Puffer. */
const VOICE_STATE_MIN_INTERVAL_MS = 220;

interface Session {
  mc: MediaCall;
  offSignal: () => void;
  offParticipants: () => void;
  detector: SpeakingDetector;
  /** Eigene Kopie des Mikrofon-Tracks NUR für die Sprecherkennung: Ein abgeschalteter Track
   * (`enabled = false`, Sprachaktivierung in Stille) liefert auch dem AnalyserNode nur Stille — mit
   * dem Original-Track könnte „spricht“ nie wieder anspringen. */
  detectorTrack: MediaStreamTrack | null;
  ptt: PushToTalkHandle;
  pttActive: boolean;
  lastStateSentAt: number;
  pendingState: { muted: boolean; speaking: boolean } | null;
  pendingTimer: ReturnType<typeof setTimeout> | null;
}

/** Deutscher Text zu einem Fehlercode beim Beitritt (Vertrag Abschnitt 2/6: voice_full, forbidden,
 * not_found, not_a_voice_room). */
export function voiceErrorText(code: string): string {
  switch (code) {
    case "voice_full":
      return "Dieser Sprachkanal hat schon 25 Teilnehmer.";
    case "forbidden":
      return "Dafür fehlt dir die Berechtigung.";
    case "not_found":
      return "Diesen Sprachkanal gibt es nicht (mehr).";
    case "not_a_voice_room":
      return "Dieser Raum ist kein Sprachkanal.";
    case "media_unavailable":
      return "Der Medienserver ist nicht verfügbar.";
    case "media_join_failed":
      return "Der Beitritt zum Medienserver ist fehlgeschlagen.";
    default:
      return "Das hat nicht geklappt.";
  }
}

/**
 * Verbindet die Bausteine aus src/voice/ (Sprecherkennung, Sendesteuerung, Einstellungen) mit dem
 * Echtzeit-Kanal und WebRTC für GENAU EINEN Sprachkanal je Tab (ein Konto ist laut Vertrag ohnehin
 * nie in zwei Gesprächen gleichzeitig). `me` ist der eigene Benutzername (für die Teilnehmerliste).
 */
export function useVoiceChannel(rt: Realtime | null, me: string, iceServers: IceServer[]): VoiceChannelController {
  const [view, setView] = useState<VoiceChannelView | null>(null);
  const [kickedNotice, setKickedNotice] = useState<string | null>(null);
  const session = useRef<Session | null>(null);
  const viewRef = useRef<VoiceChannelView | null>(null);
  viewRef.current = view;

  const sendState = useCallback(
    (roomId: string, muted: boolean, speaking: boolean) => {
      const s = session.current;
      if (!rt || !s) return;
      const now = Date.now();
      const elapsed = now - s.lastStateSentAt;
      if (elapsed >= VOICE_STATE_MIN_INTERVAL_MS) {
        s.lastStateSentAt = now;
        s.pendingState = null;
        void rt.voiceState(roomId, muted, speaking).catch(() => undefined);
        return;
      }
      s.pendingState = { muted, speaking };
      if (s.pendingTimer) return;
      s.pendingTimer = setTimeout(() => {
        const cur = session.current;
        if (!cur) return;
        cur.pendingTimer = null;
        const p = cur.pendingState;
        if (!p) return;
        cur.pendingState = null;
        cur.lastStateSentAt = Date.now();
        void rt.voiceState(roomId, p.muted, p.speaking).catch(() => undefined);
      }, VOICE_STATE_MIN_INTERVAL_MS - elapsed);
    },
    [rt],
  );

  /** Setzt `track.enabled` gemäß Modus/Stumm/Sprechen/PTT (transmit.ts) auf dem laufenden Gespräch. */
  const applyTrackState = useCallback((muted: boolean, speaking: boolean, pttActive: boolean, settings: VoiceSettings) => {
    const s = session.current;
    if (!s) return;
    const enabled = computeTrackEnabled({ mode: settings.mode, muted, speaking, pttActive });
    s.mc.setMuted(!enabled);
  }, []);

  /** PTT-Listener nur im Modus Push-to-Talk — sonst bliebe die Leertaste (Scrollen, Knöpfe) im ganzen
   * Tab gesperrt, obwohl sie gar nichts steuert. */
  const makePtt = useCallback(
    (settings: VoiceSettings, roomId: string): PushToTalkHandle => {
      if (settings.mode !== "push-to-talk") return { stop: () => undefined };
      return createPushToTalk({
        key: settings.pttKey,
        onChange: (active) => {
          const s = session.current;
          if (!s) return;
          s.pttActive = active;
          const cur = viewRef.current;
          if (!cur || cur.roomId !== roomId) return;
          applyTrackState(cur.muted, cur.speaking, active, cur.settings);
          sendState(roomId, cur.muted, cur.speaking);
        },
      });
    },
    [applyTrackState, sendState],
  );

  /**
   * Räumt die lokale Sitzung ab. `notifyServer=false` (Sprachkanäle S2, Vertrag Abschnitt B: "Der
   * Client räumt dann auf") wird benutzt, wenn der Server das Konto schon selbst entfernt hat
   * (Rauswurf: Mitglied entfernt oder Raum verlassen, während man im Kanal war) — ein zusätzliches
   * `voice_leave` wäre dann überflüssig (das Konto ist dort längst nicht mehr Mitglied, der Server
   * würde es ohnehin ignorieren) und könnte sogar `forbidden` liefern, wenn der private Kanal
   * inzwischen nicht mehr lesbar ist.
   */
  const leave = useCallback(
    (notifyServer = true) => {
      const s = session.current;
      const roomId = viewRef.current?.roomId;
      session.current = null;
      if (s) {
        s.detector.stop();
        s.detectorTrack?.stop();
        s.ptt.stop();
        if (s.pendingTimer) clearTimeout(s.pendingTimer);
        s.offParticipants();
        s.offSignal();
        s.mc.close();
      }
      if (roomId) {
        if (notifyServer && rt) void rt.voiceLeave(roomId).catch(() => undefined);
        document.querySelectorAll<HTMLAudioElement>(`audio[data-speakeasy-voice="${roomId}"]`).forEach((el) => {
          el.srcObject = null;
          el.remove();
        });
      }
      setView(null);
    },
    [rt],
  );

  /** Rauswurf (Sprachkanäle S2): kommt ein `voice_participants` für den EIGENEN Kanal ohne den
   * eigenen Benutzernamen, während man noch drin ist, hat der Server das Konto entfernt (Mitglied
   * entfernt oder selbst verlassen, während man im Gespräch war — `kickFromVoice` auf dem Server).
   * Räumt lokal auf (ohne erneutes `voice_leave`, s.o.) und zeigt den Hinweis bis zur Bestätigung. */
  const kicked = useCallback(() => {
    leave(false);
    setKickedNotice("Du wurdest aus dem Kanal entfernt.");
  }, [leave]);

  // Sicherheitsnetz: bei jedem Unmount des Tabs sofort alles abräumen (Mikrofon freigeben, Kanal
  // verlassen) — wie closeMedia in Calls.tsx.
  useEffect(() => () => leave(), [leave]);

  const join = useCallback(
    async (roomId: string, roomName: string): Promise<void> => {
      if (!rt) throw new Error("Keine Verbindung.");
      if (session.current && viewRef.current?.roomId === roomId) return; // schon drin (z. B. Doppelklick)
      if (session.current || viewRef.current) leave(); // Kanalwechsel: alten sauber verlassen (Server verschiebt sonst auch)
      setKickedNotice(null); // ein neuer Beitritt verdrängt einen alten Rauswurf-Hinweis
      const settings = loadVoiceSettings();
      try {
        await rt.voiceJoin(roomId);
      } catch (e) {
        throw new Error(voiceErrorText(e instanceof RealtimeError ? e.code : ""));
      }

      setView({ roomId, roomName, media: "connecting", muted: false, speaking: false, settings, participants: [], micError: null });

      const offParticipants = rt.watchVoiceParticipants((m) => {
        if (m.roomId !== roomId) return;
        // Rauswurf (Sprachkanäle S2, Vertrag Abschnitt B): isKicked prüft gegen die NEUE Liste vom
        // Server, nicht gegen withLocalSelfState (das würde den eigenen Eintrag künstlich wieder
        // einfügen und den Rauswurf verschleiern).
        if (isKicked(m.roomId, roomId, m.participants, me)) {
          kicked();
          return;
        }
        setView((cur) =>
          cur && cur.roomId === roomId
            ? { ...cur, participants: withLocalSelfState(applyVoiceParticipants(cur.participants, m.participants), me, { muted: cur.muted, speaking: cur.speaking }) }
            : cur,
        );
      });

      const ice = iceServers.map((s) => ({ urls: s.urls, username: s.username, credential: s.credential }));
      let cancelled = false;
      const mc = new MediaCall(
        (sig) => rt.sendMediaSignal(sig),
        {
          state: (st) => setView((cur) => (cur && cur.roomId === roomId ? { ...cur, media: st === "closed" ? "idle" : st } : cur)),
          remoteTrack: (stream) => attachRemoteAudio(stream, "speakeasyVoice", roomId),
          micError: (err) => {
            cancelled = true;
            setView((cur) => (cur && cur.roomId === roomId ? { ...cur, micError: microphoneErrorText(err) } : cur));
            leave();
          },
        },
        ice,
      );
      const offSignal = rt.watchMediaSignal((sig) => void mc.onSignal(sig));

      try {
        await mc.start(settings.micId ?? undefined);
      } catch {
        offSignal();
        offParticipants();
        return; // handlers.micError hat oben schon leave() aufgerufen
      }
      if (cancelled) return;

      const ptt = makePtt(settings, roomId);
      const original = mc.localMediaStream()?.getAudioTracks()[0] ?? null;
      const detectorTrack = original ? original.clone() : null;
      const stream = detectorTrack ? new MediaStream([detectorTrack]) : new MediaStream();
      const detector = createSpeakingDetector(stream, {
        threshold: settings.threshold,
        onChange: (speaking) => {
          setView((cur) => {
            if (!cur || cur.roomId !== roomId) return cur;
            applyTrackState(cur.muted, speaking, session.current?.pttActive ?? false, cur.settings);
            sendState(roomId, cur.muted, speaking);
            return { ...cur, speaking };
          });
        },
      });

      session.current = { mc, offSignal, offParticipants, detector, detectorTrack, ptt, pttActive: false, lastStateSentAt: 0, pendingState: null, pendingTimer: null };
      applyTrackState(false, false, false, settings);
    },
    [rt, me, iceServers, applyTrackState, sendState, leave, makePtt],
  );

  const toggleMute = useCallback(() => {
    setView((cur) => {
      if (!cur) return cur;
      const nextMuted = !cur.muted;
      const nextSpeaking = nextMuted ? false : cur.speaking;
      applyTrackState(nextMuted, nextSpeaking, session.current?.pttActive ?? false, cur.settings);
      sendState(cur.roomId, nextMuted, nextSpeaking);
      return { ...cur, muted: nextMuted, speaking: nextSpeaking };
    });
  }, [applyTrackState, sendState]);

  const updateSettings = useCallback(
    (next: VoiceSettings) => {
      setView((cur) => {
        if (!cur) return cur;
        const s = session.current;
        if (s) {
          s.detector.setThreshold(next.threshold);
          // Taste oder Modus gewechselt: Listener neu aufbauen (er bindet die Taste beim Aufbau und
          // läuft nur im Modus Push-to-Talk).
          if (next.pttKey !== cur.settings.pttKey || next.mode !== cur.settings.mode) {
            s.ptt.stop();
            s.pttActive = false;
            s.ptt = makePtt(next, cur.roomId);
          }
          applyTrackState(cur.muted, cur.speaking, s.pttActive, next);
        }
        return { ...cur, settings: next };
      });
    },
    [applyTrackState, makePtt],
  );

  const dismissMicError = useCallback(() => setView((cur) => (cur ? { ...cur, micError: null } : cur)), []);
  const dismissKickedNotice = useCallback(() => setKickedNotice(null), []);

  const level = useCallback(() => session.current?.detector.level ?? 0, []);

  return { view, join, leave: () => leave(true), toggleMute, updateSettings, dismissMicError, level, kickedNotice, dismissKickedNotice };
}
