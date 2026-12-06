import { useCallback, useEffect, useMemo, useState } from "react";
import { api, ApiError, type ServerConfig, type User } from "./api";
import { navigate, replace, useRoute } from "./route";
import { Devices } from "./pages/Devices";
import { Invites } from "./pages/Invites";
import { Login } from "./pages/Login";
import { PasswordPage } from "./pages/Password";
import { Register } from "./pages/Register";
import { RoomList, RoomView, Sidebar } from "./pages/Rooms";
import { Realtime, type ConnState } from "./realtime";
import { titleFor, totals, useUnread } from "./unread";
import { useOnline } from "./presence";
import { CallBar, CallEndedNotice, IncomingCallBanner, useCallSession, useMicDevices } from "./components/Calls";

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
  const unreadTotal = totals(unread.map).unread;
  useEffect(() => {
    document.title = titleFor("shipit-connect", unreadTotal);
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
      <header className="top">
        <a href="#/" className="brand">shipit-connect</a>
        <span className="server" title="Servername">{serverName}</span>
        {user && (
          <nav aria-label="Hauptmenü">
            <a href="#/geraete">Geräte</a>
            {user.role === "owner" && <a href="#/einladungen">Einladungen</a>}
            <a href="#/passwort">Passwort</a>
            <button className="linklike" onClick={() => void api.logout().then(signedOut)}>Abmelden</button>
          </nav>
        )}
      </header>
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
        <main className="standalone">{route.name === "invite" ? <Register token={route.token} serverName={serverName} onDone={signedIn} /> : <Login serverName={serverName} onDone={signedIn} />}</main>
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
            <span className="srv" title={serverName}>
              {(serverName || "SC").slice(0, 2).toUpperCase()}
            </span>
          </nav>
          <Sidebar user={user} unread={unread} online={online} activeRoomId={route.name === "room" ? route.id : null} serverName={serverName} />
          <main className="room-main">
            {(route.name === "home" || route.name === "login" || route.name === "invite") && (
              <RoomList user={user} unread={unread} onCall={callsEnabled ? callSession.startCall : undefined} callBusy={callSession.view.call !== null} />
            )}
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
        </div>
      )}
      <footer>
        <span>Serverversion {cfg?.server_version}</span>
        <span>Nicht Ende-zu-Ende verschlüsselt: Der Betreiber dieses Servers kann Inhalte technisch lesen.</span>
      </footer>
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
