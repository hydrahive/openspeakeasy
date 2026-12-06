package rooms

// Tests für das Tageskontingent je Konto und den Mindest-Freispeicher (Prüfbericht M2).

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestAttachQuotaRejectsOverLimit: Ein Konto mit Tageskontingent 10 MiB darf nicht mehr als 10 MiB
// in 24 Stunden hochladen; der Server lehnt den Upload ab, der das Kontingent überschreiten würde.
//
// GEGENPROBE: SetAttachLimits(0, 0) aufrufen (Kontingent aus) -> der Test muss scheitern, weil der
// zweite Upload dann angenommen wird. Siehe TestMain-Kommentar unten für den genauen Ablauf.
func TestAttachQuotaRejectsOverLimit(t *testing.T) {
	f := attachFixture(t)
	f.svc.SetAttachLimits(10<<20, 0) // 10 MiB Kontingent, kein Mindest-Freispeicher
	owner := f.user("owner", "chef")
	room := f.room(owner, "community")

	// Erster Upload: 6 MiB, passt ins Kontingent.
	if _, err := f.svc.Upload(context.Background(), owner, room.RoomID, "a.bin", strings.NewReader(strings.Repeat("x", 6<<20)), 6<<20); err != nil {
		t.Fatalf("erster Upload sollte gelingen: %v", err)
	}
	// Zweiter Upload: weitere 6 MiB, zusammen 12 MiB > 10 MiB Kontingent -> abgelehnt.
	_, err := f.svc.Upload(context.Background(), owner, room.RoomID, "b.bin", strings.NewReader(strings.Repeat("y", 6<<20)), 6<<20)
	var ie ErrInput
	if !errors.As(err, &ie) || ie.Code != "quota_exceeded" {
		t.Fatalf("erwarte quota_exceeded, bekam %v", err)
	}
}

// TestAttachQuotaResetsAfter24h: Nach 24 Stunden (gleitendes Fenster, steuerbare Uhr) ist das
// Kontingent wieder frei, weil der alte Upload aus der Zählung fällt.
func TestAttachQuotaResetsAfter24h(t *testing.T) {
	f := attachFixture(t)
	f.svc.SetAttachLimits(10<<20, 0)
	now := time.Now()
	f.svc.SetClock(func() time.Time { return now })
	owner := f.user("owner", "chef")
	room := f.room(owner, "community")

	if _, err := f.svc.Upload(context.Background(), owner, room.RoomID, "a.bin", strings.NewReader(strings.Repeat("x", 6<<20)), 6<<20); err != nil {
		t.Fatalf("erster Upload sollte gelingen: %v", err)
	}
	now = now.Add(25 * time.Hour)
	if _, err := f.svc.Upload(context.Background(), owner, room.RoomID, "b.bin", strings.NewReader(strings.Repeat("y", 6<<20)), 6<<20); err != nil {
		t.Fatalf("nach 24h sollte das Kontingent wieder frei sein: %v", err)
	}
}

// TestAttachQuotaHoldsUnderConcurrency: Das Kontingent gilt auch bei gleichzeitigen Uploads (Vormerk-
// Muster aus A1/89cdd5f): 20 parallele Uploads von je 1 MiB gegen ein Kontingent von 10 MiB dürfen in
// Summe nicht mehr als 10 angenommene Uploads zulassen (± keine Toleranz: exakt die Grenze).
//
// GEGENPROBE: die Vormerkung in reserveUpload entfernen (inflightBytes nicht mitzählen) -> der Test
// muss scheitern, weil dann alle 20 angenommen werden (jeder sieht denselben Datenbank-Stand).
func TestAttachQuotaHoldsUnderConcurrency(t *testing.T) {
	f := attachFixture(t)
	const quota = 10 << 20
	const size = 1 << 20
	const n = 20
	f.svc.SetAttachLimits(quota, 0)
	owner := f.user("owner", "chef")
	room := f.room(owner, "community")

	var wg sync.WaitGroup
	var mu sync.Mutex
	accepted := 0
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := f.svc.Upload(context.Background(), owner, room.RoomID, fmt.Sprintf("f%d.bin", i), strings.NewReader(strings.Repeat("x", size)), size)
			if err == nil {
				mu.Lock()
				accepted++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if accepted != quota/size {
		t.Fatalf("erwarte genau %d angenommene Uploads (Kontingent %d Bytes, je %d Bytes), bekam %d", quota/size, quota, size, accepted)
	}
}

// TestAttachMinFreeRejectsUpload: Unterschreitet der freie Speicherplatz den konfigurierten
// Mindestwert, lehnt der Server Uploads mit ErrInsufficientStorage ab — unabhängig vom Kontingent.
//
// GEGENPROBE: attachMinFreeBytes auf 0 setzen (Prüfung aus) -> der Test muss scheitern, weil der
// Upload dann angenommen wird (das Testverzeichnis hat echten freien Speicher übrig).
func TestAttachMinFreeRejectsUpload(t *testing.T) {
	f := attachFixture(t)
	// Ein unrealistisch hoher Mindestwert (1 PiB) ist auf jedem Testrechner sicher unterschritten,
	// ohne dass wirklich die Platte voll sein muss.
	f.svc.SetAttachLimits(0, 1<<50)
	owner := f.user("owner", "chef")
	room := f.room(owner, "community")

	_, err := f.svc.Upload(context.Background(), owner, room.RoomID, "a.bin", strings.NewReader("x"), 1)
	if !errors.Is(err, ErrInsufficientStorage) {
		t.Fatalf("erwarte ErrInsufficientStorage, bekam %v", err)
	}
}

// TestAttachLimitsDisabledByDefault: Ohne SetAttachLimits (Nullwert) gelten weder Kontingent noch
// Mindest-Freispeicher — bestehende Tests/Aufrufer ohne diese Einstellung dürfen nicht brechen.
func TestAttachLimitsDisabledByDefault(t *testing.T) {
	f := attachFixture(t)
	owner := f.user("owner", "chef")
	room := f.room(owner, "community")
	if _, err := f.svc.Upload(context.Background(), owner, room.RoomID, "a.bin", strings.NewReader(strings.Repeat("x", 20<<20)), 20<<20); err != nil {
		t.Fatalf("ohne Kontingent sollte ein großer Upload nicht am Kontingent scheitern: %v", err)
	}
}
