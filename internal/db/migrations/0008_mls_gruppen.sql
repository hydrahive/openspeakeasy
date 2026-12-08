-- M2 Scheibe 2: Epochen-Ordnung und Welcomes für MLS-Gruppen (ADR 0016, Vertrag M2 S2).
ALTER TABLE rooms ADD COLUMN mls_enabled boolean NOT NULL DEFAULT false;

-- enc war bisher immer "clear" (0002); ab jetzt auch "mls" für mls.commit.v1 und verschlüsselte
-- chat.message.v1/edit/delete (Vertrag Abschnitt 2/3).
ALTER TABLE events DROP CONSTRAINT events_enc_check;
ALTER TABLE events ADD CONSTRAINT events_enc_check CHECK (enc IN ('clear', 'mls'));

CREATE TABLE mls_groups (
    room_pk       bigint      PRIMARY KEY REFERENCES rooms (id) ON DELETE CASCADE,
    current_epoch bigint      NOT NULL DEFAULT 0,
    created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE mls_welcomes (
    id         bigserial   PRIMARY KEY,
    room_pk    bigint      NOT NULL REFERENCES rooms (id) ON DELETE CASCADE,
    device_id  bytea       NOT NULL REFERENCES e2e_devices (device_id) ON DELETE CASCADE,
    epoch      bigint      NOT NULL,
    welcome    bytea       NOT NULL CHECK (length(welcome) <= 65536),
    created_at timestamptz NOT NULL DEFAULT now(),
    claimed_at timestamptz
);
-- Abholen: unabgeholte Welcomes eines Geräts.
CREATE INDEX mls_welcomes_free_idx ON mls_welcomes (device_id, id) WHERE claimed_at IS NULL;
