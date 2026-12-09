// Zugriff auf die Server-Schnittstelle (Handbuch: Server → Schnittstellen).
// Alle Adressen sind relativ: Der Client kennt keinen Server außer dem, von dem er geladen wurde.

export interface User {
  id: string; // @name:servername
  username: string;
  display_name: string;
  role: "owner" | "member";
  /** Agenten S1 (Vertrag A4): "human" oder "agent"; bei älteren Server-Antworten (vor Agenten S1)
   * fehlt das Feld — Aufrufer behandeln ein fehlendes kind wie "human" (siehe isAgent-Hilfen). */
  kind?: "human" | "agent";
  /** Nur bei kind "agent": Benutzername des Menschen, dem der Agent gehört. */
  owner?: string;
}

export interface SessionInfo {
  id: number;
  device_name: string;
  user_agent: string;
  created_at: string;
  last_seen_at: string;
  current: boolean;
}

/** Sicht der Verwaltung auf ein Konto (GET /api/v1/admin/users); ohne "current", das gibt es dort nicht. */
export interface AdminSessionInfo {
  id: number;
  device_name: string;
  user_agent: string;
  created_at: string;
  last_seen_at: string;
}

export interface AdminUser {
  id: string;
  username: string;
  display_name: string;
  owner: boolean;
  disabled: boolean;
  locked_until?: string;
  created_at: string;
  last_login_at?: string;
  active_sessions: number;
  /** M2 S5 Vertrag Abschnitt 4d/9: ob eine Verlaufssicherung mit Wiederherstellungsschlüssel existiert —
   * Grundlage der Warnung vor `reset-password` (`false` auch, wenn die Ende-zu-Ende-Verschlüsselung auf
   * diesem Server gar nicht läuft). */
  has_recovery_key: boolean;
}

/** Agenten S1 (Vertrag A4): ein Schlüssel eines eigenen Agenten (Zeiten in ms, wie der Server sie liefert). */
export interface AgentKey {
  id: number;
  label: string;
  created_at: number;
  last_used_at: number | null;
  expires_at: number | null;
}

/** Ein eigener Agent mit seinen aktiven Schlüsseln (GET /api/v1/agents). */
export interface Agent {
  id: number;
  username: string;
  display_name: string;
  created_at: number;
  keys: AgentKey[];
}

/** Sicht der Verwaltung auf einen Agenten (GET /api/v1/admin/agents): Mensch als Benutzername. */
export interface AdminAgent {
  id: number;
  username: string;
  display_name: string;
  owner: string;
  disabled: boolean;
  created_at: number;
}

export interface AdminStatus {
  version: string;
  commit: string;
  api_version: string;
  go_version: string;
  database_ok: boolean;
  users?: number;
  rooms?: number;
  data_dir_free_bytes?: number;
  media?: { sessions: number; participants: number };
}

export interface Invite {
  id: number;
  role: "owner" | "member";
  max_uses: number;
  uses: number;
  note: string;
  status: "offen" | "verbraucht" | "abgelaufen" | "zurückgezogen";
  created_at: string;
  expires_at: string;
}

/** Ereignis-Hülle (N2), wie sie der Server liefert. */
export interface WireEvent {
  event_id: string;
  room_id: string;
  seq: number;
  sender: string;
  device_id: string;
  type: string;
  content: Record<string, unknown>;
  /** Hash über Salz und Inhalt; geht in event_id ein. */
  content_hash: string;
  /** Leer bei einem gelöschten (geschwärzten) Ereignis; dann ist content {}. */
  content_salt: string;
  /** Antwort im Faden: Kennung der Ursprungsnachricht, sonst leer. Bleibt beim Löschen. */
  thread_root: string;
  /** Ziel einer Bearbeitung oder Löschung, sonst leer. Bleibt beim Löschen. */
  target: string;
  enc: string;
  ts: number;
  prev_hash: string;
  sig: string;
}

export interface Peer {
  id: string;
  username: string;
  display_name: string;
  /** Agenten S1 (Vertrag A4): siehe User.kind. */
  kind?: "human" | "agent";
  owner?: string;
}

/** Ein Eintrag der Mitgliederliste eines Raums (schon im Server vorhanden, GET /rooms/{room}/members). */
export interface Member {
  id: string;
  username: string;
  display_name: string;
  owner: boolean;
  /** Agenten S1 (Vertrag A4): kind wie bei User; `agent_owner` statt `owner` (das Feld "owner" ist
   * hier schon die Besitzer-ROLLE, bool). */
  kind?: "human" | "agent";
  agent_owner?: string;
}

