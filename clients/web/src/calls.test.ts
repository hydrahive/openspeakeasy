import { describe, expect, it } from "vitest";
import {
  callErrorText,
  dismissEnded,
  initialCallState,
  isMuted,
  isRingingFor,
  otherParty,
  reasonText,
  reduceCall,
  type Call,
  type CallMessage,
} from "./calls";

function makeCall(partial: Partial<Call> = {}): Call {
  return { call_id: "c1", caller: "anna", callee: "bob", state: "ringing", muted: {}, started: 1700000000000, ...partial };
}

describe("reduceCall", () => {
  it("call_ring setzt den klingelnden Anruf (für den Angerufenen)", () => {
    const msg: CallMessage = { type: "call_ring", call: makeCall() };
    const next = reduceCall(initialCallState, msg, "bob");
    expect(next.call).toEqual(msg.call);
    expect(next.endedReason).toBeNull();
  });

  it("ein neu geöffneter Tab bekommt einen laufenden Anruf sofort über call_state geliefert", () => {
    const msg: CallMessage = { type: "call_state", call: makeCall({ state: "active" }) };
    const next = reduceCall(initialCallState, msg, "bob");
    expect(next.call?.state).toBe("active");
  });

  it("ein neu geöffneter Tab bekommt einen klingelnden Anruf sofort geliefert", () => {
    const msg: CallMessage = { type: "call_state", call: makeCall({ state: "ringing" }) };
    const next = reduceCall(initialCallState, msg, "bob");
    expect(next.call?.state).toBe("ringing");
  });

  it("answered_elsewhere beendet nur die Anzeige dieses Tabs, nicht den Anruf selbst", () => {
    const ringing = reduceCall(initialCallState, { type: "call_ring", call: makeCall() }, "bob");
    const next = reduceCall(ringing, { type: "call_state", call: makeCall({ state: "active" }), reason: "answered_elsewhere" }, "bob");
    expect(next.call).toBeNull();
    expect(next.endedReason).toBeNull(); // kein "Ende" für den Nutzer, kein Hinweistext
  });

  it("answered_elsewhere auf einem Tab, der einen ANDEREN Anruf zeigt, ändert nichts (Verteidigung gegen Verwechslung)", () => {
    const other = reduceCall(initialCallState, { type: "call_ring", call: makeCall({ call_id: "anders" }) }, "bob");
    const next = reduceCall(other, { type: "call_state", call: makeCall({ state: "active" }), reason: "answered_elsewhere" }, "bob");
    expect(next.call?.call_id).toBe("anders");
  });

  it.each(["hangup", "declined", "timeout", "gone", "cancelled"] as const)("call_state ended mit Grund %s beendet den Anruf und merkt den Grund", (reason) => {
    const active = reduceCall(initialCallState, { type: "call_state", call: makeCall({ state: "active" }) }, "bob");
    const next = reduceCall(active, { type: "call_state", call: makeCall({ state: "ended" }), reason }, "bob");
    expect(next.call).toBeNull();
    expect(next.endedReason).toBe(reason);
  });

  it("ack ohne reason (leerer String) bei ended setzt keinen Grund", () => {
    const active = reduceCall(initialCallState, { type: "call_state", call: makeCall({ state: "active" }) }, "bob");
    const next = reduceCall(active, { type: "call_state", call: makeCall({ state: "ended" }), reason: "" }, "bob");
    expect(next.call).toBeNull();
    expect(next.endedReason).toBeNull();
  });

  it("call_state aktualisiert muted beider Seiten während des Gesprächs", () => {
    const active = reduceCall(initialCallState, { type: "call_state", call: makeCall({ state: "active" }) }, "bob");
    const next = reduceCall(active, { type: "call_state", call: makeCall({ state: "active", muted: { anna: true, bob: false } }) }, "bob");
    expect(next.call?.muted).toEqual({ anna: true, bob: false });
    const next2 = reduceCall(next, { type: "call_state", call: makeCall({ state: "active", muted: { anna: true, bob: true } }) }, "bob");
    expect(next2.call?.muted).toEqual({ anna: true, bob: true });
  });

  it("dismissEnded löscht den gemerkten Grund", () => {
    const withReason = { call: null, endedReason: "hangup" as const };
    expect(dismissEnded(withReason)).toEqual({ call: null, endedReason: null });
    expect(dismissEnded(initialCallState)).toBe(initialCallState); // keine neue Referenz ohne Änderung
  });
});

describe("Hilfsfunktionen", () => {
  it("isRingingFor erkennt den Angerufenen", () => {
    const c = makeCall();
    expect(isRingingFor(c, "bob")).toBe(true);
    expect(isRingingFor(c, "anna")).toBe(false);
    expect(isRingingFor({ ...c, state: "active" }, "bob")).toBe(false);
  });

  it("otherParty liefert die Gegenseite", () => {
    const c = makeCall();
    expect(otherParty(c, "anna")).toBe("bob");
    expect(otherParty(c, "bob")).toBe("anna");
  });

  it("isMuted liest aus der Landkarte, fehlender Eintrag = nicht stumm", () => {
    const c = makeCall({ muted: { anna: true } });
    expect(isMuted(c, "anna")).toBe(true);
    expect(isMuted(c, "bob")).toBe(false);
  });

  it("reasonText liefert deutsche Texte für jeden Grund", () => {
    expect(reasonText("hangup")).toContain("beendet");
    expect(reasonText("declined")).toContain("abgelehnt");
    expect(reasonText("timeout")).toContain("nicht angenommen");
    expect(reasonText("gone")).toContain("Verbindung");
    expect(reasonText("cancelled")).toContain("zurückgenommen");
    expect(reasonText(null)).toContain("beendet");
  });

  it("callErrorText deckt alle Protokoll-Fehlercodes verständlich ab", () => {
    expect(callErrorText("call_self")).toContain("dich selbst");
    expect(callErrorText("call_offline", "Bob")).toBe("Bob ist gerade nicht online.");
    expect(callErrorText("call_busy", "Bob")).toBe("Bob ist gerade in einem Gespräch.");
    expect(callErrorText("forbidden")).toContain("Berechtigung");
    expect(callErrorText("call_not_found")).toContain("nicht (mehr)");
    expect(callErrorText("call_not_callee")).toContain("Angerufene");
    expect(callErrorText("call_not_participant")).toContain("beteiligt");
    expect(callErrorText("call_wrong_state")).toContain("Zustand");
    expect(callErrorText("media_unavailable")).toContain("Medienserver");
    expect(callErrorText("media_join_failed")).toContain("Beitritt");
    expect(callErrorText("media_not_joined")).toContain("Medienserver");
    expect(callErrorText("media_signal_failed")).toContain("Signalisierung");
    expect(callErrorText("invalid_input")).toContain("ungültig");
    expect(callErrorText("irgendwas_unbekanntes")).toBe("Das hat nicht geklappt.");
  });
});
