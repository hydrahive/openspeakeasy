// M2 Scheibe 6 Vertrag Abschnitt 8 ("Oberfläche"): Balken "nicht gekoppelt" (dezent, überall sichtbar,
// solange `paired === false`) und die Code-Anzeige (auf N: Kopplungscode zeigen und auf Bestätigung
// warten). Reiner Typ-Import von `../e2e` (verschwindet beim Kompilieren) — wie Sidebar.tsx importiert
// diese Datei NIE `./e2e` als Wert, nur `e2eDevice.ts` lädt die Krypto-Schicht dynamisch nach.
import { useEffect, useState } from "react";
import type { E2E } from "../e2e";
import { Button, ErrorBox, errorText } from "./ui";

/** Dezenter Balken oben, solange DIESES Gerät noch nicht gekoppelt ist (Vertrag Abschnitt 8: „Dieses Gerät
 * ist noch nicht gekoppelt – verschlüsselte Unterhaltungen sind hier nicht lesbar. [Koppeln]“). `paired`
 * ist `null`, solange noch keine Aussage möglich ist (init läuft noch) — dann zeigt der Balken nichts, um
 * nicht kurz aufzublitzen, bevor der echte Stand bekannt ist. Verschwindet automatisch, sobald `paired`
 * `true` wird (Elternkomponente reicht den aktuellen Wert durch, kein eigener Zustand hier). */
export function PairingBanner({ e2e, paired, refreshPaired }: { e2e: E2E | null; paired: boolean | null; refreshPaired: () => Promise<boolean> }) {
  const [open, setOpen] = useState(false);
  // Der Dialog bleibt offen, auch wenn `paired` währenddessen auf `true` springt (Weckruf
  // e2e.pairing_completed) — sonst verschwände er, bevor „Gekoppelt.“ zu sehen ist.
  if (!e2e) return null;
  if (open) return <PairingCodeDialog e2e={e2e} refreshPaired={refreshPaired} onClose={() => setOpen(false)} />;
  if (paired !== false) return null;
  return (
    <>
      <div className="card pairing-banner" role="region" aria-label="Gerät nicht gekoppelt">
        <p>Dieses Gerät ist noch nicht gekoppelt – verschlüsselte Unterhaltungen sind hier nicht lesbar.</p>
        <Button kind="primary" onClick={() => setOpen(true)}>
          Koppeln
        </Button>
      </div>
    </>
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
