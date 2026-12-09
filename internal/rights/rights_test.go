package rights

import "testing"

var (
	owner  = Subject{UserID: 1, Role: RoleOwner}
	member = Subject{UserID: 2, Role: RoleMember}
	// agent ist ein Agenten-Konto (Agenten S1, Vertrag A3). Ein Agent hat immer role=member, auch
	// wenn sein Mensch Besitzer ist (siehe accounts.CreateAgent) — role=owner, Agent=true testet nur,
	// dass die Sperre wirklich an Agent und nicht an der Rolle hängt.
	agent      = Subject{UserID: 3, Role: RoleMember, Agent: true}
	agentOwner = Subject{UserID: 4, Role: RoleOwner, Agent: true}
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

// Agenten S1 (Vertrag docs/entwicklung/agenten-s1-vertrag.md, Abschnitt A3): je ein Test für jede
// Zeile der Rechte-Tabelle.

// room.read, room.send, message.edit/delete (eigene), attachment.* — wie Mitglied: Community ja,
// private nur als Mitglied.
func TestAgentRoomReadSendLikeAMember(t *testing.T) {
	community := Resource{Exists: true, Visibility: VisCommunity}
	for _, a := range []string{RoomRead, RoomSend, AttachmentUpload, AttachmentRead} {
		if d := Can(agent, a, community); !d.Allowed {
			t.Errorf("Agent/%s in Community-Raum: %v", a, d)
		}
	}
	private := Resource{Exists: true, Visibility: VisPrivate}
	for _, a := range []string{RoomRead, RoomSend} {
		if d := Can(agent, a, private); d.Allowed || d.Reason != "not_member" {
			t.Errorf("Agent/%s in privatem Raum ohne Mitgliedschaft: %v", a, d)
		}
	}
	private.IsMember = true
	for _, a := range []string{RoomRead, RoomSend} {
		if d := Can(agent, a, private); !d.Allowed {
			t.Errorf("Agent/%s in privatem Raum als Mitglied: %v", a, d)
		}
	}
	// message.edit/delete: wie ein Mitglied, nur der eigene Verfasser.
	own := Resource{Exists: true, Visibility: VisCommunity, IsAuthor: true}
	for _, a := range []string{MessageEdit, MessageDelete} {
		if d := Can(agent, a, own); !d.Allowed {
			t.Errorf("Agent/%s eigene Nachricht: %v", a, d)
		}
		foreign := Resource{Exists: true, Visibility: VisCommunity}
		if d := Can(agent, a, foreign); d.Allowed || d.Reason != "not_author" {
			t.Errorf("Agent/%s fremde Nachricht: %v", a, d)
		}
	}
}

// dm.create: nein in S1 (Spam-Kanal).
func TestAgentCannotCreateDM(t *testing.T) {
	if d := Can(agent, DMCreate, Resource{}); d.Allowed || d.Reason != ReasonAgentNotAllowed {
		t.Errorf("Agent/dm.create: %v", d)
	}
}

// user.list: ja (Erwähnungen auflösen).
func TestAgentCanListUsers(t *testing.T) {
	if d := Can(agent, UserList, Resource{}); !d.Allowed {
		t.Errorf("Agent/user.list: %v", d)
	}
}

// room.create, room.manage: nein, auch nicht, wenn der Mensch Besitzer ist.
func TestAgentCannotCreateOrManageRoomsEvenAsOwner(t *testing.T) {
	for _, s := range []Subject{agent, agentOwner} {
		if d := Can(s, RoomCreate, Resource{}); d.Allowed || d.Reason != ReasonAgentNotAllowed {
			t.Errorf("Agent(Role=%s)/room.create: %v", s.Role, d)
		}
		manage := Resource{Exists: true, Visibility: VisCommunity}
		if d := Can(s, RoomManage, manage); d.Allowed || d.Reason != ReasonAgentNotAllowed {
			t.Errorf("Agent(Role=%s)/room.manage: %v", s.Role, d)
		}
	}
}

// call.start/answer, voice.connect/speak: nein in S1.
func TestAgentCannotCallOrUseVoice(t *testing.T) {
	for _, a := range []string{CallStart, CallAnswer, VoiceConnect, VoiceSpeak} {
		if d := Can(agent, a, Resource{}); d.Allowed || d.Reason != ReasonAgentNotAllowed {
			t.Errorf("Agent/%s: %v", a, d)
		}
	}
}

// E2E-Routen/mls-Nachrichten: nein (agent_not_allowed); ein Agent sendet in einen mls_enabled-Raum → 403.
// (E2E-Routen selbst haben keine rights.Resource — die Ablehnung dafür prüft httpapi/auth_test.go
// über einen zentralen Check; hier nur die room.send-Seite mit MLSEnabled.)
func TestAgentCannotSendIntoMLSEnabledRoom(t *testing.T) {
	mlsDM := Resource{Exists: true, Visibility: VisPrivate, Kind: KindDM, IsMember: true, MLSEnabled: true}
	if d := Can(agent, RoomSend, mlsDM); d.Allowed || d.Reason != ReasonAgentNotAllowed {
		t.Errorf("Agent/room.send in MLS-Raum: %v", d)
	}
	// Ein gewöhnlicher (nicht-MLS) privater Raum als Mitglied bleibt erlaubt.
	plain := Resource{Exists: true, Visibility: VisPrivate, IsMember: true, MLSEnabled: false}
	if d := Can(agent, RoomSend, plain); !d.Allowed {
		t.Errorf("Agent/room.send in normalem Raum: %v", d)
	}
}

// Die allgemeinen Prüfungen (anonym, gesperrt, unbekannte Rolle) gelten für Agenten wie für
// Menschen, unabhängig von der Agenten-Sperre.
func TestAgentStillSubjectToGeneralChecks(t *testing.T) {
	disabledAgent := Subject{UserID: 5, Role: RoleMember, Agent: true, Disabled: true}
	if d := Can(disabledAgent, RoomRead, Resource{Exists: true, Visibility: VisCommunity}); d.Allowed || d.Reason != "account_disabled" {
		t.Errorf("gesperrter Agent: %v", d)
	}
}

// Agenten S1-Nachtrag „agent-loeschen“: Ein Mensch darf die Nachrichten seines eigenen Agenten
// löschen (AuthorIsOwnAgent), aber nicht bearbeiten; ohne diese Markierung ändert sich nichts.
func TestOwnerDeletesOwnAgentsMessageButNotEdit(t *testing.T) {
	ownAgentMsg := Resource{Exists: true, Visibility: VisCommunity, IsAuthor: false, AuthorIsOwnAgent: true}
	if d := Can(owner, MessageDelete, ownAgentMsg); !d.Allowed {
		t.Errorf("Mensch löscht Nachricht seines Agenten: %v", d)
	}
	if d := Can(owner, MessageEdit, ownAgentMsg); d.Allowed || d.Reason != "not_author" {
		t.Errorf("Mensch darf die Nachricht seines Agenten NICHT bearbeiten: %v", d)
	}
	// Dieselbe Markierung gilt auch für ein Mitglied (der Mensch muss nicht Besitzer sein).
	if d := Can(member, MessageDelete, ownAgentMsg); !d.Allowed {
		t.Errorf("Mitglied löscht Nachricht seines eigenen Agenten: %v", d)
	}
}

// Gegenprobe: Ohne AuthorIsOwnAgent (ein fremder Mensch, oder der Besitzer des Servers, der nicht
// der Besitzer DIESES Agenten ist) bleibt es bei "not_author" — die Markierung muss aus
// rooms.checkTarget stammen (owner_id-Abfrage), rights.Can erfindet sie nicht selbst.
func TestForeignHumanAndServerOwnerCannotDeleteForeignAgentsMessage(t *testing.T) {
	foreignAgentMsg := Resource{Exists: true, Visibility: VisCommunity, IsAuthor: false, AuthorIsOwnAgent: false}
	if d := Can(member, MessageDelete, foreignAgentMsg); d.Allowed || d.Reason != "not_author" {
		t.Errorf("fremder Mensch löscht fremden Agenten: %v", d)
	}
	if d := Can(owner, MessageDelete, foreignAgentMsg); d.Allowed || d.Reason != "not_author" {
		t.Errorf("Besitzer des Servers löscht fremden Agenten (ohne eigener Besitzer zu sein): %v", d)
	}
}

// Ein Agent selbst darf weiterhin nur seine eigenen Nachrichten löschen (IsAuthor) — die neue
// Regel gilt zusätzlich, nicht statt der bisherigen.
func TestAgentStillOnlyDeletesOwnMessages(t *testing.T) {
	own := Resource{Exists: true, Visibility: VisCommunity, IsAuthor: true}
	if d := Can(agent, MessageDelete, own); !d.Allowed {
		t.Errorf("Agent löscht eigene Nachricht: %v", d)
	}
	foreign := Resource{Exists: true, Visibility: VisCommunity, IsAuthor: false}
	if d := Can(agent, MessageDelete, foreign); d.Allowed || d.Reason != "not_author" {
		t.Errorf("Agent löscht fremde Nachricht: %v", d)
	}
}
