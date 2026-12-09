// Command agent-echo ist ein Beispiel-Agent für OpenSpeakeasy (Agenten S1, Vertrag A6): Er meldet sich mit
// einem Agenten-Schlüssel an, liest alle Räume, die er lesen darf, und antwortet im Faden auf jede Nachricht,
// die ihn erwähnt. Gedacht als Vorlage für eigene Agenten, nicht für den Betrieb.
//
//	SPEAKEASY_URL=https://chat.example.org SPEAKEASY_AGENT_KEY=ose_… go run ./tools/agent-echo
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"
)

type event struct {
	EventID string          `json:"event_id"`
	RoomID  string          `json:"room_id"`
	Sender  string          `json:"sender"`
	Type    string          `json:"type"`
	Enc     string          `json:"enc"`
	Content json.RawMessage `json:"content"`
}

type message struct {
	Type   string `json:"type"`
	ID     string `json:"id"`
	RoomID string `json:"room_id"`
	Code   string `json:"code"`
	Msg    string `json:"message"`
	User   *struct {
		ID       string `json:"id"`
		Username string `json:"username"`
	} `json:"user"`
	Event *event `json:"event"`
}

func main() {
	base := strings.TrimRight(os.Getenv("SPEAKEASY_URL"), "/")
	key := os.Getenv("SPEAKEASY_AGENT_KEY")
	if base == "" || key == "" {
		log.Fatal("SPEAKEASY_URL und SPEAKEASY_AGENT_KEY setzen (siehe tools/agent-echo/README.md)")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	for {
		err := run(ctx, base, key)
		if ctx.Err() != nil {
			return
		}
		log.Printf("Verbindung beendet: %v – neuer Versuch in 5 s", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
}

func run(ctx context.Context, base, key string) error {
	rooms, err := readableRooms(ctx, base, key)
	if err != nil {
		return err
	}
	wsURL := "ws" + strings.TrimPrefix(base, "http") + "/api/v1/ws"
	h := http.Header{}
	h.Set("Authorization", "Bearer "+key)
	c, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{HTTPHeader: h})
	if err != nil {
		return fmt.Errorf("WebSocket: %w", err)
	}
	defer c.CloseNow()
	c.SetReadLimit(1 << 20)

	var me string // eigene Kennung @name:server
	send := func(m map[string]any) error {
		m["v"] = 1
		b, _ := json.Marshal(m)
		return c.Write(ctx, websocket.MessageText, b)
	}
	for {
		_, b, err := c.Read(ctx)
		if err != nil {
			return err
		}
		var m message
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		switch m.Type {
		case "ready":
			if m.User == nil {
				return errors.New("ready ohne Konto")
			}
			me = m.User.ID
			log.Printf("angemeldet als %s, %d Räume", me, len(rooms))
			// Nur Neues: since = aktuelle Position, damit der Agent nicht auf alte Erwähnungen antwortet.
			for id, last := range rooms {
				if err := send(map[string]any{"type": "subscribe", "id": "s:" + id, "room_id": id, "since": last}); err != nil {
					return err
				}
			}
		case "error":
			log.Printf("Fehler vom Server (%s): %s %s", m.ID, m.Code, m.Msg)
		case "event":
			e := m.Event
			if e == nil || e.Type != "chat.message.v1" || e.Enc == "mls" || e.Sender == me {
				continue
			}
			var content struct {
				Body       string   `json:"body"`
				Mentions   []string `json:"mentions"`
				ThreadRoot string   `json:"thread_root"`
			}
			if json.Unmarshal(e.Content, &content) != nil || !contains(content.Mentions, me) {
				continue
			}
			root := content.ThreadRoot
			if root == "" {
				root = e.EventID
			}
			reply := fmt.Sprintf("Hallo @%s, ich bin %s und habe gelesen: %s", localPart(e.Sender), localPart(me), cut(content.Body, 80))
			err := send(map[string]any{"type": "send", "id": "r:" + e.EventID, "room_id": m.RoomID, "event_type": "chat.message.v1", "txn_id": txn(),
				"content": map[string]any{"body": reply, "thread_root": root, "mentions": []string{e.Sender}}})
			if err != nil {
				return err
			}
			log.Printf("geantwortet in %s auf %s", m.RoomID, e.EventID)
		}
	}
}

// readableRooms liefert alle Räume, die der Agent lesen darf, mit ihrer letzten Position (ohne Sprachkanäle).
func readableRooms(ctx context.Context, base, key string) (map[string]int64, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", base+"/api/v1/rooms", nil)
	req.Header.Set("Authorization", "Bearer "+key)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("GET /api/v1/rooms: Status %d (Schlüssel gültig?)", res.StatusCode)
	}
	var body struct {
		Rooms []struct {
			RoomID       string          `json:"room_id"`
			Kind         string          `json:"kind"`
			LastSeq      int64           `json:"last_seq"`
			Capabilities map[string]bool `json:"capabilities"`
		} `json:"rooms"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return nil, err
	}
	out := map[string]int64{}
	for _, r := range body.Rooms {
		if r.Kind != "voice" && r.Capabilities["room.read"] {
			out[r.RoomID] = r.LastSeq
		}
	}
	return out, nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func localPart(id string) string {
	id = strings.TrimPrefix(id, "@")
	if i := strings.IndexByte(id, ':'); i >= 0 {
		return id[:i]
	}
	return id
}

func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n]) + "…"
}

func txn() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return "agent-echo-" + hex.EncodeToString(b)
}
