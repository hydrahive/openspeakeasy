// Einrichtungsassistent (ADR 0011, Scheibe 2, Paket 2/3): spricht mit der Server-Schnittstelle unter
// /api/v1/setup/… (internal/setup). Läuft NUR, solange der Server noch keine Konfiguration hat (sonst
// liefert jede Setup-Route 404, und normale Routen 503 setup_required — siehe App.tsx).
import { useState } from "react";
import { setupApi } from "../api";
import { Button, ErrorBox, errorText, Field, Form } from "../components/ui";
import {
  buildFinishInput,
  canAdvance,
  initialSetupData,
  reachabilityProblem,
  serverDoesTLS,
  nextStep,
  passwordMismatch,
  prevStep,
  usernamePreview,
  type SetupData,
  type SetupStep,
  type TLSChoice,
  TLS_CHOICES,
  loginURL,
} from "../setup";

/** Pollt /healthz, bis der Server im Normalbetrieb antwortet (oder das Zeitlimit erreicht ist), dann
 * navigiert sie zur Anmeldung. Eigene Funktion, damit sie sich unabhängig von der Komponente aufrufen
 * lässt (keine zusätzliche Abhängigkeit zu Testzwecken nötig: der Browser-e2e-Test wartet einfach ab). */
async function waitForNormalOperation(onReady: () => void, maxWaitMs = 20_000, intervalMs = 400): Promise<void> {
  const deadline = Date.now() + maxWaitMs;
  while (Date.now() < deadline) {
    try {
      const r = await fetch("/healthz", { cache: "no-store" });
      // Nur {"status":"ok"} zählt: Der Einrichtungsmodus antwortet mit 503 {"status":"setup"}.
      if (r.ok && (await r.json().catch(() => null))?.status === "ok") {
        onReady();
        return;
      }
    } catch {
      /* Server wechselt gerade den Modus, kurz weiter warten */
    }
    await new Promise((res) => setTimeout(res, intervalMs));
  }
}

