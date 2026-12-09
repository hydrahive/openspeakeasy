import { useState } from "react";
import { desktopPermission, loadSettings, requestDesktopPermission, saveSettings, type NotifyLevel, type NotifySettings } from "../notify";
import { Button } from "../components/ui";

const LEVELS: { value: NotifyLevel; label: string }[] = [
  { value: "all", label: "Jede neue Nachricht" },
  { value: "mentions", label: "Nur Erwähnungen und Direktnachrichten" },
  { value: "off", label: "Keine Hinweise" },
];

/** Einstellungen für Hinweise (Ton, Systembenachrichtigung). Gilt je Browser/Gerät. */
export function NotifyPage() {
  const [s, setS] = useState<NotifySettings>(loadSettings);
  const [perm, setPerm] = useState(desktopPermission);
  const update = (patch: Partial<NotifySettings>) => {
    const next = { ...s, ...patch };
    setS(next);
    saveSettings(next);
  };
  return (
    <section className="card">
      <h1>Hinweise</h1>
      <p className="lead">Ton und Systembenachrichtigung bei neuen Nachrichten. Gilt nur für diesen Browser.</p>
      <fieldset className="radio-group">
        <legend>Wann</legend>
        {LEVELS.map((l) => (
          <label key={l.value}>
            <input type="radio" name="notify-level" checked={s.level === l.value} onChange={() => update({ level: l.value })} /> {l.label}
          </label>
        ))}
      </fieldset>
      <label className="checkbox">
        <input type="checkbox" checked={s.sound} onChange={(e) => update({ sound: e.target.checked })} /> Ton abspielen
      </label>
      <label className="checkbox">
        <input type="checkbox" checked={s.desktop} onChange={(e) => update({ desktop: e.target.checked })} /> Systembenachrichtigung, wenn der Tab im
        Hintergrund ist
      </label>
      {s.desktop && perm === "default" && (
        <Button kind="primary" onClick={() => void requestDesktopPermission().then(setPerm)}>
          Systembenachrichtigungen erlauben
        </Button>
      )}
      {s.desktop && perm === "denied" && <p className="hint">Der Browser blockiert Benachrichtigungen für diese Seite. Freigabe über die Website-Einstellungen des Browsers.</p>}
      {s.desktop && perm === "unsupported" && <p className="hint">Dieser Browser kann keine Systembenachrichtigungen.</p>}
      <p className="hint">Hinweise nennen nur Raum oder Person, nie den Nachrichtentext.</p>
    </section>
  );
}
