-- Agenten S1 (Vertrag docs/entwicklung/agenten-s1-vertrag.md, Abschnitt A1).
-- Ein Agent ist ein Konto (users) mit kind='agent', role='member', owner_id = sein Mensch.
ALTER TABLE users ADD COLUMN kind text NOT NULL DEFAULT 'human' CHECK (kind IN ('human', 'agent'));
ALTER TABLE users ADD COLUMN owner_id bigint REFERENCES users (id) ON DELETE CASCADE;
ALTER TABLE users ADD CONSTRAINT users_agent_owner CHECK ((kind = 'agent') = (owner_id IS NOT NULL));

CREATE TABLE agent_keys (
    id          bigserial   PRIMARY KEY,
    agent_id    bigint      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    label       text        NOT NULL,
    key_hash    bytea       NOT NULL UNIQUE,      -- SHA-256 wie bei Sitzungen (accounts.HashToken)
    created_at  timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz,
    expires_at  timestamptz,                      -- NULL = läuft nicht ab
    revoked_at  timestamptz
);
