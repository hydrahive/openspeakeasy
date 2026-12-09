// Echtzeit-Client (Nahtstelle N4, ADR 0004). Eine Verbindung für alle Räume.
//
// - Er merkt sich je Raum die letzte gelieferte Position (`since`) und abonniert nach jedem
//   Wiederverbinden genau von dort: Es geht nichts verloren, und nichts kommt doppelt an.
// - Gesendete Nachrichten tragen eine `txn_id`. Ist sie beim Abbruch noch nicht bestätigt, sendet der
//   Client sie nach dem Wiederverbinden erneut; der Server macht daraus genau ein Ereignis.
// - Die Adresse ist relativ zur Herkunft der Seite. Der Client kennt keinen Server außer dem eigenen.

import type { VoiceParticipant, WireEvent } from "./api";
import type { UnreadRoom } from "./unread";
import type { Call, CallMessage, CallReason } from "./calls";
import type { MediaSignal } from "./media";

/** `voice_participants` (M3 S1 Vertrag Abschnitt 2): aktueller Teilnehmerstand eines Sprachkanals,
 * an alle mit Leserecht, bei jeder Änderung (beitreten/verlassen/stumm/spricht). */
export interface VoiceParticipantsMessage {
  roomId: string;
  participants: VoiceParticipant[];
}

export type ConnState = "connecting" | "online" | "offline";

/** `e2e.key_packages_low` (an die Sitzung des betroffenen Geräts), `e2e.device_list_changed` (an alle
 * Sitzungen) oder `mls.welcome` (M2 S2: Weckruf an das gerade verbundene Zielgerät eines neuen Welcome,
 * kein Chiffrat — der Inhalt kommt über GET …/mls/welcomes bzw. GET /api/v1/e2e/welcomes, Vertrag
 * docs/entwicklung/m2-s2-vertrag.md Abschnitt 2), oder `e2e.pairing_completed` (M2 S6 Vertrag Abschnitt 2d:
 * Weckruf an Ns Sitzung, sobald A die Kopplung beglaubigt hat — N fragt danach `finishPairing` ab, statt
 * nur alle 3 s zu pollen), siehe protocol/schemas/ws.server.v1.schema.json. */
export type E2EMessage =
  | { type: "e2e.key_packages_low"; deviceId: string }
  | { type: "e2e.device_list_changed"; userId: string; version: number }
  | { type: "mls.welcome"; roomId: string; epoch: number }
  | { type: "e2e.pairing_completed"; pairingId: string };

export interface Ack {
  seq: number;
  duplicate: boolean;
  event: WireEvent;
}

export class RealtimeError extends Error {
  constructor(
    public code: string,
    message: string,
    /** Nur bei code="epoch_conflict" (M2 S2): die jetzt gültige Epoche der MLS-Gruppe. */
    public currentEpoch?: number,
  ) {
    super(message);
  }
}

export interface Handlers {
  event(e: WireEvent): void;
  /** Der Server hat alles bis zur aktuellen Position geliefert (danach live). */
  synced?(seq: number): void;
  /** Der Client kennt eine Zukunft, die es auf dem Server nicht gibt: neu laden. */
  ahead?(lastSeq: number): void;
  /** Abo beendet (z. B. Mitgliedschaft entzogen) oder abgelehnt. */
  ended?(reason: string): void;
}

interface Sub {
  since: number;
  handlers: Handlers;
}

interface PendingSend {
  id: string;
  room: string;
  eventType: string;
  content: Record<string, unknown>;
  txn: string;
  /** "clear" (Vorgabe) oder "mls" (M2 S2: verschlüsselter Raum, content ist dann {ciphertext} bzw.
   * {target, ciphertext}). */
  enc?: "clear" | "mls";
  resolve(a: Ack): void;
  reject(e: RealtimeError): void;
}

type Ctor = new (url: string) => WebSocket;

export interface Options {
  url?: () => string;
  WebSocketImpl?: Ctor;
  /** Wartezeit vor dem n-ten Wiederverbinden in Millisekunden. */
  backoff?: (attempt: number) => number;
  /** Die Anmeldung ist beendet (Sitzung abgemeldet oder abgelaufen). */
  onAuthLost?: () => void;
}

