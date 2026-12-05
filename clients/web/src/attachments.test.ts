import { describe, expect, it } from "vitest";
import { attachmentsOf, canSend, checkFile, formatSize, isInlineImage, MAX_FILE_BYTES, MAX_PER_MESSAGE, readyRefs, type Pending } from "./attachments";

const ID = "AAAAAAAAAAAAAAAAAAAAAA";
const ref = { id: ID, name: "a.png", size: 10, type: "image/png" };
const p = (state: Pending["state"], withRef = true): Pending => ({ localId: state, name: "a", size: 1, progress: 1, state, ref: withRef ? ref : undefined });

describe("formatSize", () => {
  it("schreibt deutsch und mit Basis 1024", () => {
    expect(formatSize(0)).toBe("0 Bytes");
    expect(formatSize(1)).toBe("1 Byte");
    expect(formatSize(1023)).toBe("1023 Bytes");
    expect(formatSize(1024)).toBe("1 KB");
    expect(formatSize(1536)).toBe("1,5 KB");
    expect(formatSize(MAX_FILE_BYTES)).toBe("25 MB");
    expect(formatSize(1024 ** 3)).toBe("1 GB");
    expect(formatSize(-1)).toBe("");
  });
});

describe("checkFile", () => {
  it("nimmt die Grenze genau", () => {
    expect(checkFile({ name: "x", size: MAX_FILE_BYTES }, 0)).toBeNull();
    expect(checkFile({ name: "x", size: MAX_FILE_BYTES + 1 }, 0)).toMatch(/zu groß/);
  });
  it("lehnt leere Dateien und zu viele ab", () => {
    expect(checkFile({ name: "leer.txt", size: 0 }, 0)).toMatch(/leer/);
    expect(checkFile({ name: "x", size: 1 }, MAX_PER_MESSAGE - 1)).toBeNull();
    expect(checkFile({ name: "x", size: 1 }, MAX_PER_MESSAGE)).toMatch(/höchstens/);
  });
});

describe("isInlineImage", () => {
  it("lässt nur sichere Bildtypen zu, kein SVG", () => {
    for (const t of ["image/png", "image/jpeg", "image/gif", "image/webp"]) expect(isInlineImage(t)).toBe(true);
    for (const t of ["image/svg+xml", "text/html", "application/pdf", ""]) expect(isInlineImage(t)).toBe(false);
  });
});

describe("attachmentsOf", () => {
  it("liest gültige Angaben und übergeht den Rest", () => {
    expect(attachmentsOf({ attachments: [ref, { id: "../x", name: "b", size: 1, type: "t" }, null, 5, { id: ID, name: 1, size: 1, type: "t" }] })).toEqual([ref]);
    expect(attachmentsOf({})).toEqual([]);
    expect(attachmentsOf({ attachments: "x" })).toEqual([]);
  });
});

describe("Senden mit Dateien", () => {
  it("wartet, solange etwas hochgeladen wird", () => {
    expect(canSend("hallo", [p("uploading", false)])).toBe(false);
    expect(canSend("", [p("ready"), p("uploading", false)])).toBe(false);
  });
  it("erlaubt eine Datei ohne Text, aber nicht gar nichts", () => {
    expect(canSend("", [p("ready")])).toBe(true);
    expect(canSend("  ", [])).toBe(false);
    expect(canSend("", [p("failed", false)])).toBe(false);
    expect(canSend("text", [p("failed", false)])).toBe(true);
  });
  it("schickt nur fertige Dateien mit", () => {
    expect(readyRefs([p("failed", false), p("ready"), p("uploading", false)])).toEqual([ref]);
  });
});
