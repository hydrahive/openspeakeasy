import { describe, expect, it } from "vitest";
import { listInputDevices, microphoneErrorText, routeFromStats } from "./media";

describe("routeFromStats", () => {
  it("liefert unbekannt ohne ausgewähltes Kandidatenpaar", () => {
    expect(routeFromStats([])).toBe("unbekannt");
  });

  it("erkennt direkt (UDP)", () => {
    const stats = [
      { type: "candidate-pair", selected: true, localCandidateId: "l1" },
      { type: "local-candidate", id: "l1", protocol: "udp", candidateType: "host" },
    ];
    expect(routeFromStats(stats)).toBe("direkt (UDP)");
  });

  it("erkennt direkt (TCP)", () => {
    const stats = [
      { type: "candidate-pair", nominated: true, localCandidateId: "l1" },
      { type: "local-candidate", id: "l1", protocol: "tcp", candidateType: "host" },
    ];
    expect(routeFromStats(stats)).toBe("direkt (TCP)");
  });

  it("erkennt Relay unabhängig vom Protokoll", () => {
    const stats = [
      { type: "candidate-pair", selected: true, localCandidateId: "l1" },
      { type: "local-candidate", id: "l1", protocol: "udp", candidateType: "relay" },
    ];
    expect(routeFromStats(stats)).toBe("Relay");
  });

  it("liefert unbekannt, wenn der lokale Kandidat zum Paar fehlt", () => {
    const stats = [{ type: "candidate-pair", selected: true, localCandidateId: "fehlt" }];
    expect(routeFromStats(stats)).toBe("unbekannt");
  });
});

describe("microphoneErrorText", () => {
  it("erklärt verweigerten Zugriff mit Hinweis auf die Browsereinstellungen", () => {
    const e = new Error("nope");
    e.name = "NotAllowedError";
    expect(microphoneErrorText(e)).toContain("verweigert");
    expect(microphoneErrorText(e)).toContain("Browsereinstellungen");
  });

  it("erklärt fehlendes Gerät", () => {
    const e = new Error("x");
    e.name = "NotFoundError";
    expect(microphoneErrorText(e)).toContain("kein Mikrofon");
  });

  it("erklärt belegtes Gerät", () => {
    const e = new Error("x");
    e.name = "NotReadableError";
    expect(microphoneErrorText(e)).toContain("belegt");
  });

  it("hat einen Standardtext für Unbekanntes", () => {
    expect(microphoneErrorText(new Error("?"))).toContain("Mikrofon");
    expect(microphoneErrorText("kein Error-Objekt")).toContain("Mikrofon");
  });
});

describe("listInputDevices", () => {
  it("filtert auf Audioeingänge und nummeriert Geräte ohne Label", () => {
    const devices = [
      { kind: "audiooutput", deviceId: "o1", label: "" },
      { kind: "audioinput", deviceId: "a1", label: "" },
      { kind: "audioinput", deviceId: "a2", label: "Headset" },
      { kind: "videoinput", deviceId: "v1", label: "Kamera" },
    ];
    expect(listInputDevices(devices)).toEqual([
      { deviceId: "a1", label: "Mikrofon 1" },
      { deviceId: "a2", label: "Headset" },
    ]);
  });

  it("liefert eine leere Liste ohne Audioeingänge", () => {
    expect(listInputDevices([{ kind: "videoinput", deviceId: "v1", label: "x" }])).toEqual([]);
  });
});
