-- Access codes: a narrow, revocable way into one account for someone who
-- can't use its password or passkeys, such as Apple's App Review. An admin
-- makes each code; only its hash is stored. expires_at NULL never expires.
-- Revoking deletes the row, which ends every session and token it opened.
CREATE TABLE access_codes (
    id           INTEGER PRIMARY KEY,
    user_id      INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    code_hash    TEXT NOT NULL UNIQUE,
    note         TEXT NOT NULL DEFAULT '',
    created_by   INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at   INTEGER NOT NULL,
    expires_at   INTEGER,
    last_used_at INTEGER NOT NULL DEFAULT 0,
    uses         INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX access_codes_user ON access_codes (user_id);

ALTER TABLE sessions ADD COLUMN access_code_id INTEGER REFERENCES access_codes (id) ON DELETE CASCADE;
ALTER TABLE api_tokens ADD COLUMN access_code_id INTEGER REFERENCES access_codes (id) ON DELETE CASCADE;

-- A demo account (the App Review account) is shared by whoever holds its
-- code: it keeps no keys or credentials, follows few feeds, and goes back
-- to its sample state every night.
ALTER TABLE users ADD COLUMN demo INTEGER NOT NULL DEFAULT 0;
