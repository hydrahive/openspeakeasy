-- Räume, Mitglieder, Ereignisse, Server-Schlüssel (Meilenstein M1, Scheibe 2; ADR 0004)

-- Der Signaturschlüssel des Servers liegt bei den Ereignissen, damit beides immer zusammengehört.
-- Es gibt genau eine Zeile. HINWEIS: Ein Datenbankabzug enthält damit den privaten Schlüssel.
CREATE TABLE server_keys (
    id          int         PRIMARY KEY CHECK (id = 1),
    public_key  bytea       NOT NULL CHECK (length(public_key) = 32),
    private_key bytea       NOT NULL CHECK (length(private_key) = 64),
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE rooms (
    id            bigserial PRIMARY KEY,
    room_id       text        NOT NULL UNIQUE,            -- !zufall:servername
    name          text        NOT NULL,
    visibility    text        NOT NULL CHECK (visibility IN ('community', 'private')),
    created_by    bigint      REFERENCES users (id) ON DELETE SET NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    last_seq      bigint      NOT NULL DEFAULT 0 CHECK (last_seq >= 0),
    last_event_id text        NOT NULL DEFAULT ''
);

CREATE TABLE room_members (
    room_pk   bigint      NOT NULL REFERENCES rooms (id) ON DELETE CASCADE,
    user_id   bigint      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    joined_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (room_pk, user_id)
);
CREATE INDEX room_members_user_idx ON room_members (user_id);

-- content steht als Text in kanonischer Form: Der Hash gilt für genau diese Bytes.
-- (jsonb würde Feldreihenfolge und Zahlenschreibweise verändern.)
CREATE TABLE events (
    room_pk   bigint      NOT NULL REFERENCES rooms (id) ON DELETE CASCADE,
    seq       bigint      NOT NULL CHECK (seq >= 1),
    event_id  text        NOT NULL UNIQUE,
    sender_id bigint      NOT NULL REFERENCES users (id) ON DELETE RESTRICT,
    sender    text        NOT NULL,                        -- @name:servername, genau wie im Hash
    device_id text        NOT NULL,
    type      text        NOT NULL,
    content   text        NOT NULL,
    enc       text        NOT NULL CHECK (enc = 'clear'),
    ts_ms     bigint      NOT NULL,
    prev_hash text        NOT NULL,
    sig       text        NOT NULL,
    txn_id    text,
    PRIMARY KEY (room_pk, seq)
);
-- Wiederholungsschutz (T12): dieselbe txn_id desselben Kontos im selben Raum gibt es nur einmal.
CREATE UNIQUE INDEX events_txn_key ON events (room_pk, sender_id, txn_id) WHERE txn_id IS NOT NULL;
