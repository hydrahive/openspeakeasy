// Reine Schrittlogik des Einrichtungsassistenten (ADR 0011, Scheibe 2): keine DOM- oder
// Netzwerkzugriffe, damit sich der Ablauf ohne Browser und ohne laufenden Server testen lässt. Die Seite
// (pages/Setup.tsx) hält nur den React-Zustand und ruft diese Funktionen auf; die eigentlichen
// HTTP-Aufrufe stehen in api.ts (setupApi).
import type { SetupFinishInput } from "./api";

export type TLSChoice = "off" | "proxy" | "self" | "acme";

/** TLS-Wahlmöglichkeiten im Server (setup.finishInput.TLS, ADR 0011 Scheibe 3): alle vier sind gebaut. */
export const TLS_CHOICES: readonly TLSChoice[] = ["off", "proxy", "self", "acme"];

/** Prüft die Kombination aus öffentlicher Adresse und TLS-Wahl wie der Server (config.Load):
 * acme braucht eine https-Adresse mit einem Hostnamen (keine IP, kein localhost). null = in Ordnung. */
export function reachabilityProblem(data: Pick<SetupData, "publicBaseURL" | "tls">): string | null {
  if (data.tls !== "acme") return null;
  const raw = data.publicBaseURL.trim();
  if (!raw) return "Für ein automatisches Zertifikat braucht es eine öffentliche Adresse (https://<deine-domain>).";
  let u: URL;
  try {
    u = new URL(raw);
  } catch {
    return "Die öffentliche Adresse ist keine gültige Adresse.";
  }
  if (u.protocol !== "https:") return "Für ein automatisches Zertifikat muss die öffentliche Adresse mit https:// beginnen.";
  const host = u.hostname.replace(/^\[|\]$/g, "");
  if (host === "localhost" || /^[0-9.]+$/.test(host) || host.includes(":")) {
    return "Ein automatisches Zertifikat gibt es nur für einen Domainnamen, nicht für eine IP-Adresse oder localhost.";
  }
  return null;
}

/** Ob die Seite nach dem Abschluss unter https erreichbar ist (der Server macht TLS selbst). */
export function serverDoesTLS(tls: TLSChoice): boolean {
  return tls === "self" || tls === "acme";
}

export const SETUP_STEPS = ["code", "servername", "reachability", "database", "owner", "summary", "done"] as const;
export type SetupStep = (typeof SETUP_STEPS)[number];

export function stepIndex(step: SetupStep): number {
  return SETUP_STEPS.indexOf(step);
}

export function nextStep(step: SetupStep): SetupStep {
  const i = stepIndex(step);
  return SETUP_STEPS[Math.min(i + 1, SETUP_STEPS.length - 1)]!;
}

export function prevStep(step: SetupStep): SetupStep {
  const i = stepIndex(step);
  return SETUP_STEPS[Math.max(i - 1, 0)]!;
}

/** Gesammelte Eingaben über alle Schritte hinweg. `code` ist der im ersten Schritt geprüfte
 * Einrichtungscode, der ab da bei jedem weiteren Aufruf im Kopf `X-Setup-Code` mitgeschickt wird. */
export interface SetupData {
  code: string;
  serverName: string;
  publicBaseURL: string;
  tls: TLSChoice;
  dataDir: string;
  /** true: eigene PostgreSQL-Instanz (Server startet sie selbst, databaseURL bleibt unbeachtet). */
  managedDB: boolean;
  databaseURL: string;
  ownerUsername: string;
  ownerDisplayName: string;
  ownerPassword: string;
  ownerPasswordRepeat: string;
}

export function initialSetupData(): SetupData {
  return {
    code: "",
    serverName: "",
    publicBaseURL: "",
    tls: "off",
    dataDir: "",
    managedDB: true,
    databaseURL: "",
    ownerUsername: "",
    ownerDisplayName: "",
    ownerPassword: "",
    ownerPasswordRepeat: "",
  };
}

/** Clientseitige Prüfung vor dem Absenden des Besitzer-Schritts (wie pages/Register.tsx): nur der
 * Passwortabgleich wird hier geprüft, alles andere (Länge, Benutzername, Anzeigename) prüft der Server
 * ohnehin mit denselben Regeln wie bei der Registrierung (internal/password, internal/accounts). */
export function passwordMismatch(data: SetupData): string | null {
  if (data.ownerPassword !== data.ownerPasswordRepeat) return "Die beiden Passwörter stimmen nicht überein.";
  return null;
}

/** Baut die Eingaben für den letzten Schritt (finish) aus dem gesammelten Zustand: Leerraum an Text-
 * feldern wird getrimmt, und die Datenbankadresse bleibt bei einer eigenen (verwalteten) Instanz leer,
 * auch wenn im Formular vorher schon etwas in dieses Feld eingetragen war (Umschalten zurück auf
 * "eigene Datenbank" darf keinen Rest einer fremden Adresse mitschicken). Eigene, von der Netzwerkschicht
 * getrennte Funktion, damit sich diese Normalisierung ohne Server testen lässt. */
export function buildFinishInput(data: SetupData): SetupFinishInput {
  return {
    server_name: data.serverName.trim(),
    public_base_url: data.publicBaseURL.trim(),
    tls: data.tls,
    data_dir: data.dataDir.trim(),
    managed_db: data.managedDB,
    database_url: data.managedDB ? "" : data.databaseURL.trim(),
    owner_username: data.ownerUsername.trim(),
    owner_display_name: data.ownerDisplayName.trim(),
    owner_password: data.ownerPassword,
  };
}

/** Vorschau der Kennung, wie sie im Hinweistext von Schritt 2 steht (@name:servername). */
export function usernamePreview(username: string, serverName: string): string {
  const u = username.trim().toLowerCase() || "name";
  const s = serverName.trim() || "servername";
  return `@${u}:${s}`;
}

/** Ob der "Weiter"-Knopf im jeweiligen Schritt aktiv sein darf (reine Formprüfung, keine Serverantwort
 * — die holt die Seite separat über setupApi und zeigt sie als Fehler). */
export function canAdvance(step: SetupStep, data: SetupData): boolean {
  switch (step) {
    case "code":
      return data.code.trim().length > 0;
    case "servername":
      return data.serverName.trim().length > 0;
    case "reachability":
      return reachabilityProblem(data) === null;
    case "database":
      return data.dataDir.trim().length > 0 && (data.managedDB || data.databaseURL.trim().length > 0);
    case "owner":
      return data.ownerUsername.trim().length > 0 && data.ownerDisplayName.trim().length > 0 && data.ownerPassword.length > 0 && passwordMismatch(data) === null;
    case "summary":
    case "done":
      return true;
  }
}

/** Ziel des Knopfs „Zur Anmeldung“: Macht der Server TLS selbst, liegt die Anmeldung unter https. Mit fester
 * öffentlicher Adresse dort, sonst unter derselben Adresse wie diese Seite, nur mit https. */
export function loginURL(data: Pick<SetupData, "publicBaseURL" | "tls">, loc: Pick<Location, "protocol" | "host"> = window.location): string {
  const base = data.publicBaseURL.trim().replace(/\/+$/, "");
  if (base) return base + "/#/anmelden";
  if (serverDoesTLS(data.tls)) return "https://" + loc.host + "/#/anmelden";
  return "/#/anmelden";
}
