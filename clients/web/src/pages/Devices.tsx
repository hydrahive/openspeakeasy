import { useCallback, useEffect, useState } from "react";
import { api, guessDeviceName, type SessionInfo } from "../api";
import { Button, ErrorBox, errorText, Field, Form, formatTime } from "../components/ui";
import type { DeviceInfo, E2E, PairingLookup } from "../e2e";

export function Devices({
  onEndedCurrent,
  e2e,
  paired,
  deviceId,
  refreshPaired,
}: {
  onEndedCurrent: () => void;
  e2e: E2E | null;
  paired: boolean | null;
  deviceId: string | null;
  refreshPaired: () => Promise<boolean>;
}) {
  const [list, setList] = useState<SessionInfo[] | null>(null);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      setList((await api.sessions()).sessions);
    } catch (e) {
      setError(errorText(e));
    }
  }, []);
  useEffect(() => {
    void load();
  }, [load]);

  async function end(s: SessionInfo) {
    setError(null);
    try {
      await api.endSession(s.id);
      if (s.current) onEndedCurrent();
      else await load();
    } catch (e) {
      setError(errorText(e));
    }
  }

  return (
    <section className="card">
      <p className="lead">Auf diesen Geräten bist du angemeldet. Ein Gerät, das du nicht kennst, solltest du abmelden und danach dein Passwort ändern.</p>
      <ErrorBox error={error} />
      {list === null ? (
        <p>Lade …</p>
      ) : (
        <ul className="list">
          {list.map((s) => (
            <li key={s.id}>
              <div>
                <strong>{s.device_name}</strong> {s.current && <span className="badge">dieses Gerät</span>}
                <div className="hint">
                  Angemeldet {formatTime(s.created_at)} · zuletzt aktiv {formatTime(s.last_seen_at)}
                </div>
              </div>
              <Button kind="danger" onClick={() => void end(s)}>
                {s.current ? "Hier abmelden" : "Abmelden"}
              </Button>
            </li>
          ))}
        </ul>
      )}
      <EncryptedDevicesSection e2e={e2e} paired={paired} deviceId={deviceId} refreshPaired={refreshPaired} />
    </section>
  );
}

/** M2 S6 Vertrag Abschnitt 8 ("Meine Geräte: Liste der verschlüsselten Geräte … Gerät koppeln … Entfernen").
 * Eigener Abschnitt unterhalb der Sitzungsliste: betrifft eine andere Sache (Kontoschlüssel/MLS-Geräte,
 * nicht Anmeldesitzungen) — eine eigene Überschrift macht das sichtbar. Ohne bereite E2E-Sitzung (`e2e`
 * noch `null`, init läuft noch) zeigt dieser Abschnitt nur "Lade …", wie der Rest der Seite. */
