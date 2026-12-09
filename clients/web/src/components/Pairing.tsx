// M2 Scheibe 6 Vertrag Abschnitt 8 ("Oberfläche"): Balken "nicht gekoppelt" (dezent, überall sichtbar,
// solange `paired === false`) und die Code-Anzeige (auf N: Kopplungscode zeigen und auf Bestätigung
// warten). Reiner Typ-Import von `../e2e` (verschwindet beim Kompilieren) — wie Sidebar.tsx importiert
// diese Datei NIE `./e2e` als Wert, nur `e2eDevice.ts` lädt die Krypto-Schicht dynamisch nach.
import { useEffect, useState } from "react";
import type { E2E } from "../e2e";
import { Button, ErrorBox, errorText, Field, Form } from "./ui";

/** Erkennt `BackupWrapStaleError` (M2 S5, `e2e/backup.ts`) NUR am `name`, ohne die Klasse selbst als Wert
 * zu importieren — ein Wert-Import aus `../e2e` oder `../e2e/backup` würde (über `backup.ts` → `group.ts`)
 * `ts-mls` ins Startbundle ziehen (Bundle-Aufteilung, wie `mlsRoom.ts`s `translateSendError` es für
 * `epoch_conflict` am `code`-Feld statt per `instanceof` macht). Diese Komponente wird NICHT dynamisch
 * nachgeladen (anders als `e2eDevice.ts`/`./e2e`), darum hier besonders wichtig. */
function isWrapStale(e: unknown): boolean {
  return e instanceof Error && e.name === "BackupWrapStaleError";
}

/** Dezenter Balken oben, solange DIESES Gerät noch nicht gekoppelt ist (Vertrag Abschnitt 8: „Dieses Gerät
 * ist noch nicht gekoppelt – verschlüsselte Unterhaltungen sind hier nicht lesbar. [Koppeln]“). `paired`
 * ist `null`, solange noch keine Aussage möglich ist (init läuft noch) — dann zeigt der Balken nichts, um
 * nicht kurz aufzublitzen, bevor der echte Stand bekannt ist. Verschwindet automatisch, sobald `paired`
 * `true` wird (Elternkomponente reicht den aktuellen Wert durch, kein eigener Zustand hier).
 *
 * M2 S5 Vertrag Abschnitt 6 Punkt 3/9: zusätzlich ein zweiter Weg „Verlauf wiederherstellen“ — für ein
 * komplett neues Gerät OHNE gekoppeltes Altes. Der häufige Fall (frischer Login, `setupBackup` lief schon
 * automatisch mit dem Login-Passwort, `e2eDevice.ts`) braucht diesen Knopf gar nicht erst (hasBackupKey()
 * ist dann schon wahr); er bleibt für: Session-Wiederherstellung ohne frisches Passwort im Speicher, ein
 * fehlgeschlagener automatischer Versuch (`wrap_stale` nach Admin-Reset), oder den Wiederherstellungsschlüssel-Weg. */
export function PairingBanner({ e2e, paired, refreshPaired }: { e2e: E2E | null; paired: boolean | null; refreshPaired: () => Promise<boolean> }) {
  const [open, setOpen] = useState(false);
  const [restoreOpen, setRestoreOpen] = useState(false);
  const [hasBackupKey, setHasBackupKey] = useState<boolean | null>(null);
  // Der Dialog bleibt offen, auch wenn `paired` währenddessen auf `true` springt (Weckruf
  // e2e.pairing_completed) — sonst verschwände er, bevor „Gekoppelt.“ zu sehen ist.
  useEffect(() => {
    if (!e2e || paired !== false) return;
    void e2e.hasBackupKey().then(setHasBackupKey);
  }, [e2e, paired]);
  if (!e2e) return null;
  if (open) return <PairingCodeDialog e2e={e2e} refreshPaired={refreshPaired} onClose={() => setOpen(false)} />;
  if (restoreOpen) return <RestoreBackupDialog e2e={e2e} onClose={() => setRestoreOpen(false)} onDone={() => setHasBackupKey(true)} />;
  if (paired !== false) return null;
  return (
    <>
      <div className="card pairing-banner" role="region" aria-label="Gerät nicht gekoppelt">
        <p>
          Dieses Gerät ist noch nicht gekoppelt – verschlüsselte Unterhaltungen sind hier nicht lesbar.
          {hasBackupKey === true && " Dein bisheriger Verlauf ist über die Sicherung bereits lesbar."}
        </p>
        <Button kind="primary" onClick={() => setOpen(true)}>
          Koppeln
        </Button>
        {hasBackupKey === false && (
          <Button onClick={() => setRestoreOpen(true)}>Verlauf wiederherstellen</Button>
        )}
      </div>
    </>
  );
}

