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
const bin = join(root, "bin/shipitd");
export const stateFile = join(tmpdir(), "shipit-e2e-state.json");

function freePort(): Promise<number> {
  return new Promise((res, rej) => {
    const s = createServer();
    s.listen(0, "127.0.0.1", () => {
      const p = (s.address() as { port: number }).port;
      s.close(() => res(p));
    });
    s.on("error", rej);
  });
}

function run(env: NodeJS.ProcessEnv, args: string[]): string {
  return execFileSync(bin, args, { env, encoding: "utf8" });
}

export async function start(): Promise<Running> {
  if (!existsSync(bin)) throw new Error(`${bin} fehlt: erst \`make build\` ausführen`);
  const dbBase = process.env.SHIPIT_TEST_DATABASE_URL;
  if (!dbBase) throw new Error("SHIPIT_TEST_DATABASE_URL ist nicht gesetzt (make e2e startet die Testdatenbank)");
  const schema = "e2e_" + Math.random().toString(16).slice(2, 10);
  // eigenes Schema, damit der Lauf nichts anderes berührt
  execFileSync("psql", [dbBase, "-v", "ON_ERROR_STOP=1", "-qc", `CREATE SCHEMA ${schema}`]);
  // Die Adresse der privaten Testdatenbank hat keinen Host (nur einen Socket-Pfad im Anfrageteil), den
  // die URL-Klasse nicht annimmt; deshalb wird der Suchpfad als Text angehängt.
  const dbURL = dbBase + (dbBase.includes("?") ? "&" : "?") + "search_path=" + schema;

  const port = await freePort();
  const baseURL = `http://127.0.0.1:${port}`;
  const dir = mkdtempSync(join(tmpdir(), "shipit-e2e-"));
  const env: NodeJS.ProcessEnv = {
    PATH: process.env.PATH,
    SHIPIT_SERVER_NAME: "e2e.example.org",
    SHIPIT_PUBLIC_BASE_URL: baseURL,
    SHIPIT_ALLOW_INSECURE_HTTP: "true",
    SHIPIT_DATA_DIR: dir,
    SHIPIT_DATABASE_URL: dbURL,
    SHIPIT_LISTEN: `127.0.0.1:${port}`,
    // Medienserver für Anrufe (ADR 0010): eigener freier Port, Loopback erlaubt (nur für diesen Test).
    SHIPIT_MEDIA_PORT: String(await freePort()),
    SHIPIT_MEDIA_ALLOW_LOOPBACK: "true",
    // Drosselung je Konto (Prüfbericht M1): Einzelne Tests senden absichtlich viele Nachrichten in Folge (z. B. 60 zum
    // Nachladen älterer Seiten). Sie prüfen den Verlauf, nicht die Drosselung; die prüfen die Go-Tests. Darum großer Puffer.
    SHIPIT_RATE_MESSAGES_BURST: "500",
    SHIPIT_RATE_UPLOADS_BURST: "100",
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
  const dbBase = process.env.SHIPIT_TEST_DATABASE_URL;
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
  const dbBase = process.env.SHIPIT_TEST_DATABASE_URL;
  if (!dbBase) throw new Error("SHIPIT_TEST_DATABASE_URL ist nicht gesetzt");
  const env: NodeJS.ProcessEnv = {
    PATH: process.env.PATH,
    SHIPIT_SERVER_NAME: s.serverName,
    SHIPIT_PUBLIC_BASE_URL: s.baseURL,
    SHIPIT_ALLOW_INSECURE_HTTP: "true",
    SHIPIT_DATA_DIR: s.dataDir,
    SHIPIT_DATABASE_URL: dbBase + (dbBase.includes("?") ? "&" : "?") + "search_path=" + s.schema,
  };
  const out = run(env, ["invite", "-role", role, "-uses", String(uses), "-note", "e2e"]);
  return out.split("\n").find((l) => l.includes("/#/einladung/"))!.trim();
}

export function state(): Running {
  return JSON.parse(readFileSync(stateFile, "utf8")) as Running;
}
