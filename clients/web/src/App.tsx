import { useCallback, useEffect, useMemo, useState } from "react";
import { api, ApiError, type ServerConfig, type User } from "./api";
import { navigate, replace, useRoute } from "./route";
import { Devices } from "./pages/Devices";
import { Invites } from "./pages/Invites";
import { Login } from "./pages/Login";
import { PasswordPage } from "./pages/Password";
import { Register } from "./pages/Register";
import { Setup } from "./pages/Setup";
import { MembersColumn, RoomList, RoomView, Sidebar } from "./pages/Rooms";
import { Realtime, type ConnState } from "./realtime";
import { titleFor, totals, useUnread } from "./unread";
import { useOnline } from "./presence";
import { CallBar, CallEndedNotice, IncomingCallBanner, useCallSession, useMicDevices } from "./components/Calls";
import { AuthScreen } from "./components/AuthScreen";
import { Logo } from "./icons/Logo";
import { IconClock } from "./icons/Icons";
import { loadShowPlanned, plannedHint, PLANNED_SERVER_MILESTONE, saveShowPlanned } from "./planned";

type Auth = { state: "loading" } | { state: "anonymous" } | { state: "user"; user: User } | { state: "error"; message: string };

export function App() {
  const route = useRoute();
  const [cfg, setCfg] = useState<ServerConfig | null>(null);
  const [auth, setAuth] = useState<Auth>({ state: "loading" });

  const refresh = useCallback(async () => {
    try {
      const [c, me] = await Promise.all([
        api.config(),
        api.me().then(
          (r) => r.user,
          (e: unknown) => {
            if (e instanceof ApiError && e.status === 401) return null;
            throw e;
          },
        ),
      ]);
      setCfg(c);
      setAuth(me ? { state: "user", user: me } : { state: "anonymous" });
    } catch (e) {
      // Server noch nicht eingerichtet (ADR 0011, Scheibe 2): jede /api/v1/*-Anfrage außer den
      // Setup-Routen liefert 503 setup_required. Statt eine Fehlerseite zu zeigen, direkt zur
      // Einrichtung wechseln — das gilt auch für den Aufruf von "/" (Route "home").
      if (e instanceof ApiError && e.status === 503 && e.code === "setup_required") {
        // Aktuellen Ort direkt lesen statt route.name: refresh soll nicht bei jedem Seitenwechsel neu laufen.
        if (!window.location.hash.startsWith("#/einrichtung")) replace("/einrichtung");
        setAuth({ state: "anonymous" }); // zeigt währenddessen nichts Falsches an; Setup-Route übernimmt sofort
        return;
      }
      setAuth({ state: "error", message: e instanceof ApiError ? e.message : "Der Server antwortet nicht." });
    }
  }, []);
  useEffect(() => {
    void refresh();
  }, [refresh]);

  const [conn, setConn] = useState<ConnState>("offline");
  const signedInId = auth.state === "user" ? auth.user.id : null;
  const rt = useMemo(() => (signedInId ? new Realtime({ onAuthLost: () => setAuth({ state: "anonymous" }) }) : null), [signedInId]);
  useEffect(() => {
    if (!rt) {
      setConn("offline");
      return;
    }
    const off = rt.onState(setConn);
    return () => {
      off();
      rt.close();
    };
  }, [rt]);

  const unread = useUnread(rt);
  const online = useOnline(rt);
  // Schalter „Geplante Funktionen anzeigen“ (Punkt 9, Entscheidung des Auftraggebers): eine Instanz für
  // die ganze App, damit Server-Leiste und Seitenleiste immer übereinstimmen; Voreinstellung an,
  // gespeichert in localStorage (src/planned.ts).
  const [showPlanned, setShowPlanned] = useState(loadShowPlanned);
  const unreadTotal = totals(unread.map).unread;
  useEffect(() => {
    document.title = titleFor("OpenSpeakeasy", unreadTotal);
  }, [unreadTotal]);

  // Anrufe (Scheibe 6): nur, wenn der Server sie anbietet (calls_enabled). Eine Sitzung je App, über
  // alle Seiten hinweg gültig — das Klingeln und die Anrufleiste müssen sichtbar bleiben, egal welche
  // Seite gerade offen ist.
  const callsEnabled = cfg?.calls_enabled ?? false;
  const me = auth.state === "user" ? auth.user.username : "";
  // Stabiles Feld: ein neues leeres Array je Render würde den Medien-Effekt in useCallSession jedes Mal neu
  // auslösen und die laufende Verbindung ständig abbauen.
  const iceServers = useMemo(() => cfg?.ice_servers ?? [], [cfg]);
  const callSession = useCallSession(callsEnabled ? rt : null, me, iceServers);
  const micDevices = useMicDevices(callSession.media !== "idle");

  const togglePlanned = useCallback(() => {
    setShowPlanned((v) => {
      const next = !v;
      saveShowPlanned(next);
      return next;
    });
  }, []);

  const signedIn = (u: User) => {
    setAuth({ state: "user", user: u });
    // Nach Anmeldung oder Registrierung den Verlaufseintrag ersetzen: Er kann ein Einladungstoken enthalten,
    // und der Zurück-Knopf soll nicht dorthin führen.
    replace("/");
  };
  const signedOut = () => {
    setAuth({ state: "anonymous" });
    navigate("/anmelden");
  };

  // Die Einrichtungsseite zeigt sich unabhängig vom Anmeldestatus: Ein frisch installierter Server hat
  // noch gar keine Konten, "loading"/"error" wären hier nur verwirrend (siehe refresh oben, das bei
  // setup_required auf diese Route wechselt, ohne eine Fehlerseite zu zeigen).
  if (route.name === "setup") return <AuthScreen><Setup /></AuthScreen>;

  if (auth.state === "loading") return <main className="center"><p>Lade …</p></main>;
  if (auth.state === "error")
    return (
      <main className="center">
        <section className="card">
          <h1>Server nicht erreichbar</h1>
          <p>{auth.message}</p>
          <button className="btn primary" onClick={() => { setAuth({ state: "loading" }); void refresh(); }}>
            Erneut versuchen
          </button>
        </section>
      </main>
    );

  const serverName = cfg?.server_name ?? "";
  const user = auth.state === "user" ? auth.user : null;

  return (
    <>
      {user && callsEnabled && (
        <IncomingCallBanner view={callSession.view} me={me} nameFor={callSession.nameFor} onAccept={callSession.accept} onDecline={callSession.decline} />
      )}
      {user && callsEnabled && (
        <CallBar
          view={callSession.view}
          me={me}
          nameFor={callSession.nameFor}
          media={callSession.media}
          route={callSession.route}
          onAccept={callSession.accept}
          onDecline={callSession.decline}
          onHangup={callSession.hangup}
          onToggleMute={callSession.toggleMute}
          muted={callSession.muted}
          devices={micDevices}
          onSelectDevice={callSession.selectDevice}
        />
      )}
      {user && callsEnabled && (
        <CallEndedNotice reason={callSession.view.endedReason} micError={callSession.micError} onDismissReason={callSession.dismissEndedReason} onDismissMicError={callSession.dismissMicError} />
      )}
      {!user && (
        <AuthScreen>{route.name === "invite" ? <Register token={route.token} serverName={serverName} onDone={signedIn} /> : <Login serverName={serverName} onDone={signedIn} />}</AuthScreen>
      )}
      {user && route.name === "devices" && (
        <main className="standalone">
          <Devices onEndedCurrent={signedOut} />
        </main>
      )}
      {user && route.name === "invites" && (
        <main className="standalone wide">{user.role === "owner" ? <Invites /> : <Forbidden />}</main>
      )}
      {user && route.name === "password" && (
        <main className="standalone">
          <PasswordPage />
        </main>
      )}
      {user && (route.name === "home" || route.name === "login" || route.name === "invite" || route.name === "room") && (
        <div className="app-shell with-members">
          <nav className="servers" aria-label="Server">
            <span className="srv act" title={serverName}>
              <Logo size={28} />
            </span>
            {showPlanned && <PlannedServerTile label="AB" title={`Zweiter Server (M${PLANNED_SERVER_MILESTONE}: mehrere Serverkonten)`} />}
            {/* Nicht "Server hinzufügen" (wortgleich mit dem echten Knopf "Hinzufügen" im Mitgliederformular,
                sonst strict-mode-Treffer in e2e/raeume.spec.ts): eigener Wortlaut für die geplante Kachel. */}
            {showPlanned && <PlannedServerTile label="+" title={`Weiteren Server anschließen (M${PLANNED_SERVER_MILESTONE})`} />}
          </nav>
          <Sidebar
            user={user}
            unread={unread}
            online={online}
            activeRoomId={route.name === "room" ? route.id : null}
            serverName={serverName}
            serverVersion={cfg?.server_version ?? ""}
            onSignOut={() => void api.logout().then(signedOut)}
            onCall={callsEnabled ? callSession.startCall : undefined}
            callBusy={callSession.view.call !== null}
            showPlanned={showPlanned}
            onTogglePlanned={togglePlanned}
          />
          <main className="room-main">
            {(route.name === "home" || route.name === "login" || route.name === "invite") && <RoomList user={user} unread={unread} />}
            {route.name === "room" && rt && (
              <RoomView
                key={route.id}
                roomId={route.id}
                user={user}
                rt={rt}
                conn={conn}
                unread={unread}
                online={online}
                onCall={callsEnabled ? callSession.startCall : undefined}
                callBusy={callSession.view.call !== null}
              />
            )}
          </main>
          <MembersColumn roomId={route.name === "room" ? route.id : null} unread={unread} online={online} />
        </div>
      )}
    </>
  );
}

function Forbidden() {
  return (
    <section className="card">
      <h1>Kein Zugriff</h1>
      <p>Diese Seite ist nur für Besitzer dieses Servers.</p>
    </section>
  );
}

/** Zweite Server-Kachel ("AB") und die Kachel „+“ in der Server-Leiste: beide laut Vorgabe geplant (M7,
 * mehrere Serverkonten in einem Client), noch nicht gebaut. Ein Klick zeigt nur einen Hinweis, keine
 * Navigation, kein zweiter Server. */
function PlannedServerTile({ label, title }: { label: string; title: string }) {
  const [showHint, setShowHint] = useState(false);
  const hint = plannedHint(PLANNED_SERVER_MILESTONE, "mehrere Serverkonten in einem Client");
  return (
    <span className="srv-plan-wrap">
      <button type="button" className="srv plan" title={title} aria-label={title} aria-pressed={showHint} onClick={() => setShowHint((v) => !v)}>
        {label}
        <span className="badge plan tag">
          <IconClock aria-hidden="true" size={11} /> M{PLANNED_SERVER_MILESTONE}
        </span>
      </button>
      {showHint && <span className="hint srv-plan-hint">{hint}</span>}
    </span>
  );
}
