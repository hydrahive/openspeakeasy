package rooms

import (
	"context"
	"errors"
	"testing"

	"openspeakeasy/internal/rights"
)

// M3 Scheibe 1 (Offene Sprachkanäle), Vertrag docs/entwicklung/m3-s1-vertrag.md, Abschnitt 1 + 6
// (Go-Teil Räume): Kanal anlegen (nur community, nur Besitzer), kind=voice in der Liste, kein
// Senden von Nachrichten in einen Sprachkanal.

func TestCreateVoiceChannelOnlyOwnerAndCommunity(t *testing.T) {
	f := newFixture(t)
	owner := f.user("owner", "chef")
	member := f.user("member", "anna")

	// Mitglied darf keinen Sprachkanal anlegen (dieselbe Regel wie room.create generell).
	if _, err := f.svc.CreateRoom(context.Background(), member, "Lounge", rights.VisCommunity, rights.KindVoice, false); !errors.As(err, new(ErrForbidden)) {
		t.Fatalf("Mitglied darf keinen Sprachkanal anlegen: %v", err)
	}

	// Besitzer, visibility community -> klappt, kind=voice.
	r, err := f.svc.CreateRoom(context.Background(), owner, "Lounge", rights.VisCommunity, rights.KindVoice, false)
	if err != nil {
		t.Fatalf("Sprachkanal anlegen: %v", err)
	}
	if r.Kind != rights.KindVoice {
		t.Fatalf("Kind müsste voice sein: %q", r.Kind)
	}
}

// Sprachkanäle S2 (Vertrag docs/entwicklung/agenten-s1-vertrag.md Abschnitt B): private Sprachkanäle
// sind jetzt erlaubt, der Ersteller wird Mitglied (wie bei privaten Räumen); e2e bleibt in jedem
// Fall abgelehnt (Ton ist ohnehin nicht Ende-zu-Ende verschlüsselt).
func TestCreatePrivateVoiceChannel(t *testing.T) {
	f := newFixture(t)
	owner := f.user("owner", "chef")

	r, err := f.svc.CreateRoom(context.Background(), owner, "Geheimkanal", rights.VisPrivate, rights.KindVoice, false)
	if err != nil {
		t.Fatalf("privater Sprachkanal muss erlaubt sein: %v", err)
	}
	if r.Kind != rights.KindVoice || r.Visibility != rights.VisPrivate {
		t.Fatalf("Kind/Visibility falsch: %q/%q", r.Kind, r.Visibility)
	}

	// Ersteller ist Mitglied (wie bei privaten Räumen) -> List() liefert ihn mit member=true.
	list, err := f.svc.List(context.Background(), owner)
	if err != nil {
		t.Fatalf("Liste: %v", err)
	}
	found := false
	for _, x := range list {
		if x.RoomID == r.RoomID {
			found = true
			if !x.Member {
				t.Fatal("Ersteller eines privaten Sprachkanals müsste Mitglied sein")
			}
		}
	}
	if !found {
		t.Fatal("privater Sprachkanal müsste für den Ersteller in der Liste stehen")
	}

	// Ein fremdes Konto (kein Mitglied) sieht ihn NICHT in der Liste.
	other := f.user("member", "anna")
	otherList, err := f.svc.List(context.Background(), other)
	if err != nil {
		t.Fatalf("Liste (fremd): %v", err)
	}
	for _, x := range otherList {
		if x.RoomID == r.RoomID {
			t.Fatal("ein Nicht-Mitglied darf einen privaten Sprachkanal nicht in der Liste sehen")
		}
	}
}

func TestCreateVoiceChannelRejectsE2E(t *testing.T) {
	f := newFixture(t)
	owner := f.user("owner", "chef")

	// Sprachkanal + e2e:true -> 400 invalid_input, Feld "e2e" (unabhängig von visibility).
	_, err := f.svc.CreateRoom(context.Background(), owner, "Geheimkanal", rights.VisPrivate, rights.KindVoice, true)
	var ie ErrInput
	if !errors.As(err, &ie) || ie.Field != "e2e" {
		t.Fatalf("e2e bei Sprachkanälen muss abgelehnt werden: %v", err)
	}
}

func TestVoiceChannelKindInList(t *testing.T) {
	f := newFixture(t)
	owner := f.user("owner", "chef")
	r, err := f.svc.CreateRoom(context.Background(), owner, "Lounge", rights.VisCommunity, rights.KindVoice, false)
	if err != nil {
		t.Fatalf("Sprachkanal anlegen: %v", err)
	}

	list, err := f.svc.List(context.Background(), owner)
	if err != nil {
		t.Fatalf("Liste: %v", err)
	}
	found := false
	for _, x := range list {
		if x.RoomID == r.RoomID {
			found = true
			if x.Kind != rights.KindVoice {
				t.Fatalf("kind in der Liste müsste voice sein: %q", x.Kind)
			}
		}
	}
	if !found {
		t.Fatal("Sprachkanal müsste in der Liste stehen (community, jeder darf lesen)")
	}
}

func TestSendIntoVoiceChannelRejected(t *testing.T) {
	f := newFixture(t)
	owner := f.user("owner", "chef")
	r, err := f.svc.CreateRoom(context.Background(), owner, "Lounge", rights.VisCommunity, rights.KindVoice, false)
	if err != nil {
		t.Fatalf("Sprachkanal anlegen: %v", err)
	}

	_, err = f.svc.Send(context.Background(), owner, r.RoomID, TypeMessage, msg("hallo"), "t1")
	if !errors.Is(err, ErrNotATextRoom) {
		t.Fatalf("Senden in einen Sprachkanal müsste ErrNotATextRoom sein: %v", err)
	}
}

func TestVoiceChannelDefaultKindIsRoom(t *testing.T) {
	f := newFixture(t)
	owner := f.user("owner", "chef")
	// Ohne kind-Angabe (leerer String): Standard "room", unverändertes Verhalten.
	r, err := f.svc.CreateRoom(context.Background(), owner, "Normal", rights.VisCommunity, "", false)
	if err != nil {
		t.Fatalf("Raum anlegen: %v", err)
	}
	if r.Kind != rights.KindRoom {
		t.Fatalf("Standard-kind müsste room sein: %q", r.Kind)
	}
	// Senden funktioniert hier ganz normal.
	if _, err := f.svc.Send(context.Background(), owner, r.RoomID, TypeMessage, msg("hallo"), "t1"); err != nil {
		t.Fatalf("Senden in einen normalen Raum: %v", err)
	}
}

func TestCreateRoomRejectsUnknownKind(t *testing.T) {
	f := newFixture(t)
	owner := f.user("owner", "chef")
	_, err := f.svc.CreateRoom(context.Background(), owner, "X", rights.VisCommunity, "unbekannt", false)
	var ie ErrInput
	if !errors.As(err, &ie) || ie.Field != "kind" {
		t.Fatalf("unbekanntes kind muss abgelehnt werden: %v", err)
	}
}