export function Setup() {
  const [step, setStep] = useState<SetupStep>("code");
  const [data, setData] = useState<SetupData>(initialSetupData);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [configPath, setConfigPath] = useState<string | null>(null);
  const [checkingDB, setCheckingDB] = useState(false);
  const [dbCheckResult, setDbCheckResult] = useState<{ ok: boolean; text: string } | null>(null);
  const [waiting, setWaiting] = useState(false);
  const [ready, setReady] = useState(false);

  function set<K extends keyof SetupData>(key: K, value: SetupData[K]) {
    setData((d) => ({ ...d, [key]: value }));
  }

  async function submitCode() {
    setBusy(true);
    setError(null);
    try {
      await setupApi.checkCode(data.code.trim());
      setStep(nextStep("code"));
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }

  async function submitServerName() {
    setBusy(true);
    setError(null);
    try {
      const r = await setupApi.checkServername(data.code.trim(), data.serverName.trim());
      if (!r.ok) {
        setError(r.error ?? "Servername ungültig.");
        return;
      }
      setStep(nextStep("servername"));
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }

  async function testDatabaseConnection() {
    setCheckingDB(true);
    setDbCheckResult(null);
    try {
      const r = await setupApi.testDatabase(data.code.trim(), data.databaseURL.trim());
      setDbCheckResult(r.ok ? { ok: true, text: "Verbindung erfolgreich." } : { ok: false, text: r.error ?? "Verbindung fehlgeschlagen." });
    } catch (e) {
      setDbCheckResult({ ok: false, text: errorText(e) });
    } finally {
      setCheckingDB(false);
    }
  }

  async function submitFinish() {
    setBusy(true);
    setError(null);
    try {
      const r = await setupApi.finish(data.code.trim(), buildFinishInput(data));
      setConfigPath(r.config_path);
      setStep("done");
      setWaiting(true);
      if (serverDoesTLS(data.tls)) {
        // Der Normalbetrieb spricht https, diese Seite ist über http geladen: /healthz ist von hier aus nicht
        // mehr prüfbar (anderes Schema, beim selbst erzeugten Zertifikat zudem eine unbekannte Stelle). Kurz
        // warten, bis der Wechsel durch ist, dann den Weg zur https-Adresse zeigen.
        setTimeout(() => {
          setWaiting(false);
          setReady(true);
        }, 3000);
      } else {
        void waitForNormalOperation(() => {
          setWaiting(false);
          setReady(true);
        });
      }
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="card setup-card" aria-label="Einrichtungsassistent">
      <SetupProgress step={step} />
      {step === "code" && <StepCode data={data} set={set} busy={busy} error={error} onSubmit={submitCode} />}
      {step === "servername" && <StepServerName data={data} set={set} busy={busy} error={error} onBack={() => setStep(prevStep("servername"))} onSubmit={submitServerName} />}
      {step === "reachability" && (
        <StepReachability
          data={data}
          set={set}
          onBack={() => setStep(prevStep("reachability"))}
          onNext={() => setStep(nextStep("reachability"))}
        />
      )}
      {step === "database" && (
        <StepDatabase
          data={data}
          set={set}
          checking={checkingDB}
          result={dbCheckResult}
          onTest={() => void testDatabaseConnection()}
          onBack={() => setStep(prevStep("database"))}
          onNext={() => setStep(nextStep("database"))}
        />
      )}
      {step === "owner" && <StepOwner data={data} set={set} onBack={() => setStep(prevStep("owner"))} onNext={() => setStep(nextStep("owner"))} />}
      {step === "summary" && <StepSummary data={data} busy={busy} error={error} onBack={() => setStep(prevStep("summary"))} onSubmit={submitFinish} />}
      {step === "done" && <StepDone data={data} configPath={configPath} waiting={waiting} ready={ready} />}
    </section>
  );
}

const STEP_LABELS: Record<SetupStep, string> = {
  code: "Code",
  servername: "Servername",
  reachability: "Erreichbarkeit",
  database: "Datenbank",
  owner: "Besitzer",
  summary: "Zusammenfassung",
  done: "Fertig",
};

function SetupProgress({ step }: { step: SetupStep }) {
  const order: SetupStep[] = ["code", "servername", "reachability", "database", "owner", "summary", "done"];
  const i = order.indexOf(step);
  return (
    <nav aria-label="Fortschritt der Einrichtung" className="setup-progress">
      <ol>
        {order.map((s, idx) => (
          <li key={s} aria-current={s === step ? "step" : undefined} className={idx <= i ? "done" : ""}>
            {STEP_LABELS[s]}
          </li>
        ))}
      </ol>
    </nav>
  );
}

function StepCode({ data, set, busy, error, onSubmit }: { data: SetupData; set: <K extends keyof SetupData>(k: K, v: SetupData[K]) => void; busy: boolean; error: string | null; onSubmit: () => void }) {
  return (
    <>
      <h1>Server einrichten</h1>
      <p className="lead">Gib den Einrichtungscode ein, der im Server-Protokoll steht (Zeile „Einrichtungscode: …“).</p>
      <Form label="Code prüfen" onSubmit={onSubmit}>
        <Field name="setup_code" label="Einrichtungscode" value={data.code} onChange={(v) => set("code", v)} autoComplete="off" />
        <ErrorBox error={error} />
        <div className="row end">
          <Button type="submit" kind="primary" busy={busy} disabled={!canAdvance("code", data)}>
            Weiter
          </Button>
        </div>
      </Form>
    </>
  );
}

function StepServerName({
  data,
  set,
  busy,
  error,
  onBack,
  onSubmit,
}: {
  data: SetupData;
  set: <K extends keyof SetupData>(k: K, v: SetupData[K]) => void;
  busy: boolean;
  error: string | null;
  onBack: () => void;
  onSubmit: () => void;
}) {
  return (
    <>
      <h1>Servername</h1>
      <p className="lead">
        Der Servername steht später in jeder Kennung (<code>{usernamePreview("name", data.serverName)}</code>) und lässt sich danach{" "}
        <strong>nicht mehr ändern</strong>.
      </p>
      <Form label="Servername prüfen" onSubmit={onSubmit}>
        <Field name="server_name" label="Servername" value={data.serverName} onChange={(v) => set("serverName", v)} autoComplete="off" hint="Zum Beispiel chat.example.org oder ein Name im Heimnetz." />
        <ErrorBox error={error} />
        <div className="row end">
          <Button onClick={onBack}>Zurück</Button>
          <Button type="submit" kind="primary" busy={busy} disabled={!canAdvance("servername", data)}>
            Weiter
          </Button>
        </div>
      </Form>
    </>
  );
}

const TLS_LABEL: Record<TLSChoice, string> = {
  off: "Kein TLS (nur http, z. B. hinter einem Proxy oder zum Ausprobieren)",
  proxy: "TLS endet an einem vorgeschalteten Proxy",
  self: "Selbst erzeugtes Zertifikat (Heimnetz ohne Domain)",
  acme: "Automatisches Zertifikat für eine eigene Domain",
};

const TLS_HINT: Record<TLSChoice, string> = {
  off: "Der Server spricht nur http. Anmelden geht dann nur über einen Proxy mit https oder mit ausdrücklicher Freigabe für unsichere Verbindungen.",
  proxy: "Ein Proxy wie Caddy macht https und leitet an diesen Server weiter.",
  self: "Der Server macht https selbst mit einer eigenen Zertifizierungsstelle. Der Browser warnt einmal; nach dem Bestätigen (oder dem Import von ca.crt) funktionieren Anmeldung und Mikrofon.",
  acme: "Der Server holt sich selbst ein öffentliches Zertifikat. Die Domain muss auf diesen Server zeigen und von außen über Port 443 (oder 80) erreichbar sein.",
};

function StepReachability({
  data,
  set,
  onBack,
  onNext,
}: {
  data: SetupData;
  set: <K extends keyof SetupData>(k: K, v: SetupData[K]) => void;
  onBack: () => void;
  onNext: () => void;
}) {
  return (
    <>
      <h1>Erreichbarkeit</h1>
      <p className="lead">Leer lassen bedeutet Heimnetz oder Host-Modus: Der Server kennt dann keine feste öffentliche Adresse.</p>
      <Form label="Erreichbarkeit" onSubmit={onNext}>
        <Field
          name="public_base_url"
          label="Öffentliche Adresse (optional)"
          value={data.publicBaseURL}
          onChange={(v) => set("publicBaseURL", v)}
          required={false}
          autoComplete="off"
          hint="Zum Beispiel https://chat.example.org. Leer lassen, wenn es keine gibt."
        />
        <fieldset className="tls-choice">
          <legend>TLS (Verschlüsselung der Verbindung)</legend>
          {TLS_CHOICES.map((choice) => (
            <label key={choice} className="tls-option">
              <input type="radio" name="tls" value={choice} checked={data.tls === choice} onChange={() => set("tls", choice)} />
              <span>
                {TLS_LABEL[choice]}
                {data.tls === choice && <span className="hint tls-hint">{TLS_HINT[choice]}</span>}
              </span>
            </label>
          ))}
        </fieldset>
        {reachabilityProblem(data) && (
          <p className="hint warn" role="note">
            {reachabilityProblem(data)}
          </p>
        )}
        <div className="row end">
          <Button onClick={onBack}>Zurück</Button>
          <Button type="submit" kind="primary" disabled={!canAdvance("reachability", data)}>
            Weiter
          </Button>
        </div>
      </Form>
    </>
  );
}

function StepDatabase({
  data,
  set,
  checking,
  result,
  onTest,
  onBack,
  onNext,
}: {
  data: SetupData;
  set: <K extends keyof SetupData>(k: K, v: SetupData[K]) => void;
  checking: boolean;
  result: { ok: boolean; text: string } | null;
  onTest: () => void;
  onBack: () => void;
  onNext: () => void;
}) {
  return (
    <>
      <h1>Datenverzeichnis und Datenbank</h1>
      <Form label="Datenverzeichnis und Datenbank" onSubmit={onNext}>
        <Field name="data_dir" label="Datenverzeichnis" value={data.dataDir} onChange={(v) => set("dataDir", v)} autoComplete="off" hint="Pfad auf diesem Rechner, in dem der Server Dateien ablegt (Anhänge, ggf. eigene Datenbank)." />
        <fieldset className="db-choice">
          <legend>Datenbank</legend>
          <label className="db-option">
            <input type="radio" name="db" checked={data.managedDB} onChange={() => set("managedDB", true)} />
            <span>Eigene Datenbank (der Server betreibt PostgreSQL selbst)</span>
          </label>
          <label className="db-option">
            <input type="radio" name="db" checked={!data.managedDB} onChange={() => set("managedDB", false)} />
            <span>Vorhandenes PostgreSQL verwenden</span>
          </label>
        </fieldset>
        {!data.managedDB && (
          <>
            <Field name="database_url" label="Datenbankadresse" value={data.databaseURL} onChange={(v) => set("databaseURL", v)} autoComplete="off" hint="postgres://<benutzer>:<passwort>@<host>:<port>/<datenbank>" />
            <div className="row end">
              <Button onClick={onTest} busy={checking} disabled={data.databaseURL.trim() === ""}>
                Verbindung testen
              </Button>
            </div>
            {result && <p className={result.ok ? "ok-box" : "error-box"} role={result.ok ? "status" : "alert"}>{result.text}</p>}
          </>
        )}
        <div className="row end">
          <Button onClick={onBack}>Zurück</Button>
          <Button type="submit" kind="primary" disabled={!canAdvance("database", data)}>
            Weiter
          </Button>
        </div>
      </Form>
    </>
  );
}

function StepOwner({
  data,
  set,
  onBack,
  onNext,
}: {
  data: SetupData;
  set: <K extends keyof SetupData>(k: K, v: SetupData[K]) => void;
  onBack: () => void;
  onNext: () => void;
}) {
  const mismatch = passwordMismatch(data);
  return (
    <>
      <h1>Erster Besitzer</h1>
      <p className="lead">
        Deine Kennung wird <code>{usernamePreview(data.ownerUsername, data.serverName)}</code>.
      </p>
      <Form label="Ersten Besitzer anlegen" onSubmit={onNext}>
        <Field name="owner_username" label="Benutzername" value={data.ownerUsername} onChange={(v) => set("ownerUsername", v)} autoComplete="username" />
        <Field name="owner_display_name" label="Anzeigename" value={data.ownerDisplayName} onChange={(v) => set("ownerDisplayName", v)} autoComplete="nickname" />
        <Field
          name="owner_password"
          label="Passwort"
          type="password"
          value={data.ownerPassword}
          onChange={(v) => set("ownerPassword", v)}
          autoComplete="new-password"
          hint="Mindestens 10 Zeichen. Ein langer Satz ist besser als ein kurzes Passwort mit Sonderzeichen."
        />
        <Field name="owner_password_repeat" label="Passwort wiederholen" type="password" value={data.ownerPasswordRepeat} onChange={(v) => set("ownerPasswordRepeat", v)} autoComplete="new-password" error={data.ownerPasswordRepeat ? (mismatch ?? undefined) : undefined} />
        <div className="row end">
          <Button onClick={onBack}>Zurück</Button>
          <Button type="submit" kind="primary" disabled={!canAdvance("owner", data)}>
            Weiter
          </Button>
        </div>
      </Form>
    </>
  );
}

function StepSummary({ data, busy, error, onBack, onSubmit }: { data: SetupData; busy: boolean; error: string | null; onBack: () => void; onSubmit: () => void }) {
  return (
    <>
      <h1>Zusammenfassung</h1>
      <dl className="setup-summary">
        <dt>Servername</dt>
        <dd>{data.serverName}</dd>
        <dt>Öffentliche Adresse</dt>
        <dd>{data.publicBaseURL || "– (Heimnetz/Host-Modus)"}</dd>
        <dt>TLS</dt>
        <dd>{TLS_LABEL[data.tls]}</dd>
        <dt>Datenverzeichnis</dt>
        <dd>{data.dataDir}</dd>
        <dt>Datenbank</dt>
        <dd>{data.managedDB ? "Eigene Datenbank (der Server betreibt PostgreSQL selbst)" : data.databaseURL}</dd>
        <dt>Erster Besitzer</dt>
        <dd>
          {usernamePreview(data.ownerUsername, data.serverName)} ({data.ownerDisplayName})
        </dd>
      </dl>
      <ErrorBox error={error} />
      <div className="row end">
        <Button onClick={onBack}>Zurück</Button>
        <Button kind="primary" busy={busy} onClick={onSubmit}>
          Einrichtung abschließen
        </Button>
      </div>
    </>
  );
}

function StepDone({ data, configPath, waiting, ready }: { data: SetupData; configPath: string | null; waiting: boolean; ready: boolean }) {
  const target = data.publicBaseURL || window.location.origin;
  return (
    <>
      <h1>Einrichtung abgeschlossen</h1>
      {configPath && (
        <p>
          Konfigurationsdatei geschrieben: <code>{configPath}</code>
        </p>
      )}
      <p className="hint">Der Server wechselt jetzt in den Normalbetrieb. Das kann einige Sekunden dauern.</p>
      {waiting && (
        <p role="status">
          <Button busy>Warte auf den Server …</Button>
        </p>
      )}
      {ready && (
        <>
          {serverDoesTLS(data.tls) ? (
            <p className="ok-box" role="status">
              Die Einrichtung ist gespeichert. Der Server ist gleich unter <strong>{loginURL(data).replace("/#/anmelden", "")}</strong> erreichbar.
            </p>
          ) : (
            <p className="ok-box" role="status">
              Der Server läuft. {data.publicBaseURL ? <>Erreichbar unter <strong>{target}</strong>.</> : <>Erreichbar über diese Adresse.</>}
            </p>
          )}
          {serverDoesTLS(data.tls) ? (
            <p className="hint">
              Der Server spricht jetzt <strong>https</strong>
              {data.tls === "self" && <> mit einer eigenen Zertifizierungsstelle. Der Browser warnt einmal; den Fingerabdruck zum Vergleich nennt das Server-Protokoll</>}
              {data.tls === "acme" && <>. Das Zertifikat wird beim ersten Aufruf der Domain beantragt; das kann einige Sekunden dauern</>}. Die
              Anmeldung geht über die https-Adresse.
            </p>
          ) : (
            <p className="hint">
              Die Anmeldung braucht eine sichere Verbindung (https), zum Beispiel über einen vorgeschalteten Proxy — außer der Server wurde ausdrücklich für
              unsichere Verbindungen freigegeben. Diese Seite weiß nicht sicher, ob das hier zutrifft.
            </p>
          )}
          <div className="row end">
            <a className="btn primary" href={loginURL(data)}>
              Zur Anmeldung
            </a>
          </div>
        </>
      )}
    </>
  );
}
