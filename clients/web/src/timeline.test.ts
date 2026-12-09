import { describe, expect, it } from "vitest";
import { derive, mentionsOf, TYPE_DELETE, TYPE_EDIT, TYPE_MESSAGE, TYPE_ROOM_CREATED } from "./timeline";
import type { WireEvent } from "./api";

const id = (n: string) => ("$" + n.padEnd(43, "_")).slice(0, 44);

function ev(seq: number, sender: string, type: string, content: Record<string, unknown>, extra: Partial<WireEvent> = {}): WireEvent {
  return {
    event_id: id("e" + seq),
    room_id: "!r:a.example.org",
    seq,
    sender,
    device_id: "D0123456789abcdef",
    type,
    content,
    content_hash: "H".repeat(43),
    content_salt: "S".repeat(22),
    thread_root: "",
    target: "",
    enc: "clear",
    ts: 1700000000000 + seq,
    prev_hash: "",
    sig: "G".repeat(86),
    ...extra,
  };
}
const A = "@anna:a.example.org";
const B = "@bob:a.example.org";

const created = ev(1, A, TYPE_ROOM_CREATED, { name: "x", visibility: "community" });
const msg = (seq: number, who: string, body: string, thread = "") => ev(seq, who, TYPE_MESSAGE, thread ? { body, thread_root: thread } : { body }, { thread_root: thread });
const edit = (seq: number, who: string, target: string, body: string) => ev(seq, who, TYPE_EDIT, { target, body }, { target });
const del = (seq: number, who: string, target: string) => ev(seq, who, TYPE_DELETE, { target }, { target });
const redact = (e: WireEvent): WireEvent => ({ ...e, content: {}, content_salt: "" });

