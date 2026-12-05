package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"shipit-connect/internal/accounts"
	"shipit-connect/internal/config"
)

const usageCommands = `Befehle (benötigen dieselbe Konfiguration wie der Server):

  shipitd invite [-uses N] [-days N] [-role member|owner] [-note TEXT]
        Erstellt eine Einladung und gibt den Einladungslink einmal aus.
        Die erste Einladung (-role owner) legt den ersten Besitzer an.
  shipitd reset-password BENUTZERNAME
        Setzt ein neues Zufallspasswort und meldet alle Geräte ab.
`

func runCommand(ctx context.Context, args []string, cfg *config.Config, acc *accounts.Service) int {
	switch args[0] {
	case "invite":
		fs := flag.NewFlagSet("invite", flag.ContinueOnError)
		uses := fs.Int("uses", 1, "wie oft die Einladung verwendet werden kann")
		days := fs.Int("days", 7, "Gültigkeit in Tagen")
		role := fs.String("role", accounts.RoleMember, "Rolle des neuen Kontos: member oder owner")
		note := fs.String("note", "", "Notiz für dich, z. B. für wen die Einladung ist")
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		inv, tok, err := acc.CreateInvite(ctx, nil, *role, *uses, time.Duration(*days)*24*time.Hour, *note)
		if err != nil {
			fmt.Fprintln(os.Stderr, "Fehler:", err)
			return 1
		}
		fmt.Printf("Einladung %d erstellt (%s, %d× verwendbar, gültig bis %s).\n", inv.ID, inv.Role, inv.MaxUses, inv.ExpiresAt.Local().Format("02.01.2006 15:04"))
		fmt.Println("Link (wird nur jetzt angezeigt, gespeichert wird nur ein Hash):")
		if cfg.PublicBaseURL != "" {
			fmt.Println(cfg.PublicBaseURL + "/#/einladung/" + tok)
		} else {
			// Ohne feste Adresse kennt der Server seine Adresse nur aus Anfragen. Der Teil ab „#“ genügt:
			// Vorn steht die Adresse, unter der du den Server im Browser aufrufst.
			fmt.Println("<Adresse des Servers>/#/einladung/" + tok)
			fmt.Println("(SHIPIT_PUBLIC_BASE_URL ist nicht gesetzt: Ersetze <Adresse des Servers> durch die Adresse, unter der du den Server im Browser öffnest, mit https davor.)")
		}
		return 0
	case "reset-password":
		if len(args) != 2 {
			fmt.Fprint(os.Stderr, "Aufruf: shipitd reset-password BENUTZERNAME\n")
			return 2
		}
		pw, err := acc.ResetPassword(ctx, args[1])
		if errors.Is(err, accounts.ErrNotFound) {
			fmt.Fprintf(os.Stderr, "Benutzer %q gibt es nicht.\n", strings.ToLower(args[1]))
			return 1
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "Fehler:", err)
			return 1
		}
		fmt.Println("Neues Passwort (wird nur jetzt angezeigt; alle Geräte sind abgemeldet):")
		fmt.Println(pw)
		return 0
	}
	fmt.Fprintf(os.Stderr, "Unbekannter Befehl %q.\n\n%s", args[0], usageCommands)
	return 2
}
