package rights

import "testing"

var (
	owner  = Subject{UserID: 1, Role: RoleOwner}
	member = Subject{UserID: 2, Role: RoleMember}
)

func TestCommunityRoomIsOpenToEveryAccount(t *testing.T) {
	r := Resource{Exists: true, Visibility: VisCommunity}
	for _, a := range []string{RoomRead, RoomSend} {
		for _, s := range []Subject{owner, member} {
			if d := Can(s, a, r); !d.Allowed {
				t.Errorf("%s/%s: %v", s.Role, a, d)
			}
		}
	}
}

func TestPrivateRoomOnlyForMembersEvenForOwner(t *testing.T) {
	r := Resource{Exists: true, Visibility: VisPrivate}
	for _, a := range []string{RoomRead, RoomSend} {
		for _, s := range []Subject{owner, member} {
			if d := Can(s, a, r); d.Allowed || d.Reason != "not_member" {
				t.Errorf("Nicht-Mitglied (%s) darf %s nicht: %v", s.Role, a, d)
			}
		}
		r2 := r
		r2.IsMember = true
		for _, s := range []Subject{owner, member} {
			if d := Can(s, a, r2); !d.Allowed {
				t.Errorf("Mitglied (%s) muss %s dürfen: %v", s.Role, a, d)
			}
		}
	}
}

func TestOnlyOwnerCreatesAndManages(t *testing.T) {
	r := Resource{Exists: true, Visibility: VisCommunity}
	if !Can(owner, RoomCreate, Resource{}).Allowed || !Can(owner, RoomManage, r).Allowed {
		t.Error("Besitzer muss anlegen und verwalten dürfen")
	}
	if Can(member, RoomCreate, Resource{}).Allowed || Can(member, RoomManage, r).Allowed {
		t.Error("Mitglied darf weder anlegen noch verwalten")
	}
	// Auch ein Mitglied des privaten Raums verwaltet ihn nicht
	rm := Resource{Exists: true, Visibility: VisPrivate, IsMember: true}
	if Can(member, RoomManage, rm).Allowed {
		t.Error("Mitgliedschaft im Raum gibt kein Verwaltungsrecht")
	}
}

func TestMissingRoomIsDenied(t *testing.T) {
	for _, a := range []string{RoomRead, RoomSend, RoomManage} {
		if d := Can(owner, a, Resource{}); d.Allowed || d.Reason != "no_such_room" {
			t.Errorf("%s ohne Raum: %v", a, d)
		}
	}
	// Ein Mitglied erfährt bei einer Besitzer-Aktion nicht, ob der Raum existiert
	if d := Can(member, RoomManage, Resource{}); d.Reason != "owner_only" {
		t.Errorf("Mitglied, Verwalten, Raum fehlt: %v", d)
	}
	if d := Can(member, RoomManage, Resource{Exists: true, Visibility: VisPrivate}); d.Reason != "owner_only" {
		t.Errorf("Mitglied, Verwalten, Raum da: %v", d)
	}
}

func TestDefaultDeny(t *testing.T) {
	r := Resource{Exists: true, Visibility: VisCommunity, IsMember: true}
	cases := map[string]Decision{
		"unbekannte Aktion":       Can(owner, "room.delete", r),
		"leere Aktion":            Can(owner, "", r),
		"Aktion mit Großschrift":  Can(owner, "Room.Read", r),
		"anonym":                  Can(Subject{}, RoomRead, r),
		"deaktiviert":             Can(Subject{UserID: 3, Role: RoleOwner, Disabled: true}, RoomRead, r),
		"unbekannte Rolle":        Can(Subject{UserID: 3, Role: "admin"}, RoomRead, r),
		"unbekannte Sichtbarkeit": Can(owner, RoomRead, Resource{Exists: true, Visibility: "geheim", IsMember: true}),
		"leere Sichtbarkeit":      Can(owner, RoomRead, Resource{Exists: true, IsMember: true}),
	}
	for name, d := range cases {
		if d.Allowed {
			t.Errorf("%s muss verweigert werden", name)
		}
		if d.Reason == "" || d.Reason == "ok" {
			t.Errorf("%s: Grund fehlt: %v", name, d)
		}
	}
}

// Jede bekannte Aktion ist in Actions() aufgeführt und wird von Can nicht als unbekannt behandelt.
func TestAllActionsAreKnown(t *testing.T) {
	for _, a := range Actions() {
		d := Can(owner, a, Resource{Exists: true, Visibility: VisCommunity, IsMember: true})
		if d.Reason == "unknown_action" {
			t.Errorf("%s ist in Actions(), aber Can kennt sie nicht", a)
		}
	}
}
