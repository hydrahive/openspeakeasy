// Package rights enthält die einzige Rechtefunktion des Servers (Nahtstelle N3, ADR 0004).
//
// Can ist rein: Sie bekommt fertig geladene Tatsachen und fragt nichts selbst ab. Alles, was
// etwas erlaubt oder verbietet, steht hier. Unbekannte Aktionen sind verboten.
package rights

// Aktionen.
const (
	RoomCreate = "room.create" // einen Raum anlegen
	RoomManage = "room.manage" // Mitglieder eines Raums verwalten
	RoomRead   = "room.read"   // Ereignisse eines Raums lesen
	RoomSend   = "room.send"   // Ereignisse in einen Raum schreiben

	// Nachrichten ändern. Bearbeiten nur der Verfasser. Löschen: der Verfasser, ODER wenn der
	// Verfasser ein Agent ist, sein Mensch (Resource.AuthorIsOwnAgent, siehe Agenten S1-Nachtrag
	// "agent-loeschen" — ein Mensch soll die Nachrichten seiner eigenen Agenten entfernen können,
	// ohne auf Moderation durch den Raumbesitzer warten zu müssen). Fremde Moderation (ein Besitzer
	// löscht Nachrichten anderer Menschen, mit Protokoll) bleibt M4 (ADR 0005), unverändert.
	MessageEdit   = "message.edit"
	MessageDelete = "message.delete"

	// Anhänge (ADR 0009): Hochladen gehört zum Schreiben, Abrufen zum Lesen eines Raums.
	AttachmentUpload = "attachment.upload"
	AttachmentRead   = "attachment.read"

	// Direktnachrichten und Kontenliste (ADR 0006). Jedes Konto darf beides.
	DMCreate = "dm.create" // eine Direktnachricht mit einem anderen Konto beginnen
	UserList = "user.list" // die Konten dieses Servers sehen (für Direktnachrichten und Erwähnungen)

	// Sprachgespräche (ADR 0010, N5/N6). In M1 gibt es nur das private 1:1-Gespräch, keine Rollen-Overrides
	// dafür. Die drei Aktionen entscheiden gleich (wie DMCreate): Jedes aktive Konto darf ein anderes aktives
	// Konto anrufen, einen Anruf annehmen und sich mit dem Medienserver verbinden. Wer gesperrt ist oder eine
	// unbekannte Rolle hat, scheitert schon an der allgemeinen Prüfung oben in Can.
	CallStart    = "call.start"    // einen Anruf bei einem anderen Konto beginnen
	CallAnswer   = "call.answer"   // einen eingehenden Anruf annehmen
	VoiceConnect = "voice.connect" // sich mit dem Medienserver (SFU) einer Sitzung verbinden

	// VoiceSpeak entscheidet, ob das Fähigkeits-Token Publish bekommt (M3 S1, Vertrag Abschnitt 2):
	// "in S1 für alle erlaubt; Moderation später" — eine eigene Aktion statt an VoiceConnect
	// festzumachen, weil private Sprachkanäle (Abschnitt 7) und spätere Moderation (Stummschalten
	// durch den Besitzer) Verbinden und Sprechen getrennt entscheiden müssen.
	VoiceSpeak = "voice.speak"
)

// Agenten S1 (Vertrag docs/entwicklung/agenten-s1-vertrag.md, Abschnitt A3): Grund, warum eine
// Aktion für ein Agenten-Konto abgelehnt wird, unabhängig davon, ob ein Mensch sie dürfte.
const ReasonAgentNotAllowed = "agent_not_allowed"

// Rollen und Sichtbarkeit (entsprechen den Werten in der Datenbank).
const (
	RoleOwner  = "owner"
	RoleMember = "member"

	VisCommunity = "community"
	VisPrivate   = "private"

	KindRoom  = "room"
	KindDM    = "dm"
	KindVoice = "voice"
)

// Subject ist, wer handeln möchte.
type Subject struct {
	UserID   int64
	Role     string
	Disabled bool
	Agent    bool // true: ein Agenten-Konto handelt (Vertrag A3), nicht ein Mensch
}

// Resource ist, worauf gehandelt wird. Für room.create bleibt sie leer.
type Resource struct {
	Exists     bool   // der Raum ist vorhanden
	Visibility string // VisCommunity oder VisPrivate
	IsMember   bool   // der Handelnde steht in der Mitgliederliste des Raums
	IsAuthor   bool   // der Handelnde ist Verfasser der Nachricht (nur für message.*)
	Kind       string // KindRoom (auch leer) oder KindDM
	MLSEnabled bool   // der Raum ist für MLS eingerichtet (Agenten S1, Vertrag A3: Agenten senden dort nicht)
	// AuthorIsOwnAgent: der Verfasser der Nachricht ist ein Agent, dessen owner_id der Handelnde ist
	// (Agenten S1-Nachtrag "agent-loeschen"). Nur für message.delete relevant — bearbeiten darf
	// weiterhin ausschließlich der Verfasser selbst, auch wenn er ein eigener Agent ist.
	AuthorIsOwnAgent bool
}

