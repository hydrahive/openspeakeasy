// Der eigentliche mediaHub-Aufbau auf der Pion-WebRTC-Bibliothek (siehe go.mod für den genauen Modulpfad und die
// Version; ADR 0010). engine bündelt die geteilten Ressourcen (UDP- und TCP-Mux auf demselben Port,
// Codec-Einstellungen) für alle PeerConnections.
package media

import (
	"fmt"
	"log/slog"
	"net"

	"github.com/pion/ice/v4"
	"github.com/pion/interceptor"
	"github.com/pion/webrtc/v4"
)

// engineConfig steuert den Aufbau der engine (siehe internal/config: SPEAKEASY_MEDIA_PORT,
// SPEAKEASY_MEDIA_PUBLIC_IPS, SPEAKEASY_MEDIA_ALLOW_LOOPBACK).
type engineConfig struct {
	// Port gilt gleichzeitig für den UDP- und den TCP-ICE-Mux (Plan 7.2 E2 Schritt 4: ein Port muss reichen,
	// damit eine Firewall nur eine Regel braucht).
	Port int
	// PublicIPs sind die Adressen, die die mediaHub als Kandidaten meldet (SetNAT1To1IPs). Leer: Die Kandidaten
	// kommen aus den Adressen der Netzwerkschnittstellen (Standardverhalten von Pion/ICE).
	PublicIPs []string
	// AllowLoopback lässt Loopback-Adressen als Kandidaten zu (nur für Tests und lokale Entwicklung).
	AllowLoopback bool
	Log           *slog.Logger
}

// engine hält die geteilten Netzwerkressourcen der mediaHub. Sie wird einmal beim Start erzeugt und für jede
// Sitzung und jeden Teilnehmer wiederverwendet.
type engine struct {
	cfg     engineConfig
	log     *slog.Logger
	udpMux  *ice.UDPMuxDefault
	udpConn net.PacketConn
	tcpMux  *ice.TCPMuxDefault
	tcpLn   net.Listener
}

// newEngine bindet UDP- und TCP-Socket auf demselben Port. Ein belegter Port ist ein klarer Startfehler
// (Aufgabenstellung H): Der Aufrufer (cmd/speakeasyd) bricht den Start ab.
func newEngine(cfg engineConfig) (*engine, error) {
	// Port 0 (nur Tests) heißt: freien Port suchen, der für UDP UND TCP frei ist. Bei einem festen Port gibt
	// es genau einen Versuch: Ein belegter Port ist dann ein Fehler.
	tries := 1
	if cfg.Port == 0 {
		tries = 20
	}
	var err error
	for i := 0; i < tries; i++ {
		var e *engine
		if e, err = newEngineOnce(cfg); err == nil {
			return e, nil
		}
	}
	return nil, err
}

func newEngineOnce(cfg engineConfig) (*engine, error) {
	log := cfg.Log
	if log == nil {
		log = slog.Default()
	}
	udpAddr := &net.UDPAddr{Port: cfg.Port}
	udpConn, err := net.ListenUDP("udp", udpAddr)
	if err != nil {
		return nil, fmt.Errorf("Medienserver: UDP-Port %d: %w", cfg.Port, err)
	}
	// udpAddr nennt keine IP, der Socket bindet also an alle Schnittstellen. UDPMuxDefault ermittelt die
	// Kandidatenadressen dann selbst aus allen Netzwerkschnittstellen (includeLoopback regelt, ob Loopback
	// dabei ist — anders als beim Mehrfach-Mux über mehrere Sockets wird dieser eingebaute Filter hier
	// korrekt angewendet).
	udpMux := ice.NewUDPMuxDefault(ice.UDPMuxParams{UDPConn: udpConn})

	// Mit Port 0 (Tests) bekommt UDP einen freien Port; TCP nimmt denselben, damit ein Port beide Wege bedient.
	port := cfg.Port
	if ua, ok := udpConn.LocalAddr().(*net.UDPAddr); ok {
		port = ua.Port
	}
	tcpLn, err := net.ListenTCP("tcp", &net.TCPAddr{Port: port})
	if err != nil {
		_ = udpConn.Close()
		return nil, fmt.Errorf("Medienserver: TCP-Port %d: %w", port, err)
	}
	tcpMux := ice.NewTCPMuxDefault(ice.TCPMuxParams{Listener: tcpLn, ReadBufferSize: 8192})

	return &engine{
		cfg:     cfg,
		log:     log,
		udpMux:  udpMux,
		udpConn: udpConn,
		tcpMux:  tcpMux,
		tcpLn:   tcpLn,
	}, nil
}

// Close schließt die Netzwerk-Ressourcen. Laufende Sitzungen müssen vorher beendet sein.
func (e *engine) Close() error {
	_ = e.udpMux.Close()
	_ = e.tcpMux.Close()
	return nil
}

// newPeerConnection baut eine neue PeerConnection mit den geteilten Mux-Ressourcen dieser engine. Nur Audio
// (Opus) wird registriert (M1, Aufgabenstellung B): Spätere Meilensteine fügen weitere Codecs hinzu, ohne
// dass sich der mediaHub-Aufbau ändern muss.
func (e *engine) newPeerConnection() (*webrtc.PeerConnection, error) {
	m := &webrtc.MediaEngine{}
	if err := m.RegisterCodec(webrtc.RTPCodecParameters{
		RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2, SDPFmtpLine: "minptime=10;useinbandfec=1"},
		PayloadType:        111,
	}, webrtc.RTPCodecTypeAudio); err != nil {
		return nil, err
	}

	ir := &interceptor.Registry{}
	if err := webrtc.RegisterDefaultInterceptors(m, ir); err != nil {
		return nil, err
	}

	se := webrtc.SettingEngine{}
	se.SetICEUDPMux(e.udpMux)
	se.SetICETCPMux(e.tcpMux)
	se.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4, webrtc.NetworkTypeUDP6, webrtc.NetworkTypeTCP4, webrtc.NetworkTypeTCP6})
	se.SetIncludeLoopbackCandidate(e.cfg.AllowLoopback)
	if !e.cfg.AllowLoopback {
		// Pions eingebauter Loopback-Filter greift nur bei einem einzelnen ice.UDPMuxDefault, nicht bei
		// unserem ice.MultiUDPMuxDefault (mehrere Netzwerkschnittstellen auf demselben Port). Deshalb hier
		// zusätzlich ausdrücklich filtern: Loopback-Kandidaten nur mit (Test-)Konfiguration erlaubt
		// (Aufgabenstellung B).
		se.SetIPFilter(func(ip net.IP) bool { return !ip.IsLoopback() })
	}
	if len(e.cfg.PublicIPs) > 0 {
		se.SetNAT1To1IPs(e.cfg.PublicIPs, webrtc.ICECandidateTypeHost)
	}

	api := webrtc.NewAPI(webrtc.WithMediaEngine(m), webrtc.WithInterceptorRegistry(ir), webrtc.WithSettingEngine(se))
	return api.NewPeerConnection(webrtc.Configuration{})
}
