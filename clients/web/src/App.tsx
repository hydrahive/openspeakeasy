import { useCallback, useEffect, useMemo, useState, type ReactNode } from "react";
import { api, ApiError, type ServerConfig, type User } from "./api";
import { navigate, replace, useRoute } from "./route";
import { Admin } from "./pages/Admin";
import { AgentsPage } from "./pages/Agents";
import { Devices } from "./pages/Devices";
import { Invites } from "./pages/Invites";
import { Login } from "./pages/Login";
import { PasswordPage } from "./pages/Password";
import { BackupPage } from "./pages/Backup";
import { NotifyPage } from "./pages/Notify";
import { Register } from "./pages/Register";
import { Setup } from "./pages/Setup";
import { MembersColumn, RoomList, RoomView, Sidebar } from "./pages/Rooms";
import { Realtime, type ConnState } from "./realtime";
import { titleFor, totals, useUnread } from "./unread";
import { useNotifications } from "./notify";
import { useOnline } from "./presence";
import { CallBar, CallEndedNotice, IncomingCallBanner, useCallSession, useMicDevices } from "./components/Calls";
import { AuthScreen } from "./components/AuthScreen";
import { PairingBanner } from "./components/Pairing";
import { VoiceBar, VoiceErrorNotice } from "./components/VoiceBar";
import { Logo } from "./icons/Logo";
import { useE2EDevice } from "./e2eDevice";
import { useVoiceChannel } from "./voice/useVoiceChannel";

type Auth = { state: "loading" } | { state: "anonymous" } | { state: "user"; user: User } | { state: "error"; message: string };

/** Gemeinsamer Rahmen für die Einzelseiten ohne App-Navigation (Geräte, Einladungen, Passwort,
 * Hinweise, Verwaltung, Agenten): einziger Weg zurück zum Chat, sonst kommt man nur per Neustart raus
 * (auch in der Electron-App ohne Browser-Zurück-Knopf). Eine Stelle statt einer Kopie je Seite. */
function StandalonePage({ title, wide, children }: { title: string; wide?: boolean; children: ReactNode }) {
  return (
    <main className={`standalone${wide ? " wide" : ""}`}>
      <div className="standalone-inner">
        <div className="standalone-head">
          <a className="back-link" href="#/">
            ← Zurück zum Chat
          </a>
          <h1 className="standalone-title">{title}</h1>
        </div>
        {children}
      </div>
    </main>
  );
}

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
  const unreadTotal = totals(unread.map).unread;
  useNotifications(rt, unread.map, route.name === "room" ? route.id : null);
  useEffect(() => {
    document.title = titleFor("OpenSpeakeasy", unreadTotal);
  }, [unreadTotal]);

  // M2 Scheibe 1 (ADR 0016): stille Geräteregistrierung samt KeyPackages, siehe e2eDevice.ts. M2 Scheibe 2
  // Teil 2: `e2e` ist die bereite Sitzung (oder `null`, solange init() noch läuft/fehlgeschlagen ist) für
  // RoomView, um verschlüsselte DMs zu öffnen/senden/empfangen.
  const { e2e, paired, deviceId, refreshPaired } = useE2EDevice(rt, auth.state === "user" ? auth.user : null);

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

  // Sprachkanäle (M3 S1): eigener Hook, unabhängig von der 1:1-Anrufsitzung (ein Konto ist nie in
  // beidem gleichzeitig — der Server beendet ein laufendes Gespräch beim Beitritt zu einem Kanal,
  // das zeigt sich über die normale Anrufleiste/call_state, siehe useVoiceChannel.ts).
  const voiceChannel = useVoiceChannel(rt, me, iceServers);
  const voiceMicDevices = useMicDevices(voiceChannel.view !== null);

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
          iceState={callSession.iceState}
          audioFlowing={callSession.audioFlowing}
          audioBlocked={callSession.audioBlocked}
          onEnableAudio={callSession.enableAudio}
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
      {user && voiceChannel.view && (
        <VoiceBar view={voiceChannel.view} onLeave={voiceChannel.leave} onToggleMute={voiceChannel.toggleMute} onUpdateSettings={voiceChannel.updateSettings} devices={voiceMicDevices} level={voiceChannel.level} />
      )}
      {user && <VoiceErrorNotice message={voiceChannel.view?.micError ?? null} onDismiss={voiceChannel.dismissMicError} />}
      {user && <VoiceErrorNotice message={voiceChannel.kickedNotice} onDismiss={voiceChannel.dismissKickedNotice} />}
      {user && <PairingBanner e2e={e2e} paired={paired} refreshPaired={refreshPaired} />}
      {!user && (
        <AuthScreen>{route.name === "invite" ? <Register token={route.token} serverName={serverName} onDone={signedIn} /> : <Login serverName={serverName} onDone={signedIn} />}</AuthScreen>
      )}
      {user && route.name === "devices" && (
        <StandalonePage title="Meine Geräte">
          <Devices onEndedCurrent={signedOut} e2e={e2e} paired={paired} deviceId={deviceId} refreshPaired={refreshPaired} />
        </StandalonePage>
      )}
      {user && route.name === "invites" && (
        <StandalonePage title="Einladungen" wide>
          {user.role === "owner" ? <Invites /> : <Forbidden />}
        </StandalonePage>
      )}
      {user && route.name === "password" && (
        <StandalonePage title="Passwort ändern">
          <PasswordPage e2e={e2e} />
        </StandalonePage>
      )}
      {user && route.name === "backup" && (
        <StandalonePage title="Sicherung">
          <BackupPage e2e={e2e} />
        </StandalonePage>
      )}
      {user && route.name === "notify" && (
        <StandalonePage title="Hinweise">
          <NotifyPage />
        </StandalonePage>
      )}
      {user && route.name === "admin" && (
        <StandalonePage title="Verwaltung" wide>
          {user.role === "owner" ? <Admin /> : <Forbidden />}
        </StandalonePage>
      )}
      {user && route.name === "agents" && (
        <StandalonePage title="Agenten" wide>
          <AgentsPage me={user.username} />
        </StandalonePage>
      )}
      {user && (route.name === "home" || route.name === "login" || route.name === "invite" || route.name === "room") && (
        <div className="app-shell with-members">
          <nav className="servers" aria-label="Server">
            <span className="srv act" title={serverName}>
              <Logo size={28} />
            </span>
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
            e2eReady={e2e !== null}
            e2e={e2e}
            rt={rt}
            activeVoiceRoomId={voiceChannel.view?.roomId ?? null}
            onJoinVoice={voiceChannel.join}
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
                e2e={e2e}
                paired={paired}
              />
            )}
          </main>
          <MembersColumn
            roomId={route.name === "room" ? route.id : null}
            unread={unread}
            online={online}
            user={user}
            onCall={callsEnabled ? callSession.startCall : undefined}
            callBusy={callSession.view.call !== null}
            onSignOut={() => void api.logout().then(signedOut)}
            e2eReady={e2e !== null}
          />
        </div>
      )}
    </>
  );
}

function Forbidden() {
  return (
    <section className="card">
      <h2>Kein Zugriff</h2>
      <p>Diese Seite ist nur für Besitzer dieses Servers.</p>
    </section>
  );
}
