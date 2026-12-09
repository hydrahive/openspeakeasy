// WebRTC-Logik für das 1:1-Gespräch (Scheibe 6, Phase 1). Getrennt von calls.ts (Zustandsmaschine)
// und von der Oberfläche, damit die reinen Hilfsfunktionen ohne echten Browser geprüft werden
// können (Vitest/jsdom hat kein RTCPeerConnection). Die Klasse MediaCall selbst braucht einen
// echten Browser (Playwright-e2e, Phase 2) und wird dort erst eingesetzt.

/** Eine Signalisierungsnachricht, wie sie über `media_signal` läuft (Protokoll). */
export interface MediaSignal {
  kind: "offer" | "answer" | "candidate";
  sdp?: string;
  /** JSON-codiertes RTCIceCandidateInit. */
  candidate?: string;
}

/** Sendet eine Signalisierungsnachricht zum Server. */
export type SignalSender = (sig: MediaSignal) => void;

/** Anzeige der gewählten Verbindungsroute (Plan E2 Schritt 3). */
export type Route = "direkt (UDP)" | "direkt (TCP)" | "Relay" | "unbekannt";

/**
 * Liest aus einem RTCStatsReport das ausgewählte Kandidatenpaar und leitet die Route ab. `unbekannt`,
 * wenn (noch) kein Paar ausgewählt ist (z. B. vor dem Verbindungsaufbau).
 */
export function routeFromStats(stats: Iterable<unknown>): Route {
  const entries = Array.from(stats) as Array<Record<string, unknown>>;
  const pair = entries.find((e) => e.type === "candidate-pair" && (e.selected === true || e.nominated === true));
  if (!pair) return "unbekannt";
  const localId = pair.localCandidateId;
  const local = entries.find((e) => e.type === "local-candidate" && e.id === localId);
  if (!local) return "unbekannt";
  const protocol = local.protocol;
  const candType = local.candidateType;
  if (candType === "relay") return "Relay";
  if (protocol === "tcp") return "direkt (TCP)";
  if (protocol === "udp") return "direkt (UDP)";
  return "unbekannt";
}

/** Verständlicher Text, wenn getUserMedia scheitert (Berechtigung verweigert, kein Gerät, …). */
export function microphoneErrorText(err: unknown): string {
  const name = err instanceof Error ? err.name : "";
  switch (name) {
    case "NotAllowedError":
    case "SecurityError":
      return "Der Zugriff auf das Mikrofon wurde verweigert. Bitte in den Browsereinstellungen für diese Seite erlauben (meist über das Schloss-/Kamera-Symbol in der Adressleiste) und erneut versuchen.";
    case "NotFoundError":
      return "Es wurde kein Mikrofon gefunden. Bitte ein Gerät anschließen und erneut versuchen.";
    case "NotReadableError":
      return "Auf das Mikrofon kann nicht zugegriffen werden (vielleicht von einem anderen Programm belegt).";
    default:
      return "Das Mikrofon konnte nicht verwendet werden. Der Anruf wird beendet.";
  }
}

/** Schlüssel für das gemerkte Eingabegerät (localStorage). */
export const MIC_STORAGE_KEY = "speakeasy.mic_device_id";

/** Eingabegerät für die Auswahl in der Anrufleiste. */
export interface InputDevice {
  deviceId: string;
  label: string;
}

/** Filtert `enumerateDevices()` auf Audioeingänge und baut die Anzeigeliste. */
export function listInputDevices(devices: Iterable<{ kind: string; deviceId: string; label: string }>): InputDevice[] {
  const out: InputDevice[] = [];
  let i = 0;
  for (const d of devices) {
    if (d.kind !== "audioinput") continue;
    i++;
    out.push({ deviceId: d.deviceId, label: d.label || `Mikrofon ${i}` });
  }
  return out;
}

/**
 * Hängt einen eingehenden Audiostream an ein neues, unsichtbares `<audio autoplay>`-Element im
 * Dokument (gemeinsame Funktion für Calls.tsx und useVoiceChannel.ts, M3 S1 Auftrag Punkt 2: "Code
 * WIEDERVERWENDEN, nicht kopieren"). `dataAttr`/`dataValue` markieren das Element (z. B.
 * `data-speakeasy-call="<call_id>"` oder `data-speakeasy-voice="<room_id>"`), damit der Aufrufer es
 * beim Aufräumen gezielt per `querySelectorAll` wiederfindet und entfernt. Bei einer Autoplay-Sperre
 * (play() scheitert) ruft `onBlocked` den Aufrufer auf, der dann z. B. einen "Ton aktivieren"-Knopf
 * zeigt (T10).
 */
