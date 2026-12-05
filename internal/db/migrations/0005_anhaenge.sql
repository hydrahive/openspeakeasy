-- Anhänge (Meilenstein M1, Scheibe 5; ADR 0009)

-- Eine Zeile je hochgeladene Datei. Die Datei selbst liegt im Blob-Store (Datenverzeichnis). event_seq ist leer,
-- solange der Anhang noch an keiner Nachricht hängt (Hochgeladen, aber noch nicht gesendet); solche Uploads räumt
-- der Server nach einer Stunde auf. Mit der Nachricht verschwindet auch die Zeile (Löschen, ADR 0005).
CREATE TABLE attachments (
    id           text        PRIMARY KEY CHECK (id ~ '^[A-Za-z0-9_-]{22}$'),
    room_pk      bigint      NOT NULL REFERENCES rooms (id) ON DELETE CASCADE,
    uploader_id  bigint      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name         text        NOT NULL CHECK (name <> '' AND length(name) <= 255),
    size         bigint      NOT NULL CHECK (size > 0),
    content_type text        NOT NULL,
    sha256       text        NOT NULL CHECK (sha256 ~ '^[A-Za-z0-9_-]{43}$'),
    created_at   timestamptz NOT NULL DEFAULT now(),
    event_seq    bigint,
    FOREIGN KEY (room_pk, event_seq) REFERENCES events (room_pk, seq) ON DELETE CASCADE
);
CREATE INDEX attachments_event_idx ON attachments (room_pk, event_seq) WHERE event_seq IS NOT NULL;
CREATE INDEX attachments_pending_idx ON attachments (uploader_id, created_at) WHERE event_seq IS NULL;
