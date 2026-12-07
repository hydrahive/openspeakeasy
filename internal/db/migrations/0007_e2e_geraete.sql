-- M2 Scheibe 1: Geräte, Kontoschlüssel, KeyPackages, signierte Geräteliste (ADR 0016).
CREATE TABLE e2e_account_keys (
    user_id     bigint      PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    account_key bytea       NOT NULL CHECK (length(account_key) = 32),
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE e2e_devices (
    device_id    bytea       PRIMARY KEY CHECK (length(device_id) = 16),
    user_id      bigint      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    session_id   bigint      UNIQUE REFERENCES sessions (id) ON DELETE SET NULL,
    device_key   bytea       NOT NULL UNIQUE CHECK (length(device_key) = 32),
    display_name text        NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    revoked_at   timestamptz
);
CREATE INDEX e2e_devices_user_idx ON e2e_devices (user_id) WHERE revoked_at IS NULL;

CREATE TABLE e2e_key_packages (
    id                bigserial   PRIMARY KEY,
    device_id         bytea       NOT NULL REFERENCES e2e_devices (device_id) ON DELETE CASCADE,
    ref               bytea       NOT NULL UNIQUE,
    key_package       bytea       NOT NULL CHECK (length(key_package) <= 4096),
    last_resort       boolean     NOT NULL DEFAULT false,
    created_at        timestamptz NOT NULL DEFAULT now(),
    claimed_at        timestamptz,
    claimed_by_device bytea       REFERENCES e2e_devices (device_id) ON DELETE SET NULL
);
-- Abholen: ältestes freies normales Paket je Gerät.
CREATE INDEX e2e_key_packages_free_idx ON e2e_key_packages (device_id, id)
    WHERE claimed_at IS NULL AND NOT last_resort;
-- Höchstens ein Last-Resort-Paket je Gerät.
CREATE UNIQUE INDEX e2e_key_packages_last_resort_key ON e2e_key_packages (device_id) WHERE last_resort;

CREATE TABLE e2e_device_lists (
    user_id    bigint      PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    version    bigint      NOT NULL CHECK (version >= 1),
    list       bytea       NOT NULL,
    signature  bytea       NOT NULL CHECK (length(signature) = 64),
    updated_at timestamptz NOT NULL DEFAULT now()
);