/** Ein Teilnehmer eines Sprachkanals (M3 S1 Vertrag Abschnitt 1/2), wie vom Server gemeldet. */
export interface VoiceParticipant {
  username: string;
  muted: boolean;
  speaking: boolean;
}

export interface RoomInfo {
  room_id: string;
  name: string;
  visibility: "community" | "private";
  /** "dm": Direktnachricht mit genau zwei Konten (`peer` gesetzt); "voice": offener Sprachkanal
   * (M3 S1), keine Ereigniskette, dafür `voice.participants`. */
  kind: "room" | "dm" | "voice";
  peer?: Peer;
  created_at: number;
  last_seq: number;
  member: boolean;
  /** Stand beim Laden; danach hält der Echtzeit-Kanal die Zahlen aktuell (unread.ts). */
  unread: number;
  mentions: number;
  /** Fertige Antworten des Servers (rights.Can); der Client rechnet nie selbst. */
  capabilities: { "room.read": boolean; "room.send": boolean; "room.manage": boolean };
  /** M2 S2: `true`, wenn dieser Raum eine Ende-zu-Ende verschlüsselte DM ist (dauerhaft, beim Anlegen
   * festgelegt, siehe `openDM`). Nur bei `kind === "dm"` jemals `true`. */
  mls_enabled: boolean;
  /** Nur bei `kind === "voice"`: aktueller Teilnehmerstand beim Laden; danach hält
   * `watchVoiceParticipants` (realtime.ts) ihn über `voice_participants` aktuell. */
  voice?: { participants: VoiceParticipant[] };
}

/** Antwort auf das Hochladen: genau diese vier Angaben gehören in `content.attachments` der Nachricht. */
export interface UploadedFile {
  id: string;
  name: string;
  size: number;
  type: string;
}

export interface IceServer {
  urls: string | string[];
  username?: string;
  credential?: string;
}

export interface ServerConfig {
  server_name: string;
  public_base_url: string;
  api_version: string;
  server_version: string;
  /** Ob der Medienserver läuft (Scheibe 6): nur dann "Anrufen" anbieten. */
  calls_enabled: boolean;
  /** ICE-Server für WebRTC; in M1 immer leer (kein eigener STUN/TURN). */
  ice_servers: IceServer[];
}

/** Fehler der Schnittstelle mit stabilem Code, deutschem Text und optionalem Feld. */
export class ApiError extends Error {
  constructor(
    public status: number,
    public code: string,
    message: string,
    public field?: string,
    public retryAfter?: number,
  ) {
    super(message);
  }
}

