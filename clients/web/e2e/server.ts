import { appendFileSync } from "node:fs";
import { execFileSync, spawn, type ChildProcess } from "node:child_process";
import { mkdtempSync, writeFileSync, readFileSync, existsSync } from "node:fs";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

export interface Running {
  baseURL: string;
  ownerLink: string;
  pid: number;
  stateFile: string;
  schema: string;
  dataDir: string;
  serverName: string;
}

const root = resolve(dirname(fileURLToPath(import.meta.url)), "../../..");
const bin = join(root, "bin/speakeasyd");
export const stateFile = join(tmpdir(), "speakeasy-e2e-state.json");

/** Liefert `n` VERSCHIEDENE freie Ports. Alle Probe-Sockets bleiben offen, bis jeder einen Port hat — sonst
 * kann der Kern denselben gerade freigegebenen Port zweimal vergeben (Fund: HTTP und Medienserver bekamen
 * dieselbe Nummer, „address already in use“, ganze CI-Läufe rot). Prüft TCP auf allen Adressen, weil der
 * Medienserver auf `:port` lauscht, nicht nur auf 127.0.0.1. */
export async function freePorts(n: number): Promise<number[]> {
  const servers = Array.from({ length: n }, () => createServer());
  try {
    return await Promise.all(
      servers.map(
        (s) =>
          new Promise<number>((res, rej) => {
            s.on("error", rej);
            s.listen(0, () => res((s.address() as { port: number }).port));
          }),
      ),
    );
  } finally {
    await Promise.all(servers.map((s) => new Promise<void>((r) => (s.listening ? s.close(() => r()) : r()))));
  }
}

function run(env: NodeJS.ProcessEnv, args: string[]): string {
  return execFileSync(bin, args, { env, encoding: "utf8" });
}

export async function start(): Promise<Running> {
  if (!existsSync(bin)) throw new Error(`${bin} fehlt: erst \`make build\` ausführen`);
  const dbBase = process.env.SPEAKEASY_TEST_DATABASE_URL;
  if (!dbBase) throw new Error("SPEAKEASY_TEST_DATABASE_URL ist nicht gesetzt (make e2e startet die Testdatenbank)");
  const schema = "e2e_" + Math.random().toString(16).slice(2, 10);
  // eigenes Schema, damit der Lauf nichts anderes berührt
  execFileSync("psql", [dbBase, "-v", "ON_ERROR_STOP=1", "-qc", `CREATE SCHEMA ${schema}`]);
  // Die Adresse der privaten Testdatenbank hat keinen Host (nur einen Socket-Pfad im Anfrageteil), den
  // die URL-Klasse nicht annimmt; deshalb wird der Suchpfad als Text angehängt.
  const dbURL = dbBase + (dbBase.includes("?") ? "&" : "?") + "search_path=" + schema;

  const [port, mediaPort] = await freePorts(2);
  const baseURL = `http://127.0.0.1:${port}`;
  const dir = mkdtempSync(join(tmpdir(), "speakeasy-e2e-"));
  const env: NodeJS.ProcessEnv = {
    PATH: process.env.PATH,
    SPEAKEASY_SERVER_NAME: "e2e.example.org",
    SPEAKEASY_PUBLIC_BASE_URL: baseURL,
    SPEAKEASY_ALLOW_INSECURE_HTTP: "true",
    SPEAKEASY_DATA_DIR: dir,
    SPEAKEASY_DATABASE_URL: dbURL,
    SPEAKEASY_LISTEN: `127.0.0.1:${port}`,
    // Medienserver für Anrufe (ADR 0010): eigener freier Port, Loopback erlaubt (nur für diesen Test).
    SPEAKEASY_MEDIA_PORT: String(mediaPort),
    SPEAKEASY_MEDIA_ALLOW_LOOPBACK: "true",
    // Drosselung je Konto (Prüfbericht M1): Einzelne Tests senden absichtlich viele Nachrichten in Folge (z. B. 60 zum
    // Nachladen älterer Seiten). Sie prüfen den Verlauf, nicht die Drosselung; die prüfen die Go-Tests. Darum großer Puffer.
    SPEAKEASY_RATE_MESSAGES_BURST: "500",
    SPEAKEASY_RATE_UPLOADS_BURST: "100",
  };
  const ownerLink = run(env, ["invite", "-role", "owner", "-uses", "1", "-note", "e2e"]).split("\n").find((l) => l.includes("/#/einladung/"))!.trim();
  const child: ChildProcess = spawn(bin, [], { env, stdio: ["ignore", "ignore", "pipe"], detached: false });
  let log = "";
  child.stderr?.on("data", (d) => { log += d; if (process.env.E2E_SERVER_LOG) appendFileSync(process.env.E2E_SERVER_LOG, d); });
  for (let i = 0; i < 100; i++) {
    try {
      const r = await fetch(`${baseURL}/healthz`);
      if (r.ok) break;
    } catch {
      /* noch nicht bereit */
    }
    if (child.exitCode !== null) throw new Error(`Server beendet: ${log}`);
    await new Promise((r) => setTimeout(r, 100));
  }
  const state: Running = { baseURL, ownerLink, pid: child.pid!, stateFile, schema, dataDir: dir, serverName: "e2e.example.org" };
  writeFileSync(stateFile, JSON.stringify(state));
  return state;
}

