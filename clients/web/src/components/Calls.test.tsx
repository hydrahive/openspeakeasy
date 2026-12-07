// Komponententests (jsdom, kein echter Browser) für das sichtbare Klingeln und die Anrufleiste.
// Die Zustandsmaschine selbst ist in calls.test.ts erschöpfend geprüft; hier geht es um Rollen,
// aria-Labels und deutsche Texte (Barrierefreiheit wie im Rest: e2e-Tests nutzen getByRole).

import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { CallBar, CallEndedNotice, IncomingCallBanner } from "./Calls";
import type { Call, CallViewState } from "../calls";

function makeCall(partial: Partial<Call> = {}): Call {
  return { call_id: "c1", caller: "anna", callee: "bob", state: "ringing", muted: {}, started: Date.now(), ...partial };
}

describe("IncomingCallBanner", () => {
  it("zeigt 'ruft an' mit Annehmen/Ablehnen nur für den Angerufenen", () => {
    const view: CallViewState = { call: makeCall(), endedReason: null };
    render(<IncomingCallBanner view={view} me="bob" nameFor={(u) => u} onAccept={vi.fn()} onDecline={vi.fn()} />);
    expect(screen.getByRole("alertdialog", { name: "Eingehender Anruf" })).toBeTruthy();
    expect(screen.getByText(/anna/)).toBeTruthy();
    expect(screen.getByRole("button", { name: "Annehmen" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Ablehnen" })).toBeTruthy();
  });

  it("zeigt nichts für den Anrufer (der klingelt nicht, er ruft)", () => {
    const view: CallViewState = { call: makeCall(), endedReason: null };
    render(<IncomingCallBanner view={view} me="anna" nameFor={(u) => u} onAccept={vi.fn()} onDecline={vi.fn()} />);
    expect(screen.queryByRole("alertdialog")).toBeNull();
  });

  it("zeigt nichts ohne Anruf", () => {
    render(<IncomingCallBanner view={{ call: null, endedReason: null }} me="bob" nameFor={(u) => u} onAccept={vi.fn()} onDecline={vi.fn()} />);
    expect(screen.queryByRole("alertdialog")).toBeNull();
  });
});

describe("CallBar", () => {
  const noop = () => {};
  it("zeigt beim Klingeln den Anrufer-Zustand 'Ruft an …' für den Anrufer", () => {
    const view: CallViewState = { call: makeCall(), endedReason: null };
    render(<CallBar view={view} me="anna" nameFor={(u) => u} media="idle" route="unbekannt" onAccept={noop} onDecline={noop} onHangup={noop} onToggleMute={noop} muted={false} devices={[]} onSelectDevice={noop} />);
    expect(screen.getByRole("region", { name: "Anrufleiste" })).toBeTruthy();
    expect(screen.getByText("Ruft an …")).toBeTruthy();
  });

  it("zeigt beim Klingeln 'Klingelt …' und Annehmen/Ablehnen für den Angerufenen", () => {
    const view: CallViewState = { call: makeCall(), endedReason: null };
    render(<CallBar view={view} me="bob" nameFor={(u) => u} media="idle" route="unbekannt" onAccept={noop} onDecline={noop} onHangup={noop} onToggleMute={noop} muted={false} devices={[]} onSelectDevice={noop} />);
    expect(screen.getByRole("status").textContent).toBe("Klingelt …");
    expect(screen.getByRole("button", { name: "Annehmen" })).toBeTruthy();
  });

  it("trägt data-ringing=\"incoming\" beim Angerufenen, \"outgoing\" beim Anrufer, nichts im aktiven Gespräch", () => {
    const ringing: CallViewState = { call: makeCall(), endedReason: null };
    const { rerender } = render(<CallBar view={ringing} me="bob" nameFor={(u) => u} media="idle" route="unbekannt" onAccept={noop} onDecline={noop} onHangup={noop} onToggleMute={noop} muted={false} devices={[]} onSelectDevice={noop} />);
    expect(screen.getByRole("region", { name: "Anrufleiste" }).getAttribute("data-ringing")).toBe("incoming");
    rerender(<CallBar view={ringing} me="anna" nameFor={(u) => u} media="idle" route="unbekannt" onAccept={noop} onDecline={noop} onHangup={noop} onToggleMute={noop} muted={false} devices={[]} onSelectDevice={noop} />);
    expect(screen.getByRole("region", { name: "Anrufleiste" }).getAttribute("data-ringing")).toBe("outgoing");
    const active: CallViewState = { call: makeCall({ state: "active" }), endedReason: null };
    rerender(<CallBar view={active} me="bob" nameFor={(u) => u} media="connected" route="unbekannt" onAccept={noop} onDecline={noop} onHangup={noop} onToggleMute={noop} muted={false} devices={[]} onSelectDevice={noop} />);
    expect(screen.getByRole("region", { name: "Anrufleiste" }).hasAttribute("data-ringing")).toBe(false);
  });

  it("zeigt Dauer, Route, Stumm-Zustand beider Seiten während eines aktiven Gesprächs", () => {
    const view: CallViewState = { call: makeCall({ state: "active", muted: { anna: true } }), endedReason: null };
    render(<CallBar view={view} me="bob" nameFor={(u) => u} media="connected" route="direkt (UDP)" onAccept={noop} onDecline={noop} onHangup={noop} onToggleMute={noop} muted={false} devices={[]} onSelectDevice={noop} />);
    expect(screen.getByLabelText("Dauer")).toBeTruthy();
    expect(screen.getByLabelText("Verbindungsroute").textContent).toContain("direkt (UDP)");
    expect(screen.getByText("anna ist stumm")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Stummschalten" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Auflegen" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Stummschalten" }).getAttribute("aria-pressed")).toBe("false");
  });

  it("zeigt 'Stumm aufheben', wenn man selbst stumm ist", () => {
    const view: CallViewState = { call: makeCall({ state: "active" }), endedReason: null };
    render(<CallBar view={view} me="bob" nameFor={(u) => u} media="connected" route="unbekannt" onAccept={noop} onDecline={noop} onHangup={noop} onToggleMute={noop} muted={true} devices={[]} onSelectDevice={noop} />);
    expect(screen.getByRole("button", { name: "Stumm aufheben" }).getAttribute("aria-pressed")).toBe("true");
  });

  it("zeigt 'Medienserver nicht verfügbar' statt eines stillen Fehlers (Phase-1-Grenze)", () => {
    const view: CallViewState = { call: makeCall({ state: "active" }), endedReason: null };
    render(<CallBar view={view} me="bob" nameFor={(u) => u} media="unavailable" route="unbekannt" onAccept={noop} onDecline={noop} onHangup={noop} onToggleMute={noop} muted={false} devices={[]} onSelectDevice={noop} />);
    expect(screen.getByText("Medienserver nicht verfügbar.")).toBeTruthy();
  });

  it("zeigt nichts ohne Anruf", () => {
    render(<CallBar view={{ call: null, endedReason: null }} me="bob" nameFor={(u) => u} media="idle" route="unbekannt" onAccept={noop} onDecline={noop} onHangup={noop} onToggleMute={noop} muted={false} devices={[]} onSelectDevice={noop} />);
    expect(screen.queryByRole("region", { name: "Anrufleiste" })).toBeNull();
  });
});

describe("CallEndedNotice", () => {
  it("zeigt den Beendigungsgrund auf Deutsch mit Bestätigen-Schaltfläche", () => {
    render(<CallEndedNotice reason="timeout" micError={null} onDismissReason={vi.fn()} onDismissMicError={vi.fn()} />);
    expect(screen.getByText("Anruf nicht angenommen.")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Verstanden" })).toBeTruthy();
  });

  it("zeigt den Mikrofon-Fehler vorrangig vor dem Beendigungsgrund", () => {
    render(<CallEndedNotice reason="hangup" micError="Der Zugriff auf das Mikrofon wurde verweigert." onDismissReason={vi.fn()} onDismissMicError={vi.fn()} />);
    expect(screen.getByRole("alert").textContent).toContain("Mikrofon");
  });

  it("zeigt nichts ohne Grund und ohne Fehler", () => {
    render(<CallEndedNotice reason={null} micError={null} onDismissReason={vi.fn()} onDismissMicError={vi.fn()} />);
    expect(screen.queryByRole("status")).toBeNull();
    expect(screen.queryByRole("alert")).toBeNull();
  });
});
