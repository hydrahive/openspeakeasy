-- M2 Scheibe 5: Verlaufssicherung (Vertrag docs/entwicklung/m2-s5-vertrag.md, Abschnitt 8).
-- Ein Sicherungsschlüssel je Konto, zwei Einpackungen (password/recovery), verschlüsselte
-- Sicherungsdatensätze je gelesener Nachricht.
CREATE TABLE e2e_backup_wraps (
    user_id    bigint      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind       text        NOT NULL CHECK (kind IN ('password', 'recovery')),
    salt       bytea       CHECK (kind <> 'password' OR length(salt) = 16),
    kdf_m      integer,    -- Argon2id-Parameter, nur bei kind='password' (Abschnitt 4a)
    kdf_t      integer,
    kdf_p      integer,
    wrapped    bytea       NOT NULL CHECK (length(wrapped) = 60),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, kind)
);

CREATE TABLE e2e_backup_records (
    id         bigserial   PRIMARY KEY,
    user_id    bigint      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    room_pk    bigint      NOT NULL REFERENCES rooms (id) ON DELETE CASCADE,
    event_id   text        NOT NULL,
    event_seq  bigint      NOT NULL, -- Verweis auf die seq des Ereignisses, für before_seq (5d)
    ciphertext bytea       NOT NULL CHECK (length(ciphertext) <= 32768),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (user_id, event_id)
);
CREATE INDEX e2e_backup_records_read_idx ON e2e_backup_records (user_id, room_pk, event_seq);

-- Für Abschnitt 4c (wrap_stale): wann zuletzt ein Admin das Passwort zurückgesetzt hat.
ALTER TABLE users ADD COLUMN password_reset_at timestamptz;
