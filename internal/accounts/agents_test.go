// Agenten S1 (Vertrag docs/entwicklung/agenten-s1-vertrag.md, Abschnitt A1/A2).
package accounts

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestCreateAgentBuildsNameAndKind(t *testing.T) {
	s := newSvc(t)
	ctx := context.Background()
	owner, _, err := reg(s, invite(t, s, 1, time.Hour), "till")
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.CreateAgent(ctx, owner.ID, "Bot", "Bot")
	if err != nil {
		t.Fatal(err)
	}
	if a.Username != "bot_von_till" {
		t.Fatalf("Benutzername: %q", a.Username)
	}
	if a.Kind != KindAgent || a.OwnerID != owner.ID {
		t.Fatalf("Kind/OwnerID: %+v", a)
	}
	if a.Role != RoleMember {
		t.Fatalf("Agent muss role=member sein, auch wenn der Mensch Besitzer ist: %q", a.Role)
	}
}

func TestCreateAgentRejectsInvalidNameAndTooLongCombination(t *testing.T) {
	s := newSvc(t)
	ctx := context.Background()
	owner, _, err := reg(s, invite(t, s, 1, time.Hour), "till")
	if err != nil {
		t.Fatal(err)
	}
	cases := []string{"", "a", "_bot", ".bot", "bot_von_x", "ab12345678901234567"} // letztere: 19 Zeichen, >16
	for _, name := range cases {
		if _, err := s.CreateAgent(ctx, owner.ID, name, "Bot"); err == nil {
			t.Errorf("Name %q müsste abgelehnt werden", name)
		} else {
			var ie ErrInput
			if !errors.As(err, &ie) || ie.Field != "name" {
				t.Errorf("Name %q: falscher Fehler %v", name, err)
			}
		}
	}
}

func TestCreateAgentRejectsWhenCombinedNameTooLong(t *testing.T) {
	s := newSvc(t)
	ctx := context.Background()
	// Benutzername bis zu 32 Zeichen lang registrieren (lang genug, dass "<agent>_von_<mensch>" platzt).
	longName := "einmenschmiteinemsehrlangennam" // 30 Zeichen, gültig laut usernameRE
	owner, _, err := reg(s, invite(t, s, 1, time.Hour), longName)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateAgent(ctx, owner.ID, "bot", "Bot"); err == nil {
		t.Fatal("zu langer Gesamtname müsste abgelehnt werden")
	} else {
		var ie ErrInput
		if !errors.As(err, &ie) || ie.Field != "name" {
			t.Fatalf("falscher Fehler: %v", err)
		}
	}
}

func TestCreateAgentLimitIsTen(t *testing.T) {
	s := newSvc(t)
	ctx := context.Background()
	owner, _, err := reg(s, invite(t, s, 1, time.Hour), "till")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < MaxAgentsPerOwner; i++ {
		name := string(rune('a'+i)) + "bot"
		if _, err := s.CreateAgent(ctx, owner.ID, name, "Bot"); err != nil {
			t.Fatalf("Agent %d: %v", i, err)
		}
	}
	if _, err := s.CreateAgent(ctx, owner.ID, "xbot", "Bot"); !errors.Is(err, ErrTooManyAgents) {
		t.Fatalf("der elfte Agent müsste scheitern: %v", err)
	}
}

func TestCreateAgentNameCollision(t *testing.T) {
	s := newSvc(t)
	ctx := context.Background()
	owner, _, err := reg(s, invite(t, s, 1, time.Hour), "till")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateAgent(ctx, owner.ID, "bot", "Bot"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateAgent(ctx, owner.ID, "bot", "Anderer"); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("Kollision müsste ErrNameTaken liefern: %v", err)
	}
}

func TestHumanCannotRegisterWithVonInName(t *testing.T) {
	s := newSvc(t)
	if _, _, err := reg(s, invite(t, s, 1, time.Hour), "bot_von_till"); err == nil {
		t.Fatal("Registrierung mit _von_ müsste scheitern")
	} else {
		var ie ErrInput
		if !errors.As(err, &ie) || ie.Field != "username" {
			t.Fatalf("falscher Fehler: %v", err)
		}
	}
}

