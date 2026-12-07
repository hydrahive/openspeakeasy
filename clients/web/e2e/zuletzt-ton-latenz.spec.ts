import { expect, test, type Page } from "@playwright/test";
import { openDM, signUp } from "./helpers";

// Nachweis des T10-Echttests (07.12., VPS, b5882c1): künstliche Verzögerung von 300-800 ms auf JEDER
// Signalisierungsnachricht (WS-Nachrichten "media_signal", also offer/answer/candidate), unabhängig je
// Nachricht (wie eine echte, schwankende Netzlatenz) -- genau der Mechanismus aus internal/media/
// glare_latency_test.go, hier end-to-end im echten Browser statt mit zwei Pion-Clients. Ohne den Fix
// (ICE-Kandidaten puffern statt verwerfen) bleibt B unter dieser Verzögerung regelmäßig ohne Ton oder sogar
// unverbunden, weil früh gesammelte Kandidaten vor der zugehörigen Remote-Beschreibung ankommen und sonst
// verworfen würden. Mit Fix kommt der Ton trotzdem an (kann etwas länger dauern als ohne Latenz).

const bar = (p: Page) => p.getByRole("region", { name: "Anrufleiste" });

async function receivedAudioBytes(p: Page): Promise<number> {
  return p.evaluate(async () => {
    const pcs = (window as unknown as { __pcs?: RTCPeerConnection[] }).__pcs ?? [];
    let total = 0;
    for (const pc of pcs) {
      const stats = await pc.getStats();
      stats.forEach((s) => {
        if (s.type === "inbound-rtp" && s.kind === "audio") total += Number(s.bytesReceived ?? 0);
      });
    }
    return total;
  });
}

async function trackPeerConnections(p: Page): Promise<void> {
  await p.addInitScript(() => {
    const O = window.RTCPeerConnection;
    const list: RTCPeerConnection[] = [];
    (window as unknown as { __pcs: RTCPeerConnection[] }).__pcs = list;
    window.RTCPeerConnection = function (...args: ConstructorParameters<typeof RTCPeerConnection>) {
      const pc = new O(...args);
      list.push(pc);
      return pc;
    } as unknown as typeof RTCPeerConnection;
    window.RTCPeerConnection.prototype = O.prototype;
  });
}

/**
 * Verzögert JEDE gesendete und empfangene WebSocket-Nachricht vom Typ `media_signal` um eine eigene,
 * zufällige Zeit aus [300ms, 800ms] (Auftrag Punkt 1) -- wie media_signal über eine echte, schwankende
 * Verbindung zum VPS statt über Loopback. Andere Nachrichten (call_*, Chat, …) bleiben unverändert, damit
 * der Rest des Tests (Annehmen, Anzeige) nicht unnötig langsam wird.
 */
async function delaySignalingMessages(p: Page): Promise<void> {
  await p.addInitScript(() => {
    const OWS = window.WebSocket;
    const rand = () => 300 + Math.floor(Math.random() * 501);
    class DelayedWebSocket extends OWS {
      send(data: Parameters<WebSocket["send"]>[0]): void {
        let delayed = false;
        if (typeof data === "string") {
          try {
            const m = JSON.parse(data) as { type?: string };
            if (m.type === "media_signal") delayed = true;
          } catch {
            /* keine JSON-Nachricht: unverändert senden */
          }
        }
        if (delayed) {
          setTimeout(() => OWS.prototype.send.call(this, data), rand());
        } else {
          OWS.prototype.send.call(this, data);
        }
      }
      set onmessage(handler: ((ev: MessageEvent) => void) | null) {
        if (!handler) {
          super.onmessage = null;
          return;
        }
        super.onmessage = (ev: MessageEvent) => {
          let delayed = false;
          if (typeof ev.data === "string") {
            try {
              const m = JSON.parse(ev.data) as { type?: string };
              if (m.type === "media_signal") delayed = true;
            } catch {
              /* keine JSON-Nachricht: unverändert zustellen */
            }
          }
          if (delayed) {
            setTimeout(() => handler(ev), rand());
          } else {
            handler(ev);
          }
        };
      }
      get onmessage(): ((ev: MessageEvent) => void) | null {
        return super.onmessage;
      }
    }
    window.WebSocket = DelayedWebSocket as unknown as typeof WebSocket;
  });
}

test.describe.serial("Gespräch mit Ton unter künstlicher Signalisierungslatenz (T10-Nachweis)", () => {
  test("A ruft B an, B nimmt an: trotz 300-800ms Latenz je media_signal-Nachricht kommt beidseitig Ton an", async ({ browser }) => {
    const ctxA = await browser.newContext({ permissions: ["microphone"] });
    const ctxB = await browser.newContext({ permissions: ["microphone"] });
    const a = await ctxA.newPage();
    const b = await ctxB.newPage();
    await trackPeerConnections(a);
    await trackPeerConnections(b);
    await delaySignalingMessages(a);
    await delaySignalingMessages(b);
    await signUp(a, "owner", "owtl1");
    await signUp(b, "member", "metl1");
    await openDM(b, "owtl1");
    await openDM(a, "metl1");

    await a.getByRole("button", { name: "metl1 anrufen" }).click();
    await b.getByRole("alertdialog", { name: "Eingehender Anruf" }).getByRole("button", { name: "Annehmen" }).click();

    // Großzügiges Zeitfenster: die künstliche Latenz verlangsamt jede Signalisierungsrunde um bis zu 0.8s,
    // und mehrere Runden (Angebot, Antwort, mehrere Kandidaten) summieren sich.
    await expect(bar(a)).toContainText("Verbunden", { timeout: 30_000 });
    await expect(bar(b)).toContainText("Verbunden", { timeout: 30_000 });

    // Der eigentliche Nachweis (T10): trotz Latenz kommt wirklich Ton an, auf BEIDEN Seiten.
    await expect.poll(() => receivedAudioBytes(a), { timeout: 30_000, message: "A empfängt kein Audio (T10-Fehlerbild unter Latenz)" }).toBeGreaterThan(2000);
    await expect.poll(() => receivedAudioBytes(b), { timeout: 30_000, message: "B empfängt kein Audio (T10-Fehlerbild unter Latenz)" }).toBeGreaterThan(2000);

    await bar(a).getByRole("button", { name: "Auflegen" }).click();
    await expect(bar(a)).toHaveCount(0, { timeout: 10_000 });
    await expect(bar(b)).toHaveCount(0, { timeout: 10_000 });
  });
});
