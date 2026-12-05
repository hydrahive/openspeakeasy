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

// M1: Jedes aktive Konto darf ein anderes anrufen, annehmen und sich mit dem Medienserver verbinden (wie
// dm.create, ADR 0010). Resource bleibt leer: Ein 1:1-Anruf ist keine Ressource mit Mitgliedschaft.
func TestVoiceActionsOpenToEveryActiveAccount(t *testing.T) {
	for _, a := range []string{CallStart, CallAnswer, VoiceConnect} {
		for _, s := range []Subject{owner, member} {
			if d := Can(s, a, Resource{}); !d.Allowed {
				t.Errorf("%s/%s: %v", s.Role, a, d)
			}
		}
	}
}

func TestVoiceActionsDenyDisabledAndUnknownRole(t *testing.T) {
	disabled := Subject{UserID: 9, Role: RoleMember, Disabled: true}
	unknown := Subject{UserID: 10, Role: "admin"}
	anon := Subject{}
	for _, a := range []string{CallStart, CallAnswer, VoiceConnect} {
		if d := Can(disabled, a, Resource{}); d.Allowed || d.Reason != "account_disabled" {
			t.Errorf("gesperrtes Konto, %s: %v", a, d)
		}
		if d := Can(unknown, a, Resource{}); d.Allowed || d.Reason != "unknown_role" {
			t.Errorf("unbekannte Rolle, %s: %v", a, d)
		}
		if d := Can(anon, a, Resource{}); d.Allowed || d.Reason != "anonymous" {
			t.Errorf("anonym, %s: %v", a, d)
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

func TestOnlyAuthorEditsAndDeletes(t *testing.T) {
	for _, a := range []string{MessageEdit, MessageDelete} {
		room := Resource{Exists: true, Visibility: VisCommunity}
		// Verfasser darf, Besitzer und Mitglied ohne Urheberschaft nicht
		if d := Can(member, a, Resource{Exists: true, Visibility: VisCommunity, IsAuthor: true}); !d.Allowed {
			t.Errorf("%s: Verfasser muss dürfen: %v", a, d)
		}
		if d := Can(owner, a, Resource{Exists: true, Visibility: VisCommunity, IsAuthor: true}); !d.Allowed {
			t.Errorf("%s: Besitzer als Verfasser muss dürfen: %v", a, d)
		}
		for _, s := range []Subject{owner, member} {
			if d := Can(s, a, room); d.Allowed || d.Reason != "not_author" {
				t.Errorf("%s: %s ohne Urheberschaft: %v", a, s.Role, d)
			}
		}
		// Ein Verfasser, der den privaten Raum nicht mehr schreiben darf, ändert auch nichts mehr
		gone := Resource{Exists: true, Visibility: VisPrivate, IsMember: false, IsAuthor: true}
		if d := Can(member, a, gone); d.Allowed || d.Reason != "not_member" {
			t.Errorf("%s: entfernter Verfasser: %v", a, d)
		}
		if d := Can(member, a, Resource{IsAuthor: true}); d.Allowed || d.Reason != "no_such_room" {
			t.Errorf("%s: Raum fehlt: %v", a, d)
		}
		if d := Can(Subject{UserID: 3, Role: RoleMember, Disabled: true}, a, Resource{Exists: true, Visibility: VisCommunity, IsAuthor: true}); d.Allowed {
			t.Errorf("%s: deaktiviertes Konto", a)
		}
	}
}

// Anhänge folgen genau den Raumrechten: Hochladen wie Schreiben, Abrufen wie Lesen.
func TestAttachmentRightsFollowRoomRights(t *testing.T) {
	cases := []Resource{
		{Exists: true, Visibility: VisCommunity},
		{Exists: true, Visibility: VisPrivate},
		{Exists: true, Visibility: VisPrivate, IsMember: true},
		{Exists: true, Visibility: VisPrivate, IsMember: true, Kind: KindDM},
		{Exists: true, Visibility: VisPrivate, Kind: KindDM},
		{},
	}
	for _, r := range cases {
		for _, s := range []Subject{owner, member, {}, {UserID: 3, Role: RoleMember, Disabled: true}} {
			if Can(s, AttachmentUpload, r) != Can(s, RoomSend, r) {
				t.Errorf("Hochladen weicht vom Schreiben ab: %+v %+v", s, r)
			}
			if Can(s, AttachmentRead, r) != Can(s, RoomRead, r) {
				t.Errorf("Abrufen weicht vom Lesen ab: %+v %+v", s, r)
			}
		}
	}
}

func TestDirectMessageAndUserListAreOpenToEveryAccountButNotToAnonymous(t *testing.T) {
	for _, a := range []string{DMCreate, UserList} {
		for _, s := range []Subject{owner, member} {
			if d := Can(s, a, Resource{}); !d.Allowed {
				t.Errorf("%s/%s: %v", s.Role, a, d)
			}
		}
		if Can(Subject{}, a, Resource{}).Allowed {
			t.Errorf("%s: anonym darf nicht", a)
		}
		if Can(Subject{UserID: 3, Role: RoleMember, Disabled: true}, a, Resource{}).Allowed {
			t.Errorf("%s: abgeschaltetes Konto darf nicht", a)
		}
	}
}

// Die Teilnehmer einer Direktnachricht stehen fest: auch der Besitzer ändert sie nicht, und wer nicht
// Teilnehmer ist, liest nicht, auch nicht als Besitzer.
func TestDirectMessageParticipantsAreFixedAndPrivate(t *testing.T) {
	dm := Resource{Exists: true, Visibility: VisPrivate, Kind: KindDM}
	if d := Can(owner, RoomManage, dm); d.Allowed || d.Reason != "dm_fixed" {
		t.Errorf("Besitzer verwaltet Direktnachricht: %v", d)
	}
	if d := Can(member, RoomManage, dm); d.Reason != "owner_only" {
		t.Errorf("Mitglied: Rolle zählt zuerst: %v", d)
	}
	for _, s := range []Subject{owner, member} {
		for _, a := range []string{RoomRead, RoomSend} {
			if d := Can(s, a, dm); d.Allowed || d.Reason != "not_member" {
				t.Errorf("%s/%s Nicht-Teilnehmer: %v", s.Role, a, d)
			}
		}
	}
	dm.IsMember = true
	for _, a := range []string{RoomRead, RoomSend} {
		if d := Can(member, a, dm); !d.Allowed {
			t.Errorf("Teilnehmer/%s: %v", a, d)
		}
	}
	// Ein gewöhnlicher privater Raum bleibt für den Besitzer verwaltbar
	if d := Can(owner, RoomManage, Resource{Exists: true, Visibility: VisPrivate, Kind: KindRoom}); !d.Allowed {
		t.Errorf("Besitzer verwaltet privaten Raum: %v", d)
	}
}