func TestAgentCannotLogin(t *testing.T) {
	s := newSvc(t)
	ctx := context.Background()
	owner, _, err := reg(s, invite(t, s, 1, time.Hour), "till")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateAgent(ctx, owner.ID, "bot", "Bot"); err != nil {
		t.Fatal(err)
	}
	// Login als Agent (egal welches Passwort) scheitert wie ein falsches Passwort.
	if _, _, err := s.Login(ctx, "bot_von_till", pw, "Browser", "ua", "198.51.100.1"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("Login als Agent müsste ErrInvalidCredentials liefern: %v", err)
	}
	if _, _, err := s.Login(ctx, "bot_von_till", "", "Browser", "ua", "198.51.100.1"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("Login mit leerem Passwort als Agent: %v", err)
	}
}

func TestDeleteAgentOnlyOwnAgent(t *testing.T) {
	s := newSvc(t)
	ctx := context.Background()
	till, _, err := reg(s, invite(t, s, 1, time.Hour), "till")
	if err != nil {
		t.Fatal(err)
	}
	anna, _, err := reg(s, invite(t, s, 1, time.Hour), "anna")
	if err != nil {
		t.Fatal(err)
	}
	bot, err := s.CreateAgent(ctx, till.ID, "bot", "Bot")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteAgent(ctx, anna.ID, bot.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("fremder Agent müsste ErrNotFound liefern: %v", err)
	}
	if err := s.DeleteAgent(ctx, till.ID, bot.ID); err != nil {
		t.Fatalf("eigenen Agenten löschen: %v", err)
	}
	agents, err := s.ListAgents(ctx, till.ID)
	if err != nil || len(agents) != 0 {
		t.Fatalf("nach dem Löschen keine Agenten mehr: %v %v", err, agents)
	}
}

func TestCreateAgentKeyOnlyHashStoredAndSecretOnce(t *testing.T) {
	s := newSvc(t)
	ctx := context.Background()
	till, _, err := reg(s, invite(t, s, 1, time.Hour), "till")
	if err != nil {
		t.Fatal(err)
	}
	bot, err := s.CreateAgent(ctx, till.ID, "bot", "Bot")
	if err != nil {
		t.Fatal(err)
	}
	k, secret, err := s.CreateAgentKey(ctx, till.ID, bot.ID, "Hauptschlüssel", 0)
	if err != nil {
		t.Fatal(err)
	}
	if secret == "" || len(secret) < 40 || secret[:4] != "ose_" {
		t.Fatalf("Schlüsselformat: %q", secret)
	}
	if k.ExpiresAt != nil {
		t.Fatalf("ohne expires_in_days darf der Schlüssel nicht ablaufen: %v", k.ExpiresAt)
	}
	var rawHash []byte
	if err := s.db.Pool.QueryRow(ctx, "SELECT key_hash FROM agent_keys WHERE id = $1", k.ID).Scan(&rawHash); err != nil {
		t.Fatal(err)
	}
	if string(rawHash) != string(HashToken(secret)) {
		t.Fatal("gespeicherter Hash passt nicht zum Klartext")
	}
}

func TestCreateAgentKeyLimitIsFive(t *testing.T) {
	s := newSvc(t)
	ctx := context.Background()
	till, _, err := reg(s, invite(t, s, 1, time.Hour), "till")
	if err != nil {
		t.Fatal(err)
	}
	bot, err := s.CreateAgent(ctx, till.ID, "bot", "Bot")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < MaxActiveKeysPerAgent; i++ {
		if _, _, err := s.CreateAgentKey(ctx, till.ID, bot.ID, "Schlüssel", 0); err != nil {
			t.Fatalf("Schlüssel %d: %v", i, err)
		}
	}
	if _, _, err := s.CreateAgentKey(ctx, till.ID, bot.ID, "Sechster", 0); !errors.Is(err, ErrTooManyKeys) {
		t.Fatalf("der sechste Schlüssel müsste scheitern: %v", err)
	}
}

