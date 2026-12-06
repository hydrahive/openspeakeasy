package main

import (
	"context"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"shipit-connect/internal/accounts"
	"shipit-connect/internal/config"
	"shipit-connect/internal/db/dbtest"
	"shipit-connect/internal/password"
)

// Schwache Hash-Parameter, nur damit die Tests schnell sind; das Verhalten ist dasselbe wie im Betrieb.
var cmdFastParams = password.Params{Memory: 8, Time: 1, Threads: 1, KeyLen: 32, SaltLen: 16}

func newCmdAccounts(t *testing.T) *accounts.Service {
	t.Helper()
	s, err := accounts.New(dbtest.New(t), accounts.Options{Params: cmdFastParams})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// capture leitet os.Stdout und os.Stderr während f() auf Puffer um und liefert ihren Inhalt.
func capture(t *testing.T, f func()) (stdout, stderr string) {
	t.Helper()
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = outW, errW
	defer func() { os.Stdout, os.Stderr = oldOut, oldErr }()

	done := make(chan struct{})
	var gotOut, gotErr strings.Builder
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := outR.Read(buf)
			if n > 0 {
				gotOut.Write(buf[:n])
			}
			if err != nil {
				break
			}
		}
		close(done)
	}()
	doneErr := make(chan struct{})
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := errR.Read(buf)
			if n > 0 {
				gotErr.Write(buf[:n])
			}
			if err != nil {
				break
			}
		}
		close(doneErr)
	}()

	f()
	_ = outW.Close()
	_ = errW.Close()
	<-done
	<-doneErr
	return gotOut.String(), gotErr.String()
}

// invite legt über den echten Weg (CreateInvite) ein Konto an und liefert den Benutzer.
func cmdReg(t *testing.T, acc *accounts.Service, role, name string) accounts.User {
	t.Helper()
	_, tok, err := acc.CreateInvite(context.Background(), nil, role, 1, time.Hour, "")
	if err != nil {
		t.Fatal(err)
	}
	u, _, err := acc.Register(context.Background(), tok, name, "Anzeige "+name, "korrektes pferd batterie", "d", "ua", "198.51.100.1")
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestCmdUnlock(t *testing.T) {
	acc := newCmdAccounts(t)
	ctx := context.Background()
	cmdReg(t, acc, accounts.RoleMember, "anna")
	ip := "198.51.100.10"
	for i := 0; i < accounts.ThrottleMax; i++ {
		_, _, _ = acc.Login(ctx, "anna", "falsch-falsch-falsch", "d", "u", ip)
	}
	var code int
	stdout, _ := capture(t, func() { code = runCommand(ctx, []string{"unlock", "anna"}, &config.Config{}, acc) })
	if code != 0 {
		t.Fatalf("Exit-Code: %d, Ausgabe: %s", code, stdout)
	}
	if !strings.Contains(stdout, "aufgehoben") || !strings.Contains(stdout, "10") {
		t.Fatalf("Ausgabe erwartet 'aufgehoben' und die Anzahl 10: %q", stdout)
	}
	// Danach klappt der Login wieder sofort (keine Sperre mehr).
	if _, _, err := acc.Login(ctx, "anna", "korrektes pferd batterie", "d", "u", ip); err != nil {
		t.Fatalf("Login nach unlock: %v", err)
	}
}

func TestCmdUnlockUnknownUser(t *testing.T) {
	acc := newCmdAccounts(t)
	ctx := context.Background()
	var code int
	_, stderr := capture(t, func() { code = runCommand(ctx, []string{"unlock", "gibtsnicht"}, &config.Config{}, acc) })
	if code != 1 {
		t.Fatalf("Exit-Code: %d", code)
	}
	if !strings.Contains(stderr, "gibtsnicht") {
		t.Fatalf("Fehlermeldung erwähnt den Benutzernamen nicht: %q", stderr)
	}
}

func TestCmdDisableEnable(t *testing.T) {
	acc := newCmdAccounts(t)
	ctx := context.Background()
	// Erster Besitzer, zweiter Besitzer, damit der erste gesperrt werden darf.
	cmdReg(t, acc, accounts.RoleOwner, "anna")
	cmdReg(t, acc, accounts.RoleOwner, "berta")

	var code int
	stdout, _ := capture(t, func() { code = runCommand(ctx, []string{"disable", "anna"}, &config.Config{}, acc) })
	if code != 0 {
		t.Fatalf("disable Exit-Code: %d, %s", code, stdout)
	}
	if !strings.Contains(stdout, "gesperrt") {
		t.Fatalf("Ausgabe erwartet 'gesperrt': %q", stdout)
	}
	if _, _, err := acc.Login(ctx, "anna", "korrektes pferd batterie", "d", "u", "198.51.100.1"); err == nil {
		t.Fatal("Login nach disable darf nicht klappen")
	}

	stdout, _ = capture(t, func() { code = runCommand(ctx, []string{"enable", "anna"}, &config.Config{}, acc) })
	if code != 0 {
		t.Fatalf("enable Exit-Code: %d, %s", code, stdout)
	}
	if !strings.Contains(stdout, "entsperrt") {
		t.Fatalf("Ausgabe erwartet 'entsperrt': %q", stdout)
	}
	if _, _, err := acc.Login(ctx, "anna", "korrektes pferd batterie", "d", "u", "198.51.100.1"); err != nil {
		t.Fatalf("Login nach enable: %v", err)
	}
}

func TestCmdDisableLastOwnerRefused(t *testing.T) {
	acc := newCmdAccounts(t)
	ctx := context.Background()
	cmdReg(t, acc, accounts.RoleOwner, "anna")
	var code int
	_, stderr := capture(t, func() { code = runCommand(ctx, []string{"disable", "anna"}, &config.Config{}, acc) })
	if code != 1 {
		t.Fatalf("Exit-Code: %d", code)
	}
	if !strings.Contains(stderr, "weiteren Besitzer") {
		t.Fatalf("Fehlermeldung erklärt nicht, dass ein weiterer Besitzer nötig wäre: %q", stderr)
	}
}

func TestCmdDisableUnknownUser(t *testing.T) {
	acc := newCmdAccounts(t)
	ctx := context.Background()
	var code int
	_, stderr := capture(t, func() { code = runCommand(ctx, []string{"disable", "gibtsnicht"}, &config.Config{}, acc) })
	if code != 1 {
		t.Fatalf("Exit-Code: %d", code)
	}
	if !strings.Contains(stderr, "gibtsnicht") {
		t.Fatalf("Fehlermeldung erwähnt den Benutzernamen nicht: %q", stderr)
	}
}

func TestCmdEnableUnknownUser(t *testing.T) {
	acc := newCmdAccounts(t)
	ctx := context.Background()
	var code int
	_, stderr := capture(t, func() { code = runCommand(ctx, []string{"enable", "gibtsnicht"}, &config.Config{}, acc) })
	if code != 1 {
		t.Fatalf("Exit-Code: %d", code)
	}
	if !strings.Contains(stderr, "gibtsnicht") {
		t.Fatalf("Fehlermeldung erwähnt den Benutzernamen nicht: %q", stderr)
	}
}

func TestCmdInvites(t *testing.T) {
	acc := newCmdAccounts(t)
	ctx := context.Background()
	inv, _, err := acc.CreateInvite(ctx, nil, accounts.RoleMember, 3, 24*time.Hour, "für Team B")
	if err != nil {
		t.Fatal(err)
	}
	var code int
	stdout, _ := capture(t, func() { code = runCommand(ctx, []string{"invites"}, &config.Config{}, acc) })
	if code != 0 {
		t.Fatalf("Exit-Code: %d, %s", code, stdout)
	}
	for _, want := range []string{strconv.FormatInt(inv.ID, 10), "member", "0/3", "offen", "für Team B"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("Ausgabe enthält %q nicht:\n%s", want, stdout)
		}
	}
}

