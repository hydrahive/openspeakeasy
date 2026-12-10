// M2 Scheibe 5 Vertrag Abschnitt 9 ("Konto-Einstellungen → Sicherung"): Status, Wiederherstellungsschlüssel
// erzeugen/widerrufen. Reiner Typ-Import von `../e2e` (wie Password.tsx/Devices.tsx) — diese Datei lädt
// `./e2e` nie selbst als Wert, das macht ausschließlich `e2eDevice.ts` dynamisch.
//
// Sicherheitsreview Befund C3: Der Server verlangt jetzt `current_password` bei `PUT`/`DELETE …/wrap`
// (createRecoveryKey/deleteRecoveryKey) — diese Seite fragt es VOR beiden Aktionen in einem eigenen
// kleinen Dialog ab (PasswordPromptDialog), mit Feldfehler bei falschem Passwort.
import { useCallback, useEffect, useRef, useState } from "react";
import { api } from "../api";
import type { E2E } from "../e2e";
import { fetchRoomEventsForMigration } from "../e2eDevice";
import { Button, ErrorBox, errorText, Field, Form, formatTime } from "../components/ui";

/** Erkennt `WrongCurrentPasswordError` (M2 S5, `e2e/backup.ts`) NUR am `name`, ohne die Klasse selbst
 * als Wert zu importieren — ein Wert-Import aus `../e2e`/`../e2e/backup` würde (über `backup.ts` →
 * `group.ts`) `ts-mls` ins Startbundle ziehen (Bundle-Aufteilung, wie `components/Pairing.tsx`s
 * `isWrapStale` für `BackupWrapStaleError`). Diese Seite wird NICHT dynamisch nachgeladen. */
function isWrongPassword(e: unknown): boolean {
  return e instanceof Error && e.name === "WrongCurrentPasswordError";
}

/** `e2e` ist `null`, solange `init()` noch läuft/fehlgeschlagen ist (wie auf Devices.tsx/Password.tsx) —
 * dann zeigt diese Seite nur „Lade …“, statt mit einer nutzlosen Fehlermeldung aufzuwarten. */
