-- Direktnachrichten, Lesemarken, Erwähnungen (Meilenstein M1, Scheibe 4; ADR 0006)

-- Eine Direktnachricht ist ein privater Raum mit genau zwei Mitgliedern. dm_key = "kleinere:größere"
-- Konto-ID: Für ein Paar gibt es höchstens einen Raum, in welcher Richtung auch immer er angelegt wurde.
ALTER TABLE rooms
    ADD COLUMN kind   text NOT NULL DEFAULT 'room' CHECK (kind IN ('room', 'dm')),
    ADD COLUMN dm_key text;
ALTER TABLE rooms
    ADD CONSTRAINT rooms_dm_shape CHECK ((kind = 'dm') = (dm_key IS NOT NULL) AND (kind <> 'dm' OR visibility = 'private'));
CREATE UNIQUE INDEX rooms_dm_key ON rooms (dm_key) WHERE dm_key IS NOT NULL;

-- Ab welcher Position ein Mitglied eines privaten Raums (oder einer Direktnachricht) dazugehört: die letzte
-- Position des Raums beim Eintragen. Nachrichten davor zählen nie als „ungelesen“.
ALTER TABLE room_members ADD COLUMN joined_seq bigint NOT NULL DEFAULT 0 CHECK (joined_seq >= 0);

-- Bis wohin ein Konto einen Raum gelesen hat. Die Marke steigt nur (GREATEST im Dienst).
CREATE TABLE read_marks (
    room_pk    bigint      NOT NULL REFERENCES rooms (id) ON DELETE CASCADE,
    user_id    bigint      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    seq        bigint      NOT NULL CHECK (seq >= 0),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (room_pk, user_id)
);

-- Wer in einer Nachricht erwähnt wurde. Die Zeilen verschwinden mit der Nachricht (Löschen, ADR 0005).
CREATE TABLE event_mentions (
    room_pk bigint NOT NULL,
    seq     bigint NOT NULL,
    user_id bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    PRIMARY KEY (room_pk, seq, user_id),
    FOREIGN KEY (room_pk, seq) REFERENCES events (room_pk, seq) ON DELETE CASCADE
);
CREATE INDEX event_mentions_user_idx ON event_mentions (user_id, room_pk, seq);
