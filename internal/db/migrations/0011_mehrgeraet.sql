-- M2 Scheibe 6 (Kern): Mehrere Geräte je Konto, Kopplung per Code (Vertrag docs/entwicklung/m2-s6-vertrag.md,
-- Abschnitt 6). pairing_id ist nach außen base64url, code_hash ist SHA-256 über die 6 Ziffern + pairing_id
-- (Vertrag Abschnitt 2b/2c), pairing_key der öffentliche X25519-Schlüssel von N (Abschnitt 3). sealed ist der
-- versiegelte Kontoschlüssel (NULL vor complete, und wieder NULL nach der ersten Abholung durch N — einmalige
-- Zustellung, Vertrag Abschnitt 2e).
CREATE TABLE e2e_pairings (
    id            bigserial PRIMARY KEY,
    pairing_id    bytea       NOT NULL UNIQUE,      -- 16 Zufallsbytes, nach außen base64url
    user_id       bigint      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    device_id     bytea       NOT NULL REFERENCES e2e_devices (device_id) ON DELETE CASCADE,
    code_hash     bytea       NOT NULL,             -- SHA-256 über die 6 Ziffern + pairing_id
    pairing_key   bytea       NOT NULL CHECK (length(pairing_key) = 32),
    sealed        bytea,                            -- nach complete, nach erster Abholung wieder NULL
    status        text        NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','completed','expired')),
    created_at    timestamptz NOT NULL DEFAULT now(),
    expires_at    timestamptz NOT NULL
);
CREATE INDEX ON e2e_pairings (user_id, status);
