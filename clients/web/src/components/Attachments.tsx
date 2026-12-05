import { useEffect, useState } from "react";
import { api, ApiError } from "../api";
import { formatSize, isInlineImage, type AttachmentRef } from "../attachments";

/**
 * Zeigt die Dateien einer Nachricht: Bilder als Vorschau, alles andere als Name mit Größe und „Herunterladen“.
 * Die Adresse ist ein kurzlebiger Link, den der Server nur für Konten ausgibt, die den Raum lesen dürfen.
 */
export function Attachments({ items }: { items: readonly AttachmentRef[] }) {
  if (items.length === 0) return null;
  return (
    <ul className="attachments" aria-label="Angehängte Dateien">
      {items.map((a) => (
        <li key={a.id}>{isInlineImage(a.type) ? <ImageItem a={a} /> : <FileItem a={a} />}</li>
      ))}
    </ul>
  );
}

function problemText(e: unknown): string {
  if (e instanceof ApiError && (e.status === 404 || e.status === 410)) return "Diese Datei gibt es nicht mehr.";
  if (e instanceof ApiError && e.status === 403) return "Du darfst diese Datei nicht öffnen.";
  return "Die Datei lässt sich gerade nicht laden.";
}

async function download(a: AttachmentRef, setErr: (m: string | null) => void) {
  setErr(null);
  try {
    const { url } = await api.attachmentLink(a.id);
    // Der Server liefert Nicht-Bilder immer als Download; die Seite bleibt stehen.
    window.location.assign(url);
  } catch (e) {
    setErr(problemText(e));
  }
}

function FileItem({ a }: { a: AttachmentRef }) {
  const [err, setErr] = useState<string | null>(null);
  return (
    <div className="file">
      <span className="file-name">{a.name}</span> <span className="sub">{formatSize(a.size)}</span>{" "}
      <button type="button" className="linklike" onClick={() => void download(a, setErr)} aria-label={`${a.name} herunterladen`}>
        Herunterladen
      </button>
      {err && (
        <span className="field-error" role="alert">
          {" "}
          {err}
        </span>
      )}
    </div>
  );
}

function ImageItem({ a }: { a: AttachmentRef }) {
  const [url, setUrl] = useState<string | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [tries, setTries] = useState(0);

  useEffect(() => {
    let alive = true;
    api
      .attachmentLink(a.id)
      .then((r) => alive && setUrl(r.url))
      .catch((e) => alive && setErr(problemText(e)));
    return () => {
      alive = false;
    };
  }, [a.id, tries]);

  if (err)
    return (
      <div className="file">
        <span className="file-name">{a.name}</span> <span className="sub">{err}</span>
      </div>
    );
  return (
    <figure className="image">
      {url ? (
        <a href={url} target="_blank" rel="noopener noreferrer" aria-label={`${a.name} in voller Größe öffnen`}>
          <img
            src={url}
            alt={a.name}
            loading="lazy"
            onError={() => {
              // Der Link kann abgelaufen sein (fünf Minuten): einmal einen frischen holen.
              if (tries === 0) setTries(1);
              else setErr("Das Bild lässt sich gerade nicht laden.");
            }}
          />
        </a>
      ) : (
        <span className="sub">Lade Bild …</span>
      )}
      <figcaption>
        {a.name} <span className="sub">{formatSize(a.size)}</span>
      </figcaption>
    </figure>
  );
}