/** Vertrag Abschnitt 6 Punkt 3 ("Alle Geräte weg"): Passwort (öffnet die vorhandene `password`-Einpackung)
 * oder Wiederherstellungsschlüssel. Bei `wrap_stale` (4c, nur beim Passwort-Weg) bietet diese Komponente
 * an, es stattdessen mit dem ALTEN Passwort zu versuchen — dieselbe Methode (`restoreFromBackup`) öffnet
 * damit weiterhin die (unverändert vorhandene) alte Einpackung. */
function RestoreBackupDialog({ e2e, onClose, onDone }: { e2e: E2E; onClose: () => void; onDone: () => void }) {
  const [mode, setMode] = useState<"password" | "recovery">("password");
  const [value, setValue] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [stale, setStale] = useState(false);
  const [done, setDone] = useState(false);

  async function submit() {
    setBusy(true);
    setError(null);
    setStale(false);
    try {
      await e2e.restoreFromBackup(mode === "password" ? { password: value } : { recoveryKey: value });
      setDone(true);
      onDone();
    } catch (e) {
      if (isWrapStale(e) && mode === "password") {
        // Vertrag 4c: "Kennst du dein ALTES Passwort noch? Damit lässt sich der Verlauf öffnen." — derselbe
        // Dialog bleibt offen, dasselbe Feld, der nächste Versuch mit dem alten Passwort läuft genauso über
        // restoreFromBackup({password}), nur eben mit einem anderen Wert im selben Feld.
        setStale(true);
        setValue("");
        setError("Dieses Passwort öffnet die Sicherung nicht mehr (ein Admin hat es zurückgesetzt). Kennst du dein ALTES Passwort noch? Damit lässt sich der Verlauf öffnen.");
      } else {
        setError(errorText(e));
      }
    } finally {
      setBusy(false);
    }
  }

  return (
    <dialog open aria-label="Verlauf wiederherstellen">
      <h2>Verlauf wiederherstellen</h2>
      {done ? (
        <>
          <p>
            Dein alter Verlauf ist jetzt lesbar. Für neue verschlüsselte Nachrichten koppele dieses Gerät mit einem anderen, oder richte die Verschlüsselung neu ein.
          </p>
          <div className="row end">
            <Button kind="primary" onClick={onClose}>
              Schließen
            </Button>
          </div>
        </>
      ) : (
        <>
          {!stale && (
            <div className="row">
              <Button kind={mode === "password" ? "primary" : undefined} onClick={() => setMode("password")}>
                Mit Passwort
              </Button>
              <Button kind={mode === "recovery" ? "primary" : undefined} onClick={() => setMode("recovery")}>
                Mit Wiederherstellungsschlüssel
              </Button>
            </div>
          )}
          <Form label="Verlauf wiederherstellen" onSubmit={submit}>
            {mode === "password" ? (
              <Field name="old_password" label={stale ? "Altes Passwort" : "Passwort"} type="password" value={value} onChange={setValue} autoComplete="current-password" revealable />
            ) : (
              <Field name="recovery_key" label="Wiederherstellungsschlüssel" value={value} onChange={setValue} />
            )}
            <ErrorBox error={error} />
            <div className="row end">
              <Button type="submit" kind="primary" busy={busy}>
                Wiederherstellen
              </Button>
              <Button onClick={onClose}>Abbrechen</Button>
            </div>
          </Form>
        </>
      )}
    </dialog>
  );
}

