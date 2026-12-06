package rooms

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"shipit-connect/internal/accounts"
	"strconv"
	"strings"
	"testing"
	"time"

	"shipit-connect/internal/blobs"
)

func attachFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	store, err := blobs.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f.svc.SetBlobs(store)
	return f
}

func token(f *fixture, id string, uid int64, exp time.Time) string {
	return strconv.FormatInt(exp.Unix(), 10) + "." + strconv.FormatInt(uid, 10) + "." + f.svc.sign(id, uid, exp.Unix())
}

// Ein ungesendeter Upload gehört nur dem Hochladenden: Auch ein gültig signierter Link eines anderen Kontos, der
// im Raum lesen darf, öffnet ihn nicht (Open prüft das selbst, nicht nur Link).
func TestOpenRefusesForeignPendingUploadEvenWithValidToken(t *testing.T) {
	f := attachFixture(t)
	owner := f.user("owner", "chef")
	anna := f.user("member", "anna")
	room := f.room(owner, "community")
	ctx := context.Background()
	up, err := f.svc.Upload(ctx, anna, room.RoomID, "a.txt", strings.NewReader("hallo"), 0)
	if err != nil {
		t.Fatal(err)
	}
	exp := time.Now().Add(time.Minute)
	if _, err := f.svc.Open(ctx, up.ID, token(f, up.ID, anna.UserID, exp)); err != nil {
		t.Fatalf("Hochladender: %v", err)
	}
	var fb ErrForbidden
	if _, err := f.svc.Open(ctx, up.ID, token(f, up.ID, owner.UserID, exp)); !errors.As(err, &fb) {
		t.Errorf("fremder Upload mit gültigem Link: %v", err)
	}
}

// Die Signatur deckt Datei, Konto und Frist ab: Wird eines davon im Token getauscht, ist er ungültig.
func TestTokenSignatureCoversFileAccountAndDeadline(t *testing.T) {
	f := attachFixture(t)
	owner := f.user("owner", "chef")
	room := f.room(owner, "community")
	ctx := context.Background()
	mk := func(name string) Attachment {
		up, err := f.svc.Upload(ctx, owner, room.RoomID, name, strings.NewReader(name), 0)
		if err != nil {
			t.Fatal(err)
		}
		return up
	}
	a, b := mk("a.txt"), mk("b.txt")
	exp := time.Now().Add(time.Minute)
	good := token(f, a.ID, owner.UserID, exp)
	if _, err := f.svc.Open(ctx, a.ID, good); err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(good, ".")
	later := strconv.FormatInt(exp.Add(time.Hour).Unix(), 10) + "." + parts[1] + "." + parts[2]
	for name, c := range map[string]struct{ id, tok string }{
		"andere Datei": {b.ID, good},
		"späte Frist":  {a.ID, later},
	} {
		if _, err := f.svc.Open(ctx, c.id, c.tok); !errors.Is(err, ErrBadLink) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestLinkKeyDependsOnServerKey(t *testing.T) {
	f := attachFixture(t)
	owner := f.user("owner", "chef")
	room := f.room(owner, "community")
	up, _ := f.svc.Upload(context.Background(), owner, room.RoomID, "a.txt", bytes.NewReader([]byte("x")), 0)
	exp := time.Now().Add(time.Minute)
	other := attachFixture(t) // anderer Server, anderer Schlüssel
	if _, err := f.svc.Open(context.Background(), up.ID, token(other, up.ID, owner.UserID, exp)); !errors.Is(err, ErrBadLink) {
		t.Errorf("Link eines anderen Servers: %v", err)
	}
}

// Eine Kennung, die keine ist (etwa ein Pfad), wird beim Abruf als ungültiger Link abgewiesen, selbst wenn der
// Aufrufer sie mit dem Schlüssel des Servers ordentlich signiert hätte.
func TestOpenRejectsMalformedIDEvenIfSigned(t *testing.T) {
	f := attachFixture(t)
	owner := f.user("owner", "chef")
	for _, id := range []string{"../../etc/passwd", "kurz", strings.Repeat("A", 23)} {
		if _, err := f.svc.Open(context.Background(), id, token(f, id, owner.UserID, time.Now().Add(time.Minute))); !errors.Is(err, ErrBadLink) {
			t.Errorf("Kennung %q: %v", id, err)
		}
	}
}

// Prüfbericht A1: Ein Upload, der scheitert (zu groß, leer, abgebrochen), gibt seinen Platz zurück. Sonst könnte ein
// Konto sich mit Fehlschlägen selbst sperren oder, schlimmer, die Zählung dauerhaft verfälschen.
func TestFailedUploadsReleaseTheirSlot(t *testing.T) {
	f := attachFixture(t)
	owner := f.user(accounts.RoleOwner, "chef")
	r := f.room(owner, "community")
	ctx := context.Background()
	// Zu groß (ohne Längenangabe, der Dienst bricht im Strom ab), leer, und vom Leser abgebrochen.
	for i := 0; i < MaxPendingUploads+5; i++ {
		if _, err := f.svc.Upload(ctx, owner, r.RoomID, "gross", io.LimitReader(zeros{}, MaxAttachmentBytes+1), 0); err == nil {
			t.Fatal("zu große Datei muss abgelehnt werden")
		}
		if _, err := f.svc.Upload(ctx, owner, r.RoomID, "leer", strings.NewReader(""), 0); err == nil {
			t.Fatal("leere Datei muss abgelehnt werden")
		}
		if _, err := f.svc.Upload(ctx, owner, r.RoomID, "kaputt", io.MultiReader(strings.NewReader("anfang"), errReader{}), 0); err == nil {
			t.Fatal("abgebrochener Upload muss einen Fehler melden")
		}
	}
	f.svc.uploadMu.Lock()
	n := f.svc.inflight[owner.UserID]
	f.svc.uploadMu.Unlock()
	if n != 0 {
		t.Fatalf("nach Fehlschlägen stehen noch %d Vormerkungen", n)
	}
	for i := 0; i < MaxPendingUploads; i++ {
		if _, err := f.svc.Upload(ctx, owner, r.RoomID, "ok", strings.NewReader("x"), 0); err != nil {
			t.Fatalf("Platz nach Fehlschlägen nicht zurückgegeben (Upload %d): %v", i, err)
		}
	}
	if _, err := f.svc.Upload(ctx, owner, r.RoomID, "zuviel", strings.NewReader("x"), 0); err == nil {
		t.Fatal("der 21. Upload muss abgelehnt werden")
	}
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("Verbindung abgebrochen") }

// Prüfbericht A3: Das Aufräumen entfernt auch unfertige Dateien aus einem harten Abbruch, aber keine frischen.
func TestCleanupOrphansAlsoSweepsOldTempFiles(t *testing.T) {
	dir := t.TempDir()
	f := newFixture(t)
	store, err := blobs.NewFS(dir)
	if err != nil {
		t.Fatal(err)
	}
	f.svc.SetBlobs(store)
	sub := filepath.Join(dir, "ab")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	alt, neu := filepath.Join(sub, ".tmp-alt"), filepath.Join(sub, ".tmp-neu")
	for _, p := range []string{alt, neu} {
		if err := os.WriteFile(p, []byte("halb"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	vor := time.Now().Add(-3 * time.Hour)
	if err := os.Chtimes(alt, vor, vor); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CleanupOrphans(context.Background(), time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(alt); err == nil {
		t.Error("die alte unfertige Datei muss aufgeräumt sein")
	}
	if _, err := os.Stat(neu); err != nil {
		t.Errorf("die frische unfertige Datei (laufender Upload) darf nicht aufgeräumt werden: %v", err)
	}
}