function EncryptedDevicesSection({ e2e, paired, deviceId, refreshPaired }: { e2e: E2E | null; paired: boolean | null; deviceId: string | null; refreshPaired: () => Promise<boolean> }) {
  const [devices, setDevices] = useState<DeviceInfo[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [pairDialog, setPairDialog] = useState(false);
  const [resetDialog, setResetDialog] = useState(false);

  const loadDevices = useCallback(async () => {
    if (!e2e) return;
    try {
      const list = await e2e.fetchDeviceList(e2e.userId);
      setDevices([...list.devices].sort((a, b) => a.addedAt.localeCompare(b.addedAt)));
    } catch (e) {
      setError(errorText(e));
    }
  }, [e2e]);
  useEffect(() => {
    if (paired) void loadDevices();
  }, [paired, loadDevices]);

  async function remove(d: DeviceInfo) {
    if (!e2e) return;
    if (!window.confirm(`„${d.displayName}“ wirklich entfernen? Dieses Gerät kann danach keine neuen verschlüsselten Nachrichten mehr lesen.`)) return;
    setError(null);
    try {
      await e2e.revokeDevice(d.deviceId);
      await loadDevices();
    } catch (e) {
      setError(errorText(e));
    }
  }

  if (paired === null) return null; // noch keine Aussage möglich (init läuft noch)

  return (
    <div className="devices-e2e">
      <h2>Verschlüsselte Geräte</h2>
      {!paired ? (
        <>
          <p className="hint">
            Dieses Gerät ist noch nicht gekoppelt. Koppel es über ein bereits gekoppeltes Gerät, oder setze die Verschlüsselung zurück, wenn kein gekoppeltes Gerät mehr verfügbar ist.
          </p>
          <Button kind="danger" onClick={() => setResetDialog(true)}>
            Verschlüsselung zurücksetzen
          </Button>
          {resetDialog && e2e && <ResetAccountDialog e2e={e2e} onClose={() => setResetDialog(false)} onDone={() => void refreshPaired()} />}
        </>
      ) : (
        <>
          <ErrorBox error={error} />
          {devices === null ? (
            <p>Lade …</p>
          ) : (
            <ul className="list">
              {devices.map((d) => (
                <li key={d.deviceId}>
                  <div>
                    <strong>{d.displayName}</strong> {d.deviceId === deviceId && <span className="badge">dieses Gerät</span>}
                    <div className="hint">Gekoppelt seit {formatTime(d.addedAt)}</div>
                  </div>
                  <Button kind="danger" onClick={() => void remove(d)}>
                    Entfernen
                  </Button>
                </li>
              ))}
            </ul>
          )}
          <Button onClick={() => setPairDialog(true)}>Gerät koppeln</Button>
          {pairDialog && e2e && <ApprovePairingDialog e2e={e2e} onClose={() => setPairDialog(false)} onDone={() => void loadDevices()} />}
        </>
      )}
    </div>
  );
}

/** Auf A (Vertrag Abschnitt 1/8): Codefeld → Gerätenamen anzeigen → „Koppeln“ bestätigen. `lookupPairing`
 * holt die Gerätedaten (noch nichts beglaubigt); erst `approvePairing` schreibt die neue Geräteliste und
 * versiegelt den Kontoschlüssel für N. */
function ApprovePairingDialog({ e2e, onClose, onDone }: { e2e: E2E; onClose: () => void; onDone: () => void }) {
  const [code, setCode] = useState("");
  const [lookup, setLookup] = useState<PairingLookup | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [done, setDone] = useState(false);

  async function lookupCode() {
    setBusy(true);
    setError(null);
    try {
      setLookup(await e2e.lookupPairing(code));
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }

  async function approve() {
    if (!lookup) return;
    setBusy(true);
    setError(null);
    try {
      await e2e.approvePairing(lookup);
      setDone(true);
      onDone();
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <dialog open aria-label="Gerät koppeln">
      <h2>Gerät koppeln</h2>
      {done ? (
        <>
          <p>„{lookup?.displayName}“ ist jetzt gekoppelt.</p>
          <div className="row end">
            <Button kind="primary" onClick={onClose}>
              Schließen
            </Button>
          </div>
        </>
      ) : lookup ? (
        <>
          <p>
            Gerät „<strong>{lookup.displayName}</strong>“ koppeln?
          </p>
          <ErrorBox error={error} />
          <div className="row end">
            <Button kind="primary" busy={busy} onClick={() => void approve()}>
              Koppeln
            </Button>
            <Button onClick={onClose}>Abbrechen</Button>
          </div>
        </>
      ) : (
        <Form label="Gerät koppeln" onSubmit={() => void lookupCode()}>
          <Field name="pairing_code" label="Kopplungscode" value={code} onChange={setCode} hint="Steht auf dem Gerät, das du koppeln willst." />
          <ErrorBox error={error} />
          <div className="row end">
            <Button type="submit" kind="primary" busy={busy}>
              Weiter
            </Button>
            <Button onClick={onClose}>Abbrechen</Button>
          </div>
        </Form>
      )}
    </dialog>
  );
}

/** Endpunkt 7 (Vertrag Abschnitt 7, "Kein gekoppeltes Gerät mehr"): nur sichtbar, solange DIESES Gerät
 * nicht gekoppelt ist (kein gekoppeltes Gerät mehr verfügbar, sonst wäre Koppeln der richtige Weg). Setzt
 * ALLE Geräte des Kontos zurück — deutliche Warnung, Passwort-Bestätigung Pflicht (Server verlangt es). */
function ResetAccountDialog({ e2e, onClose, onDone }: { e2e: E2E; onClose: () => void; onDone: () => void }) {
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function doReset() {
    setBusy(true);
    setError(null);
    try {
      await e2e.resetAccount(password, guessDeviceName());
      onDone();
      onClose();
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <dialog open aria-label="Verschlüsselung zurücksetzen">
      <h2>Verschlüsselung zurücksetzen</h2>
      <p className="warn">
        {/* M2 S5 Vertrag Abschnitt 7: account/reset erhält jetzt die Sicherung — der alte Warntext
            ("Alle verschlüsselten Verläufe werden auf allen Geräten unlesbar") stimmt nicht mehr. */}
        <strong>Achtung:</strong> Alle Geräte verlieren den Zugriff auf <strong>neue</strong> verschlüsselte Nachrichten, bis sie neu gekoppelt werden. Dein <strong>bisheriger</strong> Verlauf bleibt über dein Passwort oder deinen Wiederherstellungsschlüssel lesbar. Dieser Schritt lässt sich nicht rückgängig machen.
      </p>
      <Form label="Verschlüsselung zurücksetzen" onSubmit={() => void doReset()}>
        <Field name="password" type="password" label="Passwort zur Bestätigung" value={password} onChange={setPassword} revealable />
        <ErrorBox error={error} />
        <div className="row end">
          <Button type="submit" kind="danger" busy={busy}>
            Zurücksetzen
          </Button>
          <Button onClick={onClose}>Abbrechen</Button>
        </div>
      </Form>
    </dialog>
  );
}