func TestAgentKeyExpiryAndRevocation(t *testing.T) {
	s := newSvc(t)
	ctx := context.Background()
	till, _, err := reg(s, invite(t, s, 1, time.Hour), "till")
	if err != nil {
		t.Fatal(err)
	}
	bot, err := s.CreateAgent(ctx, till.ID, "bot", "Bot")
	if err != nil {
		t.Fatal(err)
	}
	k, secret, err := s.CreateAgentKey(ctx, till.ID, bot.ID, "Schlüssel", 1)
	if err != nil {
		t.Fatal(err)
	}
	u, gotKey, err := s.AuthenticateKey(ctx, secret)
	if err != nil || u.ID != bot.ID || gotKey.ID != k.ID {
		t.Fatalf("AuthenticateKey vor Ablauf: %v %+v", err, u)
	}
	// Ablauf in die Vergangenheit setzen (direkt in der Datenbank, da CreateAgentKey keine negative Zahl erlaubt).
	if _, err := s.db.Pool.Exec(ctx, "UPDATE agent_keys SET expires_at = now() - interval '1 minute' WHERE id = $1", k.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.AuthenticateKey(ctx, secret); !errors.Is(err, ErrNotFound) {
		t.Fatalf("abgelaufener Schlüssel müsste ErrNotFound liefern: %v", err)
	}

	// Zweiter Schlüssel: Widerruf wirkt sofort.
	k2, secret2, err := s.CreateAgentKey(ctx, till.ID, bot.ID, "Zweiter", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.AuthenticateKey(ctx, secret2); err != nil {
		t.Fatalf("vor Widerruf: %v", err)
	}
	if err := s.RevokeAgentKey(ctx, till.ID, bot.ID, k2.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.AuthenticateKey(ctx, secret2); !errors.Is(err, ErrNotFound) {
		t.Fatalf("widerrufener Schlüssel müsste ErrNotFound liefern: %v", err)
	}
	// Widerruf eines fremden Agenten scheitert mit ErrNotFound.
	anna, _, err := reg(s, invite(t, s, 1, time.Hour), "anna")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RevokeAgentKey(ctx, anna.ID, bot.ID, k.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("fremder Widerruf müsste ErrNotFound liefern: %v", err)
	}
}

func TestAuthenticateKeyRejectsDisabledHumanOwner(t *testing.T) {
	s := newSvc(t)
	ctx := context.Background()
	till, _, err := reg(s, invite(t, s, 1, time.Hour), "till")
	if err != nil {
		t.Fatal(err)
	}
	bot, err := s.CreateAgent(ctx, till.ID, "bot", "Bot")
	if err != nil {
		t.Fatal(err)
	}
	_, secret, err := s.CreateAgentKey(ctx, till.ID, bot.ID, "Schlüssel", 0)
	if err != nil {
		t.Fatal(err)
	}
	// Till ist der einzige Besitzer (RoleMember per invite()) — direkt in der Datenbank sperren,
	// um Disable()s "letzter Besitzer"-Regel hier nicht mitprüfen zu müssen.
	if _, err := s.db.Pool.Exec(ctx, "UPDATE users SET disabled_at = now() WHERE id = $1", till.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.AuthenticateKey(ctx, secret); !errors.Is(err, ErrNotFound) {
		t.Fatalf("gesperrter Mensch müsste den Agenten-Schlüssel ungültig machen: %v", err)
	}
}

func TestAuthenticateKeyRejectsDisabledAgent(t *testing.T) {
	s := newSvc(t)
	ctx := context.Background()
	till, _, err := reg(s, invite(t, s, 1, time.Hour), "till")
	if err != nil {
		t.Fatal(err)
	}
	bot, err := s.CreateAgent(ctx, till.ID, "bot", "Bot")
	if err != nil {
		t.Fatal(err)
	}
	_, secret, err := s.CreateAgentKey(ctx, till.ID, bot.ID, "Schlüssel", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Pool.Exec(ctx, "UPDATE users SET disabled_at = now() WHERE id = $1", bot.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.AuthenticateKey(ctx, secret); !errors.Is(err, ErrNotFound) {
		t.Fatalf("gesperrter Agent müsste ErrNotFound liefern: %v", err)
	}
}

func TestAuthenticateKeyUnknownSecret(t *testing.T) {
	s := newSvc(t)
	ctx := context.Background()
	if _, _, err := s.AuthenticateKey(ctx, "ose_unbekannt"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unbekannter Schlüssel: %v", err)
	}
	if _, _, err := s.AuthenticateKey(ctx, "kein-ose-schluessel"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("falsches Format: %v", err)
	}
}
