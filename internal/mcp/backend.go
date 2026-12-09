package mcp

import "context"

// Backend ist die Schnittstelle, gegen die tools/call läuft (Vertrag Abschnitt 4: "reine
// Funktionen gegen eine kleine Schnittstelle Backend – kein Wissen über HTTP-Cookies").
// internal/httpapi/mcp.go implementiert sie als Adapter auf rooms.Service/accounts.Service mit
// dem Agenten als Actor; Tests implementieren sie mit einem Fake.
type Backend interface {
	// ListRooms liefert die Räume, die der Agent lesen darf (keine Sprachkanäle, keine
	// MLS-Räume — Vertrag Abschnitt 3).
	ListRooms(ctx context.Context) ([]RoomInfo, error)
	// ReadMessages liefert höchstens limit Nachrichten (chat.message.v1, Bearbeitungen
	// eingerechnet, gelöschte weggelassen) mit seq < beforeSeq (0: die jüngsten), älteste zuerst.
	ReadMessages(ctx context.Context, roomID string, limit int, beforeSeq int64) ([]MessageInfo, bool, error)
	// SendMessage sendet eine chat.message.v1 in den Raum; mentions sind Benutzernamen.
	SendMessage(ctx context.Context, roomID, body, threadRoot string, mentions []string) (eventID string, seq int64, err error)
	// DeleteMessage löscht eine EIGENE Nachricht des Agenten (chat.delete.v1, Nachtrag
	// „agent-loeschen“: der Agent hat kein Werkzeug, um fremde oder die Nachrichten seines
	// Menschen zu löschen — rights.Can prüft das ohnehin über IsAuthor).
	DeleteMessage(ctx context.Context, roomID, eventID string) error
	// SearchUsers sucht Konten (wie GET /api/v1/users).
	SearchUsers(ctx context.Context, query, roomID string) ([]UserInfo, error)
	// Whoami liefert das eigene Konto (den Agenten).
	Whoami(ctx context.Context) (WhoamiInfo, error)
}

// RoomInfo ist ein Raum im Ergebnis von list_rooms (Vertrag Abschnitt 3).
type RoomInfo struct {
	RoomID     string `json:"room_id"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Visibility string `json:"visibility"`
	Unread     int64  `json:"unread"`
	Mentions   int64  `json:"mentions"`
}

// MessageInfo ist eine Nachricht im Ergebnis von read_messages (Vertrag Abschnitt 3). Mentions
// (Nachtrag „agent-loeschen“): Benutzernamen der Erwähnten, nur gesetzt, wenn es welche gibt.
type MessageInfo struct {
	Seq        int64    `json:"seq"`
	EventID    string   `json:"event_id"`
	Sender     string   `json:"sender"`
	SenderKind string   `json:"sender_kind"`
	Body       string   `json:"body"`
	ThreadRoot string   `json:"thread_root,omitempty"`
	Mentions   []string `json:"mentions,omitempty"`
	TS         int64    `json:"ts"`
}

// UserInfo ist ein Konto im Ergebnis von search_users (Vertrag Abschnitt 3).
type UserInfo struct {
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Kind        string `json:"kind"`
}

// WhoamiInfo ist das Ergebnis von whoami (Vertrag Abschnitt 3).
type WhoamiInfo struct {
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Owner       string `json:"owner"`
	ServerName  string `json:"server_name"`
}

// ToolError ist ein fachlicher Fehler eines Werkzeugs (Vertrag Abschnitt 3: "isError: true mit
// deutschem Text und dem stabilen Code der REST-Schnittstelle"). Jeder Fehler, den ein Backend
// liefert und der NICHT dieser Typ ist, gilt als interner Fehler (Code "internal").
type ToolError struct {
	Code string
	Msg  string
}

func (e ToolError) Error() string { return e.Msg }
