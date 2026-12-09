// Einfaches Routing über das Fragment der Adresse (#/…). Das Fragment wird vom Browser nie an den
// Server gesendet: Ein Einladungstoken in #/einladung/<token> landet so in keinem Server-Protokoll.
import { useEffect, useState } from "react";

export type Route =
  | { name: "home" }
  | { name: "login" }
  | { name: "invite"; token: string }
  | { name: "devices" }
  | { name: "invites" }
  | { name: "password" }
  | { name: "backup" }
  | { name: "notify" }
  | { name: "admin" }
  | { name: "agents" }
  | { name: "room"; id: string }
  | { name: "setup" };

export function parseRoute(hash: string): Route {
  const h = hash.replace(/^#\/?/, "");
  const [first = "", ...rest] = h.split("/");
  switch (first) {
    case "einrichtung":
      return { name: "setup" };
    case "anmelden":
      return { name: "login" };
    case "einladung": {
      let token = rest.join("/");
      try {
        token = decodeURIComponent(token);
      } catch {
        /* unverändert lassen */
      }
      return { name: "invite", token };
    }
    case "geraete":
      return { name: "devices" };
    case "einladungen":
      return { name: "invites" };
    case "passwort":
      return { name: "password" };
    case "sicherung":
      return { name: "backup" };
    case "hinweise":
      return { name: "notify" };
    case "verwaltung":
      return { name: "admin" };
    case "agenten":
      return { name: "agents" };
    case "raum": {
      let id = rest.join("/");
      try {
        id = decodeURIComponent(id);
      } catch {
        /* unverändert lassen */
      }
      return id ? { name: "room", id } : { name: "home" };
    }
    default:
      return { name: "home" };
  }
}

/** Wechselt die Seite und legt einen Verlaufseintrag an (Zurück-Knopf funktioniert). */
export function navigate(to: string): void {
  window.location.hash = to;
}

/**
 * Wechselt die Seite und ERSETZT den aktuellen Verlaufseintrag. Nötig, wenn die aktuelle Adresse ein
 * Geheimnis enthält (Einladungstoken): Sonst führte der Zurück-Knopf wieder dorthin.
 */
export function replace(to: string): void {
  history.replaceState(null, "", window.location.pathname + window.location.search + "#" + to);
  window.dispatchEvent(new HashChangeEvent("hashchange"));
}

export function useRoute(): Route {
  const [route, setRoute] = useState<Route>(() => parseRoute(window.location.hash));
  useEffect(() => {
    const on = () => setRoute(parseRoute(window.location.hash));
    window.addEventListener("hashchange", on);
    return () => window.removeEventListener("hashchange", on);
  }, []);
  return route;
}