/** Code-Anzeige (Vertrag Abschnitt 1/8): erzeugt beim Öffnen einen Kopplungscode (`startPairing`), zeigt
 * ihn groß an, fragt den Bestätigungsstand ab (Realtime-Weckruf über `refreshPaired`, dazu alle 3 s als
 * Rückfalloption — Abschnitt 2e: „ohne Weckruf alle 3 Sekunden, solange die Kopplungsanzeige offen ist“)
 * und zeigt nach Erfolg „Gekoppelt“. Auch von `pages/Devices.tsx` genutzt (dort als Teil von „Gerät
 * koppeln“ auf der ANDEREN Seite — siehe `ApprovePairingDialog` dort, eigene Komponente). */
export function PairingCodeDialog({ e2e, refreshPaired, onClose }: { e2e: E2E; refreshPaired: () => Promise<boolean>; onClose: () => void }) {
  const [state, setState] = useState<{ code: string; pairingId: string; expiresAt: string } | "loading" | { error: string }>("loading");
  const [done, setDone] = useState(false);

  useEffect(() => {
    let alive = true;
    void e2e.startPairing().then(
      (r) => {
        if (alive) setState(r);
      },
      (e: unknown) => {
        if (alive) setState({ error: errorText(e) });
      },
    );
    return () => {
      alive = false;
    };
  }, [e2e]);

  // Vertrag Abschnitt 2e: ohne WS-Weckruf alle 3 Sekunden nachfragen, solange diese Anzeige offen ist. Der
  // Weckruf selbst läuft in e2eDevice.ts (e2e.pairing_completed → finishPairing → refreshPaired setzt den
  // Hook-State); dieser Zeitgeber ist nur die Rückfalloption, falls der Weckruf nicht ankommt.
  useEffect(() => {
    if (done || typeof state !== "object" || !("code" in state)) return;
    const pairingId = state.pairingId;
    const tick = async () => {
      // Erst selbst abholen versuchen (Rückfall, falls der Weckruf nicht ankam; wirft, solange A noch nicht
      // bestätigt hat), dann den Stand fürs ganze Gerät neu lesen.
      await e2e.finishPairing(pairingId).catch(() => undefined);
      if (await refreshPaired()) setDone(true);
    };
    void tick(); // sofort einmal (Weckruf kann schon vor dem ersten Takt gekommen sein)
    const id = setInterval(() => void tick(), 1000);
    return () => clearInterval(id);
  }, [e2e, state, done, refreshPaired]);

  return (
    <dialog open aria-label="Gerät koppeln">
      <h2>Gerät koppeln</h2>
      {done ? (
        <>
          <p className="pairing-done">Gekoppelt.</p>
          <div className="row end">
            <Button kind="primary" onClick={onClose}>
              Schließen
            </Button>
          </div>
        </>
      ) : state === "loading" ? (
        <p>Code wird erzeugt …</p>
      ) : "error" in state ? (
        <>
          <ErrorBox error={state.error} />
          <div className="row end">
            <Button onClick={onClose}>Schließen</Button>
          </div>
        </>
      ) : (
        <>
          <p>Gib diesen Code auf einem gekoppelten Gerät unter „Meine Geräte → Gerät koppeln“ ein:</p>
          <p className="pairing-code" aria-label="Kopplungscode">
            {state.code}
          </p>
          <p className="hint">Gültig bis {new Date(state.expiresAt).toLocaleTimeString("de-DE")}.</p>
          <div className="row end">
            <Button onClick={onClose}>Schließen</Button>
          </div>
        </>
      )}
    </dialog>
  );
}