export function BackupPage({ e2e }: { e2e: E2E | null }) {
  const [recovery, setRecovery] = useState<{ has: boolean; updatedAt?: string } | null>(null);
  const [error, setError] = useState<unknown>(null);
  // "create": Passwort abfragen, danach den Schlüssel erzeugen und zeigen (RecoveryKeyDialog).
  // "revoke": Passwort abfragen, danach direkt widerrufen (kein zweiter Dialog).
  const [passwordPromptFor, setPasswordPromptFor] = useState<"create" | "revoke" | null>(null);
  const [recoveryDialogPassword, setRecoveryDialogPassword] = useState<string | null>(null);

  // Sicherheitsreview Befund C7 ("Ehrlicher Sicherungsstatus"): die drei Zustände der Oberfläche.
  // `knownRoomIds` kommt aus api.rooms() (dieselbe mls_enabled-Filterung wie e2eDevice.ts), `status`
  // aus e2e.backupStatus(). `running` unterscheidet "wird eingerichtet" von "unvollständig" — dasselbe
  // pendingRoomIds-Ergebnis heißt "läuft gerade" (running=true, z. B. der Hintergrundlauf aus
  // e2eDevice.ts bei diesem oder einem früheren App-Start) oder "ist stehen geblieben" (running=false,
  // kein Lauf unterwegs, der Nutzer kann "Erneut versuchen" klicken).
  const [knownRoomIds, setKnownRoomIds] = useState<string[] | null>(null);
  const [status, setStatus] = useState<{ hasBackupKey: boolean; pendingRoomIds: string[]; lastDoneAt: number | undefined } | null>(null);
  const [running, setRunning] = useState(false);
  // StrictMode mountet Effekte doppelt; ein zweiter gleichzeitiger resumeBackup-Lauf wäre zwar harmlos
  // (idempotent), aber unnötige Arbeit — wie replenishing in e2eDevice.ts.
  const resuming = useRef(false);

  const load = useCallback(async () => {
    if (!e2e) return;
    try {
      const [rk, rooms] = await Promise.all([e2e.hasRecoveryKey(), api.rooms()]);
      setRecovery(rk);
      const mlsRoomIds = rooms.rooms.filter((r) => r.mls_enabled).map((r) => r.room_id);
      setKnownRoomIds(mlsRoomIds);
      setStatus(await e2e.backupStatus(mlsRoomIds));
    } catch (e) {
      setError(e);
    }
  }, [e2e]);
  useEffect(() => {
    void load();
  }, [load]);

  /** "Erneut versuchen" (Befund C7, dritter Zustand "Unvollständig … [Erneut versuchen]") — ruft
   * `resumeBackup` explizit mit den aktuell bekannten Räumen auf, kein Passwort nötig (der Schlüssel
   * liegt ja schon lokal). Derselbe Weg wie der stille Hintergrundlauf in e2eDevice.ts, hier nur vom
   * Nutzer selbst ausgelöst statt automatisch beim App-Start. */
  const retry = useCallback(async () => {
    if (!e2e || !knownRoomIds || resuming.current) return;
    resuming.current = true;
    setRunning(true);
    try {
      await e2e.resumeBackup(knownRoomIds, fetchRoomEventsForMigration);
    } catch (e) {
      setError(e);
    } finally {
      resuming.current = false;
      setRunning(false);
      await load();
    }
  }, [e2e, knownRoomIds, load]);

  // Räume, die nach dem letzten Nachladen dazugekommen sind (z. B. eine neue DM), sind „ausstehend“, ohne
  // dass ein Lauf sie holt. Beim Öffnen der Seite einmal still nachholen; das braucht kein Passwort (der
  // Schlüssel liegt lokal). Erst wenn das scheitert, zeigt die Seite „Unvollständig … Erneut versuchen“.
  const autoTried = useRef(false);
  useEffect(() => {
    if (autoTried.current || !status?.hasBackupKey || status.pendingRoomIds.length === 0) return;
    autoTried.current = true;
    void retry();
  }, [status, retry]);

  async function revoke(currentPassword: string): Promise<string | undefined> {
    if (!e2e) return undefined;
    try {
      await e2e.deleteRecoveryKey(currentPassword);
      await load();
      return undefined;
    } catch (e) {
      if (isWrongPassword(e)) return errorText(e);
      setError(e);
      return undefined;
    }
  }

  if (!e2e || status === null || knownRoomIds === null) return <p>Lade …</p>;

  return (
    <section className="card">
      <ErrorBox error={error ? errorText(error) : null} />
      {!status.hasBackupKey ? (
        // Vertrag Abschnitt 3.4 Schritt 0: "Das Passwort ist nötig … Ein schon angemeldetes Gerät hat es
        // nicht … darum geschieht dieser Ablauf entweder direkt bei der nächsten Anmeldung oder über eine
        // einmalige Aufforderung." Diese Seite fragt das Passwort hier noch nicht erneut ab (das wäre ein
        // eigener, größerer Dialog mit Passwortfeld) — die einfachste Abhilfe, die der Vertrag selbst nennt,
        // ist die erneute Anmeldung, bei der `setupBackup` automatisch mit dem Passwort läuft.
        <p className="hint" role="status">
          Dieses Gerät hat noch keine Verlaufssicherung eingerichtet. Melde dich einmal neu an, um sie einzurichten.
        </p>
      ) : status.pendingRoomIds.length > 0 ? (
        running ? (
          <p className="hint" role="status">
            Sicherung wird eingerichtet … ({knownRoomIds.length - status.pendingRoomIds.length} von {knownRoomIds.length} Räumen)
          </p>
        ) : (
          <p className="warn" role="status">
            <strong>Unvollständig:</strong> {status.pendingRoomIds.length} {status.pendingRoomIds.length === 1 ? "Raum konnte" : "Räume konnten"} nicht gesichert werden.{" "}
            <Button onClick={() => void retry()}>Erneut versuchen</Button>
          </p>
        )
      ) : (
        <p className="ok-box" role="status">
          Gesichert, zuletzt am {status.lastDoneAt !== undefined ? formatTime(new Date(status.lastDoneAt).toISOString()) : "unbekannt"}.
        </p>
      )}

      {status.hasBackupKey && (
        <>
          <h2>Wiederherstellungsschlüssel</h2>
          <p className="lead">Öffnet die Sicherung auch ohne dein Passwort — für den Fall, dass du es vergisst oder ein Admin es zurücksetzt.</p>
          {recovery?.has ? (
            <>
              <p>Erzeugt am {recovery.updatedAt ? formatTime(recovery.updatedAt) : "unbekannt"}.</p>
              <Button kind="danger" onClick={() => setPasswordPromptFor("revoke")}>
                Widerrufen
              </Button>
            </>
          ) : (
            <Button kind="primary" onClick={() => setPasswordPromptFor("create")}>
              Wiederherstellungsschlüssel erzeugen
            </Button>
          )}
          {passwordPromptFor === "create" && (
            <PasswordPromptDialog
              title="Wiederherstellungsschlüssel erzeugen"
              label="Mit deinem Passwort bestätigen"
              submit={(pw) => {
                // Erfolg kann erst der eigentliche Schlüssel-Aufruf feststellen (RecoveryKeyDialog ruft
                // createRecoveryKey selbst auf) — dieser Dialog prüft das Passwort nicht vorab separat,
                // er übergibt es nur. Ein falsches Passwort zeigt sich dann im RecoveryKeyDialog selbst.
                setPasswordPromptFor(null);
                setRecoveryDialogPassword(pw);
                return Promise.resolve(undefined);
              }}
              onClose={() => setPasswordPromptFor(null)}
            />
          )}
          {passwordPromptFor === "revoke" && (
            <PasswordPromptDialog
              title="Wiederherstellungsschlüssel widerrufen"
              label="Mit deinem Passwort bestätigen"
              warning="Wiederherstellungsschlüssel wirklich widerrufen? Er öffnet die Sicherung danach nicht mehr."
              submit={async (pw) => {
                const err = await revoke(pw);
                if (!err) setPasswordPromptFor(null);
                return err;
              }}
              onClose={() => setPasswordPromptFor(null)}
            />
          )}
          {recoveryDialogPassword !== null && (
            <RecoveryKeyDialog
              e2e={e2e}
              currentPassword={recoveryDialogPassword}
              onClose={() => {
                setRecoveryDialogPassword(null);
                void load();
              }}
            />
          )}
        </>
      )}
    </section>
  );
}

