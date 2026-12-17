-- 1.5 : jetons d'API personnels (seul le hachage SHA-256 est stocké).
CREATE TABLE api_tokens (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name         text NOT NULL,
    hint         text NOT NULL,              -- début du jeton (rg_xxxx…), pour le reconnaître
    hash         text NOT NULL UNIQUE,
    scopes       text[] NOT NULL,
    expires_at   timestamptz NOT NULL,
    last_used_at timestamptz,
    last_ip      text NOT NULL DEFAULT '',
    revoked_at   timestamptz,
    revoked_by   text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX api_tokens_user_idx ON api_tokens(user_id);
