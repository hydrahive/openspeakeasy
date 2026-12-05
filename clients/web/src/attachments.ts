// Anhänge im Client (ADR 0009): Größenangaben, Vorprüfung vor dem Hochladen, Anzeigeart.
// Die Grenzen stehen auch im Server; er ist maßgeblich. Die Vorprüfung erspart nur das nutzlose Hochladen.

/** Größte Datei in Bytes (wie MaxAttachmentBytes im Server: 25 MiB). */
export const MAX_FILE_BYTES = 25 * 1024 * 1024;
/** Höchstzahl Anhänge an einer Nachricht (wie MaxAttachmentsPerMessage im Server). */
export const MAX_PER_MESSAGE = 10;

/** Angabe zu einem Anhang, wie sie in `content.attachments` steht. */
export interface AttachmentRef {
  id: string;
  name: string;
  size: number;
  type: string;
}

/** Typen, die der Browser als Bild anzeigen darf (wie InlineType im Server; SVG gehört bewusst nicht dazu). */
const INLINE = new Set(["image/png", "image/jpeg", "image/gif", "image/webp"]);

export function isInlineImage(type: string): boolean {
  return INLINE.has(type);
}

/** „1,5 MB“, „830 KB“, „12 Bytes“: deutsche Schreibweise, Basis 1024 wie im Dateimanager. */
export function formatSize(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return "";
  if (bytes < 1024) return `${bytes} ${bytes === 1 ? "Byte" : "Bytes"}`;
  const units = ["KB", "MB", "GB"];
  let v = bytes / 1024;
  let u = 0;
  while (v >= 1024 && u < units.length - 1) {
    v /= 1024;
    u++;
  }
  const s = v >= 100 || Number.isInteger(v) ? String(Math.round(v)) : v.toFixed(1).replace(".", ",");
  return `${s} ${units[u]}`;
}

/** Sagt, warum eine Datei nicht angehängt werden kann, oder null. */
export function checkFile(f: { name: string; size: number }, already: number): string | null {
  if (already >= MAX_PER_MESSAGE) return `Es sind höchstens ${MAX_PER_MESSAGE} Dateien pro Nachricht möglich.`;
  if (f.size === 0) return `„${f.name}“ ist leer.`;
  if (f.size > MAX_FILE_BYTES) return `„${f.name}“ ist mit ${formatSize(f.size)} zu groß (erlaubt sind ${formatSize(MAX_FILE_BYTES)}).`;
  return null;
}

/** Liest `content.attachments` eines Ereignisses; ungültige Einträge werden übergangen. */
export function attachmentsOf(content: Record<string, unknown>): AttachmentRef[] {
  const a = content.attachments;
  if (!Array.isArray(a)) return [];
  const out: AttachmentRef[] = [];
  for (const x of a) {
    if (!x || typeof x !== "object") continue;
    const r = x as Record<string, unknown>;
    if (typeof r.id === "string" && /^[A-Za-z0-9_-]{22}$/.test(r.id) && typeof r.name === "string" && typeof r.size === "number" && typeof r.type === "string") {
      out.push({ id: r.id, name: r.name, size: r.size, type: r.type });
    }
  }
  return out;
}

/** Eine Datei, die gerade hochgeladen wird oder schon hochgeladen ist und auf das Senden wartet. */
export interface Pending {
  localId: string;
  name: string;
  size: number;
  /** 0 bis 1 */
  progress: number;
  state: "uploading" | "ready" | "failed";
  error?: string;
  ref?: AttachmentRef;
}

/** Die Angaben, die mit der Nachricht gesendet werden: nur fertig hochgeladene, in der Reihenfolge der Auswahl. */
export function readyRefs(list: readonly Pending[]): AttachmentRef[] {
  return list.flatMap((p) => (p.state === "ready" && p.ref ? [p.ref] : []));
}

/** Darf gesendet werden? Mit Datei darf der Text leer sein, solange nichts mehr hochgeladen wird. */
export function canSend(text: string, list: readonly Pending[]): boolean {
  if (list.some((p) => p.state === "uploading")) return false;
  return text.trim() !== "" || readyRefs(list).length > 0;
}