export function defaultUrl(): string {
  return (location.protocol === "https:" ? "wss:" : "ws:") + "//" + location.host + "/api/v1/ws";
}

/** Antwort (ack) auf eine Anruf-Anfrage; `call` ist nur bei call_start/call_accept gesetzt. */
export interface CallAck {
  call?: Call;
}

export class Realtime {
  private ws: WebSocket | null = null;
  private subs = new Map<string, Sub>();
  private pending = new Map<string, PendingSend>();
  private callPending = new Map<string, { resolve(v: CallAck): void; reject(e: RealtimeError): void }>();
  private mediaJoinPending = new Map<string, { resolve(v: { sessionId: string; token: string; expiresAt: number }): void; reject(e: RealtimeError): void }>();
  private stateCbs = new Set<(s: ConnState) => void>();
  private unreadCbs = new Set<(rooms: UnreadRoom[]) => void>();
  private presenceCbs = new Set<(online: string[]) => void>();
  private callCbs = new Set<(m: CallMessage) => void>();
  private mediaSignalCbs = new Set<(sig: MediaSignal) => void>();
  private e2eCbs = new Set<(m: E2EMessage) => void>();
  private voiceCbs = new Set<(m: VoiceParticipantsMessage) => void>();
  private voicePending = new Map<string, { resolve(): void; reject(e: RealtimeError): void }>();
  private state: ConnState = "offline";
  private ready = false;
  private closed = false;
  private attempt = 0;
  private timer: ReturnType<typeof setTimeout> | null = null;
  private idSeq = 0;

  constructor(private opts: Options = {}) {}

  get connection(): ConnState {
    return this.state;
  }

  onState(cb: (s: ConnState) => void): () => void {
    this.stateCbs.add(cb);
    cb(this.state);
    return () => this.stateCbs.delete(cb);
  }

  private setState(s: ConnState) {
    if (this.state === s) return;
    this.state = s;
    for (const cb of this.stateCbs) cb(s);
  }

  /** Verbindet, falls noch nicht geschehen. Wird von subscribe und send selbst aufgerufen. */
  start(): void {
    if (this.closed || this.ws || this.timer) return;
    this.open();
  }

  private open() {
    this.timer = null;
    this.setState("connecting");
    const Impl = this.opts.WebSocketImpl ?? WebSocket;
    const ws = new Impl((this.opts.url ?? defaultUrl)());
    this.ws = ws;
    this.ready = false;
    ws.onmessage = (ev) => {
      if (this.ws === ws && typeof ev.data === "string") this.onMessage(ev.data);
    };
    ws.onclose = () => {
      if (this.ws !== ws) return;
      this.ws = null;
      this.ready = false;
      if (this.closed) return;
      this.setState("offline");
      const wait = (this.opts.backoff ?? defaultBackoff)(this.attempt++);
      this.timer = setTimeout(() => this.open(), wait);
    };
    ws.onerror = () => {
      /* onclose folgt */
    };
  }

  private raw(m: Record<string, unknown>): boolean {
    if (!this.ws || !this.ready) return false;
    this.ws.send(JSON.stringify({ v: 1, ...m }));
    return true;
  }

  private nextId(prefix: string): string {
    return `${prefix}${++this.idSeq}`;
  }

  subscribe(room: string, since: number, handlers: Handlers): () => void {
    this.subs.set(room, { since, handlers });
    this.start();
    this.sendSubscribe(room);
    return () => {
      if (this.subs.get(room)?.handlers === handlers) {
        this.subs.delete(room);
        this.raw({ type: "unsubscribe", id: this.nextId("u"), room_id: room });
      }
    };
  }

  private sendSubscribe(room: string) {
    const sub = this.subs.get(room);
    if (sub) this.raw({ type: "subscribe", id: "s:" + room, room_id: room, since: sub.since });
  }

  /**
   * Fordert die Zähler (ungelesen, Erwähnungen) an. Der Server meldet zuerst den Gesamtstand und danach nur
   * Änderungen. Nach jedem Wiederverbinden wird neu angefordert. Jede neue Anmeldung eines Zuhörers holt den
   * Gesamtstand noch einmal (für alle Zuhörer, das schadet nicht: Gesamtstand ersetzt je Raum).
   */
  watchUnread(cb: (rooms: UnreadRoom[]) => void): () => void {
    this.unreadCbs.add(cb);
    this.start();
    this.raw({ type: "watch_unread", id: "wu" });
    return () => {
      this.unreadCbs.delete(cb);
    };
  }

