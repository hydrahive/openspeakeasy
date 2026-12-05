package calls

import "errors"

// Stabile Fehler (mit errors.Is prüfbar). Der Aufrufer (httpapi) bildet sie auf HTTP-/WS-Antworten ab.
var (
	// ErrBusy: das betroffene Konto (Anrufer oder Angerufener) steckt schon in einem anderen Anruf.
	// Ein Konto führt höchstens einen Anruf gleichzeitig, egal in welcher Rolle (Regel aus dem Auftrag).
	ErrBusy = errors.New("calls: Konto ist bereits in einem Anruf")
	// ErrOffline: das Zielkonto hat keine offene Verbindung (kein Tab, kein Gerät). Ohne Verbindung
	// könnte niemand das Klingeln empfangen, also lohnt sich der Anrufversuch gar nicht erst.
	ErrOffline = errors.New("calls: Konto ist nicht verbunden")
	// ErrSelf: ein Konto kann sich nicht selbst anrufen.
	ErrSelf = errors.New("calls: ein Anruf an sich selbst ist nicht möglich")
	// ErrForbidden: die Rechteprüfung (Env.Allowed) hat die Aktion abgelehnt.
	ErrForbidden = errors.New("calls: keine Berechtigung")
	// ErrNotFound: es gibt keinen Anruf mit dieser Kennung mehr. Gilt auch, wenn der Anruf inzwischen
	// beendet und darum vergessen wurde (nach Ende wird nichts aufbewahrt).
	ErrNotFound = errors.New("calls: Anruf nicht gefunden")
	// ErrNotCallee: nur der Angerufene darf annehmen oder (in ringing) ablehnen; der Anrufer selbst nicht.
	ErrNotCallee = errors.New("calls: nur der Angerufene darf diese Aktion ausführen")
	// ErrNotParticipant: das Konto ist weder Anrufer noch Angerufener dieses Anrufs.
	ErrNotParticipant = errors.New("calls: Konto ist an diesem Anruf nicht beteiligt")
	// ErrWrongState: die Aktion passt nicht zum aktuellen Zustand des Anrufs (z. B. zweites Annehmen,
	// Stummschalten vor Annahme).
	ErrWrongState = errors.New("calls: Anruf ist nicht im passenden Zustand")
)
