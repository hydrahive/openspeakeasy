// MLS-Commits und Welcomes (M2 Scheibe 2, Vertrag docs/entwicklung/m2-s2-vertrag.md, Teil A).
//
// Dieses Paket enthält bewusst KEINE MLS-Logik: Der Server prüft nur, dass Commit und Welcome als
// die erwartete MLSMessage lesbar sind (internal/e2e, TLS-Formprüfung), und ordnet Commits je Gruppe
// über die Epoche. Die kryptografische Gültigkeit bleibt beim Client.
package rooms

import (
	"context"
	"encoding/base64"
	"errors"

	"github.com/jackc/pgx/v5"

	"openspeakeasy/internal/events"
	"openspeakeasy/internal/rights"
)

const (
	// MLSTypeCommit ist der Ereignistyp, unter dem ein angenommener Commit in events gespeichert wird.
	MLSTypeCommit = "mls.commit.v1"
	// MaxMLSCommitBytes begrenzt einen einzelnen Commit (Formprüfung geht über die ganze Nachricht;
	// ein großzügiger, aber endlicher Rahmen wie bei KeyPackages schützt vor beliebig großen Eingaben).
	MaxMLSCommitBytes = 65536
	// MaxMLSWelcomeBytes entspricht der Spaltenbegrenzung in der Migration (mls_welcomes.welcome).
	MaxMLSWelcomeBytes = 65536
)

// Fehler für POST /api/v1/rooms/{room_id}/mls/commits (Vertrag M2 S2, Abschnitt 2).
var (
	// ErrNotMLSEnabled meldet, dass der Raum nicht mls_enabled ist (Teil B setzt das beim Anlegen
	// einer DM; Teil A braucht es für die eigenen Go-Tests direkt in der Datenbank).
	ErrNotMLSEnabled = errors.New("dieser Raum ist nicht für MLS eingerichtet")
	// ErrEpochConflict meldet, dass ein anderer Commit diese Epoche schon abgelöst hat.
	ErrEpochConflict = errors.New("ein anderer Commit war schneller")
)

// ErrEpochConflictWith trägt die jetzt gültige Epoche (für die Antwort an den Client, Vertrag:
// "409 epoch_conflict mit current_epoch").
type ErrEpochConflictWith struct{ CurrentEpoch int64 }

func (e ErrEpochConflictWith) Error() string { return ErrEpochConflict.Error() }
func (e ErrEpochConflictWith) Unwrap() error { return ErrEpochConflict }

// MLSWelcomeInput ist ein Welcome für genau ein Gerät (Vertrag: "ein Welcome ist nicht an die Gruppe
// gerichtet, sondern an ein neues Mitglied"). DeviceID ist roh (16 Byte), Welcome die TLS-kodierten
// Bytes der MLSMessage (wire_format mls_welcome), schon formgeprüft durch den Aufrufer.
type MLSWelcomeInput struct {
	DeviceID []byte
	Welcome  []byte
}

// AddMLSCommitResult ist die Antwort von AddMLSCommit.
type AddMLSCommitResult struct {
	NewEpoch int64
	Event    events.Event
}

