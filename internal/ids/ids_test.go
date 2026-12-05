package ids

import "testing"

func TestParse(t *testing.T) {
	good := []string{"@anna:chat.example.org", "!abc123:chat.example.org", "@anna:chat.example.org:8443"}
	for _, s := range good {
		id, err := Parse(s)
		if err != nil {
			t.Errorf("%q: %v", s, err)
			continue
		}
		if id.String() != s {
			t.Errorf("Rundlauf: %q -> %q", s, id.String())
		}
	}
	bad := []string{"", "anna:chat.example.org", "@anna", "@:chat.example.org", "@Anna:chat.example.org",
		"@anna:192.0.2.1", "@anna:localhost", "#x:chat.example.org", "@a b:chat.example.org"}
	for _, s := range bad {
		if _, err := Parse(s); err == nil {
			t.Errorf("%q sollte abgelehnt werden", s)
		}
	}
}

func TestNewRoomUnique(t *testing.T) {
	a, err := NewRoom("chat.example.org")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := NewRoom("chat.example.org")
	if a.String() == b.String() || a.Sigil != '!' || a.Server != "chat.example.org" {
		t.Errorf("Raumkennungen: %v %v", a, b)
	}
}
