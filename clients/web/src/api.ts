// Zugriff auf die Server-Schnittstelle (Handbuch: Server → Schnittstellen).
// Alle Adressen sind relativ: Der Client kennt keinen Server außer dem, von dem er geladen wurde.

export interface User {
  id: string; // @name:servername
  username: string;
  display_name: string;
  role: "owner" | "member";
}

export interface SessionInfo {
  id: number;
  device_name: string;
  user_agent: string;
  created_at: string;
  last_seen_at: string;
  current: boolean;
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
}

export interface RoomInfo {
  room_id: string;
  name: string;
  visibility: "community" | "private";
  /** "dm": Direktnachricht mit genau zwei Konten; `peer` ist dann das andere Konto. */
  kind: "room" | "dm";
  peer?: Peer;
  created_at: number;
  last_seq: number;
  member: boolean;
  /** Stand beim Laden; danach hält der Echtzeit-Kanal die Zahlen aktuell (unread.ts). */
  unread: number;
  mentions: number;
  /** Fertige Antworten des Servers (rights.Can); der Client rechnet nie selbst. */
  capabilities: { "room.read": boolean; "room.send": boolean; "room.manage": boolean };
}

export interface ServerConfig {
  server_name: string;
  public_base_url: string;
  api_version: string;
  server_version: string;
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

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  let res: Response;
  try {
    res = await fetch(path, {
      method,
      credentials: "same-origin",
      headers: body === undefined ? undefined : { "Content-Type": "application/json" },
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
  changePassword: (current_password: string, new_password: string) =>
    request<void>("POST", "/api/v1/password", { current_password, new_password }),
  invites: () => request<{ invites: Invite[] }>("GET", "/api/v1/invites"),
  createInvite: (p: { role: string; max_uses: number; days: number; note: string }) =>
    request<{ invite: Invite; link: string }>("POST", "/api/v1/invites", p),
  revokeInvite: (id: number) => request<void>("DELETE", `/api/v1/invites/${id}`),
  rooms: () => request<{ rooms: RoomInfo[] }>("GET", "/api/v1/rooms"),
  createRoom: (name: string, visibility: string) => request<{ room: RoomInfo }>("POST", "/api/v1/rooms", { name, visibility }),
  /** Die jüngsten Ereignisse (before = 0) oder die davor. Aufsteigend sortiert. */
  eventsBefore: (room: string, before: number, limit = 50) =>
    request<{ events: WireEvent[]; last_seq: number }>("GET", `/api/v1/rooms/${encodeURIComponent(room)}/events?before=${before}&limit=${limit}`),
  /** Sucht Konten (Anfang des Benutzernamens oder Teil des Anzeigenamens). Mit room nur solche, die den Raum lesen dürfen. */
  users: (q: string, room?: string) =>
    request<{ users: Peer[] }>("GET", `/api/v1/users?q=${encodeURIComponent(q)}` + (room ? `&room=${encodeURIComponent(room)}` : "")),
  /** Öffnet die Direktnachricht mit einem Konto (legt sie beim ersten Mal an). */
  openDM: (username: string) => request<{ room: RoomInfo }>("PUT", `/api/v1/dm/${encodeURIComponent(username)}`),
  /** Setzt die Lesemarke; sie steigt nur. */
  markRead: (room: string, seq: number) => request<{ seq: number }>("PUT", `/api/v1/rooms/${encodeURIComponent(room)}/read`, { seq }),
  addMember: (room: string, username: string) => request<void>("PUT", `/api/v1/rooms/${encodeURIComponent(room)}/members/${encodeURIComponent(username)}`),
  removeMember: (room: string, username: string) => request<void>("DELETE", `/api/v1/rooms/${encodeURIComponent(room)}/members/${encodeURIComponent(username)}`),
};