describe("derive", () => {
  it("zeigt Nachrichten in Reihenfolge der Position, unabhängig von der Ankunftsreihenfolge", () => {
    const a = msg(2, A, "eins");
    const b = msg(3, B, "zwei");
    const v1 = derive([created, a, b]);
    const v2 = derive([b, created, a]);
    expect(v1.main.map((i) => (i.kind === "message" ? i.msg.body : i.text))).toEqual(["Raum angelegt.", "eins", "zwei"]);
    expect(v2.main.map((i) => (i.kind === "message" ? i.msg.body : i.text))).toEqual(["Raum angelegt.", "eins", "zwei"]);
  });

  it("die jüngste Bearbeitung gilt und die Nachricht ist als bearbeitet markiert", () => {
    const a = msg(2, A, "alt");
    const v = derive([a, edit(3, A, a.event_id, "neu"), edit(4, A, a.event_id, "neuer")]);
    const m = v.byId.get(a.event_id)!;
    expect(m.body).toBe("neuer");
    expect(m.edited).toBe(true);
    // gleiche Bestand, andere Ankunft: gleiches Ergebnis
    const w = derive([edit(4, A, a.event_id, "neuer"), edit(3, A, a.event_id, "neu"), a]);
    expect(w.byId.get(a.event_id)!.body).toBe("neuer");
  });

  it("Bearbeitungen anderer werden ignoriert, auch wenn der Server sie (fälschlich) lieferte", () => {
    const a = msg(2, A, "Annas Text");
    const v = derive([a, edit(3, B, a.event_id, "Bobs Text")]);
    expect(v.byId.get(a.event_id)!.body).toBe("Annas Text");
    expect(v.byId.get(a.event_id)!.edited).toBe(false);
  });

  it("eine Bearbeitung vor der Nachricht (unmögliche Reihenfolge) wird ignoriert", () => {
    const a = msg(5, A, "später");
    const v = derive([a, edit(3, A, a.event_id, "vorher")]);
    expect(v.byId.get(a.event_id)!.body).toBe("später");
  });

  it("Löschen: kein Text mehr, als gelöscht markiert; Bearbeitung danach belebt nichts wieder", () => {
    const a = msg(2, A, "Geheimnis");
    const v = derive([a, del(3, A, a.event_id), edit(4, A, a.event_id, "wieder da")]);
    const m = v.byId.get(a.event_id)!;
    expect(m.deleted).toBe(true);
    expect(m.body).toBe("");
    expect(m.edited).toBe(false);
  });

  it("Löschen eines anderen wird ignoriert", () => {
    const a = msg(2, A, "bleibt");
    const v = derive([a, del(3, B, a.event_id)]);
    expect(v.byId.get(a.event_id)!.deleted).toBe(false);
    expect(v.byId.get(a.event_id)!.body).toBe("bleibt");
  });

  it("der Mensch löscht die Nachricht seines Agenten; bearbeiten darf er sie nicht; ein Fremder löscht sie nicht", () => {
    const BOT = "@bot_von_anna:a.example.org";
    const a = msg(2, BOT, "Test vom Agenten");
    const v1 = derive([a, edit(3, A, a.event_id, "umformuliert"), del(4, B, a.event_id)]);
    expect(v1.byId.get(a.event_id)!.body).toBe("Test vom Agenten");
    expect(v1.byId.get(a.event_id)!.deleted).toBe(false);
    const v2 = derive([a, del(3, A, a.event_id)]);
    expect(v2.byId.get(a.event_id)!.deleted).toBe(true);
  });

  it("geschwärzte Ereignisse (vom Server nach dem Löschen) zeigen keinen Text und lassen sich nicht auflösen", () => {
    const a = redact(msg(2, A, "Geheimnis"));
    const e1 = redact(edit(3, A, id("e2"), "auch geheim"));
    const d = del(4, A, id("e2"));
    const v = derive([created, a, e1, d]);
    const m = v.byId.get(a.event_id)!;
    expect(m.deleted).toBe(true);
    expect(m.body).toBe("");
    expect(m.edited).toBe(false); // geschwärzte Bearbeitung zählt nicht
  });

  it("eine geschwärzte Bearbeitung löscht den Text einer (noch vorhandenen) Nachricht nicht und markiert sie nicht", () => {
    // Unmöglicher Zustand (der Server schwärzt Bearbeitungen nur zusammen mit der Nachricht), aber der Client darf
    // dann nicht den Text der Nachricht durch einen leeren ersetzen.
    const a = msg(2, A, "bleibt sichtbar");
    const v = derive([a, redact(edit(3, A, a.event_id, "wird nie angezeigt"))]);
    const m = v.byId.get(a.event_id)!;
    expect(m.body).toBe("bleibt sichtbar");
    expect(m.edited).toBe(false);
    expect(m.deleted).toBe(false);
  });

  it("Fäden: Antworten erscheinen nicht im Hauptverlauf, der Zähler am Ursprung stimmt", () => {
    const q = msg(2, A, "Frage");
    const r1 = msg(3, B, "Antwort 1", q.event_id);
    const r2 = msg(4, A, "Antwort 2", q.event_id);
    const other = msg(5, B, "etwas anderes");
    const v = derive([created, q, r1, r2, other]);
    expect(v.main.filter((i) => i.kind === "message").map((i) => (i as { msg: { body: string } }).msg.body)).toEqual(["Frage", "etwas anderes"]);
    expect(v.byId.get(q.event_id)!.replyCount).toBe(2);
    expect(v.threads.get(q.event_id)!.map((m) => m.body)).toEqual(["Antwort 1", "Antwort 2"]);
    expect(v.byId.get(other.event_id)!.replyCount).toBe(0);
  });

  it("Fäden: gelöschte Antworten bleiben im Faden (ohne Text) und zählen nicht mehr mit; nie im Hauptverlauf", () => {
    const q = msg(2, A, "Frage");
    const r1 = redact(msg(3, B, "Antwort mit Passwort", q.event_id));
    const r2 = msg(4, A, "Antwort 2", q.event_id);
    const v = derive([q, r1, r2, del(5, B, r1.event_id)]);
    expect(v.byId.get(q.event_id)!.replyCount).toBe(1);
    const thread = v.threads.get(q.event_id)!;
    expect(thread).toHaveLength(2);
    expect(thread[0]!.deleted).toBe(true);
    expect(thread[0]!.body).toBe("");
    expect(v.main.filter((i) => i.kind === "message")).toHaveLength(1);
  });

  it("Fäden: Wird der Ursprung gelöscht, bleiben die Antworten bestehen", () => {
    const q = msg(2, A, "Frage");
    const r = msg(3, B, "Antwort", q.event_id);
    const v = derive([q, r, del(4, A, q.event_id)]);
    expect(v.byId.get(q.event_id)!.deleted).toBe(true);
    expect(v.threads.get(q.event_id)!.map((m) => m.body)).toEqual(["Antwort"]);
    expect(v.byId.get(q.event_id)!.replyCount).toBe(1);
  });

  it("Fäden: Antwort, deren Ursprung nicht geladen ist, taucht nicht im Hauptverlauf auf", () => {
    const r = msg(9, B, "Antwort auf Altes", id("nichtgeladen"));
    const v = derive([r, msg(10, A, "normal")]);
    expect(v.main.filter((i) => i.kind === "message")).toHaveLength(1);
    expect(v.threads.get(id("nichtgeladen"))).toHaveLength(1);
  });

  it("Bearbeiten einer Antwort ändert den Faden nicht", () => {
    const q = msg(2, A, "Frage");
    const r = msg(3, B, "Antwort", q.event_id);
    const v = derive([q, r, edit(4, B, r.event_id, "Antwort, besser")]);
    expect(v.byId.get(r.event_id)!.threadRoot).toBe(q.event_id);
    expect(v.byId.get(r.event_id)!.body).toBe("Antwort, besser");
    expect(v.main.filter((i) => i.kind === "message")).toHaveLength(1);
  });

  it("das Ergebnis hängt nicht von der Reihenfolge ab (zufällige Umordnungen)", () => {
    const q = msg(2, A, "Frage");
    const r1 = msg(3, B, "R1", q.event_id);
    const r2 = msg(4, A, "R2", q.event_id);
    const all = [created, q, r1, r2, edit(5, A, q.event_id, "Frage 2"), del(6, B, r1.event_id), msg(7, A, "frei"), edit(8, A, id("e7"), "frei 2")];
    const summary = (v: ReturnType<typeof derive>) =>
      JSON.stringify([
        v.main.map((i) => (i.kind === "message" ? [i.msg.root.seq, i.msg.body, i.msg.edited, i.msg.deleted, i.msg.replyCount] : [i.seq])),
        [...v.threads.entries()].map(([k, l]) => [k, l.map((m) => [m.root.seq, m.body, m.deleted])]),
      ]);
    const base = summary(derive(all));
    let seed = 42;
    const rnd = () => ((seed = (seed * 1664525 + 1013904223) % 4294967296) / 4294967296);
    for (let i = 0; i < 200; i++) {
      const shuffled = [...all].sort(() => rnd() - 0.5);
      expect(summary(derive(shuffled))).toBe(base);
    }
  });

  it("Systemereignisse und unbekannte Typen stören nicht", () => {
    const v = derive([created, ev(2, A, "chat.reaction.v1", {}), msg(3, A, "x")]);
    expect(v.main).toHaveLength(2);
  });
});


