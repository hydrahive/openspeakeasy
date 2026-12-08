// Oberfläche für private 1:1-Gespräche (Scheibe 6, Phase 1): eingehendes Klingeln auf jedem Tab und
// die Anrufleiste während des Gesprächs. Die Zustandsmaschine steht in calls.ts (ohne DOM), die
// WebRTC-Logik in media.ts; hier wird beides mit dem Echtzeit-Kanal (realtime.ts) verbunden und
// angezeigt. Klingelton/Freizeichen über ringtone.ts (Auftrag d8c498f1), sonst keine Systembenachrichtigung.

import { useCallback, useEffect, useRef, useState } from "react";
import type { IceServer } from "../api";
import {
  callErrorText,
  initialCallState,
  isMuted,
  isRingingFor,
  otherParty,
  reasonText,
  reduceCall,
  type CallReason,
  type CallViewState,
} from "../calls";
import { listInputDevices, MediaCall, microphoneErrorText, MIC_STORAGE_KEY, type InputDevice, type Route } from "../media";
import { RealtimeError, type Realtime } from "../realtime";
import { installAutoplayUnlock, isAudioUnlocked, onAudioUnlocked, startRingtone, stopRingtone, type RingtoneKind } from "../ringtone";
import { Button } from "./ui";
import { IconHangup, IconLockOpen, IconMic } from "../icons/Icons";

/** Medienzustand dieses Tabs, getrennt vom Gesprächszustand aus calls.ts (ringing/active/ended). */
export type MediaStatus = "idle" | "connecting" | "connected" | "reconnecting" | "failed" | "unavailable";