  /**
   * Fordert die Anwesenheit an (ADR 0008). Der Server meldet zuerst die vollständige Liste der Benutzernamen, die
   * online sind, und danach bei jeder Änderung wieder die vollständige Liste. Nach jedem Wiederverbinden wird neu
   * angefordert.
   */
  watchPresence(cb: (online: string[]) => void): () => void {
    this.presenceCbs.add(cb);
    this.start();
    this.raw({ type: "watch_presence", id: "wp" });
    return () => {
      this.presenceCbs.delete(cb);
    };
  }

  /**
   * Meldet Anruf-Ereignisse (`call_ring`, `call_state`): Klingeln, Annahme/Ablehnung, Ende, auch die
   * sofortige Lieferung eines laufenden/klingelnden Anrufs an einen neu geöffneten Tab. Braucht keine
   * eigene Anforderung wie watch_unread/watch_presence: Der Server liefert von sich aus.
   */
  watchCalls(cb: (m: CallMessage) => void): () => void {
    this.callCbs.add(cb);
    this.start();
    return () => {
      this.callCbs.delete(cb);
    };
  }

  /** Meldet eingehende `media_signal` (Angebot/Antwort/Kandidat) des Servers. */
  watchMediaSignal(cb: (sig: MediaSignal) => void): () => void {
    this.mediaSignalCbs.add(cb);
    return () => {
      this.mediaSignalCbs.delete(cb);
    };
  }

  /** Meldet `e2e.key_packages_low` und `e2e.device_list_changed` (M2 Scheibe 1). Braucht keine eigene
   * Anforderung: Der Server liefert von sich aus, sobald die Sitzung verbunden ist. */
  watchE2E(cb: (m: E2EMessage) => void): () => void {
    this.e2eCbs.add(cb);
    this.start();
    return () => {
      this.e2eCbs.delete(cb);
    };
  }

  private callRequest(type: string, body: Record<string, unknown>): Promise<CallAck> {
    if (this.closed) return Promise.reject(new RealtimeError("closed", "Die Verbindung wurde beendet."));
    this.start();
    return new Promise<CallAck>((resolve, reject) => {
      const id = this.nextId("c");
      this.callPending.set(id, { resolve, reject });
      if (!this.raw({ type, id, ...body })) {
        // Verbindung noch nicht bereit: einmalig bei "ready" erneut versuchen (Anrufe sind nicht
        // dauerhaft angelegt wie send() mit txn_id — ein verzögertes Senden reicht hier).
        const off = this.onState((s) => {
          if (s === "online") {
            off();
            this.raw({ type, id, ...body });
          }
        });
      }
    });
  }

  /** `call_start`: Anruf an `username` beginnen. */
  startCall(username: string): Promise<CallAck> {
    return this.callRequest("call_start", { username });
  }

  /** `call_accept`: eingehenden Anruf annehmen. */
  acceptCall(callId: string): Promise<CallAck> {
    return this.callRequest("call_accept", { call_id: callId });
  }

  /** `call_decline`: eingehenden Anruf ablehnen. */
  declineCall(callId: string): Promise<CallAck> {
    return this.callRequest("call_decline", { call_id: callId });
  }

  /** `call_hangup`: laufenden oder klingelnden Anruf beenden. */
  hangupCall(callId: string): Promise<CallAck> {
    return this.callRequest("call_hangup", { call_id: callId });
  }

  /** `call_mute`: eigenen Stumm-Zustand melden (zusätzlich zu `track.enabled = false` lokal). */
  setCallMuted(callId: string, muted: boolean): Promise<CallAck> {
    return this.callRequest("call_mute", { call_id: callId, muted });
  }

