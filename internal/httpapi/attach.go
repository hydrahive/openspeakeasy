package httpapi

// Anhänge (ADR 0009): hochladen, Abruf-Link holen, Datei abrufen, ungesendeten Upload entfernen.

import (
	"errors"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"openspeakeasy/internal/rooms"
)

func (s *Server) routesAttachments() []Route {
	return []Route{
		{
			Method: "POST", Path: "/api/v1/rooms/{room}/attachments", Auth: "Sitzung, Schreibrecht im Raum", Since: "M1, M2",
			Summary: "Lädt eine Datei in einen Raum hoch. Der Rumpf ist die Datei selbst (roh, kein Formular), ihr Name steht in der Anfrage als `name`. Erlaubt sind bis zu 25 MB (26 214 400 Bytes); der Typ wird aus dem Inhalt erkannt, nicht aus Angaben des Clients. Die Antwort enthält `id`, `name`, `size` und `type`; diese vier Angaben schickt der Client mit der nächsten Nachricht in `content.attachments`. Bis dahin sieht nur der Hochladende die Datei; nicht gesendete Uploads räumt der Server nach einer Stunde auf. Höchstens 20 ungesendete Uploads je Konto. Drosselung je Konto (Standard 2/s, Puffer 10): bei Überschreitung 429 mit `rate_limited` und Kopfzeile `Retry-After`. Tageskontingent je Konto (Standard 500 MiB/24 h): bei Überschreitung 429 mit `quota_exceeded`. Unterschreitet der freie Speicherplatz des Servers 1 GiB, lehnt der Server jeden Upload mit 507 ab, unabhängig vom Kontingent. In einem `mls_enabled`-Raum lehnt der Server JEDEN Upload mit `403 encryption_attachments_unsupported` ab (Sicherheitsreview 2026-12-10, B2): Anhänge liegen im Blob-Store unverschlüsselt, das widerspräche dem Verschlüsselungsversprechen des Raums; gilt auch für Agenten. Siehe Betrieb.",
			handler: s.auth(false, func(w http.ResponseWriter, r *http.Request) {
				if r.ContentLength > rooms.MaxAttachmentBytes {
					writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": apiError{Code: "file_too_large", Message: "Die Datei ist größer als " + strconv.Itoa(rooms.MaxAttachmentBytes>>20) + " MB.", Field: "file"}})
					return
				}
				if rateLimitedHTTP(w, s.rates.uploads, actorFrom(r).UserID) {
					return
				}
				// Etwas Luft über der Grenze, damit der Dienst „zu groß“ selbst erkennt; mehr liest der Server nie.
				r.Body = http.MaxBytesReader(w, r.Body, rooms.MaxAttachmentBytes+1<<20)
				att, err := s.rooms.Upload(r.Context(), actorFrom(r), r.PathValue("room"), r.URL.Query().Get("name"), r.Body, r.ContentLength)
				if err != nil {
					s.handleRoomErr(w, r, err)
					return
				}
				writeJSON(w, http.StatusCreated, attachmentJSON(att))
			}),
		},
		{
			Method: "GET", Path: "/api/v1/attachments/{id}/link", Auth: "Sitzung, Leserecht im Raum", Since: "M1",
			Summary: "Liefert einen kurzlebigen Link (`url`, gültig bis `expires_at`, fünf Minuten) zum Abrufen eines Anhangs. Den Link zu holen verlangt das Leserecht im Raum; den Abruf selbst prüft der Server beim Öffnen noch einmal.",
			handler: s.auth(false, func(w http.ResponseWriter, r *http.Request) {
				u, exp, err := s.rooms.Link(r.Context(), actorFrom(r), r.PathValue("id"))
				if err != nil {
					s.handleRoomErr(w, r, err)
					return
				}
				writeJSON(w, http.StatusOK, map[string]any{"url": u, "expires_at": exp.UnixMilli()})
			}),
		},
		{
			Method: "GET", Path: "/api/v1/files/{id}", Auth: "Abruf-Link (Angabe `t`), Leserecht im Raum", Since: "M1",
			Summary: "Liefert die Datei eines Anhangs. Der Zugang ist der kurzlebige Link aus `GET /api/v1/attachments/{id}/link`; zusätzlich muss das Konto den Raum im Moment des Abrufs noch lesen dürfen. Bilder (PNG, JPEG, GIF, WebP) werden zur Anzeige geliefert, alles andere nur als Download (`Content-Disposition: attachment`, Typ `application/octet-stream`). Teilabrufe (`Range`) sind möglich.",
			handler: s.fileHandler,
		},
		{
			Method: "DELETE", Path: "/api/v1/attachments/{id}", Auth: "Sitzung, nur der Hochladende", Since: "M1",
			Summary: "Entfernt einen hochgeladenen Anhang, der noch an keiner Nachricht hängt (der Nutzer nimmt ihn vor dem Senden wieder weg). Einen gesendeten Anhang entfernt man, indem man die Nachricht löscht.",
			handler: s.auth(false, func(w http.ResponseWriter, r *http.Request) {
				if err := s.rooms.DeleteAttachment(r.Context(), actorFrom(r), r.PathValue("id")); err != nil {
					s.handleRoomErr(w, r, err)
					return
				}
				w.WriteHeader(http.StatusNoContent)
			}),
		},
	}
}

func attachmentJSON(a rooms.Attachment) map[string]any {
	return map[string]any{"id": a.ID, "name": a.Name, "size": a.Size, "type": a.Type}
}

// fileHandler liefert eine Datei gegen einen gültigen Link. Es gibt keine Sitzungsprüfung: Der Link trägt die
// Kennung des Kontos, und der Dienst prüft dessen Recht neu.
func (s *Server) fileHandler(w http.ResponseWriter, r *http.Request) {
	if !s.transportAllowed(w, r) {
		return
	}
	o, err := s.rooms.Open(r.Context(), r.PathValue("id"), r.URL.Query().Get("t"))
	if err != nil {
		switch {
		case errors.Is(err, rooms.ErrBadLink):
			writeErr(w, http.StatusForbidden, "bad_link", "Dieser Link ist ungültig.")
		case errors.Is(err, rooms.ErrLinkExpire):
			writeErr(w, http.StatusGone, "link_expired", "Dieser Link ist abgelaufen. Hole dir einen neuen.")
		default:
			s.handleRoomErr(w, r, err)
		}
		return
	}
	defer o.File.Close()
	h := w.Header()
	typ, disp := "application/octet-stream", "attachment"
	if o.Inline {
		typ, disp = o.Type, "inline"
	}
	h.Set("Content-Type", typ)
	h.Set("Content-Disposition", mime.FormatMediaType(disp, map[string]string{"filename": asciiName(o.Name)})+"; filename*=UTF-8''"+url.PathEscape(o.Name))
	// Die Datei bleibt eine Datei: keine Skripte, keine Einbettung, kein Raten des Typs.
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Cache-Control", "private, max-age="+strconv.Itoa(int(rooms.LinkTTL/time.Second)))
	h.Set("ETag", `"`+o.Sum+`"`)
	http.ServeContent(w, r, "", o.Modified, o.File)
}

// asciiName ersetzt alles außer einfachen ASCII-Zeichen, für den Ersatznamen in Content-Disposition.
func asciiName(n string) string {
	b := make([]byte, 0, len(n))
	for _, r := range n {
		if r >= 0x20 && r < 0x7f && r != '"' && r != '\\' && r != '%' {
			b = append(b, byte(r))
		} else {
			b = append(b, '_')
		}
	}
	return string(b)
}
