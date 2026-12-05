package rooms

import (
	"bytes"
	"context"
	"errors"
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
	up, err := f.svc.Upload(ctx, anna, room.RoomID, "a.txt", strings.NewReader("hallo"))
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
		up, err := f.svc.Upload(ctx, owner, room.RoomID, name, strings.NewReader(name))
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
	up, _ := f.svc.Upload(context.Background(), owner, room.RoomID, "a.txt", bytes.NewReader([]byte("x")))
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
