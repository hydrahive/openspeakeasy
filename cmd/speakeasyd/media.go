package main

import (
	"time"

	"openspeakeasy/internal/httpapi"
	"openspeakeasy/internal/media"
)

// mediaAdapter schließt den Medienserver an die kleine Schnittstelle von httpapi an. Er enthält keine
// eigene Logik: Er übersetzt nur Typen und stellt Token mit dem Schlüssel des Medienservers aus.
type mediaAdapter struct {
	srv    *media.Server
	secret []byte
}

func (m *mediaAdapter) IssueToken(sessionID, username string, publish, subscribe bool, ttl time.Duration) (string, time.Time) {
	exp := time.Now().Add(ttl)
	return media.IssueToken(m.secret, media.Claims{SessionID: sessionID, Username: username, Publish: publish, Subscribe: subscribe, Expires: exp}), exp
}

func (m *mediaAdapter) Join(token string, send func(httpapi.MediaSignal), onClosed func()) (httpapi.MediaParticipant, error) {
	p, err := m.srv.Join(token, func(s media.Signal) {
		send(httpapi.MediaSignal{Kind: s.Kind, SDP: s.SDP, Candidate: s.Candidate})
	}, onClosed)
	if err != nil {
		return nil, err
	}
	return mediaPart{p}, nil
}

func (m *mediaAdapter) CloseSession(sessionID string) { m.srv.CloseSession(sessionID) }

func (m *mediaAdapter) Stats() (sessions, participants int) { return m.srv.Stats() }

type mediaPart struct{ p *media.Participant }

func (m mediaPart) Handle(s httpapi.MediaSignal) error {
	return m.p.Handle(media.Signal{Kind: s.Kind, SDP: s.SDP, Candidate: s.Candidate})
}
func (m mediaPart) Close()          { m.p.Close() }
func (m mediaPart) SetMuted(b bool) { m.p.SetMuted(b) }