/** Sicherheitsreview Befund C3: fragt das aktuelle Passwort ab, BEVOR eine `PUT`/`DELETE …/wrap`-Aktion
 * läuft. `submit` liefert bei Erfolg `undefined` (Dialog-Aufrufer schließt dann selbst) oder eine
 * Fehlermeldung (Feld bleibt offen, zeigt die Meldung am Feld — wie `fieldError` bei anderen Formularen,
 * hier aber kein `ApiError`, darum ein eigener kleiner `string`-Rückweg statt `fieldError(error, …)`). */
function PasswordPromptDialog({
  title,
  label,
  warning,
  submit,
  onClose,
}: {
  title: string;
  label: string;
  warning?: string;
  submit: (password: string) => Promise<string | undefined>;
  onClose: () => void;
}) {
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | undefined>(undefined);

  async function onSubmit() {
    setBusy(true);
    setError(undefined);
    try {
      const err = await submit(password);
      if (err) setError(err);
    } finally {
      setBusy(false);
    }
  }

  return (
    <dialog open aria-label="Mit Passwort bestätigen">
      <h2>{title}</h2>
      {warning && (
        <p className="warn">
          <strong>Achtung:</strong> {warning}
        </p>
      )}
      <Form label={label} onSubmit={() => void onSubmit()}>
        <Field name="current_password" label="Passwort" type="password" value={password} onChange={setPassword} autoComplete="current-password" revealable error={error} />
        <div className="row end">
          <Button type="submit" kind="primary" busy={busy}>
            Bestätigen
          </Button>
          <Button onClick={onClose}>Abbrechen</Button>
        </div>
      </Form>
    </dialog>
  );
}

/** Vertrag Abschnitt 4b/6 Punkt 6: Erzeugt den Schlüssel sofort beim Öffnen, zeigt ihn EINMAL mit
 * Kopieren-Knopf, und verlangt erst „Hast du ihn dir gemerkt?“ als Bestätigung, bevor der Dialog
 * schließt (kein zweites Mal abrufbar, wie der Agenten-Schlüssel, Agents.tsx `AgentRow`).
 * `currentPassword` kommt aus dem vorgeschalteten `PasswordPromptDialog` (Befund C3). */
function RecoveryKeyDialog({ e2e, currentPassword, onClose }: { e2e: E2E; currentPassword: string; onClose: () => void }) {
  const [key, setKey] = useState<string | "loading" | { error: unknown }>("loading");
  const [copied, setCopied] = useState(false);
  const [confirmed, setConfirmed] = useState(false);

  useEffect(() => {
    let alive = true;
    void e2e.createRecoveryKey(currentPassword).then(
      (k) => {
        if (alive) setKey(k);
      },
      (e: unknown) => {
        if (alive) setKey({ error: e });
      },
    );
    return () => {
      alive = false;
    };
  }, [e2e, currentPassword]);

  async function copy() {
    if (typeof key !== "string") return;
    try {
      await navigator.clipboard.writeText(key);
      setCopied(true);
    } catch {
      setCopied(false);
    }
  }

  return (
    <dialog open aria-label="Wiederherstellungsschlüssel erzeugen">
      <h2>Wiederherstellungsschlüssel</h2>
      {key === "loading" ? (
        <p>Wird erzeugt …</p>
      ) : typeof key === "object" ? (
        <>
          <ErrorBox error={isWrongPassword(key.error) ? "Dieses Passwort ist falsch." : errorText(key.error)} />
          <div className="row end">
            <Button onClick={onClose}>Schließen</Button>
          </div>
        </>
      ) : !confirmed ? (
        <>
          <p className="warn">
            <strong>Dieser Schlüssel wird nicht erneut angezeigt.</strong> Bewahre ihn sicher auf (Passwort-Manager, Ausdruck).
          </p>
          <div className="link-box" role="status">
            <input className="full-width recovery-key" readOnly value={key} aria-label="Wiederherstellungsschlüssel" onFocus={(e) => e.currentTarget.select()} />
            <Button onClick={() => void copy()}>{copied ? "Kopiert" : "Kopieren"}</Button>
          </div>
          <div className="row end">
            <Button kind="primary" onClick={() => setConfirmed(true)}>
              Weiter
            </Button>
          </div>
        </>
      ) : (
        <>
          <p>Hast du ihn gespeichert? Danach wird er nie wieder angezeigt.</p>
          <div className="row end">
            <Button kind="primary" onClick={onClose}>
              Ja, gespeichert
            </Button>
          </div>
        </>
      )}
    </dialog>
  );
}