export function stop(): void {
  if (!existsSync(stateFile)) return;
  const s = JSON.parse(readFileSync(stateFile, "utf8")) as Running;
  try {
    process.kill(s.pid, "SIGTERM");
  } catch {
    /* schon beendet */
  }
  const dbBase = process.env.SPEAKEASY_TEST_DATABASE_URL;
  if (dbBase) {
    try {
      execFileSync("psql", [dbBase, "-qc", `DROP SCHEMA IF EXISTS ${s.schema} CASCADE`]);
    } catch {
      /* Aufräumen ist best effort */
    }
  }
}

/** Erstellt mit dem Server-Befehl eine neue Einladung (wie ein Betreiber) und liefert den Link. */
export function newInvite(role: "owner" | "member", uses = 1): string {
  const s = state();
  const dbBase = process.env.SPEAKEASY_TEST_DATABASE_URL;
  if (!dbBase) throw new Error("SPEAKEASY_TEST_DATABASE_URL ist nicht gesetzt");
  const env: NodeJS.ProcessEnv = {
    PATH: process.env.PATH,
    SPEAKEASY_SERVER_NAME: s.serverName,
    SPEAKEASY_PUBLIC_BASE_URL: s.baseURL,
    SPEAKEASY_ALLOW_INSECURE_HTTP: "true",
    SPEAKEASY_DATA_DIR: s.dataDir,
    SPEAKEASY_DATABASE_URL: dbBase + (dbBase.includes("?") ? "&" : "?") + "search_path=" + s.schema,
  };
  const out = run(env, ["invite", "-role", role, "-uses", String(uses), "-note", "e2e"]);
  return out.split("\n").find((l) => l.includes("/#/einladung/"))!.trim();
}

/** Hebt die Anmeldesperre nach Fehlversuchen für diesen Testserver auf. konten.spec.ts erzeugt absichtlich
 * zehn Fehlversuche von 127.0.0.1 und sperrt damit das Anmeldeformular für alle später laufenden Specs
 * (die Sperre gilt je Adresse). Wer danach noch über das Formular anmelden muss, ruft das vorher auf. */
export function clearLoginThrottle(): void {
  const dbBase = process.env.SPEAKEASY_TEST_DATABASE_URL;
  if (!dbBase) throw new Error("SPEAKEASY_TEST_DATABASE_URL ist nicht gesetzt");
  execFileSync("psql", [dbBase, "-v", "ON_ERROR_STOP=1", "-qc", `DELETE FROM ${state().schema}.login_failures`]);
}

export function state(): Running {
  return JSON.parse(readFileSync(stateFile, "utf8")) as Running;
}

/** Zieht einen Textdump des aktuellen Testschemas über `pg_dump` (Vertrag M2 S2 Abschnitt 7: "Dump der
 * Testdatenbank … automatisiert pg_dump + grep, wie S1 beim privaten Schlüssel"; gleiches Muster wie der
 * Go-Test `TestMLSPlaintextNotInDatabaseDump`, internal/httpapi/mls_test.go `pgDump`). `SPEAKEASY_TEST_
 * DATABASE_URL` ist entweder ein Unix-Socket (devdb.sh: `postgres://user@/db?host=/pfad/sock`, kein
 * Passwort nötig) oder eine TCP-Adresse mit Benutzer und Passwort (so in der CI) —
 * beide Formen werden unterstützt, `PGPASSWORD` wird nur gesetzt, wenn ein Passwort in der URL steht.
 */
export function pgDump(): string {
  const dbBase = process.env.SPEAKEASY_TEST_DATABASE_URL;
  if (!dbBase) throw new Error("SPEAKEASY_TEST_DATABASE_URL ist nicht gesetzt");
  const m = dbBase.match(/^postgres:\/\/([^:@]+)(?::([^@]*))?@([^/]*)\/([^?]+)(?:\?(.*))?$/);
  if (!m) throw new Error("SPEAKEASY_TEST_DATABASE_URL nicht erkannt: " + dbBase);
  const [, user, pass, hostport, db, query] = m as unknown as [string, string, string | undefined, string, string, string | undefined];
  const params = new URLSearchParams(query ?? "");
  const socketHost = params.get("host");
  const host = socketHost ?? hostport.split(":")[0]!;
  const port = socketHost ? null : Number(hostport.split(":")[1] ?? "5432");
  const schema = state().schema;
  const args = ["-h", host, "-U", user, "-d", db, "-n", schema, "--data-only"];
  if (port !== null) args.push("-p", String(port));
  const env: NodeJS.ProcessEnv = { ...process.env };
  if (pass) env.PGPASSWORD = pass;
  // maxBuffer: Der Dump eines Schemas wächst über die ganze Suite (alle Specs teilen es) über die 1 MB
  // Standardpuffer von execFileSync — dann meldet Node ENOBUFS (CI-Fund nach 59 Specs). 256 MB reichen weit.
  return execFileSync("pg_dump", args, { env, encoding: "utf8", maxBuffer: 256 * 1024 * 1024 });
}