export function attachRemoteAudio(stream: MediaStream, dataAttr: string, dataValue: string, onBlocked?: () => void): HTMLAudioElement {
  const el = document.createElement("audio");
  el.autoplay = true;
  el.srcObject = stream;
  el.dataset[dataAttr] = dataValue;
  document.body.appendChild(el);
  el.addEventListener("emptied", () => el.remove());
  // T10: `autoplay` allein reicht nicht — manche Browser (vor allem Mobilgeräte) blockieren die
  // Wiedergabe trotzdem stillschweigend. play() explizit aufrufen und den Fehler auswerten.
  void el.play().catch((err: unknown) => {
    onBlocked?.();
    const name = err instanceof Error ? err.name : "";
    if (name !== "NotAllowedError") {
      // Ein anderer Fehler (kein Decoder, Stream schon beendet, …) ist kein Autoplay-Problem —
      // trotzdem onBlocked aufrufen, der Knopf hilft auch hier (ruft play() erneut auf).
      console.warn("Audiowiedergabe fehlgeschlagen:", err);
    }
  });
  return el;
}

/** Zustände, die MediaCall nach außen meldet. */
export type MediaCallState = "connecting" | "connected" | "reconnecting" | "failed" | "closed";

export interface MediaCallHandlers {
  state(s: MediaCallState): void;
  /** Ein Audiotrack der Gegenseite ist eingetroffen; soll an ein <audio autoplay> gehängt werden. */
  remoteTrack(stream: MediaStream): void;
  /** Das Mikrofon konnte nicht geöffnet werden (siehe microphoneErrorText). */
  micError(err: unknown): void;
}

const ICE_RECOVERY_GRACE_MS = 3000;

/**
 * Hält EINE RTCPeerConnection für ein Gespräch. Erzeugt bei `start()` das lokale Angebot, wendet
 * eingehende Signalisierung an (inkl. "Server gewinnt bei Kollision, Client ist polite": eigenes
 * Offer zurückrollen und das Server-Offer annehmen), sammelt Kandidaten (Trickle), erkennt
 * Verbindungsverlust (ICE-Neustart nach ~3 s failed/disconnected oder beim `online`-Ereignis) und
 * liefert die gewählte Route über getStats().
 */
export class MediaCall {
  private pc: RTCPeerConnection;
  private localStream: MediaStream | null = null;
  private makingOffer = false;
  private recoveryTimer: ReturnType<typeof setTimeout> | null = null;
  private closed = false;
  private onlineHandler = () => this.maybeIceRestart();

  constructor(
    private send: SignalSender,
    private handlers: MediaCallHandlers,
    iceServers: RTCIceServer[] = [],
  ) {
    this.pc = new RTCPeerConnection({ iceServers });
    this.pc.onicecandidate = (ev) => {
      if (ev.candidate) this.send({ kind: "candidate", candidate: JSON.stringify(ev.candidate.toJSON()) });
    };
    this.pc.ontrack = (ev) => {
      // Nach dem Auflegen darf kein Audioelement mehr entstehen (ein verspätetes Ereignis wäre sonst ein Leck).
      if (!this.closed && ev.streams[0]) this.handlers.remoteTrack(ev.streams[0]);
    };
    this.pc.oniceconnectionstatechange = () => this.onIceStateChange();
    window.addEventListener("online", this.onlineHandler);
  }

  /** Öffnet das Mikrofon, fügt den Track hinzu und sendet das erste Angebot. */
  async start(deviceId?: string): Promise<void> {
    try {
      const stream = await navigator.mediaDevices.getUserMedia({ audio: deviceId ? { deviceId: { exact: deviceId } } : true });
      this.localStream = stream;
      const track = stream.getAudioTracks()[0];
      if (track) this.pc.addTrack(track, stream);
    } catch (err) {
      this.handlers.micError(err);
      throw err;
    }
    await this.makeOffer();
  }

  private async makeOffer(): Promise<void> {
    this.makingOffer = true;
    try {
      const offer = await this.pc.createOffer();
      await this.pc.setLocalDescription(offer);
      this.send({ kind: "offer", sdp: offer.sdp });
    } finally {
      this.makingOffer = false;
    }
  }

  /** Verarbeitet eine Signalisierungsnachricht des Servers. */
  async onSignal(sig: MediaSignal): Promise<void> {
    if (sig.kind === "candidate") {
      if (sig.candidate) {
        try {
          await this.pc.addIceCandidate(JSON.parse(sig.candidate) as RTCIceCandidateInit);
        } catch {
          /* ein verspäteter Kandidat vor der Remote-Beschreibung ist nicht schlimm */
        }
      }
      return;
    }
    if (sig.kind === "offer") {
      // Kollision: Der Client macht selbst gerade ein Angebot. Regel: Server gewinnt, Client ist
      // "polite" — eigenes Angebot zurückrollen und das des Servers annehmen.
      if (this.makingOffer || this.pc.signalingState !== "stable") {
        await this.pc.setLocalDescription({ type: "rollback" });
      }
      await this.pc.setRemoteDescription({ type: "offer", sdp: sig.sdp });
      const answer = await this.pc.createAnswer();
      await this.pc.setLocalDescription(answer);
      this.send({ kind: "answer", sdp: answer.sdp });
      return;
    }
    if (sig.kind === "answer") {
      await this.pc.setRemoteDescription({ type: "answer", sdp: sig.sdp });
      return;
    }
  }