func TestCmdInvitesEmpty(t *testing.T) {
	acc := newCmdAccounts(t)
	ctx := context.Background()
	var code int
	stdout, _ := capture(t, func() { code = runCommand(ctx, []string{"invites"}, &config.Config{}, acc) })
	if code != 0 {
		t.Fatalf("Exit-Code: %d", code)
	}
	if !strings.Contains(stdout, "Keine Einladungen") {
		t.Fatalf("Ausgabe erwartet Hinweis auf keine Einladungen: %q", stdout)
	}
}

func TestCmdRevokeInvite(t *testing.T) {
	acc := newCmdAccounts(t)
	ctx := context.Background()
	inv, _, err := acc.CreateInvite(ctx, nil, accounts.RoleMember, 1, time.Hour, "")
	if err != nil {
		t.Fatal(err)
	}
	var code int
	stdout, _ := capture(t, func() {
		code = runCommand(ctx, []string{"revoke-invite", strconv.FormatInt(inv.ID, 10)}, &config.Config{}, acc)
	})
	if code != 0 {
		t.Fatalf("Exit-Code: %d, %s", code, stdout)
	}
	if !strings.Contains(stdout, "zurückgezogen") {
		t.Fatalf("Ausgabe erwartet 'zurückgezogen': %q", stdout)
	}
	list, err := acc.ListInvites(ctx)
	if err != nil || len(list) != 1 || list[0].Status() != "zurückgezogen" {
		t.Fatalf("Einladung nach revoke-invite: %v %+v", err, list)
	}
}

func TestCmdRevokeInviteUnknownID(t *testing.T) {
	acc := newCmdAccounts(t)
	ctx := context.Background()
	var code int
	_, stderr := capture(t, func() { code = runCommand(ctx, []string{"revoke-invite", "999999"}, &config.Config{}, acc) })
	if code != 1 {
		t.Fatalf("Exit-Code: %d", code)
	}
	if !strings.Contains(stderr, "999999") {
		t.Fatalf("Fehlermeldung erwähnt die ID nicht: %q", stderr)
	}
}

func TestCmdRevokeInviteInvalidID(t *testing.T) {
	acc := newCmdAccounts(t)
	ctx := context.Background()
	var code int
	_, stderr := capture(t, func() { code = runCommand(ctx, []string{"revoke-invite", "abc"}, &config.Config{}, acc) })
	if code != 2 {
		t.Fatalf("Exit-Code: %d", code)
	}
	if !strings.Contains(stderr, "abc") {
		t.Fatalf("Fehlermeldung erwähnt die ungültige Eingabe nicht: %q", stderr)
	}
}