  /** `media_join`: Fähigkeits-Token für den Medienserver anfordern. */
  joinMedia(callId: string): Promise<{ sessionId: string; token: string; expiresAt: number }> {
    if (this.closed) return Promise.reject(new RealtimeError("closed", "Die Verbindung wurde beendet."));
    this.start();
    return new Promise((resolve, reject) => {
      const id = this.nextId("mj");
      this.mediaJoinPending.set(id, { resolve, reject });
      this.raw({ type: "media_join", id, call_id: callId });
    });
  }

  /** `media_signal`: Signalisierung (Angebot/Antwort/Kandidat) an den Server senden. */
  sendMediaSignal(sig: MediaSignal): void {
    this.raw({ type: "media_signal", kind: sig.kind, sdp: sig.sdp, candidate: sig.candidate });
  }

  /** `media_join` mit `room_id` statt `call_id` (M3 S1 Vertrag Abschnitt 2): Fähigkeits-Token für
   * die Medien-Sitzung `voice:<room_id>` eines Sprachkanals, den dieses Konto gerade per
   * `voiceJoin` betreten hat. Die vorhandene Anruf-Variante (`joinMedia`, mit `call_id`) bleibt
   * unverändert und unberührt — beide teilen sich nur die Antwortnachricht `media_token`. */
  joinVoiceMedia(roomId: string): Promise<{ sessionId: string; token: string; expiresAt: number }> {
    if (this.closed) return Promise.reject(new RealtimeError("closed", "Die Verbindung wurde beendet."));
    this.start();
    return new Promise((resolve, reject) => {
      const id = this.nextId("mj");
      this.mediaJoinPending.set(id, { resolve, reject });
      this.raw({ type: "media_join", id, room_id: roomId });
    });
  }

  private voiceRequest(type: string, body: Record<string, unknown>): Promise<void> {
    if (this.closed) return Promise.reject(new RealtimeError("closed", "Die Verbindung wurde beendet."));
    this.start();
    return new Promise<void>((resolve, reject) => {
      const id = this.nextId("v");
      this.voicePending.set(id, { resolve, reject });
      if (!this.raw({ type, id, ...body })) {
        const off = this.onState((s) => {
          if (s === "online") {
            off();
            this.raw({ type, id, ...body });
          }
        });
      }
    });
  }

  /** `voice_join`: einen offenen Sprachkanal betreten (M3 S1 Vertrag Abschnitt 2). Ein laufendes
   * 1:1-Gespräch wird dabei vom Server beendet (ein Konto, ein Gespräch) — die Anrufleiste zeigt
   * das über die normale `call_state`-Nachricht (`reduceCall`), hier ist nichts Zusätzliches nötig. */
  voiceJoin(roomId: string): Promise<void> {
    return this.voiceRequest("voice_join", { room_id: roomId });
  }

  /** `voice_leave`: den Sprachkanal verlassen. */
  voiceLeave(roomId: string): Promise<void> {
    return this.voiceRequest("voice_leave", { room_id: roomId });
  }

  /** `voice_state`: eigenen Zustand (stumm/spricht) melden. Höchstens 5×/s je Verbindung (Server
   * drosselt mit `error rate_limited`, der Aufrufer muss selbst drosseln, siehe useVoiceChannel). */
  voiceState(roomId: string, muted: boolean, speaking: boolean): Promise<void> {
    return this.voiceRequest("voice_state", { room_id: roomId, muted, speaking });
  }

  /** Meldet `voice_participants` (M3 S1 Vertrag Abschnitt 2): aktueller Teilnehmerstand eines
   * Sprachkanals, bei jeder Änderung. Braucht keine eigene Anforderung: Der Server liefert von
   * sich aus an alle mit Leserecht, auch ohne selbst im Kanal zu sein. */
  watchVoiceParticipants(cb: (m: VoiceParticipantsMessage) => void): () => void {
    this.voiceCbs.add(cb);
    this.start();
    return () => {
      this.voiceCbs.delete(cb);
    };
  }