// Decision ist die Antwort. Der Client bekommt sie fertig geliefert und rechnet nicht selbst.
type Decision struct {
	Allowed bool
	Reason  string // stabile Kennung für Tests und Protokoll
}

func deny(reason string) Decision { return Decision{false, reason} }
func allow() Decision             { return Decision{true, "ok"} }

// Can entscheidet, ob s die Aktion a auf r ausführen darf.
func Can(s Subject, a string, r Resource) Decision {
	if s.UserID == 0 {
		return deny("anonymous")
	}
	if s.Disabled {
		return deny("account_disabled")
	}
	if s.Role != RoleOwner && s.Role != RoleMember {
		return deny("unknown_role")
	}
	// Agenten S1 (Vertrag A3): einige Aktionen sind Agenten grundsätzlich verwehrt, auch wenn ihr
	// Mensch Besitzer ist (ein Agent hat selbst immer role=member — RoomCreate/RoomManage würden
	// unten ohnehin mit "owner_only" scheitern, aber der Vertrag verlangt den eigenen, stabilen
	// Grund "agent_not_allowed" statt der Mensch-Begründung). Vor dem switch, weil er für mehrere,
	// sonst unterschiedlich begründete Aktionen gilt.
	if s.Agent {
		switch a {
		case DMCreate, CallStart, CallAnswer, VoiceConnect, VoiceSpeak, RoomCreate, RoomManage:
			return deny(ReasonAgentNotAllowed)
		}
	}
	switch a {
	case RoomCreate:
		// In M1 nur der Besitzer. Mitglieder legen später Räume an, wenn die Rollentabelle
		// mit Overrides gebaut ist (M3).
		if s.Role == RoleOwner {
			return allow()
		}
		return deny("owner_only")
	case DMCreate, UserList, CallStart, CallAnswer, VoiceSpeak:
		return allow()
	case VoiceConnect:
		// Sprachkanäle S2: ein PRIVATER Sprachkanal braucht Mitgliedschaft (wie RoomRead bei privaten
		// Text-Räumen). Das 1:1-Gespräch (kein Raum, r.Kind leer/KindDM) und offene Sprachkanäle
		// (KindVoice + VisCommunity) bleiben unverändert: jedes aktive Konto darf sich verbinden.
		if r.Kind == KindVoice && r.Visibility == VisPrivate && !r.IsMember {
			return deny("not_member")
		}
		return allow()
	case RoomManage:
		// Die Rolle zählt zuerst: Wer nicht Besitzer ist, erfährt nicht, ob der Raum existiert.
		if s.Role != RoleOwner {
			return deny("owner_only")
		}
		if !r.Exists {
			return deny("no_such_room")
		}
		// Die beiden Teilnehmer einer Direktnachricht stehen fest; auch ein Besitzer ändert sie nicht.
		if r.Kind == KindDM {
			return deny("dm_fixed")
		}
		return allow()
	case MessageEdit, MessageDelete:
		// Zuerst die Schreibrechte im Raum (ein entfernter Teilnehmer ändert nichts mehr), dann die Urheberschaft.
		if d := Can(s, RoomSend, r); !d.Allowed {
			return d
		}
		if r.IsAuthor {
			return allow()
		}
		// message.delete zusätzlich: der Verfasser ist ein Agent, dessen Mensch gerade handelt
		// (Agenten S1-Nachtrag "agent-loeschen"). message.edit bleibt ausschließlich dem Verfasser
		// selbst vorbehalten — ein Mensch soll Nachrichten seines Agenten entfernen, aber nicht in
		// seinem Namen umformulieren können.
		if a == MessageDelete && r.AuthorIsOwnAgent {
			return allow()
		}
		return deny("not_author")
	case AttachmentUpload:
		return Can(s, RoomSend, r)
	case AttachmentRead:
		return Can(s, RoomRead, r)
	case RoomRead, RoomSend:
		if !r.Exists {
			return deny("no_such_room")
		}
		// Ein Agent schreibt nie in einen MLS-Raum (Vertrag A3: "ein Agent sendet in einen
		// mls_enabled-Raum → 403"); lesen ist ohnehin witzlos, weil er die Inhalte nicht entschlüsseln
		// kann, aber nicht eigens verboten — der Vertrag nennt nur das Senden.
		if s.Agent && a == RoomSend && r.MLSEnabled {
			return deny(ReasonAgentNotAllowed)
		}
		switch r.Visibility {
		case VisCommunity:
			return allow()
		case VisPrivate:
			// Der Besitzer ist NICHT automatisch Mitglied: nur die eigene Liste zählt.
			if r.IsMember {
				return allow()
			}
			return deny("not_member")
		}
		return deny("unknown_visibility")
	}
	return deny("unknown_action")
}

// Actions listet alle bekannten Aktionen (für Tests und die Handbuchseite).
func Actions() []string {
	return []string{RoomCreate, RoomManage, RoomRead, RoomSend, MessageEdit, MessageDelete, DMCreate, UserList, AttachmentUpload, AttachmentRead, CallStart, CallAnswer, VoiceConnect, VoiceSpeak}
}