describe("mentionsOf und Message.mentions", () => {
  it("liest Benutzernamen aus content.mentions und ignoriert Fremdes", () => {
    const e = ev(2, A, TYPE_MESSAGE, { body: "@bob", mentions: ["@bob:a.example.org", "@bob:a.example.org", 5, "kaputt", "@X:a.example.org"] });
    expect(mentionsOf(e)).toEqual(["bob"]);
    expect(mentionsOf(ev(2, A, TYPE_MESSAGE, { body: "x" }))).toEqual([]);
    expect(mentionsOf(ev(2, A, TYPE_MESSAGE, { body: "x", mentions: "bob" }))).toEqual([]);
  });
  it("hängt die Erwähnungen an die Nachricht; eine Bearbeitung ändert sie nicht; eine Löschung leert sie", () => {
    const m = ev(2, A, TYPE_MESSAGE, { body: "@bob hallo", mentions: ["@bob:a.example.org"] });
    const edit = ev(3, A, TYPE_EDIT, { target: m.event_id, body: "anderer Text" }, { target: m.event_id });
    expect(derive([created, m, edit]).byId.get(m.event_id)!.mentions).toEqual(["bob"]);
    const gone = { ...m, content: {}, content_salt: "" };
    expect(derive([created, gone]).byId.get(m.event_id)!.mentions).toEqual([]);
  });
});