async function request<T>(method: string, path: string, body?: unknown, extraHeaders?: Record<string, string>): Promise<T> {
  let res: Response;
  try {
    res = await fetch(path, {
      method,
      credentials: "same-origin",
      headers: { ...(body === undefined ? undefined : { "Content-Type": "application/json" }), ...extraHeaders },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
  } catch {
    throw new ApiError(0, "network", "Der Server ist nicht erreichbar. Prüfe deine Verbindung und versuche es noch einmal.");
  }
  if (res.status === 204) return undefined as T;
  let data: unknown = null;
  try {
    data = await res.json();
  } catch {
    /* keine JSON-Antwort */
  }
  if (!res.ok) {
    const e = (data as { error?: { code?: string; message?: string; field?: string } } | null)?.error;
    const ra = Number(res.headers.get("Retry-After"));
    throw new ApiError(
      res.status,
      e?.code ?? "unknown",
      e?.message ?? `Unerwartete Antwort des Servers (${res.status}).`,
      e?.field,
      Number.isFinite(ra) && ra > 0 ? ra : undefined,
    );
  }
  return data as T;
}

/** Name dieses Geräts für die Geräteliste: Browser und Betriebssystem, grob und ohne Versionsnummern. */
export function guessDeviceName(ua: string = navigator.userAgent): string {
  const browser = /Edg\//.test(ua) ? "Edge" : /Firefox\//.test(ua) ? "Firefox" : /Chrome\//.test(ua) ? "Chrome" : /Safari\//.test(ua) ? "Safari" : "Browser";
  const os = /Windows/.test(ua) ? "Windows" : /Android/.test(ua) ? "Android" : /iPhone|iPad/.test(ua) ? "iOS" : /Mac OS X/.test(ua) ? "macOS" : /Linux/.test(ua) ? "Linux" : "";
  return os ? `${browser} auf ${os}` : browser;
}

/**
 * Lädt eine Datei in einen Raum hoch (roher Rumpf, Name in der Adresse). fetch kann den Fortschritt des Hochladens
 * nicht melden, daher XMLHttpRequest. Mit `signal` lässt sich der Vorgang abbrechen.
 */
export function uploadFile(room: string, file: File, onProgress: (fraction: number) => void, signal?: AbortSignal): Promise<UploadedFile> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    xhr.open("POST", `/api/v1/rooms/${encodeURIComponent(room)}/attachments?name=${encodeURIComponent(file.name)}`);
    xhr.withCredentials = true;
    xhr.responseType = "text";
    xhr.upload.onprogress = (e) => {
      if (e.lengthComputable && e.total > 0) onProgress(e.loaded / e.total);
    };
    xhr.onerror = () => reject(new ApiError(0, "network", "Der Server ist nicht erreichbar. Prüfe deine Verbindung und versuche es noch einmal."));
    xhr.onabort = () => reject(new ApiError(0, "aborted", "Abgebrochen."));
    xhr.onload = () => {
      let data: { error?: { code?: string; message?: string; field?: string } } & Partial<UploadedFile> = {};
      try {
        data = JSON.parse(xhr.responseText);
      } catch {
        /* keine JSON-Antwort */
      }
      if (xhr.status >= 200 && xhr.status < 300 && typeof data.id === "string") resolve(data as UploadedFile);
      else reject(new ApiError(xhr.status, data.error?.code ?? "unknown", data.error?.message ?? `Unerwartete Antwort des Servers (${xhr.status}).`, data.error?.field));
    };
    signal?.addEventListener("abort", () => xhr.abort());
    xhr.send(file);
  });
}

// ---- Einrichtungsassistent (ADR 0011, Scheibe 2): eigener kleiner Namensraum, weil diese Aufrufe nur im
// Einrichtungsmodus angesprochen werden können (sonst 404) und ein eigenes Kopffeld statt des Cookies
// tragen (der Server hat zu diesem Zeitpunkt noch keine Konten, also auch keine Anmeldesitzung). ----

/** Eingaben für den letzten Schritt (finish); leere öffentliche Adresse = Host-Modus, leere
 * Datenbankadresse bei managed_db=true (eigene PostgreSQL-Instanz). */
export interface SetupFinishInput {
  server_name: string;
  public_base_url: string;
  tls: "off" | "proxy" | "self" | "acme";
  data_dir: string;
  managed_db: boolean;
  database_url: string;
  owner_username: string;
  owner_display_name: string;
  owner_password: string;
}

/** Kopfzeile, in der alle Setup-Aufrufe außer check-code den geprüften Code tragen (setup.HeaderCode). */
const SETUP_CODE_HEADER = "X-Setup-Code";

export const setupApi = {
  /** Prüft NUR den Code aus dem Server-Protokoll; dieser Aufruf trägt den Code im Rumpf, nicht im Kopf
   * (den gibt es ja noch nicht zu prüfen). */
  checkCode: (code: string) => request<{ ok: true }>("POST", "/api/v1/setup/check-code", { code }),
  /** Ab hier tragen alle Aufrufe den geprüften Code im Kopf `X-Setup-Code` (setup.HeaderCode im Server). */
  checkServername: (code: string, server_name: string) =>
    request<{ ok: boolean; error?: string }>("POST", "/api/v1/setup/check-servername", { server_name }, { [SETUP_CODE_HEADER]: code }),
  testDatabase: (code: string, database_url: string) =>
    request<{ ok: boolean; error?: string }>("POST", "/api/v1/setup/test-database", { database_url }, { [SETUP_CODE_HEADER]: code }),
  finish: (code: string, input: SetupFinishInput) =>
    request<{ ok: true; config_path: string }>("POST", "/api/v1/setup/finish", input, { [SETUP_CODE_HEADER]: code }),
};

