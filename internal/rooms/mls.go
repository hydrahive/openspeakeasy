// MLS-Commits und Welcomes (M2 Scheibe 2, Vertrag docs/entwicklung/m2-s2-vertrag.md, Teil A).
//
// Dieses Paket enthält bewusst KEINE MLS-Logik: Der Server prüft nur, dass Commit und Welcome als
// die erwartete MLSMessage lesbar sind (internal/e2e, TLS-Formprüfung), und ordnet Commits je Gruppe
// über die Epoche. Die kryptografische Gültigkeit bleibt beim Client.
package rooms

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"

	"openspeakeasy/internal/e2e"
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

// Fehler für POST /api/v1/rooms/{room_id}/mls/commits (Vertrag M2 S2, Abschnitt 2) und für
// SendEnc/Send (Abschnitt 3/4: Durchsetzung von enc passend zu mls_enabled).
var (
	// ErrNotMLSEnabled meldet, dass der Raum nicht mls_enabled ist, aber enc="mls" verlangt wurde
	// (400 encryption_not_enabled) — Commit in einem Klartext-Raum oder eine mls-Nachricht dort.
	ErrNotMLSEnabled = errors.New("dieser Raum ist nicht für MLS eingerichtet")
	// ErrEncryptionRequired meldet umgekehrt, dass ein mls_enabled-Raum enc="clear" abgelehnt hat
	// (400 encryption_required, Vertrag Abschnitt 4: "kein stilles Zurückfallen").
	ErrEncryptionRequired = errors.New("dieser Raum ist verschlüsselt; enc muss mls sein")
	// ErrEpochConflict meldet, dass ein anderer Commit diese Epoche schon abgelöst hat.
	ErrEpochConflict = errors.New("ein anderer Commit war schneller")
	// ErrMembershipPending meldet, dass die letzte Entfernung in diesem Raum noch nicht durch einen
	// Commit quittiert ist (409 membership_pending, Vertrag M2 S3 Abschnitt 3). Nur beim Senden von
	// chat.*, nicht bei Commits selbst (die dürfen immer durch, sonst ließe sich die Sperre nie
	// auflösen).
	ErrMembershipPending = errors.New("eine Entfernung in diesem Raum ist noch nicht quittiert")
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
//
// acksMemberSeq ist M2 S3 (Vertrag Abschnitt 3, optional, nur bei einem Remove-Commit gesetzt): die
// seq eines room.member.v1 mit change="removed" in diesem Raum, das dieser Commit quittiert. Der
// Server nimmt den Wert nur an, wenn an dieser seq wirklich eine solche Entfernung steht (sonst
// ErrInput "invalid_input"), hebt mls_groups.acked_member_seq nur nach oben (GREATEST) und schreibt
// ihn zusätzlich in den gespeicherten Ereignisinhalt ({"commit":"…","acks_member_seq":n}), damit
// Clients die Quittung beim Anwenden prüfen können (Vertrag: "Quittung für alle sichtbar").
func (s *Service) AddMLSCommit(ctx context.Context, a Actor, roomID string, epoch int64, commitBytes []byte, groupID []byte, welcomes []MLSWelcomeInput, acksMemberSeq *int64) (AddMLSCommitResult, error) {
	var out AddMLSCommitResult
	err := pgx.BeginFunc(ctx, s.db.Pool, func(tx pgx.Tx) error {
		r, member, err := s.roomLookup(ctx, tx, roomID, a.UserID, true)
		if err != nil {
			return err
		}
		if d := rights.Can(a.subject(), rights.RoomSend, resource(r, member)); !d.Allowed {
			return ErrForbidden{d.Reason}
		}
		if !r.MLSEnabled {
			return ErrNotMLSEnabled
		}
		if string(groupID) != roomID {
			return ErrInput{"commit", "invalid_input", "group_id des Commits passt nicht zu diesem Raum."}
		}
		if acksMemberSeq != nil {
			var typ string
			var change *string
			err := tx.QueryRow(ctx, `SELECT type, content::jsonb->>'change' FROM events WHERE room_pk = $1 AND seq = $2`, r.pk, *acksMemberSeq).Scan(&typ, &change)
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && (typ != TypeRoomMember || change == nil || *change != "removed")) {
				return ErrInput{"acks_member_seq", "invalid_input", "acks_member_seq muss auf ein room.member.v1 mit change removed in diesem Raum zeigen."}
			}
			if err != nil {
				return err
			}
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

		// acked_member_seq steigt nur (GREATEST, Vertrag: "eine kleinere Quittung senkt nicht").
		if acksMemberSeq != nil {
			if _, err := tx.Exec(ctx, `UPDATE mls_groups SET acked_member_seq = GREATEST(acked_member_seq, $2) WHERE room_pk = $1`, r.pk, *acksMemberSeq); err != nil {
				return err
			}
		}

		contentMap := map[string]any{"commit": base64.RawURLEncoding.EncodeToString(commitBytes)}
		if acksMemberSeq != nil {
			contentMap["acks_member_seq"] = *acksMemberSeq
		}
		contentRaw, err := json.Marshal(contentMap)
		if err != nil {
			return err
		}
		canon, err := events.Canonical(contentRaw)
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

// checkMLSContent prüft Typ und Inhalt eines verschlüsselten Ereignisses (enc="mls", Vertrag
// Abschnitt 3): bei einer Nachricht ist content ausschließlich {"ciphertext":"…"}, bei einer
// Bearbeitung zusätzlich "target" (bleibt Klartext der Hülle, Vertrag: "target bleibt im Klartext der
// Hülle" — darum ein eigenes Feld, NICHT im Ciphertext; je ein eigener, strikter Typ pro
// Ereignistyp, damit ein fremdes Feld wie "target" bei einer Nachricht abgelehnt wird). Der
// Ciphertext selbst muss als MLSMessage mit wire_format=mls_private_message, content_type=application
// lesbar sein und zu groupID passen; die Epoche darin prüft der Aufrufer (SendEnc) gegen
// current_epoch, weil die dafür nötige Raumsperre hier noch nicht gilt. mentions/thread_root/
// attachments gibt es bei enc="mls" nicht (Vertrag: "keine serverseitig geprüften und gezählten
// Erwähnungen"; Anhänge und Fäden sind nicht Teil von S2).
func checkMLSContent(typ, roomID string, raw json.RawMessage) (parsed, error) {
	var p parsed
	switch typ {
	case TypeMessage:
		var m struct {
			Ciphertext *string `json:"ciphertext"`
		}
		if err := strictDecode(raw, &m); err != nil || m.Ciphertext == nil {
			return p, ErrInput{"content", "invalid_content", "Eine verschlüsselte Nachricht braucht genau das Feld ciphertext."}
		}
		epoch, err := decodeMLSCiphertext(*m.Ciphertext, roomID)
		if err != nil {
			return p, err
		}
		p.mlsEpoch = epoch
	case TypeEdit:
		var m struct {
			Target     *string `json:"target"`
			Ciphertext *string `json:"ciphertext"`
		}
		if err := strictDecode(raw, &m); err != nil || m.Ciphertext == nil || m.Target == nil {
			return p, ErrInput{"content", "invalid_content", "Eine verschlüsselte Bearbeitung braucht genau die Felder target und ciphertext."}
		}
		if !threadRootRE.MatchString(*m.Target) {
			return p, ErrInput{"content", "invalid_target", "target muss eine Ereigniskennung sein."}
		}
		p.target = *m.Target
		epoch, err := decodeMLSCiphertext(*m.Ciphertext, roomID)
		if err != nil {
			return p, err
		}
		p.mlsEpoch = epoch
	case TypeDelete:
		// Vertrag Abschnitt 3: "chat.edit.v1 UND chat.delete.v1 bekommen ebenfalls enc=mls und
		// dasselbe {"ciphertext":"…"}-Feld" — derselbe Aufbau wie bei edit (target im Klartext der
		// Hülle, ciphertext formgeprüft); der Inhalt wird direkt im Anschluss ohnehin geschwärzt
		// (Vertrag: "Löschen funktioniert identisch zu heute"), der Ciphertext selbst bleibt also nur
		// so lange gespeichert wie jeder andere Klartext-Inhalt auch (nämlich gar nicht).
		var m struct {
			Target     *string `json:"target"`
			Ciphertext *string `json:"ciphertext"`
		}
		if err := strictDecode(raw, &m); err != nil || m.Ciphertext == nil || m.Target == nil {
			return p, ErrInput{"content", "invalid_content", "Eine verschlüsselte Löschung braucht genau die Felder target und ciphertext."}
		}
		if !threadRootRE.MatchString(*m.Target) {
			return p, ErrInput{"content", "invalid_target", "target muss eine Ereigniskennung sein."}
		}
		p.target = *m.Target
		epoch, err := decodeMLSCiphertext(*m.Ciphertext, roomID)
		if err != nil {
			return p, err
		}
		p.mlsEpoch = epoch
	default:
		return p, ErrInput{"type", "unknown_type", "Diesen Ereignistyp kann ein Client nicht senden."}
	}
	c, err := events.Canonical(raw)
	if err != nil {
		return p, ErrInput{"content", "invalid_content", "Der Inhalt enthält Zeichen oder Zahlen, die nicht erlaubt sind."}
	}
	p.canon = c
	return p, nil
}

// MLSWelcome ist ein abgeholtes Welcome (Antwort von ClaimMLSWelcomes/ClaimMLSWelcomesForDevice,
// Vertrag Abschnitt 2: "GET …/mls/welcomes … 200 {"welcomes":[{"epoch":4,"welcome":"…"}]}").
type MLSWelcome struct {
	RoomID  string // nur bei ClaimMLSWelcomesForDevice gesetzt (Vertrag: "GET /api/v1/e2e/welcomes … plus room_id je Eintrag")
	Epoch   int64
	Welcome []byte
}

// ClaimMLSWelcomes liefert alle noch nicht abgeholten Welcomes des Geräts deviceID in roomID und
// markiert sie als abgeholt (genau einmal, wie ein KeyPackage-Claim: FOR UPDATE SKIP LOCKED +
// claimed_at, Vertrag Abschnitt 2 / Muster keypackages_service.go claimOneDevice). Recht: eigenes
// Gerät (vom Aufrufer schon geprüft, hier nicht erneut), Mitglied des Raums.
func (s *Service) ClaimMLSWelcomes(ctx context.Context, a Actor, roomID string, deviceID []byte) ([]MLSWelcome, error) {
	var out []MLSWelcome
	err := pgx.BeginFunc(ctx, s.db.Pool, func(tx pgx.Tx) error {
		r, member, err := s.roomLookup(ctx, tx, roomID, a.UserID, false)
		if err != nil {
			return err
		}
		if d := rights.Can(a.subject(), rights.RoomRead, resource(r, member)); !d.Allowed {
			return ErrForbidden{d.Reason}
		}
		out, err = claimWelcomesTx(ctx, tx, deviceID, &r.pk)
		return err
	})
	return out, err
}

// ClaimMLSWelcomesForDevice liefert alle noch nicht abgeholten Welcomes des Geräts deviceID über ALLE
// Räume (Vertrag Abschnitt 2, "Entscheidung — Abholen ohne Raumkennung": GET /api/v1/e2e/welcomes,
// Recht nur "eigenes Gerät" — kein Raumbezug nötig, init ruft nur diesen Endpunkt auf). Jeder Eintrag
// trägt zusätzlich die room_id.
func (s *Service) ClaimMLSWelcomesForDevice(ctx context.Context, deviceID []byte) ([]MLSWelcome, error) {
	var out []MLSWelcome
	err := pgx.BeginFunc(ctx, s.db.Pool, func(tx pgx.Tx) error {
		var err error
		out, err = claimWelcomesTx(ctx, tx, deviceID, nil)
		return err
	})
	return out, err
}

// claimWelcomesTx holt und markiert die unabgeholten Welcomes eines Geräts (optional auf einen Raum
// eingeschränkt, roomPK nil = alle Räume). FOR UPDATE SKIP LOCKED wie claimOneDevice (KeyPackages):
// Ein paralleler zweiter Aufruf desselben Geräts überspringt gerade gesperrte Zeilen statt zu warten,
// liefert sie also beim nächsten Aufruf — kein Doppel-Ausliefern, kein Blockieren.
func claimWelcomesTx(ctx context.Context, tx pgx.Tx, deviceID []byte, roomPK *int64) ([]MLSWelcome, error) {
	sql := `SELECT w.id, w.epoch, w.welcome, r.room_id FROM mls_welcomes w
		JOIN rooms r ON r.id = w.room_pk
		WHERE w.device_id = $1 AND w.claimed_at IS NULL`
	args := []any{deviceID}
	if roomPK != nil {
		sql += ` AND w.room_pk = $2`
		args = append(args, *roomPK)
	}
	sql += ` ORDER BY w.id ASC FOR UPDATE OF w SKIP LOCKED`
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	var ids []int64
	var out []MLSWelcome
	for rows.Next() {
		var id int64
		var w MLSWelcome
		if err := rows.Scan(&id, &w.Epoch, &w.Welcome, &w.RoomID); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
		out = append(out, w)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if len(ids) > 0 {
		if _, err := tx.Exec(ctx, `UPDATE mls_welcomes SET claimed_at = now() WHERE id = ANY($1)`, ids); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// decodeMLSCiphertext dekodiert und formprüft den Ciphertext einer Nachricht (Vertrag Abschnitt 3):
// base64url ohne Füllzeichen, lesbar als MLSMessage mit wire_format=mls_private_message,
// content_type=application, group_id gleich roomID. Liefert die Epoche aus dem Klartext-Kopf (die
// current_epoch-Prüfung macht der Aufrufer, SendEnc, unter der Raumsperre).
func decodeMLSCiphertext(b64, roomID string) (epoch uint64, err error) {
	raw, decErr := base64.RawURLEncoding.DecodeString(b64)
	if decErr != nil || len(raw) == 0 || len(raw) > MaxMLSCommitBytes {
		return 0, ErrInput{"content", "invalid_input", "ciphertext lässt sich nicht als base64url lesen oder ist zu groß."}
	}
	parsedMsg, perr := e2e.ParseApplicationMessage(raw)
	if perr != nil {
		return 0, ErrInput{"content", "invalid_input", "ciphertext lässt sich nicht als MLSMessage mit wire_format mls_private_message und content_type application lesen."}
	}
	if string(parsedMsg.GroupID) != roomID {
		return 0, ErrInput{"content", "invalid_input", "group_id des Ciphertexts passt nicht zu diesem Raum."}
	}
	return parsedMsg.Epoch, nil
}
