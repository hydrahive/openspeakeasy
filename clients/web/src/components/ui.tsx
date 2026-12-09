import { type FormEvent, type ReactNode, useId, useState } from "react";
import { ApiError } from "../api";
import { colorFor, initials } from "../avatar";
import { IconEye, IconEyeOff } from "../icons/Icons";

/** Avatar: Initialen auf farbigem Grund, wie in der abgenommenen Vorschau. `online` zeigt zusätzlich den
 * Anwesenheitspunkt (für Bildschirmleser bleibt er ein eigenes, benanntes Element, s. Dot in Rooms.tsx). */
export function Avatar({ name, size = 32 }: { name: string; size?: number }) {
  return (
    <span className="av" style={{ background: colorFor(name), width: size, height: size, fontSize: Math.max(10, size * 0.4) }} aria-hidden="true">
      {initials(name)}
    </span>
  );
}

/** Abzeichen „Agent“ (Vertrag docs/entwicklung/agenten-s1-vertrag.md A5): in Mitgliederliste,
 * Nachrichten, Erwähnungsauswahl, Nutzerkarte. `title` (optional) ergänzt z. B. "Agent von <Mensch>"
 * als Tooltip, ohne den sichtbaren Text zu verlängern. */
export function AgentBadge({ title }: { title?: string }) {
  return (
    <span className="badge agent-badge" title={title}>
      Agent
    </span>
  );
}

export function Field(props: {
  label: string;
  type?: string;
  value: string;
  onChange: (v: string) => void;
  error?: string;
  hint?: string;
  autoComplete?: string;
  required?: boolean;
  name: string;
  /** Nur bei type="password": Knopf „Passwort anzeigen“, der den Inhalt kurz als Text zeigt. */
  revealable?: boolean;
}) {
  const id = useId();
  const hintId = `${id}-hint`;
  const errId = `${id}-err`;
  const [reveal, setReveal] = useState(false);
  const canReveal = props.revealable && props.type === "password";
  return (
    <div className="field">
      <label htmlFor={id}>{props.label}</label>
      <div className={canReveal ? "field-reveal-wrap" : undefined}>
        <input
          id={id}
          name={props.name}
          type={canReveal && reveal ? "text" : props.type ?? "text"}
          value={props.value}
          required={props.required ?? true}
          autoComplete={props.autoComplete}
          aria-invalid={props.error ? true : undefined}
          aria-describedby={[props.hint ? hintId : "", props.error ? errId : ""].filter(Boolean).join(" ") || undefined}
          onChange={(e) => props.onChange(e.target.value)}
        />
        {canReveal && (
          <button
            type="button"
            className="field-reveal"
            onClick={() => setReveal((v) => !v)}
            aria-label={reveal ? "Passwort verbergen" : "Passwort anzeigen"}
            title={reveal ? "Passwort verbergen" : "Passwort anzeigen"}
          >
            {reveal ? <IconEyeOff aria-hidden="true" size={17} /> : <IconEye aria-hidden="true" size={17} />}
          </button>
        )}
      </div>
      {props.hint && (
        <p id={hintId} className="hint">
          {props.hint}
        </p>
      )}
      {props.error && (
        <p id={errId} className="field-error" role="alert">
          {props.error}
        </p>
      )}
    </div>
  );
}

export function Form(props: { onSubmit: () => void; children: ReactNode; label: string }) {
  return (
    <form
      aria-label={props.label}
      onSubmit={(e: FormEvent) => {
        e.preventDefault();
        props.onSubmit();
      }}
    >
      {props.children}
    </form>
  );
}

export function ErrorBox({ error }: { error: string | null }) {
  if (!error) return null;
  return (
    <p className="error-box" role="alert">
      {error}
    </p>
  );
}

export function Button(props: {
  children: ReactNode;
  busy?: boolean;
  kind?: "primary" | "danger" | "plain";
  type?: "button" | "submit";
  onClick?: () => void;
  disabled?: boolean;
  /** Zugänglicher Name, falls er vom sichtbaren Inhalt abweicht (z. B. Icon-Knopf ohne sichtbaren Text). */
  "aria-label"?: string;
  className?: string;
}) {
  return (
    <button
      type={props.type ?? "button"}
      className={`btn ${props.kind ?? "plain"}${props.className ? " " + props.className : ""}`}
      disabled={props.busy || props.disabled}
      aria-busy={props.busy ? true : undefined}
      aria-label={props["aria-label"]}
      onClick={props.onClick}
    >
      {props.busy ? "Einen Moment …" : props.children}
    </button>
  );
}

/** Wandelt einen Fehler in Text für die Anzeige; bei Sperre mit Wartezeit. */
export function errorText(e: unknown): string {
  if (e instanceof ApiError) return e.message;
  return "Das hat nicht geklappt. Bitte versuche es noch einmal.";
}

/** Feldfehler aus einem ApiError, falls er zu diesem Feld gehört. */
export function fieldError(e: unknown, field: string): string | undefined {
  return e instanceof ApiError && e.field === field ? e.message : undefined;
}

export function formatTime(iso: string): string {
  return new Date(iso).toLocaleString("de-DE", { dateStyle: "medium", timeStyle: "short" });
}