export const api = {
  config: () => request<ServerConfig>("GET", "/config"),
  me: () => request<{ user: User }>("GET", "/api/v1/me"),
  login: (username: string, password: string) =>
    request<{ user: User }>("POST", "/api/v1/login", { username, password, device_name: guessDeviceName() }),
  register: (invite: string, username: string, display_name: string, password: string) =>
    request<{ user: User }>("POST", "/api/v1/register", { invite, username, display_name, password, device_name: guessDeviceName() }),
  logout: () => request<void>("POST", "/api/v1/logout"),
  sessions: () => request<{ sessions: SessionInfo[] }>("GET", "/api/v1/sessions"),
  endSession: (id: number) => request<void>("DELETE", `/api/v1/sessions/${id}`),
  /** `backup_wrap` (M2 S5, Vertrag 4a): neue Einpackung des Sicherungsschlüssels, atomar mit dem Passwort. */
  changePassword: (current_password: string, new_password: string, backup_wrap?: { salt: string; wrapped: string; kdf_m: number; kdf_t: number; kdf_p: number }) =>
    request<void>("POST", "/api/v1/password", { current_password, new_password, ...(backup_wrap ? { backup_wrap } : {}) }),
  invites: () => request<{ invites: Invite[] }>("GET", "/api/v1/invites"),
  createInvite: (p: { role: string; max_uses: number; days: number; note: string }) =>
    request<{ invite: Invite; link: string }>("POST", "/api/v1/invites", p),
  revokeInvite: (id: number) => request<void>("DELETE", `/api/v1/invites/${id}`),
  rooms: () => request<{ rooms: RoomInfo[] }>("GET", "/api/v1/rooms"),
  /** `e2e: true` (M2 S3, Vertrag Abschnitt 1) macht einen `private`-Raum verschlüsselt; nur zusammen mit
   * `visibility: "private"` sinnvoll (bei `community` lehnt der Server mit `400 invalid_input` ab).
   * `kind: "voice"` (M3 S1 Vertrag Abschnitt 1) legt einen offenen Sprachkanal an; nur zusammen mit
   * `visibility: "community"` sinnvoll (sonst `400 invalid_input`, Feld `kind`). */
  createRoom: (name: string, visibility: string, e2e?: boolean, kind?: "room" | "voice") =>
    request<{ room: RoomInfo }>("POST", "/api/v1/rooms", { name, visibility, ...(e2e ? { e2e: true } : {}), ...(kind ? { kind } : {}) }),
  /** Verlässt einen privaten Raum (M2 S3 Vertrag Abschnitt 5); nicht für Community-Räume oder DMs. */
  leaveRoom: (room: string) => request<void>("POST", `/api/v1/rooms/${encodeURIComponent(room)}/leave`),
  /** Die jüngsten Ereignisse (before = 0) oder die davor. Aufsteigend sortiert. */
  eventsBefore: (room: string, before: number, limit = 50) =>
    request<{ events: WireEvent[]; last_seq: number }>("GET", `/api/v1/rooms/${encodeURIComponent(room)}/events?before=${before}&limit=${limit}`),
  /** Ereignisse NACH Position `after` (aufsteigend). M2 S2: Nachholen fehlender `mls.commit.v1` bei
   * `409 epoch_conflict` (mlsRoom.ts, `sendEncrypted`/`catchUp`) — gezielter als ein erneutes `subscribe`,
   * weil es sofort antwortet, statt auf den nächsten Live-Push zu warten. */
  eventsAfter: (room: string, after: number, limit = 100) =>
    request<{ events: WireEvent[]; last_seq: number }>("GET", `/api/v1/rooms/${encodeURIComponent(room)}/events?after=${after}&limit=${limit}`),
  /** Sucht Konten (Anfang des Benutzernamens oder Teil des Anzeigenamens). Mit room nur solche, die den Raum lesen dürfen. */
  users: (q: string, room?: string) =>
    request<{ users: Peer[] }>("GET", `/api/v1/users?q=${encodeURIComponent(q)}` + (room ? `&room=${encodeURIComponent(room)}` : "")),
  /** Öffnet die Direktnachricht mit einem Konto (legt sie beim ersten Mal an). `e2e: true` fordert eine
   * verschlüsselte DM an (`?e2e=1`, Vertrag M2 S2 Abschnitt 4); ohne eigenes Gerät (E2E-Sitzung noch nicht
   * bereit) wird sie ohne gestellt, der Server entscheidet dann unabhängig anhand der Geräte beider Konten. */
  openDM: (username: string, e2e?: boolean) => request<{ room: RoomInfo }>("PUT", `/api/v1/dm/${encodeURIComponent(username)}` + (e2e ? "?e2e=1" : "")),
  /** Setzt die Lesemarke; sie steigt nur. */
  markRead: (room: string, seq: number) => request<{ seq: number }>("PUT", `/api/v1/rooms/${encodeURIComponent(room)}/read`, { seq }),
  /** Kurzlebiger Link (Pfad) zum Anzeigen oder Laden eines Anhangs; gilt fünf Minuten. */
  attachmentLink: (id: string) => request<{ url: string; expires_at: number }>("GET", `/api/v1/attachments/${encodeURIComponent(id)}/link`),
  /** Nimmt eine hochgeladene, noch nicht gesendete Datei wieder weg. */
  deleteAttachment: (id: string) => request<void>("DELETE", `/api/v1/attachments/${encodeURIComponent(id)}`),
  /** Konten, die diesen Raum lesen dürfen (rechte Mitgliederliste); Besitzer zuerst. */
  members: (room: string) => request<{ members: Member[] }>("GET", `/api/v1/rooms/${encodeURIComponent(room)}/members`),
  addMember: (room: string, username: string) => request<void>("PUT", `/api/v1/rooms/${encodeURIComponent(room)}/members/${encodeURIComponent(username)}`),
  removeMember: (room: string, username: string) => request<void>("DELETE", `/api/v1/rooms/${encodeURIComponent(room)}/members/${encodeURIComponent(username)}`),
};

