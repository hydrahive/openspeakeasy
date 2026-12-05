-- Konten, Sitzungen, Einladungen (Meilenstein M1, Scheibe 1)

CREATE TABLE server_meta (
    key   text PRIMARY KEY,
    value text NOT NULL
);

CREATE TABLE users (
    id            bigserial PRIMARY KEY,
    username      text        NOT NULL,
    display_name  text        NOT NULL,
    password_hash text        NOT NULL,
    role          text        NOT NULL CHECK (role IN ('owner', 'member')),
    created_at    timestamptz NOT NULL DEFAULT now(),
    disabled_at   timestamptz
);
CREATE UNIQUE INDEX users_username_key ON users (username);

CREATE TABLE sessions (
    id           bigserial PRIMARY KEY,
    user_id      bigint      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    token_hash   bytea       NOT NULL UNIQUE,
    device_name  text        NOT NULL,
    user_agent   text        NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz NOT NULL,
    revoked_at   timestamptz
);
CREATE INDEX sessions_user_idx ON sessions (user_id);

CREATE TABLE invites (
    id         bigserial PRIMARY KEY,
    token_hash bytea       NOT NULL UNIQUE,
    created_by bigint      REFERENCES users (id) ON DELETE SET NULL,
    role       text        NOT NULL CHECK (role IN ('owner', 'member')),
    max_uses   int         NOT NULL CHECK (max_uses > 0),
    uses       int         NOT NULL DEFAULT 0,
    note       text        NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    CHECK (uses <= max_uses)
);

CREATE TABLE invite_uses (
    invite_id bigint      NOT NULL REFERENCES invites (id) ON DELETE CASCADE,
    user_id   bigint      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    used_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (invite_id, user_id)
);

-- Fehlversuche für die Sperre: kind 'login' (falsches Passwort, unbekannter Benutzer) oder
-- 'register' (ungültige Einladung). Benutzername und Adresse werden nur für die Sperre gebraucht
-- und nach einem Tag gelöscht.
CREATE TABLE login_failures (
    id       bigserial PRIMARY KEY,
    kind     text        NOT NULL CHECK (kind IN ('login', 'register')),
    username text        NOT NULL,
    ip       text        NOT NULL,
    at       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX login_failures_user_idx ON login_failures (kind, username, at);
CREATE INDEX login_failures_ip_idx   ON login_failures (kind, ip, at);