  /** Sendet eine Nachricht. Das Versprechen wird mit der Bestätigung erfüllt, auch nach einem
   * Wiederverbinden. `enc`: "mls" in einem verschlüsselten Raum (M2 S2), sonst weggelassen (Vorgabe
   * "clear" auf dem Server). */
  send(room: string, content: Record<string, unknown>, txn: string, eventType = "chat.message.v1", enc?: "clear" | "mls"): Promise<Ack> {
    if (this.closed) return Promise.reject(new RealtimeError("closed", "Die Verbindung wurde beendet."));
    this.start();
    return new Promise<Ack>((resolve, reject) => {
      const id = "m:" + txn;
      if (this.pending.has(id)) {
        reject(new RealtimeError("duplicate_txn", "Diese Nachricht wird gerade schon gesendet."));
        return;
      }
      const p: PendingSend = { id, room, eventType, content, txn, enc, resolve, reject };
      this.pending.set(id, p);
      this.transmit(p); // ist die Verbindung noch nicht bereit, geschieht es bei "ready"
    });
  }

  private transmit(p: PendingSend) {
    this.raw({ type: "send", id: p.id, room_id: p.room, event_type: p.eventType, content: p.content, txn_id: p.txn, enc: p.enc });
  }

  /** Alles beenden; es wird nicht wieder verbunden. */
  close(): void {
    this.closed = true;
    if (this.timer) clearTimeout(this.timer);
    this.timer = null;
    const ws = this.ws;
    this.ws = null;
    this.ready = false;
    this.setState("offline");
    ws?.close();
    for (const p of this.pending.values()) p.reject(new RealtimeError("closed", "Die Verbindung wurde beendet."));
    this.pending.clear();
    for (const p of this.callPending.values()) p.reject(new RealtimeError("closed", "Die Verbindung wurde beendet."));
    this.callPending.clear();
    for (const p of this.mediaJoinPending.values()) p.reject(new RealtimeError("closed", "Die Verbindung wurde beendet."));
    this.mediaJoinPending.clear();
    for (const p of this.voicePending.values()) p.reject(new RealtimeError("closed", "Die Verbindung wurde beendet."));
    this.voicePending.clear();
  }

