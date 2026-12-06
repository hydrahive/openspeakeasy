package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"openspeakeasy/internal/accounts"
	"openspeakeasy/internal/config"
)

const usageCommands = `Befehle (benötigen dieselbe Konfiguration wie der Server):

  speakeasyd invite [-uses N] [-days N] [-role member|owner] [-note TEXT]
        Erstellt eine Einladung und gibt den Einladungslink einmal aus.
        Die erste Einladung (-role owner) legt den ersten Besitzer an.
  speakeasyd reset-password BENUTZERNAME
        Setzt ein neues Zufallspasswort und meldet alle Geräte ab.
  speakeasyd unlock BENUTZERNAME
        Hebt die Anmeldesperre auf (Fehlversuche löschen). Passwort und Sitzungen bleiben unverändert.
  speakeasyd disable BENUTZERNAME
        Sperrt ein Konto und beendet alle seine Sitzungen. Der letzte aktive Besitzer kann nicht gesperrt werden.
  speakeasyd enable BENUTZERNAME
        Hebt die Sperre eines Kontos wieder auf.
  speakeasyd invites
        Listet alle Einladungen (ID, Rolle, Nutzung, Gültigkeit, Status, Notiz).
  speakeasyd revoke-invite ID
        Zieht eine Einladung zurück (bereits angelegte Konten bleiben bestehen).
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
			fmt.Println("(SPEAKEASY_PUBLIC_BASE_URL ist nicht gesetzt: Ersetze <Adresse des Servers> durch die Adresse, unter der du den Server im Browser öffnest, mit https davor.)")
		}
		return 0
	case "reset-password":
		if len(args) != 2 {
			fmt.Fprint(os.Stderr, "Aufruf: speakeasyd reset-password BENUTZERNAME\n")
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
	case "unlock":
		if len(args) != 2 {
			fmt.Fprint(os.Stderr, "Aufruf: speakeasyd unlock BENUTZERNAME\n")
			return 2
		}
		n, err := acc.Unlock(ctx, args[1])
		if errors.Is(err, accounts.ErrNotFound) {
			fmt.Fprintf(os.Stderr, "Benutzer %q gibt es nicht.\n", strings.ToLower(args[1]))
			return 1
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "Fehler:", err)
			return 1
		}
		fmt.Printf("Anmeldesperre für %q aufgehoben (%d Fehlversuch(e) entfernt).\n", strings.ToLower(args[1]), n)
		return 0
	case "disable":
		if len(args) != 2 {
			fmt.Fprint(os.Stderr, "Aufruf: speakeasyd disable BENUTZERNAME\n")
			return 2
		}
		err := acc.Disable(ctx, args[1])
		switch {
		case errors.Is(err, accounts.ErrNotFound):
			fmt.Fprintf(os.Stderr, "Benutzer %q gibt es nicht.\n", strings.ToLower(args[1]))
			return 1
		case errors.Is(err, accounts.ErrLastOwner):
			fmt.Fprintln(os.Stderr, "Dieses Konto ist der letzte aktive Besitzer und kann nicht gesperrt werden: Es müsste zuerst einen weiteren Besitzer geben.")
			return 1
		case err != nil:
			fmt.Fprintln(os.Stderr, "Fehler:", err)
			return 1
		}
		fmt.Printf("Konto %q gesperrt. Alle seine Sitzungen sind beendet.\n", strings.ToLower(args[1]))
		return 0
	case "enable":
		if len(args) != 2 {
			fmt.Fprint(os.Stderr, "Aufruf: speakeasyd enable BENUTZERNAME\n")
			return 2
		}
		err := acc.Enable(ctx, args[1])
		if errors.Is(err, accounts.ErrNotFound) {
			fmt.Fprintf(os.Stderr, "Benutzer %q gibt es nicht.\n", strings.ToLower(args[1]))
			return 1
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "Fehler:", err)
			return 1
		}
		fmt.Printf("Konto %q ist wieder entsperrt.\n", strings.ToLower(args[1]))
		return 0
	case "invites":
		list, err := acc.ListInvites(ctx)
		if err != nil {
			fmt.Fprintln(os.Stderr, "Fehler:", err)
			return 1
		}
		if len(list) == 0 {
			fmt.Println("Keine Einladungen vorhanden.")
			return 0
		}
		fmt.Printf("%-6s %-8s %-10s %-19s %-13s %s\n", "ID", "Rolle", "Nutzung", "Gültig bis", "Status", "Notiz")
		for _, inv := range list {
			fmt.Printf("%-6d %-8s %-10s %-19s %-13s %s\n",
				inv.ID, inv.Role, strconv.Itoa(inv.Uses)+"/"+strconv.Itoa(inv.MaxUses),
				inv.ExpiresAt.Local().Format("02.01.2006 15:04"), inv.Status(), inv.Note)
		}
		return 0
	case "revoke-invite":
		if len(args) != 2 {
			fmt.Fprint(os.Stderr, "Aufruf: speakeasyd revoke-invite ID\n")
			return 2
		}
		id, perr := strconv.ParseInt(args[1], 10, 64)
		if perr != nil {
			fmt.Fprintf(os.Stderr, "%q ist keine gültige Einladungs-ID.\n", args[1])
			return 2
		}
		if err := acc.RevokeInvite(ctx, id); err != nil {
			if errors.Is(err, accounts.ErrNotFound) {
				fmt.Fprintf(os.Stderr, "Einladung %d gibt es nicht oder ist schon zurückgezogen.\n", id)
				return 1
			}
			fmt.Fprintln(os.Stderr, "Fehler:", err)
			return 1
		}
		fmt.Printf("Einladung %d zurückgezogen.\n", id)
		return 0
	}
	fmt.Fprintf(os.Stderr, "Unbekannter Befehl %q.\n\n%s", args[0], usageCommands)
	return 2
}
