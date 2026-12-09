// Sprachleiste (M3 S1 Vertrag Abschnitt 4): sichtbar unten in der Seitenleiste, solange ein Tab
// einem Sprachkanal beigetreten ist. Gleiches Aussehen wie die Anrufleiste (Calls.tsx: .call-bar),
// mit demselben Hinweis "nicht Ende-zu-Ende verschlüsselt" wie dort (T14: der Ton läuft über den
// Medienserver, unabhängig davon, ob der Raum selbst verschlüsselt wäre — Sprachkanäle sind es laut
// Vertrag Abschnitt 0 ohnehin nicht).

import { useEffect, useState } from "react";
import type { InputDevice } from "../media";
import { DEFAULT_PTT_KEY } from "../voice/transmit";
import { saveVoiceSettings, type VoiceSettings } from "../voice/settings";
import type { VoiceChannelView } from "../voice/useVoiceChannel";
import { IconGear, IconHangup, IconLockOpen, IconMic } from "../icons/Icons";
import { Button } from "./ui";

const mediaStatusText: Record<VoiceChannelView["media"], string> = {
  idle: "",
  connecting: "Medienverbindung wird aufgebaut …",
  connected: "Verbunden",
  reconnecting: "Verbindung wird wiederhergestellt …",
  failed: "Medienverbindung fehlgeschlagen.",
  unavailable: "Medienserver nicht verfügbar.",
};

/** Zeigt einen Mikrofon-Fehler ODER den Rauswurf-Hinweis (Sprachkanäle S2, Vertrag Abschnitt B:
 * „Du wurdest aus dem Kanal entfernt.“), bis der Nutzer ihn bestätigt (gleiches Muster wie
 * CallEndedNotice). `message` statt eines eigens benannten Felds, damit App.tsx dieselbe Komponente
 * für beide Fälle WIEDERVERWENDET statt eine zweite, fast identische zu bauen. */
export function VoiceErrorNotice(props: { message: string | null; onDismiss: () => void }) {
  if (!props.message) return null;
  return (
    <div className="card call-bar ended" role="alert">
      <p>{props.message}</p>
      <Button onClick={props.onDismiss}>Verstanden</Button>
    </div>
  );
}

export function VoiceBar(props: {
  view: VoiceChannelView;
  onLeave: () => void;
  onToggleMute: () => void;
  onUpdateSettings: (next: VoiceSettings) => void;
  devices: InputDevice[];
  /** Aktueller Mikrofonpegel 0..1 (Live-Pegelbalken der Schwelle). */
  level: () => number;
}) {
  const { view } = props;
  const [settingsOpen, setSettingsOpen] = useState(false);
  const stateText = mediaStatusText[view.media] || "Verbunden";
  return (
    <div className="card call-bar voice-bar" role="region" aria-label="Sprachleiste">
      <span className="call-peer">
        <strong>{view.roomName}</strong>
      </span>
      <span className="call-state" role="status">
        {stateText}
      </span>
      {/* T14: derselbe Hinweis wie an der Anrufleiste — der Ton läuft über den Medienserver und ist dort
          technisch abhörbar, unabhängig vom Verschlüsselungsstand des Raums selbst. */}
      <span
        className="e2e-note"
        role="img"
        aria-label="Nicht Ende-zu-Ende verschlüsselt: Der Ton läuft über den Medienserver und ist dort technisch abhörbar."
        title="Nicht Ende-zu-Ende verschlüsselt: Der Ton läuft über den Medienserver und ist dort technisch abhörbar."
      >
        <IconLockOpen aria-hidden="true" size={15} />
      </span>
      <div className="row call-actions">
        <button type="button" className={"btn" + (view.muted ? " primary" : " plain")} aria-pressed={view.muted} onClick={props.onToggleMute}>
          <IconMic aria-hidden="true" /> {view.muted ? "Stumm aufheben" : "Stummschalten"}
        </button>
        <button type="button" className="btn plain" aria-haspopup="dialog" aria-expanded={settingsOpen} onClick={() => setSettingsOpen((o) => !o)}>
          <IconGear aria-hidden="true" /> Einstellungen
        </button>
        <Button kind="danger" onClick={props.onLeave}>
          <IconHangup aria-hidden="true" /> Verlassen
        </Button>
      </div>
      {settingsOpen && (
        <VoiceSettingsPanel
          settings={view.settings}
          devices={props.devices}
          level={props.level}
          onChange={(next) => {
            props.onUpdateSettings(next);
            saveVoiceSettings(next);
          }}
          onClose={() => setSettingsOpen(false)}
        />
      )}
    </div>
  );
}

/** Einstellungsdialog der Sprachleiste (Vertrag Abschnitt 4): Modus, Taste (nächster Tastendruck),
 * Schwelle mit Live-Pegelbalken, Mikrofon (`useMicDevices`, bereits vorhanden). */
function VoiceSettingsPanel(props: { settings: VoiceSettings; devices: InputDevice[]; level: () => number; onChange: (next: VoiceSettings) => void; onClose: () => void }) {
  const { settings } = props;
  const [listening, setListening] = useState(false);
  const [level, setLevel] = useState(0);
  const readLevel = props.level;
  useEffect(() => {
    const t = setInterval(() => setLevel(readLevel()), 100);
    return () => clearInterval(t);
  }, [readLevel]);

  function onKeyCapture(ev: React.KeyboardEvent) {
    if (!listening) return;
    ev.preventDefault();
    setListening(false);
    props.onChange({ ...settings, pttKey: ev.code });
  }

  return (
    <div className="card voice-settings" role="dialog" aria-label="Spracheinstellungen" onKeyDown={onKeyCapture} tabIndex={-1}>
      <div className="field">
        <label htmlFor="voice_mode">Modus</label>
        <select
          id="voice_mode"
          value={settings.mode}
          onChange={(ev) => props.onChange({ ...settings, mode: ev.target.value as VoiceSettings["mode"] })}
        >
          <option value="voice-activity">Sprachaktivierung</option>
          <option value="push-to-talk">Push-to-Talk</option>
        </select>
      </div>
      {settings.mode === "push-to-talk" && (
        <div className="field">
          <span id="voice_ptt_label">Taste</span>
          <button type="button" className="btn" aria-labelledby="voice_ptt_label" onClick={() => setListening(true)}>
            {listening ? "Taste drücken …" : settings.pttKey === DEFAULT_PTT_KEY ? "Leertaste" : settings.pttKey}
          </button>
        </div>
      )}
      {settings.mode === "voice-activity" && (
        <div className="field">
          <label htmlFor="voice_threshold">Schwelle</label>
          <input
            id="voice_threshold"
            type="range"
            min={0}
            max={1}
            step={0.01}
            value={settings.threshold}
            onChange={(ev) => props.onChange({ ...settings, threshold: Number(ev.target.value) })}
          />
          <meter aria-label="Aktueller Pegel" min={0} max={1} low={settings.threshold} value={level} />
        </div>
      )}
      <div className="field">
        <label htmlFor="voice_mic">Mikrofon</label>
        <select id="voice_mic" value={settings.micId ?? ""} onChange={(ev) => props.onChange({ ...settings, micId: ev.target.value || null })}>
          <option value="">Standardmikrofon</option>
          {props.devices.map((d) => (
            <option key={d.deviceId} value={d.deviceId}>
              {d.label}
            </option>
          ))}
        </select>
      </div>
      <div className="row end">
        <Button onClick={props.onClose}>Schließen</Button>
      </div>
    </div>
  );
}