// AddMLSCommit nimmt einen Commit für die Gruppe (= Raum) roomID an, wenn epoch genau der
// gespeicherten current_epoch entspricht (Vertrag Abschnitt 2: "epoch ist die Epoche, auf der der
// Commit aufbaut"). Bei Erfolg: current_epoch wird atomar auf epoch+1 gesetzt, der Commit als
// Ereignis mls.commit.v1 (enc="mls") gespeichert, jedes Welcome in mls_welcomes abgelegt.
//
// deviceID ist das Gerät der Sitzung (vom Aufrufer schon mit RequireDeviceForSession geprüft, hier
// nur noch zur Ablage der Event-Device-Kennung nicht gebraucht — die Ereignis-Hülle leitet device_id
// weiterhin aus der Sitzung ab, wie jedes andere Ereignis, siehe appendTx/deviceID).
func (s *Service) AddMLSCommit(ctx context.Context, a Actor, roomID string, epoch int64, commitBytes []byte, groupID []byte, welcomes []MLSWelcomeInput) (AddMLSCommitResult, error) {
	var out AddMLSCommitResult
	err := pgx.BeginFunc(ctx, s.db.Pool, func(tx pgx.Tx) error {
		r, member, err := s.roomLookup(ctx, tx, roomID, a.UserID, true)
		if err != nil {
			return err
		}
		if d := rights.Can(a.subject(), rights.RoomSend, resource(r, member)); !d.Allowed {
			return ErrForbidden{d.Reason}
		}
		var mlsEnabled bool
		if err := tx.QueryRow(ctx, `SELECT mls_enabled FROM rooms WHERE id = $1`, r.pk).Scan(&mlsEnabled); err != nil {
			return err
		}
		if !mlsEnabled {
			return ErrNotMLSEnabled
		}
		if string(groupID) != roomID {
			return ErrInput{"commit", "invalid_input", "group_id des Commits passt nicht zu diesem Raum."}
		}

		// Anlage bei Epoche 0 (Vertrag Abschnitt 1, "beide legen gleichzeitig an"): Für diese Gruppe
		// gibt es noch keine Zeile, der erste erfolgreiche Commit legt current_epoch=0 an.
		// ON CONFLICT DO NOTHING macht das nebenläufigkeitssicher (die Raumzeile ist durch FOR UPDATE
		// oben schon gesperrt, ein zweiter gleichzeitiger Versuch wartet dort, nicht hier).
		if _, err := tx.Exec(ctx, `INSERT INTO mls_groups (room_pk, current_epoch) VALUES ($1, 0) ON CONFLICT (room_pk) DO NOTHING`, r.pk); err != nil {
			return err
		}

		// Epochenprüfung atomar: UPDATE … WHERE current_epoch = $epoch. 0 betroffene Zeilen heißt "zu
		// spät" (Vertrag Abschnitt 2) — es gibt keine Lücke zwischen Prüfen und Schreiben, weil die
		// Raumzeile (und damit implizit diese Transaktion) schon exklusiv gesperrt ist (FOR UPDATE
		// oben); ein gleichzeitiger zweiter Versuch wartet dort, bis dieser hier committet oder
		// zurückrollt, sieht danach den neuen Stand und bekommt hier korrekt 0 Zeilen.
		tag, err := tx.Exec(ctx, `UPDATE mls_groups SET current_epoch = $2 WHERE room_pk = $1 AND current_epoch = $3`, r.pk, epoch+1, epoch)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			var current int64
			if err := tx.QueryRow(ctx, `SELECT current_epoch FROM mls_groups WHERE room_pk = $1`, r.pk).Scan(&current); err != nil {
				return err
			}
			return ErrEpochConflictWith{CurrentEpoch: current}
		}

		canon, err := events.Canonical([]byte(`{"commit":"` + base64.RawURLEncoding.EncodeToString(commitBytes) + `"}`))
		if err != nil {
			return err
		}
		ev, err := s.appendMLSTx(ctx, tx, &r, a, canon)
		if err != nil {
			return err
		}
		for _, w := range welcomes {
			if _, err := tx.Exec(ctx, `INSERT INTO mls_welcomes (room_pk, device_id, epoch, welcome) VALUES ($1,$2,$3,$4)`,
				r.pk, w.DeviceID, epoch+1, w.Welcome); err != nil {
				return err
			}
		}
		out = AddMLSCommitResult{NewEpoch: epoch + 1, Event: ev}
		return nil
	})
	return out, err
}

// appendMLSTx ist wie appendTx, aber mit enc = EncMLS statt EncClear (Vertrag Abschnitt 2/3: Commits
// und verschlüsselte Nachrichten tragen enc="mls"; der Inhalt selbst ist hier schon das fertige,
// kanonische JSON {"commit":"…"}, kein weiteres SetContent-Argument nötig als canon).
func (s *Service) appendMLSTx(ctx context.Context, tx pgx.Tx, r *Room, a Actor, canon []byte) (events.Event, error) {
	var prev string
	var last int64
	if err := tx.QueryRow(ctx, `SELECT last_seq, last_event_id FROM rooms WHERE id = $1`, r.pk).Scan(&last, &prev); err != nil {
		return events.Event{}, err
	}
	var ts int64
	if err := tx.QueryRow(ctx, `SELECT (extract(epoch from clock_timestamp())*1000)::bigint`).Scan(&ts); err != nil {
		return events.Event{}, err
	}
	ev := events.Event{
		RoomID: r.RoomID, Seq: last + 1, Sender: s.senderID(a), DeviceID: s.deviceID(a.SessionID), Type: MLSTypeCommit,
		Enc: events.EncMLS, TS: ts, PrevHash: prev,
	}
	if err := ev.SetContent(canon); err != nil {
		return events.Event{}, err
	}
	if err := ev.Seal(s.priv); err != nil {
		return events.Event{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO events (room_pk, seq, event_id, sender_id, sender, device_id, type, content, content_hash, content_salt, enc, ts_ms, prev_hash, sig, thread_root, target)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
		r.pk, ev.Seq, ev.EventID, a.UserID, ev.Sender, ev.DeviceID, ev.Type, string(ev.Content), ev.ContentHash, ev.ContentSalt, ev.Enc, ev.TS, ev.PrevHash, ev.Sig,
		ev.ThreadRoot, ev.Target); err != nil {
		return events.Event{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE rooms SET last_seq = $2, last_event_id = $3 WHERE id = $1`, r.pk, ev.Seq, ev.EventID); err != nil {
		return events.Event{}, err
	}
	r.LastSeq = ev.Seq
	return ev, nil
}
