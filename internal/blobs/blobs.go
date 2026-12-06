// Package blobs speichert Dateien (Anhänge) hinter einer kleinen Schnittstelle (ADR 0009).
//
// Der Rest des Servers kennt nur Store. Heute gibt es einen Speicher im Dateisystem; ein Objektspeicher
// (S3 und ähnliche) ließe sich später hinter dieselbe Schnittstelle setzen, ohne den Rest anzufassen.
package blobs

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// ErrTooLarge meldet, dass die Daten die erlaubte Größe überschreiten. Es wird nichts gespeichert.
var ErrTooLarge = errors.New("Datei zu groß")

// ErrNotFound meldet, dass es zu der Kennung keine Datei gibt.
var ErrNotFound = errors.New("Datei nicht gefunden")

// File ist eine geöffnete Datei. Sie lässt sich teilweise lesen (Range-Anfragen).
type File interface {
	io.ReadSeeker
	io.Closer
}

// Entry ist ein Eintrag der Dateiliste.
type Entry struct {
	ID       string
	Modified time.Time
}

// Store ist die Schnittstelle zum Speicher.
type Store interface {
	// Put speichert höchstens max Bytes. Mehr führt zu ErrTooLarge, und nichts bleibt zurück. head sind die
	// ersten (bis zu 512) Bytes, damit der Aufrufer den Typ erkennen kann; sum ist der SHA-256 (Base64url).
	Put(ctx context.Context, id string, r io.Reader, max int64) (n int64, head []byte, sum string, err error)
	Open(id string) (File, error)
	Delete(id string) error
	List() ([]Entry, error)
	// SweepTemp entfernt unfertige Dateien (`.tmp-…`), die seit olderThan nicht mehr beschrieben wurden. Sie bleiben nur
	// nach einem harten Abbruch (SIGKILL, Stromausfall) zurück und erscheinen in List nie (Prüfbericht A3).
	SweepTemp(olderThan time.Duration) (int, error)
	// FreeBytes liefert den freien Speicherplatz im Dateisystem des Speichers (Prüfbericht M2: Mindest-
	// Freispeicher, bevor der Server weitere Uploads mit 507 ablehnt).
	FreeBytes() (uint64, error)
}

var idRE = regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`)

// ValidID sagt, ob id die Form einer Kennung hat. Nur solche Kennungen erreichen das Dateisystem.
func ValidID(id string) bool { return idRE.MatchString(id) }

// FS speichert Dateien in einem Verzeichnis.
type FS struct{ dir string }

// NewFS legt das Verzeichnis an (Rechte 0700) und liefert den Speicher.
func NewFS(dir string) (*FS, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("Anhang-Verzeichnis %s: %w", dir, err)
	}
	return &FS{dir: dir}, nil
}

func (f *FS) path(id string) (string, error) {
	if !ValidID(id) {
		return "", errors.New("ungültige Kennung")
	}
	return filepath.Join(f.dir, id[:2], id), nil
}

// Put siehe Store.
func (f *FS) Put(ctx context.Context, id string, r io.Reader, max int64) (int64, []byte, string, error) {
	p, err := f.path(id)
	if err != nil {
		return 0, nil, "", err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return 0, nil, "", err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".tmp-")
	if err != nil {
		return 0, nil, "", err
	}
	tmpName := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			tmp.Close()
			os.Remove(tmpName)
		}
	}()
	h := sha256.New()
	head := make([]byte, 0, 512)
	var n int64
	buf := make([]byte, 64<<10)
	for {
		if err := ctx.Err(); err != nil {
			return 0, nil, "", err
		}
		k, rerr := r.Read(buf)
		if k > 0 {
			n += int64(k)
			if n > max {
				return 0, nil, "", ErrTooLarge
			}
			if len(head) < 512 {
				head = append(head, buf[:min(k, 512-len(head))]...)
			}
			h.Write(buf[:k])
			if _, err := tmp.Write(buf[:k]); err != nil {
				return 0, nil, "", err
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return 0, nil, "", rerr
		}
	}
	if err := tmp.Sync(); err != nil {
		return 0, nil, "", err
	}
	if err := tmp.Close(); err != nil {
		return 0, nil, "", err
	}
	if err := os.Rename(tmpName, p); err != nil {
		return 0, nil, "", err
	}
	ok = true
	return n, head, base64.RawURLEncoding.EncodeToString(h.Sum(nil)), nil
}

// Open siehe Store.
func (f *FS) Open(id string) (File, error) {
	p, err := f.path(id)
	if err != nil {
		return nil, ErrNotFound
	}
	file, err := os.Open(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	return file, err
}

// Delete siehe Store. Eine fehlende Datei ist kein Fehler.
func (f *FS) Delete(id string) error {
	p, err := f.path(id)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// List siehe Store. Unfertige Dateien (.tmp-) erscheinen nicht.
func (f *FS) List() ([]Entry, error) {
	var out []Entry
	subs, err := os.ReadDir(f.dir)
	if err != nil {
		return nil, err
	}
	for _, d := range subs {
		if !d.IsDir() {
			continue
		}
		files, err := os.ReadDir(filepath.Join(f.dir, d.Name()))
		if err != nil {
			return nil, err
		}
		for _, e := range files {
			if !ValidID(e.Name()) {
				continue
			}
			info, err := e.Info()
			if err != nil {
				continue
			}
			out = append(out, Entry{ID: e.Name(), Modified: info.ModTime()})
		}
	}
	return out, nil
}

// SweepTemp siehe Store. Ein laufender Upload schreibt fortlaufend und ist daher nie älter als olderThan; wähle olderThan
// deutlich länger als der längste denkbare Upload ohne Lebenszeichen.
func (f *FS) SweepTemp(olderThan time.Duration) (int, error) {
	subs, err := os.ReadDir(f.dir)
	if err != nil {
		return 0, err
	}
	removed := 0
	cutoff := time.Now().Add(-olderThan)
	for _, d := range subs {
		if !d.IsDir() {
			continue
		}
		files, err := os.ReadDir(filepath.Join(f.dir, d.Name()))
		if err != nil {
			return removed, err
		}
		for _, e := range files {
			if !strings.HasPrefix(e.Name(), ".tmp-") || e.IsDir() {
				continue
			}
			info, err := e.Info()
			if err != nil || !info.ModTime().Before(cutoff) {
				continue
			}
			if os.Remove(filepath.Join(f.dir, d.Name(), e.Name())) == nil {
				removed++
			}
		}
	}
	return removed, nil
}

// FreeBytes liefert den freien Speicherplatz im Dateisystem dieses Verzeichnisses (Prüfbericht M2).
func (f *FS) FreeBytes() (uint64, error) { return freeBytes(f.dir) }
