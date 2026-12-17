-- L3 : PKI interne, jetons d'enrôlement, binaires d'agent.
CREATE TABLE pki_ca (
    id         int PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    cert_pem   text NOT NULL,
    key_enc    bytea NOT NULL,  -- clé privée chiffrée
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE pki_revoked (
    serial     text PRIMARY KEY,
    machine_id uuid,
    reason     text NOT NULL DEFAULT '',
    revoked_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE enrollment_tokens (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    token_hash  text NOT NULL UNIQUE,
    token_hint  text NOT NULL,       -- 6 premiers caractères pour l'affichage
    description text NOT NULL DEFAULT '',
    group_id    uuid REFERENCES groups(id) ON DELETE SET NULL,
    max_uses    int NOT NULL DEFAULT 1,
    uses        int NOT NULL DEFAULT 0,
    expires_at  timestamptz NOT NULL,
    revoked     boolean NOT NULL DEFAULT false,
    created_by  text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now()
);