  private onMessage(data: string) {
    let m: Record<string, unknown>;
    try {
      m = JSON.parse(data) as Record<string, unknown>;
    } catch {
      return;
    }
    const type = m.type;
    const room = typeof m.room_id === "string" ? m.room_id : "";
    switch (type) {
      case "ready": {
        this.ready = true;
        this.attempt = 0;
        this.setState("online");
        for (const r of this.subs.keys()) this.sendSubscribe(r);
        if (this.unreadCbs.size > 0) this.raw({ type: "watch_unread", id: "wu" });
        if (this.presenceCbs.size > 0) this.raw({ type: "watch_presence", id: "wp" });
        for (const p of this.pending.values()) this.transmit(p);
        return;
      }
      case "unread": {
        const rooms = Array.isArray(m.rooms) ? (m.rooms as UnreadRoom[]) : [];
        for (const cb of [...this.unreadCbs]) cb(rooms);
        return;
      }
      case "presence": {
        const list = m["online"];
        const online = Array.isArray(list) ? (list as unknown[]).filter((x): x is string => typeof x === "string") : [];
        for (const cb of [...this.presenceCbs]) cb(online);
        return;
      }
      case "event": {
        const e = m.event as WireEvent;
        const sub = this.subs.get(room);
        if (!sub || !e) return;
        if (e.seq <= sub.since) return; // schon gesehen (z. B. doppelt nach erneutem Abonnieren)
        if (e.seq > sub.since + 1) {
          // Lücke: sollte nie vorkommen. Neu abonnieren, damit der Server ab der letzten bekannten Position liefert.
          this.sendSubscribe(room);
          return;
        }
        sub.since = e.seq;
        sub.handlers.event(e);
        return;
      }
      case "synced":
        this.subs.get(room)?.handlers.synced?.(Number(m.seq));
        return;
      case "since_ahead":
        this.subs.get(room)?.handlers.ahead?.(Number(m.last_seq));
        return;
      case "unsubscribed": {
        const sub = this.subs.get(room);
        this.subs.delete(room);
        sub?.handlers.ended?.(String(m.reason ?? "forbidden"));
        return;
      }
      case "ack": {
        const id = typeof m.id === "string" ? m.id : "";
        const p = this.pending.get(id);
        if (p) {
          this.pending.delete(id);
          p.resolve({ seq: Number(m.seq), duplicate: m.duplicate === true, event: m.event as WireEvent });
          return;
        }
        const cp = this.callPending.get(id);
        if (cp) {
          this.callPending.delete(id);
          cp.resolve({ call: m.call as Call | undefined });
          return;
        }
        const vp = this.voicePending.get(id);
        if (vp) {
          this.voicePending.delete(id);
          vp.resolve();
        }
        return;
      }
      case "call_ring":
      case "call_state": {
        const call = m.call as Call | undefined;
        if (!call) return;
        const reason = typeof m.reason === "string" ? (m.reason as CallReason) : undefined;
        const cm: CallMessage = { type, call, reason };
        for (const cb of [...this.callCbs]) cb(cm);
        return;
      }
      case "media_token": {
        const id = typeof m.id === "string" ? m.id : "";
        const mp = this.mediaJoinPending.get(id);
        if (mp) {
          this.mediaJoinPending.delete(id);
          mp.resolve({ sessionId: String(m.session_id ?? ""), token: String(m.token ?? ""), expiresAt: Number(m.expires_at ?? 0) });
        }
        return;
      }
      case "media_signal": {
        const sig: MediaSignal = { kind: m.kind as MediaSignal["kind"], sdp: typeof m.sdp === "string" ? m.sdp : undefined, candidate: typeof m.candidate === "string" ? m.candidate : undefined };
        for (const cb of [...this.mediaSignalCbs]) cb(sig);
        return;
      }
      case "voice_participants": {
        const list = Array.isArray(m.participants) ? (m.participants as VoiceParticipant[]) : [];
        const vm: VoiceParticipantsMessage = { roomId: room, participants: list };
        for (const cb of [...this.voiceCbs]) cb(vm);
        return;
      }
      case "e2e.key_packages_low": {
        const deviceId = typeof m.device_id === "string" ? m.device_id : "";
        if (!deviceId) return;
        for (const cb of [...this.e2eCbs]) cb({ type: "e2e.key_packages_low", deviceId });
        return;
      }
      case "e2e.device_list_changed": {
        const userId = typeof m.user_id === "string" ? m.user_id : "";
        const version = Number(m.version);
        if (!userId || !Number.isFinite(version)) return;
        for (const cb of [...this.e2eCbs]) cb({ type: "e2e.device_list_changed", userId, version });
        return;
      }
      case "mls.welcome": {
        const roomId = typeof m.room_id === "string" ? m.room_id : "";
        const epoch = Number(m.epoch);
        if (!roomId || !Number.isFinite(epoch)) return;
        for (const cb of [...this.e2eCbs]) cb({ type: "mls.welcome", roomId, epoch });
        return;
      }
      case "e2e.pairing_completed": {
        const pairingId = typeof m.pairing_id === "string" ? m.pairing_id : "";
        if (!pairingId) return;
        for (const cb of [...this.e2eCbs]) cb({ type: "e2e.pairing_completed", pairingId });
        return;
      }
      case "error": {
        const id = typeof m.id === "string" ? m.id : "";
        const code = String(m.code ?? "unknown");
        const msg = String(m.message ?? "Unbekannter Fehler.");
        const currentEpoch = typeof m.current_epoch === "number" ? m.current_epoch : undefined;
        const p = this.pending.get(id);
        if (p) {
          this.pending.delete(id);
          p.reject(new RealtimeError(code, msg, currentEpoch));
          return;
        }
        const cp = this.callPending.get(id);
        if (cp) {
          this.callPending.delete(id);
          cp.reject(new RealtimeError(code, msg));
          return;
        }
        const mp = this.mediaJoinPending.get(id);
        if (mp) {
          this.mediaJoinPending.delete(id);
          mp.reject(new RealtimeError(code, msg));
          return;
        }
        const vp = this.voicePending.get(id);
        if (vp) {
          this.voicePending.delete(id);
          vp.reject(new RealtimeError(code, msg));
          return;
        }
        if (id.startsWith("s:")) {
          const r = id.slice(2);
          const sub = this.subs.get(r);
          this.subs.delete(r);
          sub?.handlers.ended?.(code);
        }
        if (code === "unauthenticated") this.opts.onAuthLost?.();
        return;
      }
    }
  }
}

export function defaultBackoff(attempt: number): number {
  return Math.min(1000 * 2 ** attempt, 15000);
}
