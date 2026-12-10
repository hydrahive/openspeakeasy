import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { api, type Peer } from "../../api";
import { AgentBadge, Button } from "../../components/ui";
import { canSend as canSendNow, formatSize, type Pending } from "../../attachments";
import { activeToken, applyPick, type Token } from "../../mentions";
import { IconClip, IconSend } from "../../icons/Icons";

export function Composer(props: {
  label: string;
  boxId: string;
  boxLabel: string;
  value: string;
  onChange: (v: string) => void;
  onSend: () => void;
  /** Raum, dessen Leser vorgeschlagen werden */
  roomId: string;
  onPick: (p: Peer) => void;
  /** Nur im Hauptfeld: Dateien, die bereitliegen, und die Funktionen dazu. Ohne sie gibt es keine Dateiauswahl. */
  files?: readonly Pending[];
  onFiles?: (list: File[]) => void;
  onDropFile?: (lid: string) => void;
  /** M2 S2 Vertrag Abschnitt 3: "keine serverseitig geprüften und gezählten Erwähnungen" in einem
   * mls_enabled-Raum — die Autovervollständigung (@-Vorschläge) bleibt dort aus. Vorgabe `true`
   * (unverändertes Verhalten für Räume und Klartext-DMs). */
  mentionsEnabled?: boolean;
  /** Sicherheitsreview Befund C2: In `mls_enabled`-Räumen gibt es (noch) keine verschlüsselten Anhänge.
   * Gesetzt statt `onFiles`, zeigt diesen Text als Hinweis bei Ablegen/Einfügen einer Datei, OHNE
   * `onFiles` je aufzurufen — es geht dann GARANTIERT keine Anfrage an `/attachments` raus, weil die
   * Datei den Composer gar nicht als `File`-Objekt in Richtung RoomView verlässt (kein `onFiles`-Aufruf,
   * kein Anhang-Knopf). Auch der Anhang-Knopf selbst entfällt (siehe unten, `props.onFiles` ungesetzt). */
  attachmentsDisabledHint?: string;
}) {
  const mentionsEnabled = props.mentionsEnabled ?? true;
  const [over, setOver] = useState(false);
  const [disabledHint, setDisabledHint] = useState(false);
  const picker = useRef<HTMLInputElement>(null);
  const [caret, setCaret] = useState(0);
  const [hits, setHits] = useState<Peer[]>([]);
  const [sel, setSel] = useState(0);
  const area = useRef<HTMLTextAreaElement>(null);
  const token: Token | null = mentionsEnabled ? activeToken(props.value, caret) : null;
  const query = token?.query ?? null;
  const listId = props.boxId + "-suggest";

  // Wächst mit dem Inhalt bis etwa 5 Zeilen, danach scrollt das Feld (kein Resize-Griff, siehe CSS
  // "resize: none"). Höhe wird aus scrollHeight berechnet, darum erst auf 0 zurücksetzen.
  function autoGrow(el: HTMLTextAreaElement) {
    el.style.height = "auto";
    const max = 5 * 20 + 16; // ~5 Zeilen bei 20px Zeilenhöhe plus Innenabstand
    el.style.height = Math.min(el.scrollHeight, max) + "px";
  }
  useEffect(() => {
    if (area.current) autoGrow(area.current);
  }, [props.value]);

  useEffect(() => {
    if (query === null) {
      setHits([]);
      return;
    }
    let alive = true;
    const t = setTimeout(() => {
      api
        .users(query, props.roomId)
        .then((r) => alive && (setHits(r.users), setSel(0)))
        .catch(() => alive && setHits([]));
    }, 120);
    return () => {
      alive = false;
      clearTimeout(t);
    };
  }, [query, props.roomId]);

  function pick(p: Peer) {
    if (!token) return;
    const r = applyPick(props.value, caret, token, p.username);
    props.onChange(r.text);
    props.onPick(p);
    setHits([]);
    setCaret(r.caret);
    pendingCaret.current = r.caret;
  }

  // Schreibmarke nach einer Auswahl SOFORT nach dem Rendern setzen (vor dem nächsten Tastendruck). Vorher lief
  // das über requestAnimationFrame: Wer schnell weitertippte, bekam Buchstaben vertauscht („schau mal“ →
  // „chau mals“), weil der erste Buchstabe vor dem Setzen der Marke am Ende landete.
  const pendingCaret = useRef<number | null>(null);
  useLayoutEffect(() => {
    const at = pendingCaret.current;
    if (at === null || !area.current) return;
    pendingCaret.current = null;
    area.current.focus();
    area.current.setSelectionRange(at, at);
  }, [props.value]);

  const open = token !== null && hits.length > 0;
  return (
    <form
      aria-label={props.label}
      className={"composer" + (over ? " dragover" : "")}
      onSubmit={(event) => {
        event.preventDefault();
        props.onSend();
      }}
      onDragOver={(event) => {
        if ((props.onFiles || props.attachmentsDisabledHint) && event.dataTransfer.types.includes("Files")) {
          event.preventDefault();
          setOver(true);
        }
      }}
      onDragLeave={(event) => {
        if (!event.currentTarget.contains(event.relatedTarget as Node | null)) setOver(false);
      }}
      onDrop={(event) => {
        setOver(false);
        if (event.dataTransfer.files.length === 0) return;
        event.preventDefault();
        // C2: In mls_enabled-Räumen (attachmentsDisabledHint gesetzt, onFiles bewusst nicht übergeben)
        // wird NIE uploadFile/addFiles erreicht — nur der Hinweis erscheint, keine Datei verlässt diese
        // Komponente Richtung RoomView.
        if (props.onFiles) props.onFiles(Array.from(event.dataTransfer.files));
        else if (props.attachmentsDisabledHint) setDisabledHint(true);
      }}
    >
      {disabledHint && props.attachmentsDisabledHint && (
        <p className="hint" role="status">
          {props.attachmentsDisabledHint}
        </p>
      )}
      {props.files && props.files.length > 0 && (
        <ul className="pending" aria-label="Dateien für diese Nachricht">
          {props.files.map((f) => (
            <li key={f.localId} className={f.state}>
              <span className="file-name">{f.name}</span> <span className="sub">{formatSize(f.size)}</span>{" "}
              {f.state === "uploading" && <progress max={1} value={f.progress} aria-label={`${f.name} wird hochgeladen`} />}
              {f.state === "ready" && <span className="sub">bereit</span>}
              {f.state === "failed" && (
                <span className="field-error" role="alert">
                  {f.error}
                </span>
              )}{" "}
              <button type="button" className="linklike" onClick={() => props.onDropFile?.(f.localId)} aria-label={`${f.name} entfernen`}>
                Entfernen
              </button>
            </li>
          ))}
        </ul>
      )}
      <div className="composer-box">
      {props.onFiles && (
        <>
          <input
            ref={picker}
            type="file"
            multiple
            hidden
            aria-label="Dateien auswählen"
            onChange={(event) => {
              if (event.target.files) props.onFiles?.(Array.from(event.target.files));
              event.target.value = ""; // dieselbe Datei lässt sich danach noch einmal wählen
            }}
          />
          <button type="button" className="icon-btn" onClick={() => picker.current?.click()} aria-label="Datei anhängen" title="Datei anhängen (oder hineinziehen, oder einfügen)">
            <IconClip aria-hidden="true" />
          </button>
        </>
      )}
      <label htmlFor={props.boxId} className="sr-only">
        {props.boxLabel}
      </label>
      <div className="composer-wrap">
        {open && (
          <ul className="suggest" id={listId} role="listbox" aria-label="Personen erwähnen">
            {hits.map((p, i) => (
              <li
                key={p.id}
                role="option"
                aria-selected={i === sel}
                onMouseDown={(ev) => {
                  ev.preventDefault(); // das Eingabefeld behält den Fokus
                  pick(p);
                }}
              >
                <strong>@{p.username}</strong> {p.kind === "agent" && <AgentBadge />}
                <span className="sub">{p.display_name}</span>
              </li>
            ))}
          </ul>
        )}
        <textarea
          id={props.boxId}
          ref={area}
          value={props.value}
          rows={1}
          maxLength={16000}
          placeholder={props.boxLabel + " schreiben (Enter sendet, Umschalt+Enter macht eine neue Zeile" + (mentionsEnabled ? ", @ erwähnt jemanden)" : ")")}
          role="combobox"
          aria-expanded={open}
          aria-controls={open ? listId : undefined}
          aria-autocomplete="list"
          onChange={(event) => {
            props.onChange(event.target.value);
            setCaret(event.target.selectionStart ?? event.target.value.length);
            autoGrow(event.target);
          }}
          onSelect={(event) => setCaret(event.currentTarget.selectionStart ?? 0)}
          onPaste={(event) => {
            const fs = Array.from(event.clipboardData.files);
            if (fs.length === 0) return;
            if (props.onFiles) {
              event.preventDefault(); // eingefügte Bilder und Dateien werden Anhänge
              props.onFiles(fs);
            } else if (props.attachmentsDisabledHint) {
              event.preventDefault(); // C2: kein Upload, nur der Hinweis unten
              setDisabledHint(true);
            }
          }}
          onKeyDown={(event) => {
            if (open) {
              if (event.code === "ArrowDown") {
                event.preventDefault();
                setSel((sel + 1) % hits.length);
                return;
              }
              if (event.code === "ArrowUp") {
                event.preventDefault();
                setSel((sel - 1 + hits.length) % hits.length);
                return;
              }
              if (event.code === "Enter" || event.code === "Tab") {
                event.preventDefault();
                pick(hits[sel]!);
                return;
              }
              if (event.code === "Escape") {
                event.preventDefault();
                setHits([]);
                return;
              }
            }
            if (event.code === "Enter" && !event.shiftKey) {
              event.preventDefault();
              props.onSend();
            }
          }}
        />
      </div>
      <Button type="submit" kind="primary" className="send-btn" aria-label="Senden" disabled={props.files ? !canSendNow(props.value, props.files) : !props.value.trim()}>
        <IconSend aria-hidden="true" />
      </Button>
      </div>
    </form>
  );
}
