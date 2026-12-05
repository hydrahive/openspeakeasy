-- Löschen entfernt den Inhalt, Bearbeiten, Threads (Meilenstein M1, Scheibe 3; ADR 0005)

-- ADR 0005 ändert die Bildung der event_id. Ereignisse der alten Form (ADR 0004) lassen sich nicht
-- umrechnen: Die Kennungen und damit die Kette würden sich ändern. Es gibt vor dem ersten Release keine
-- Betreiber mit Daten; eine Entwicklungsdatenbank mit Ereignissen ist neu anzulegen.
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM events) THEN
        RAISE EXCEPTION 'Diese Datenbank enthält Ereignisse in der Form von ADR 0004. Sie lassen sich nicht auf ADR 0005 umstellen (die Kennungen ändern sich). Bitte die Entwicklungsdatenbank neu anlegen.';
    END IF;
END
$$;

ALTER TABLE events
    ADD COLUMN content_hash text NOT NULL,
    ADD COLUMN content_salt text NOT NULL,
    ADD COLUMN thread_root  text NOT NULL DEFAULT '',
    ADD COLUMN target       text NOT NULL DEFAULT '';

-- Ein geschwärztes Ereignis hat kein Salz und immer den Inhalt {}. Das erzwingt die Datenbank selbst.
ALTER TABLE events
    ADD CONSTRAINT events_redacted_is_empty CHECK (content_salt <> '' OR content = '{}'),
    ADD CONSTRAINT events_hash_format CHECK (content_hash ~ '^[A-Za-z0-9_-]{43}$'),
    ADD CONSTRAINT events_salt_format CHECK (content_salt = '' OR content_salt ~ '^[A-Za-z0-9_-]{22}$'),
    ADD CONSTRAINT events_thread_root_format CHECK (thread_root = '' OR thread_root ~ '^\$[A-Za-z0-9_-]{43}$'),
    ADD CONSTRAINT events_target_format CHECK (target = '' OR target ~ '^\$[A-Za-z0-9_-]{43}$'),
    ADD CONSTRAINT events_thread_or_target CHECK (thread_root = '' OR target = '');

-- Antworten eines Fadens und Ziele von Bearbeitungen und Löschungen werden über die event_id gefunden.
CREATE INDEX events_thread_idx ON events (room_pk, thread_root) WHERE thread_root <> '';
CREATE INDEX events_target_idx ON events (room_pk, target) WHERE target <> '';