/** Verwaltungs-Schnittstelle (Admin-Konsole Stufe 1, schon im Server vorhanden): nur für Besitzer. */
export const adminApi = {
  users: () => request<{ users: AdminUser[] }>("GET", "/api/v1/admin/users"),
  unlock: (username: string) => request<void>("POST", `/api/v1/admin/users/${encodeURIComponent(username)}/unlock`),
  disable: (username: string) => request<void>("POST", `/api/v1/admin/users/${encodeURIComponent(username)}/disable`),
  enable: (username: string) => request<void>("POST", `/api/v1/admin/users/${encodeURIComponent(username)}/enable`),
  resetPassword: (username: string) => request<{ password: string }>("POST", `/api/v1/admin/users/${encodeURIComponent(username)}/reset-password`),
  sessions: (username: string) => request<{ sessions: AdminSessionInfo[] }>("GET", `/api/v1/admin/users/${encodeURIComponent(username)}/sessions`),
  endSessions: (username: string) => request<void>("DELETE", `/api/v1/admin/users/${encodeURIComponent(username)}/sessions`),
  status: () => request<AdminStatus>("GET", "/api/v1/admin/status"),
  /** Agenten S1 (Vertrag A4): alle Agenten des Servers mit ihrem Menschen, nur für Besitzer. */
  agents: () => request<{ agents: AdminAgent[] }>("GET", "/api/v1/admin/agents"),
  disableAgent: (id: number) => request<void>("POST", `/api/v1/admin/agents/${id}/disable`),
  enableAgent: (id: number) => request<void>("POST", `/api/v1/admin/agents/${id}/enable`),
};

/** Eigene Agenten verwalten (Vertrag A4/A5): nur für Menschen, nur die eigenen Agenten. */
export const agentsApi = {
  list: () => request<{ agents: Agent[] }>("GET", "/api/v1/agents"),
  /** Legt einen Agenten an: Konto heißt `<name>_von_<eigener Benutzername>` (name: 2–16 Zeichen
   * a-z/0-9/-, am Anfang ein Buchstabe). Fehler `invalid_input` (Feld `name`), `name_taken`,
   * `too_many_agents` (höchstens 10). */
  create: (name: string, display_name: string) => request<{ agent: Agent }>("POST", "/api/v1/agents", { name, display_name }),
  /** Löscht einen eigenen Agenten samt Schlüsseln; seine Nachrichten bleiben mit Namen stehen. */
  remove: (id: number) => request<void>("DELETE", `/api/v1/agents/${id}`),
  /** Legt einen Schlüssel an: `secret` (`ose_…`) steht nur in dieser Antwort, danach nie wieder.
   * `expiresInDays` 0 (oder weggelassen) = läuft nicht ab. `409 too_many_keys` (höchstens 5 aktive). */
  createKey: (agentId: number, label: string, expiresInDays?: number) =>
    request<{ key: AgentKey; secret: string }>("POST", `/api/v1/agents/${agentId}/keys`, { label, expires_in_days: expiresInDays ?? 0 }),
  revokeKey: (agentId: number, keyId: number) => request<void>("DELETE", `/api/v1/agents/${agentId}/keys/${keyId}`),
};