  private onIceStateChange() {
    const st = this.pc.iceConnectionState;
    if (st === "connected" || st === "completed") {
      this.clearRecoveryTimer();
      this.handlers.state("connected");
      return;
    }
    if (st === "failed" || st === "disconnected") {
      this.handlers.state("reconnecting");
      if (!this.recoveryTimer) {
        this.recoveryTimer = setTimeout(() => this.maybeIceRestart(), ICE_RECOVERY_GRACE_MS);
      }
      return;
    }
    if (st === "closed") {
      this.handlers.state("closed");
    }
  }

  private clearRecoveryTimer() {
    if (this.recoveryTimer) clearTimeout(this.recoveryTimer);
    this.recoveryTimer = null;
  }

  private maybeIceRestart() {
    if (this.closed) return;
    const st = this.pc.iceConnectionState;
    if (st !== "failed" && st !== "disconnected") return;
    void this.restartIce();
  }

  private async restartIce(): Promise<void> {
    this.clearRecoveryTimer();
    try {
      const offer = await this.pc.createOffer({ iceRestart: true });
      await this.pc.setLocalDescription(offer);
      this.send({ kind: "offer", sdp: offer.sdp });
    } catch {
      this.handlers.state("failed");
    }
  }

  /** Wechselt das Mikrofon während des Gesprächs, ohne neu auszuhandeln (replaceTrack). */
  async switchDevice(deviceId: string): Promise<void> {
    const stream = await navigator.mediaDevices.getUserMedia({ audio: { deviceId: { exact: deviceId } } });
    const track = stream.getAudioTracks()[0];
    if (!track) return;
    const oldStream = this.localStream;
    this.localStream = stream;
    const sender = this.pc.getSenders().find((s) => s.track?.kind === "audio");
    if (sender) await sender.replaceTrack(track);
    oldStream?.getTracks().forEach((t) => t.stop());
    try {
      localStorage.setItem(MIC_STORAGE_KEY, deviceId);
    } catch {
      /* z. B. privater Modus: Merken ist nur ein Komfort */
    }
  }

  /** Stumm/nicht stumm: betrifft nur den eigenen Track; call_mute an den Server ist Sache des Aufrufers. */
  setMuted(muted: boolean): void {
    const sender = this.pc.getSenders().find((s) => s.track?.kind === "audio");
    if (sender?.track) sender.track.enabled = !muted;
  }

  /** Der ausgehende Mikrofon-Track für Sprecherkennung (M3 S1: `createSpeakingDetector` braucht den
   * `MediaStream`). `null`, solange kein Mikrofon offen ist (vor `start()` oder nach `close()`). Für
   * Sprachkanäle steuert `useVoiceChannel` `track.enabled` über `setMuted(!enabled)` — `setMuted`
   * heißt hier technisch nur "Track aus", die Protokoll-Semantik "stumm" bleibt Sache des Aufrufers. */
  localMediaStream(): MediaStream | null {
    return this.localStream;
  }

  /** Die aktuell gewählte Verbindungsroute (Plan E2 Schritt 3). */
  async route(): Promise<Route> {
    const stats = await this.pc.getStats();
    return routeFromStats(stats.values());
  }

  /** ICE-Verbindungszustand, roh für die Diagnoseanzeige (Auftrag Punkt 4: „damit Till beim nächsten
   * Echttest selbst sieht, wo es hängt“). */
  iceState(): RTCIceConnectionState {
    return this.pc.iceConnectionState;
  }

  /** Summe der empfangenen Audio-Pakete aller eingehenden RTP-Ströme (Plan Punkt 4: `getStats` ->
   * `inboundRtp.packetsReceived`). Steigt die Zahl zwischen zwei Aufrufen nicht, kommt kein Ton an, auch
   * wenn ICE verbunden ist (T10, 10:42 UTC: „beide verbunden, trotzdem kein Ton“). */
  async packetsReceived(): Promise<number> {
    const stats = await this.pc.getStats();
    let total = 0;
    stats.forEach((s) => {
      const r = s as Record<string, unknown>;
      if (r.type === "inbound-rtp" && r.kind === "audio") total += Number(r.packetsReceived ?? 0);
    });
    return total;
  }

  /** Beendet die Verbindung und stoppt die Mikrofon-Tracks. */
  close(): void {
    if (this.closed) return;
    this.closed = true;
    this.clearRecoveryTimer();
    window.removeEventListener("online", this.onlineHandler);
    this.localStream?.getTracks().forEach((t) => t.stop());
    this.pc.close();
  }
}
