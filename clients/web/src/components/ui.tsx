import { type FormEvent, type ReactNode, useId } from "react";
import { ApiError } from "../api";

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
}) {
  const id = useId();
  const hintId = `${id}-hint`;
  const errId = `${id}-err`;
  return (
    <div className="field">
      <label htmlFor={id}>{props.label}</label>
      <input
        id={id}
        name={props.name}
        type={props.type ?? "text"}
        value={props.value}
        required={props.required ?? true}
        autoComplete={props.autoComplete}
        aria-invalid={props.error ? true : undefined}
        aria-describedby={[props.hint ? hintId : "", props.error ? errId : ""].filter(Boolean).join(" ") || undefined}
        onChange={(e) => props.onChange(e.target.value)}
      />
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

export function Button(props: { children: ReactNode; busy?: boolean; kind?: "primary" | "danger" | "plain"; type?: "button" | "submit"; onClick?: () => void; disabled?: boolean }) {
  return (
    <button
      type={props.type ?? "button"}
      className={`btn ${props.kind ?? "plain"}`}
      disabled={props.busy || props.disabled}
      aria-busy={props.busy ? true : undefined}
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