/** Verbindet die Zustandsmaschine (calls.ts) und die WebRTC-Logik (media.ts) mit dem Echtzeit-Kanal. */
export function useCallSession(rt: Realtime | null, me: string, iceServers: IceServer[]) {
  const [view, setView] = useState<CallViewState>(initialCallState);
  const [media, setMedia] = useState<MediaStatus>("idle");
  const [route, setRoute] = useState<Route>("unbekannt");
  const [micError, setMicError] = useState<string | null>(null);
  // Diagnose für den nächsten Echttest (Auftrag Punkt 4): ICE-Zustand roh (nicht nur media, das ist der
  // GRÖBERE, vom Projekt interpretierte Status) und ob wirklich Audio-PAKETE ankommen (nicht nur „ICE
  // verbunden“ — T10, 10:42 UTC: genau das war einmal auseinander).
  const [iceState, setIceState] = useState<RTCIceConnectionState | "">("");
  const [audioFlowing, setAudioFlowing] = useState<"unbekannt" | "ja" | "nein">("unbekannt");
  // T10 (echter VPS-Test, 07.12.): einmal waren beide Seiten verbunden und hatten Audiotracks, trotzdem kam
  // kein Ton — eine mögliche Ursache ist eine von Browsern blockierte Autoplay-Wiedergabe (vor allem auf
  // Mobilgeräten: <audio autoplay> ohne vorherige Nutzerinteraktion). audioBlocked wird gesetzt, wenn
  // el.play() mit genau diesem Fehler scheitert; „Ton aktivieren“ ruft play() aus einem echten Klick heraus
  // erneut auf (Autoplay-Sperren erlauben Wiedergabe als Reaktion auf eine Nutzerinteraktion).
  const [audioBlocked, setAudioBlocked] = useState(false);
  const session = useRef<{ mc: MediaCall; offSignal: () => void; routeTimer: ReturnType<typeof setInterval> } | null>(null);
  const names = useRef(new Map<string, string>()); // Benutzername -> Anzeigename, für Fehlertexte und Anzeige
  const nameFor = useCallback((username: string): string => names.current.get(username) ?? username, []);

  useEffect(() => {
    if (!rt) return;
    return rt.watchCalls((msg) => setView((cur) => reduceCall(cur, msg, me)));
  }, [rt, me]);

  // Klingelton/Freizeichen (Auftrag d8c498f1): rein aus dem Anrufzustand abgeleitet, kein eigener
  // Zustand nötig. "incoming" (Zweiklang) beim Angerufenen, solange der Anruf klingelt; "outgoing"
  // (Freizeichen) beim Anrufer, solange die Gegenseite noch nicht angenommen hat. Jeder andere Zustand
  // (aktiv, beendet, kein Anruf) hat keinen Ton. Die 30-s-Grenze braucht keinen eigenen Timer: Der
  // Server beendet dann selbst mit reason "timeout", wodurch view.call auf null fällt (siehe calls.ts).
  const call = view.call;
  const ringtoneKind: RingtoneKind | null = call && call.state === "ringing" ? (isRingingFor(call, me) ? "incoming" : "outgoing") : null;
  useEffect(() => {
    if (ringtoneKind) startRingtone(ringtoneKind);
    else stopRingtone();
    // Sicherheitsnetz: bei jedem Unmount/Wechsel sofort stumm, kein hängender Ton (auch über Tabs hinweg
    // gilt das automatisch, weil jeder Tab sein eigenes Modul mit eigenem AudioContext hat).
    return () => stopRingtone();
  }, [ringtoneKind]);

  // Vibration (Auftrag Punkt 3, "wo vorhanden"): nur beim eingehenden Klingeln, im selben Takt wie der
  // Zweiklang (1 s an, 2 s aus); 10 Wiederholungen entsprechen den höchstens 30 s, die ein Anruf klingelt.
  useEffect(() => {
    if (ringtoneKind !== "incoming" || !navigator.vibrate) return;
    navigator.vibrate(Array<[number, number]>(10).fill([1000, 2000]).flat());
    return () => {
      navigator.vibrate?.(0);
    };
  }, [ringtoneKind]);

  // Autoplay-Sperre (Auftrag Punkt 3): Die erste Interaktion auf der SEITE (nicht nur in dieser Komponente)
  // entsperrt den einen gemeinsamen AudioContext. Bis dahin blinkt bei eingehendem Klingeln der Tab-Titel
  // sichtbar zwischen "📞 Anruf von …" und dem bisherigen Titel; danach steht wieder der bisherige Titel,
  // der eigentliche Ton übernimmt (jetzt hörbar).
  useEffect(() => installAutoplayUnlock(), []);
  useEffect(() => {
    if (ringtoneKind !== "incoming" || isAudioUnlocked() || !call) return;
    const previousTitle = document.title;
    const label = `📞 Anruf von ${nameFor(otherParty(call, me))}`;
    let on = false;
    const blink = setInterval(() => {
      on = !on;
      document.title = on ? label : previousTitle;
    }, 1000);
    const offUnlock = onAudioUnlocked(() => {
      clearInterval(blink);
      document.title = previousTitle;
    });
    return () => {
      clearInterval(blink);
      offUnlock();
      document.title = previousTitle;
    };
  }, [ringtoneKind, call, me, nameFor]);

  const closeMedia = useCallback(() => {
    if (!session.current) return;
    clearInterval(session.current.routeTimer);
    session.current.offSignal();
    session.current.mc.close();
    session.current = null;
    // Die Audioelemente des Gesprächs entfernen und freigeben: Sonst bliebe nach dem Auflegen ein Element mit
    // totem Strom im Dokument (das „emptied“-Ereignis kommt dafür nicht zuverlässig).
    document.querySelectorAll<HTMLAudioElement>("audio[data-speakeasy-call]").forEach((el) => {
      el.srcObject = null;
      el.remove();
    });
    setMedia("idle");
    setRoute("unbekannt");
    setAudioBlocked(false);
    setIceState("");
    setAudioFlowing("unbekannt");
  }, []);

  // „Ton aktivieren“ (T10): play() aus einer echten Nutzerinteraktion heraus erneut versuchen. Das hebt die
  // Autoplay-Sperre der meisten Browser auf (Reaktion auf eine Nutzeraktion ist erlaubt).
  const enableAudio = useCallback(() => {
    const els = document.querySelectorAll<HTMLAudioElement>("audio[data-speakeasy-call]");
    let anyFailed = false;
    els.forEach((el) => {
      void el.play().catch(() => {
        anyFailed = true;
      });
    });
    if (!anyFailed) setAudioBlocked(false);
  }, []);

  // Aktiver Anruf: dem Medienserver beitreten und die Verbindung aufbauen. Beendet/kein Anruf: aufräumen.
  useEffect(() => {
    if (!rt) return;
    const call = view.call;
    if (!call || call.state !== "active") {
      closeMedia();
      return;
    }
    if (session.current) return; // schon verbunden/im Aufbau
    let cancelled = false;
    setMedia("connecting");
    const ice = iceServers.map((s) => ({ urls: s.urls, username: s.username, credential: s.credential }));
    (async () => {
      try {
        const joined = await rt.joinMedia(call.call_id);
        void joined; // session_id/token werden vom Server über den Fähigkeits-Token-Pfad geprüft; der Client braucht sie hier nicht weiter
        if (cancelled) return;
        const mc = new MediaCall(
          (sig) => rt.sendMediaSignal(sig),
          {
            state: (s) => !cancelled && setMedia(s === "closed" ? "idle" : s),
            remoteTrack: (stream) => {
              const el = document.createElement("audio");
              el.autoplay = true;
              el.srcObject = stream;
              el.dataset.speakeasyCall = call.call_id;
              document.body.appendChild(el);
              el.addEventListener("emptied", () => el.remove());
              // T10: `autoplay` allein reicht nicht — manche Browser (vor allem Mobilgeräte) blockieren die
              // Wiedergabe trotzdem stillschweigend. play() explizit aufrufen und den Fehler auswerten: Bei
              // einer Autoplay-Sperre (NotAllowedError) zeigt die Anrufleiste den Knopf „Ton aktivieren“.
              void el.play().catch((err: unknown) => {
                if (!cancelled) setAudioBlocked(true);
                const name = err instanceof Error ? err.name : "";
                if (name !== "NotAllowedError") {
                  // Ein anderer Fehler (kein Decoder, Stream schon beendet, …) ist kein Autoplay-Problem —
                  // trotzdem den Knopf anbieten, er ruft play() aus einer echten Nutzerinteraktion heraus
                  // erneut auf, was die meisten dieser Fälle ebenfalls behebt.
                  console.warn("Audiowiedergabe fehlgeschlagen:", err);
                }
              });
            },
            micError: (err) => {
              if (cancelled) return;
              setMicError(microphoneErrorText(err));
              void rt.hangupCall(call.call_id).catch(() => undefined);
            },
          },
          ice,
        );
        let saved: string | undefined;
        try {
          saved = localStorage.getItem(MIC_STORAGE_KEY) ?? undefined;
        } catch {
          /* kein Zugriff (privater Modus): ohne gemerktes Gerät starten */
        }
        const offSignal = rt.watchMediaSignal((sig) => void mc.onSignal(sig));
        // Diagnose für den nächsten Echttest (Auftrag Punkt 4): ICE-Zustand, Route und ob Audiopakete
        // wirklich ANKOMMEN (nicht nur, ob ICE verbunden ist — T10, 10:42 UTC: beides kann auseinanderfallen).
        let lastPackets = -1;
        const routeTimer = setInterval(() => {
          if (cancelled) return;
          void mc.route().then((r) => !cancelled && setRoute(r));
          setIceState(mc.iceState());
          void mc.packetsReceived().then((n) => {
            if (cancelled) return;
            if (lastPackets >= 0) setAudioFlowing(n > lastPackets ? "ja" : "nein");
            lastPackets = n;
          });
        }, 2000);
        session.current = { mc, offSignal, routeTimer };
        await mc.start(saved);
      } catch (e) {
        if (cancelled) return;
        const code = e instanceof RealtimeError ? e.code : "media_join_failed";
        setMedia(code === "media_unavailable" ? "unavailable" : "failed");
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [rt, view.call?.call_id, view.call?.state, closeMedia, iceServers]);

  useEffect(() => () => closeMedia(), [closeMedia]);

  const rememberName = useCallback((username: string, displayName?: string) => {
    if (displayName) names.current.set(username, displayName);
  }, []);

  const startCall = useCallback(
    async (username: string, displayName?: string) => {
      if (!rt) return;
      rememberName(username, displayName);
      try {
        const ack = await rt.startCall(username);
        // Der Server meldet dem Anrufer den eigenen Anruf nur in der Bestätigung (nicht als call_state):
        // Ohne diese Übernahme bliebe die Anrufleiste leer, bis sich der Zustand ändert.
        if (ack.call) {
          const call = ack.call;
          setView((cur) => reduceCall(cur, { type: "call_state", call }, me));
        }
      } catch (e) {
        const code = e instanceof RealtimeError ? e.code : "";
        throw new Error(callErrorText(code, displayName ?? username));
      }
    },
    [rt, rememberName, me],
  );

  const accept = useCallback(() => {
    if (view.call) {
      void rt
        ?.acceptCall(view.call.call_id)
        .then((ack) => {
          // Auch die Bestätigung der Annahme trägt den aktuellen Anruf (aktiv): sofort anzeigen.
          if (ack.call) {
            const call = ack.call;
            setView((cur) => reduceCall(cur, { type: "call_state", call }, me));
          }
        })
        .catch(() => undefined);
    }
  }, [rt, view.call, me]);
  const decline = useCallback(() => {
    if (view.call) void rt?.declineCall(view.call.call_id).catch(() => undefined);
  }, [rt, view.call]);
  const hangup = useCallback(() => {
    if (view.call) void rt?.hangupCall(view.call.call_id).catch(() => undefined);
  }, [rt, view.call]);
  const toggleMute = useCallback(() => {
    if (!view.call) return;
    const next = !isMuted(view.call, me);
    session.current?.mc.setMuted(next);
    void rt?.setCallMuted(view.call.call_id, next).catch(() => undefined);
  }, [rt, view.call, me]);
  const selectDevice = useCallback((deviceId: string) => {
    if (deviceId) void session.current?.mc.switchDevice(deviceId);
  }, []);
  const dismissEndedReason = useCallback(() => setView((cur) => ({ ...cur, endedReason: null })), []);
  const dismissMicError = useCallback(() => setMicError(null), []);

  return {
    view,
    media,
    muted: view.call ? isMuted(view.call, me) : false,
    route,
    micError,
    audioBlocked,
    enableAudio,
    iceState,
    audioFlowing,
    startCall,
    accept,
    decline,
    hangup,
    toggleMute,
    selectDevice,
    dismissEndedReason,
    dismissMicError,
    nameFor,
    rememberName,
  };
}

/** Banner „<Name> ruft an“ mit Annehmen/Ablehnen; wird nur gezeigt, solange dieser Tab klingelt. */
export function IncomingCallBanner(props: { view: CallViewState; me: string; nameFor: (u: string) => string; onAccept: () => void; onDecline: () => void }) {
  const { view, me } = props;
  if (!view.call || !isRingingFor(view.call, me)) return null;
  const caller = otherParty(view.call, me);
  return (
    <div className="card call-banner" role="alertdialog" aria-label="Eingehender Anruf">
      <p>
        <strong>{props.nameFor(caller)}</strong> ruft an.
      </p>
      <div className="row">
        <Button kind="primary" onClick={props.onAccept}>
          Annehmen
        </Button>
        <Button kind="danger" onClick={props.onDecline}>
          Ablehnen
        </Button>
      </div>
    </div>
  );
}

const mediaStatusText: Record<MediaStatus, string> = {
  idle: "",
  connecting: "Medienverbindung wird aufgebaut …",
  connected: "Verbunden",
  reconnecting: "Verbindung wird wiederhergestellt …",
  failed: "Medienverbindung fehlgeschlagen.",
  unavailable: "Medienserver nicht verfügbar.",
};

/** Dauer seit `started` als mm:ss, aktualisiert sich jede Sekunde selbst. */
function useDuration(startedMs: number | undefined): string {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!startedMs) return;
    const t = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(t);
  }, [startedMs]);
  if (!startedMs) return "00:00";
  const s = Math.max(0, Math.floor((now - startedMs) / 1000));
  const mm = String(Math.floor(s / 60)).padStart(2, "0");
  const ss = String(s % 60).padStart(2, "0");
  return `${mm}:${ss}`;
}

/** Zeigt den Grund eines gerade beendeten Anrufs oder einen Mikrofon-Fehler, bis der Nutzer bestätigt. */
export function CallEndedNotice(props: { reason: CallReason | null; micError: string | null; onDismissReason: () => void; onDismissMicError: () => void }) {
  if (props.micError) {
    return (
      <div className="card call-bar ended" role="alert">
        <p>{props.micError}</p>
        <Button onClick={props.onDismissMicError}>Verstanden</Button>
      </div>
    );
  }
  if (!props.reason) return null;
  return (
    <div className="card call-bar ended" role="status">
      <p>{reasonText(props.reason)}</p>
      <Button onClick={props.onDismissReason}>Verstanden</Button>
    </div>
  );
}

/** Anrufleiste: immer sichtbar während eines laufenden oder klingelnden Gesprächs. */
export function CallBar(props: {
  view: CallViewState;
  me: string;
  nameFor: (u: string) => string;
  media: MediaStatus;
  route: Route;
  iceState?: string;
  audioFlowing?: "unbekannt" | "ja" | "nein";
  audioBlocked?: boolean;
  onEnableAudio?: () => void;
  onAccept: () => void;
  onDecline: () => void;
  onHangup: () => void;
  onToggleMute: () => void;
  muted: boolean;
  devices: InputDevice[];
  onSelectDevice: (id: string) => void;
}) {
  const { view, me } = props;
  const duration = useDuration(view.call?.started);
  if (!view.call) return null;
  const call = view.call;
  const other = otherParty(call, me);
  const iAmCallee = call.callee === me;
  const otherMuted = isMuted(call, other);
  const stateText = call.state === "ringing" ? (iAmCallee ? "Klingelt …" : "Ruft an …") : mediaStatusText[props.media] || "Verbunden";
  // Für Tests und Diagnose (Auftrag Punkt 4): "incoming", solange ICH klingle (bin der Angerufene),
  // "outgoing", solange ICH anrufe und noch niemand angenommen hat; sonst kein Attribut.
  const ringing = call.state === "ringing" ? (iAmCallee ? "incoming" : "outgoing") : undefined;
  return (
    <div className="card call-bar" role="region" aria-label="Anrufleiste" data-ringing={ringing}>
      <span className="call-peer">
        <strong>{props.nameFor(other)}</strong>
      </span>
      <span className="call-state" role="status">
        {stateText}
      </span>
      {/* T14: Der Ton läuft über den Medienserver und ist bis M3 (SFrame) nicht Ende-zu-Ende verschlüsselt,
          auch wenn die DM selbst es ist. Deshalb steht der Hinweis an der Anrufleiste, nicht am Raum. */}
      <span
        className="e2e-note"
        role="img"
        aria-label="Nicht Ende-zu-Ende verschlüsselt: Der Ton läuft über den Medienserver und ist dort technisch abhörbar."
        title="Nicht Ende-zu-Ende verschlüsselt: Der Ton läuft über den Medienserver und ist dort technisch abhörbar."
      >
        <IconLockOpen aria-hidden="true" size={15} />
      </span>
      {call.state === "active" && (
        <>
          <span className="call-duration" aria-label="Dauer">
            {duration}
          </span>
          <span className="call-route hint" aria-label="Verbindungsroute">
            Route: {props.route}
          </span>
          {/* Diagnose für den nächsten Echttest (Auftrag Punkt 4): ICE-Zustand und ob wirklich Audiopakete
              ankommen — klein und nur informativ, kein Bedienelement. */}
          <span className="call-diag hint" aria-label="Verbindungsdiagnose">
            ICE: {props.iceState || "…"} · Ton empfangen: {props.audioFlowing ?? "unbekannt"}
          </span>
        </>
      )}
      {call.state === "active" && props.audioBlocked && (
        <Button kind="primary" onClick={props.onEnableAudio}>
          Ton aktivieren
        </Button>
      )}
      {call.state === "active" && otherMuted && <span className="badge">{props.nameFor(other)} ist stumm</span>}
      <div className="row call-actions">
        {call.state === "ringing" && iAmCallee && (
          <>
            <Button kind="primary" onClick={props.onAccept}>
              Annehmen
            </Button>
            <Button kind="danger" onClick={props.onDecline}>
              Ablehnen
            </Button>
          </>
        )}
        {call.state === "active" && (
          <>
            <button type="button" className={"btn" + (props.muted ? " primary" : " plain")} aria-pressed={props.muted} onClick={props.onToggleMute}>
              <IconMic aria-hidden="true" /> {props.muted ? "Stumm aufheben" : "Stummschalten"}
            </button>
            <label>
              <span className="sr-only">Mikrofon</span>
              <select aria-label="Mikrofon" defaultValue="" onChange={(e) => props.onSelectDevice(e.target.value)}>
                <option value="">Standardmikrofon</option>
                {props.devices.map((d) => (
                  <option key={d.deviceId} value={d.deviceId}>
                    {d.label}
                  </option>
                ))}
              </select>
            </label>
          </>
        )}
        <Button kind="danger" onClick={props.onHangup}>
          <IconHangup aria-hidden="true" /> Auflegen
        </Button>
      </div>
    </div>
  );
}

/** Lädt die Liste der Mikrofone (Labels gibt es erst nach einer erteilten Berechtigung). */
export function useMicDevices(active: boolean): InputDevice[] {
  const [devices, setDevices] = useState<InputDevice[]>([]);
  useEffect(() => {
    if (!active || !navigator.mediaDevices?.enumerateDevices) return;
    let alive = true;
    const refresh = () => {
      navigator.mediaDevices.enumerateDevices().then((list) => {
        if (alive) setDevices(listInputDevices(list));
      });
    };
    refresh();
    navigator.mediaDevices.addEventListener("devicechange", refresh);
    return () => {
      alive = false;
      navigator.mediaDevices.removeEventListener("devicechange", refresh);
    };
  }, [active]);
  return devices;
}
