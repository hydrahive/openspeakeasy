package blobs

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const id1 = "AAAAAAAAAAAAAAAAAAAAAA"

func store(t *testing.T) (*FS, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "blobs")
	s, err := NewFS(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s, dir
}

func TestPutOpenDeleteRoundTrip(t *testing.T) {
	s, _ := store(t)
	data := bytes.Repeat([]byte("abc\x00\xff"), 5000)
	n, head, sum, err := s.Put(context.Background(), id1, bytes.NewReader(data), 1<<20)
	if err != nil || n != int64(len(data)) {
		t.Fatalf("Put: %d %v", n, err)
	}
	if !bytes.Equal(head, data[:512]) {
		t.Error("head sind nicht die ersten 512 Bytes")
	}
	want := sha256.Sum256(data)
	if sum != base64.RawURLEncoding.EncodeToString(want[:]) {
		t.Errorf("Prüfsumme: %s", sum)
	}
	f, err := s.Open(id1)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(f)
	f.Close()
	if !bytes.Equal(got, data) {
		t.Error("Inhalt weicht ab")
	}
	if err := s.Delete(id1); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Open(id1); !errors.Is(err, ErrNotFound) {
		t.Errorf("nach dem Löschen: %v", err)
	}
	if err := s.Delete(id1); err != nil {
		t.Errorf("Löschen einer fehlenden Datei ist kein Fehler: %v", err)
	}
}

func TestExactlyMaxIsFineOneMoreIsRefusedAndLeavesNothing(t *testing.T) {
	s, dir := store(t)
	const max = 1000
	if _, _, _, err := s.Put(context.Background(), id1, bytes.NewReader(make([]byte, max)), max); err != nil {
		t.Fatalf("genau max: %v", err)
	}
	id2 := "BBBBBBBBBBBBBBBBBBBBBB"
	if _, _, _, err := s.Put(context.Background(), id2, bytes.NewReader(make([]byte, max+1)), max); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("max+1: %v", err)
	}
	if _, err := s.Open(id2); !errors.Is(err, ErrNotFound) {
		t.Error("zu große Datei darf nicht gespeichert sein")
	}
	// auch keine unfertigen Reste
	var rest []string
	filepath.Walk(dir, func(p string, i os.FileInfo, err error) error {
		if err == nil && !i.IsDir() && strings.Contains(i.Name(), ".tmp-") {
			rest = append(rest, p)
		}
		return nil
	})
	if len(rest) != 0 {
		t.Errorf("Reste: %v", rest)
	}
	// ein Strom unbekannter Länge wird nach max+1 abgebrochen, ohne alles zu lesen
	r := &countingReader{}
	if _, _, _, err := s.Put(context.Background(), id2, r, max); !errors.Is(err, ErrTooLarge) {
		t.Fatal(err)
	}
	if r.n > max+(64<<10) {
		t.Errorf("es wurde zu viel gelesen: %d", r.n)
	}
}

type countingReader struct{ n int64 }

func (c *countingReader) Read(p []byte) (int, error) { c.n += int64(len(p)); return len(p), nil }

func TestOnlyWellFormedIDsReachTheFilesystem(t *testing.T) {
	s, dir := store(t)
	outside := filepath.Join(filepath.Dir(dir), "geheim.txt")
	os.WriteFile(outside, []byte("nicht lesbar"), 0o600)
	for _, bad := range []string{"", "../geheim.txt", "../../etc/passwd", "AAAAAAAAAAAAAAAAAAAAA", "AAAAAAAAAAAAAAAAAAAAAAA", "AAAAAAAAAAAAAAAAAAAA/A", `AAAAAAAAAAAAAAAAAAAA\A`, "AAAAAAAAAAAAAAAAAAAA.A", "AAAAAAAAAAAAAAAAAAAA\x00A"} {
		if _, _, _, err := s.Put(context.Background(), bad, strings.NewReader("x"), 10); err == nil {
			t.Errorf("Put(%q) angenommen", bad)
		}
		if _, err := s.Open(bad); err == nil {
			t.Errorf("Open(%q) angenommen", bad)
		}
		if err := s.Delete(bad); err == nil {
			t.Errorf("Delete(%q) angenommen", bad)
		}
	}
	if b, _ := os.ReadFile(outside); string(b) != "nicht lesbar" {
		t.Error("Datei außerhalb verändert")
	}
}

func TestListShowsOnlyFinishedFiles(t *testing.T) {
	s, dir := store(t)
	s.Put(context.Background(), id1, strings.NewReader("x"), 10)
	os.WriteFile(filepath.Join(dir, "AA", ".tmp-12345"), []byte("halb"), 0o600)
	os.WriteFile(filepath.Join(dir, "fremd.txt"), []byte("x"), 0o600)
	es, err := s.List()
	if err != nil || len(es) != 1 || es[0].ID != id1 {
		t.Fatalf("Liste: %v %v", es, err)
	}
}

func TestDirectoryIsPrivate(t *testing.T) {
	_, dir := store(t)
	st, err := os.Stat(dir)
	if err != nil || st.Mode().Perm() != 0o700 {
		t.Errorf("Rechte des Verzeichnisses: %v %v", st.Mode().Perm(), err)
	}
}

func TestCancelledContextStopsAndLeavesNothing(t *testing.T) {
	s, _ := store(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, _, err := s.Put(ctx, id1, strings.NewReader("abc"), 100); err == nil {
		t.Fatal("abgebrochen, aber gespeichert")
	}
	if _, err := s.Open(id1); !errors.Is(err, ErrNotFound) {
		t.Error("nach Abbruch darf nichts da sein")
	}
}

// Prüfbericht A3: Nach einem harten Abbruch bleibt eine unfertige Datei (.tmp-…) liegen, die List nie zeigt. SweepTemp
// räumt sie weg, aber nur, wenn sie alt ist: Ein laufender Upload schreibt fortlaufend und darf nicht getroffen werden.
func TestSweepTempRemovesOnlyOldUnfinishedFiles(t *testing.T) {
	dir := t.TempDir()
	st, err := NewFS(dir)
	if err != nil {
		t.Fatal(err)
	}
	id := "AAAAAAAAAAAAAAAAAAAAAA"
	if _, _, _, err := st.Put(context.Background(), id, strings.NewReader("fertig"), 100); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(dir, id[:2])
	alt := filepath.Join(sub, ".tmp-alt")
	neu := filepath.Join(sub, ".tmp-neu")
	fremd := filepath.Join(sub, "notiz.txt")
	for _, p := range []string{alt, neu, fremd} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	vorStunden := time.Now().Add(-3 * time.Hour)
	if err := os.Chtimes(alt, vorStunden, vorStunden); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(fremd, vorStunden, vorStunden); err != nil {
		t.Fatal(err)
	}
	n, err := st.SweepTemp(time.Hour)
	if err != nil || n != 1 {
		t.Fatalf("erwartet genau 1 entfernte Datei: n=%d err=%v", n, err)
	}
	if _, err := os.Stat(alt); err == nil {
		t.Error("die alte unfertige Datei muss entfernt sein")
	}
	for name, p := range map[string]string{"frische unfertige Datei": neu, "fremde Datei": fremd, "fertige Datei": filepath.Join(sub, id)} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s darf nicht entfernt werden: %v", name, err)
		}
	}
	// Ein laufender Upload (Put) ist nie betroffen, auch mit sehr kurzer Frist, solange er gerade schreibt.
	if n, _ := st.SweepTemp(0); n < 1 {
		t.Error("mit Frist 0 gilt alles Unfertige als alt")
	}
}
