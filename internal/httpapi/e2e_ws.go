// Zustellung der E2E-WebSocket-Ereignisse (M2 S1 Teil B, Vertrag Punkt 2/5):
//   - e2e.key_packages_low: an die Sitzung, die an das betroffene Gerät gebunden ist.
//   - e2e.device_list_changed: an alle Sitzungen (S1: "an alle Sitzungen des Servers").
//
// Eine eigene, schlanke Registry statt callConns (das ist nach Benutzername indiziert; hier zählt die
// SITZUNG, und für device_list_changed braucht es schlicht ALLE offenen Verbindungen).
package httpapi

import (
	"context"
	"sync"
)

// e2eConns hält alle offenen WebSocket-Verbindungen, zusätzlich nach Sitzungs-Kennung indiziert.
type e2eConns struct {
	mu        sync.Mutex
	all       map[uint64]*wsConn
	bySession map[int64]map[uint64]*wsConn
	next      uint64
}

func newE2EConns() *e2eConns {
	return &e2eConns{all: map[uint64]*wsConn{}, bySession: map[int64]map[uint64]*wsConn{}}
}

// register meldet eine Verbindung an und liefert eine Funktion zum Abmelden.
func (r *e2eConns) register(sessionID int64, w *wsConn) (unregister func()) {
	r.mu.Lock()
	r.next++
	id := r.next
	r.all[id] = w
	if r.bySession[sessionID] == nil {
		r.bySession[sessionID] = map[uint64]*wsConn{}
	}
	r.bySession[sessionID][id] = w
	r.mu.Unlock()
	return func() {
		r.mu.Lock()
		delete(r.all, id)
		if m := r.bySession[sessionID]; m != nil {
			delete(m, id)
			if len(m) == 0 {
				delete(r.bySession, sessionID)
			}
		}
		r.mu.Unlock()
	}
}

// bySessionSnapshot liefert einen Schnappschuss der Verbindungen einer Sitzung.
func (r *e2eConns) bySessionSnapshot(sessionID int64) []*wsConn {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]*wsConn, 0, len(r.bySession[sessionID]))
	for _, w := range r.bySession[sessionID] {
		out = append(out, w)
	}
	return out
}

// allSnapshot liefert einen Schnappschuss aller offenen Verbindungen (für device_list_changed, S1:
// "an alle Sitzungen des Servers").
func (r *e2eConns) allSnapshot() []*wsConn {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]*wsConn, 0, len(r.all))
	for _, w := range r.all {
		out = append(out, w)
	}
	return out
}

// sendKeyPackagesLow meldet, dass für dieses Gerät weniger als 10 normale KeyPackages übrig sind, an
// die Sitzung(en), die an das Gerät gebunden sind.
func (s *Server) sendKeyPackagesLow(sessionID int64, deviceID string) {
	for _, w := range s.e2eConns.bySessionSnapshot(sessionID) {
		_ = w.write(wsOut{Type: "e2e.key_packages_low", DeviceID: deviceID})
	}
}

// sendDeviceListChanged meldet eine neue Geräteliste an alle offenen Sitzungen des Servers (S1).
func (s *Server) sendDeviceListChanged(userID string, version int64) {
	v := version
	for _, w := range s.e2eConns.allSnapshot() {
		_ = w.write(wsOut{Type: "e2e.device_list_changed", UserID: userID, Version: &v})
	}
}

// sendPairingCompleted meldet N (das koppelnde Gerät), dass die Kopplung abgeschlossen ist (M2 S6,
// Vertrag Abschnitt 2d: "an Ns Sitzung e2e.pairing_completed {pairing_id}"), falls N gerade
// verbunden ist. Ohne diesen Weckruf bleibt das Abfragen alle 3 Sekunden (Abschnitt 2e) der
// verlässliche Weg — wie bei sendMLSWelcome nur eine Abkürzung.
func (s *Server) sendPairingCompleted(ctx context.Context, deviceID []byte, pairingID string) {
	sessionID, ok, err := s.e2e.SessionIDForDevice(ctx, deviceID)
	if err != nil || !ok {
		return
	}
	for _, w := range s.e2eConns.bySessionSnapshot(sessionID) {
		_ = w.write(wsOut{Type: "e2e.pairing_completed", PairingID: pairingID})
	}
}

// sendMLSWelcome meldet dem betroffenen, gerade verbundenen Gerät sofort ein neues Welcome (M2 S2,
// Vertrag Abschnitt 2: "kein Chiffrat in der WS-Nachricht — nur ein Weckruf"). Ist das Gerät nicht
// verbunden, passiert nichts (sessionIDForDevice liefert ok=false) — die Abholung über GET
// …/mls/welcomes bzw. GET /api/v1/e2e/welcomes bleibt der verlässliche Weg, dieser Weckruf ist nur
// eine Abkürzung für die sofortige Zustellung.
func (s *Server) sendMLSWelcome(ctx context.Context, deviceID []byte, roomID string, epoch int64) {
	sessionID, ok, err := s.e2e.SessionIDForDevice(ctx, deviceID)
	if err != nil || !ok {
		return
	}
	for _, w := range s.e2eConns.bySessionSnapshot(sessionID) {
		_ = w.write(wsOut{Type: "mls.welcome", RoomID: roomID, Epoch: &epoch})
	}
}
