import { useState } from "react";
import { Avatar, Button } from "../../components/ui";
import { Rich } from "../../components/Rich";
import { Attachments } from "../../components/Attachments";
import { type AttachmentRef } from "../../attachments";
import { type Message } from "../../timeline";
import { shortName, timeOf } from "./shared";

export interface Outgoing {
  txn: string;
  body: string;
  /** Erwähnte Konten (Kennungen); bei „Erneut senden“ dieselben. */
  mentions?: string[];
  /** Angehängte Dateien (schon hochgeladen); bei „Erneut senden“ dieselben. */
  attachments?: AttachmentRef[];
  /** Antwort im Faden: Kennung der Ursprungsnachricht */
  thread?: string;
  state: "sending" | "failed";
  error?: string;
}

export function OutgoingView({ o, retry }: { o: Outgoing; retry: (o: Outgoing) => void }) {
  return (
    <article className={"msg mine " + o.state} aria-label="Wird gesendet">
      <div className="body">
        <span className="txt">{o.body}</span>
      </div>
      {o.attachments && o.attachments.length > 0 && (
        <p className="sub">
          {o.attachments.length === 1 ? "1 Datei: " : `${o.attachments.length} Dateien: `}
          {o.attachments.map((a) => a.name).join(", ")}
        </p>
      )}
      <p className="hint">
        {o.state === "sending" ? (
          "Wird gesendet …"
        ) : (
          <>
            Nicht gesendet: {o.error}{" "}
            <button className="linklike" onClick={() => retry(o)}>
              Erneut senden
            </button>
          </>
        )}
      </p>
    </article>
  );
}

export function MessageView(props: {
  msg: Message;
  me: string;
  change: (type: "chat.edit.v1" | "chat.delete.v1", target: string, body?: string) => Promise<string | null>;
  onThread: (() => void) | undefined;
  inThread?: boolean;
}) {
  const { msg, me } = props;
  const root = msg.root;
  const mine = root.sender.startsWith("@" + me + ":");
  const [mode, setMode] = useState<"view" | "edit" | "confirm">("view");
  const [draft, setDraft] = useState(msg.body);
  const [err, setErr] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  async function run(type: "chat.edit.v1" | "chat.delete.v1", body?: string) {
    setBusy(true);
    setErr(null);
    const problem = await props.change(type, root.event_id, body);
    setBusy(false);
    if (problem) setErr(problem);
    else setMode("view");
  }

  return (
    <article className={"msg" + (mine ? " mine" : "") + (msg.deleted ? " deleted" : "")} data-seq={root.seq} data-event={root.event_id}>
      <Avatar name={shortName(root.sender)} size={32} />
      <div className="msg-main">
      <header>
        <strong>{shortName(root.sender)}</strong> <time dateTime={new Date(root.ts).toISOString()}>{timeOf(root.ts)}</time>
        {msg.edited && !msg.deleted && <span className="badge">bearbeitet</span>}
      </header>
      {msg.deleted ? (
        <p className="body gone">Diese Nachricht wurde gelöscht.</p>
      ) : mode === "edit" ? (
        <form
          aria-label="Nachricht bearbeiten"
          className="editor"
          onSubmit={(event) => {
            event.preventDefault();
            if (draft.trim()) void run("chat.edit.v1", draft);
          }}
        >
          <label htmlFor={"edit-" + root.seq} className="sr-only">
            Neuer Text
          </label>
          <textarea id={"edit-" + root.seq} value={draft} rows={3} maxLength={16000} onChange={(event) => setDraft(event.target.value)} />
          <p className="hint">Der bisherige Text bleibt gespeichert und abrufbar, bis die Nachricht gelöscht wird. Zum Entfernen eines Geheimnisses: Nachricht löschen.</p>
          <div className="row">
            <Button type="submit" kind="primary" busy={busy} disabled={!draft.trim()}>
              Speichern
            </Button>
            <Button
              onClick={() => {
                setMode("view");
                setDraft(msg.body);
                setErr(null);
              }}
            >
              Abbrechen
            </Button>
          </div>
        </form>
      ) : (
        <>
          {msg.body.trim() !== "" && <Rich body={msg.body} mentions={msg.mentions} me={me} />}
          <Attachments items={msg.attachments} />
        </>
      )}
      {err && (
        <p className="error-box" role="alert">
          {err}
        </p>
      )}
      {!msg.deleted && mode === "confirm" && (
        <div className="confirm" role="alertdialog" aria-label="Löschen bestätigen">
          <p>Diese Nachricht wirklich löschen? Der Text wird endgültig entfernt, auch frühere Fassungen. Wer ihn schon gelesen hat, behält ihn.</p>
          <div className="row">
            <Button kind="danger" busy={busy} onClick={() => void run("chat.delete.v1")}>
              Endgültig löschen
            </Button>
            <Button onClick={() => setMode("view")}>Abbrechen</Button>
          </div>
        </div>
      )}
      {mode === "view" && (
        <footer className="actions">
          {props.onThread && !props.inThread && (!msg.deleted || msg.replyCount > 0) && (
            <button type="button" className="linklike" onClick={props.onThread}>
              {msg.replyCount === 0 ? "Antworten" : msg.replyCount === 1 ? "1 Antwort" : `${msg.replyCount} Antworten`}
            </button>
          )}
          {mine && !msg.deleted && (
            <>
              <button
                type="button"
                className="linklike"
                onClick={() => {
                  setDraft(msg.body);
                  setMode("edit");
                }}
              >
                Bearbeiten
              </button>
              <button type="button" className="linklike" onClick={() => setMode("confirm")}>
                Löschen
              </button>
            </>
          )}
        </footer>
      )}
      </div>
    </article>
  );
}
