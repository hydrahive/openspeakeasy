// M2 Scheibe 5 Vertrag Abschnitt 9 ("Konto-Einstellungen → Sicherung"): Status, Wiederherstellungsschlüssel
// erzeugen/widerrufen. Reiner Typ-Import von `../e2e` (wie Password.tsx/Devices.tsx) — diese Datei lädt
// `./e2e` nie selbst als Wert, das macht ausschließlich `e2eDevice.ts` dynamisch.
import { useCallback, useEffect, useState } from "react";
import type { E2E } from "../e2e";
import { Button, ErrorBox, errorText, formatTime } from "../components/ui";

/** `e2e` ist `null`, solange `init()` noch läuft/fehlgeschlagen ist (wie auf Devices.tsx/Password.tsx) —
 * dann zeigt diese Seite nur „Lade …“, statt mit einer nutzlosen Fehlermeldung aufzuwarten. */
export function BackupPage({ e2e }: { e2e: E2E | null }) {
  const [hasKey, setHasKey] = useState<boolean | null>(null);
  const [recovery, setRecovery] = useState<{ has: boolean; updatedAt?: string } | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [dialog, setDialog] = useState(false);

  const load = useCallback(async () => {
    if (!e2e) return;
    try {
      const [hk, rk] = await Promise.all([e2e.hasBackupKey(), e2e.hasRecoveryKey()]);
      setHasKey(hk);
      setRecovery(rk);
    } catch (e) {
      setError(e);
    }
  }, [e2e]);
  useEffect(() => {
    void load();
  }, [load]);

  async function revoke() {
    if (!e2e) return;
    if (!window.confirm("Wiederherstellungsschlüssel wirklich widerrufen? Er öffnet die Sicherung danach nicht mehr.")) return;
    setError(null);
    try {
      await e2e.deleteRecoveryKey();
      await load();
    } catch (e) {
      setError(e);
    }
  }

  if (!e2e || hasKey === null) return <p>Lade …</p>;

  return (
    <section className="card">
      <ErrorBox error={error ? errorText(error) : null} />
      {hasKey ? (
        <p className="ok-box" role="status">
          Dein Verlauf ist gesichert. Dein Passwort öffnet die Sicherung auf jedem neuen Gerät.
        </p>
      ) : (
        // Vertrag Abschnitt 3.4 Schritt 0: "Das Passwort ist nötig … Ein schon angemeldetes Gerät hat es
        // nicht … darum geschieht dieser Ablauf entweder direkt bei der nächsten Anmeldung oder über eine
        // einmalige Aufforderung." Diese Seite fragt das Passwort hier noch nicht erneut ab (das wäre ein
        // eigener, größerer Dialog mit Passwortfeld) — die einfachste Abhilfe, die der Vertrag selbst nennt,
        // ist die erneute Anmeldung, bei der `setupBackup` automatisch mit dem Passwort läuft.
        <p className="hint" role="status">
          Dieses Gerät hat noch keine Verlaufssicherung eingerichtet. Melde dich einmal neu an, um sie einzurichten.
        </p>
      )}

      {hasKey && (
        <>
          <h2>Wiederherstellungsschlüssel</h2>
          <p className="lead">Öffnet die Sicherung auch ohne dein Passwort — für den Fall, dass du es vergisst oder ein Admin es zurücksetzt.</p>
          {recovery?.has ? (
            <>
              <p>Erzeugt am {recovery.updatedAt ? formatTime(recovery.updatedAt) : "unbekannt"}.</p>
              <Button kind="danger" onClick={() => void revoke()}>
                Widerrufen
              </Button>
            </>
          ) : (
            <Button kind="primary" onClick={() => setDialog(true)}>
              Wiederherstellungsschlüssel erzeugen
            </Button>
          )}
          {dialog && (
            <RecoveryKeyDialog
              e2e={e2e}
              onClose={() => {
                setDialog(false);
                void load();
              }}
            />
          )}
        </>
      )}
    </section>
  );
}

/** Vertrag Abschnitt 4b/6 Punkt 6: Erzeugt den Schlüssel sofort beim Öffnen, zeigt ihn EINMAL mit
 * Kopieren-Knopf, und verlangt erst „Hast du ihn dir gemerkt?“ als Bestätigung, bevor der Dialog
 * schließt (kein zweites Mal abrufbar, wie der Agenten-Schlüssel, Agents.tsx `AgentRow`). */
function RecoveryKeyDialog({ e2e, onClose }: { e2e: E2E; onClose: () => void }) {
  const [key, setKey] = useState<string | "loading" | { error: unknown }>("loading");
  const [copied, setCopied] = useState(false);
  const [confirmed, setConfirmed] = useState(false);

  useEffect(() => {
    let alive = true;
    void e2e.createRecoveryKey().then(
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
  }, [e2e]);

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
          <ErrorBox error={errorText(key.error)} />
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
