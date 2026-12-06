//go:build linux

package blobs

import "syscall"

// freeBytes liefert den freien Speicherplatz im Dateisystem von dir (Prüfbericht M2: Mindest-
// Freispeicher). Bavail statt Bfree: Bavail ist der Platz, der auch einem unprivilegierten
// Prozess zur Verfügung steht (ohne die für root reservierte Reserve), das ist die für den
// Server realistische Zahl.
func freeBytes(dir string) (uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return st.Bavail * uint64(st.Bsize), nil
}
