-- L11 : configurations, politiques d'état désiré, mots de passe admin local.
CREATE TABLE policies (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name        text NOT NULL UNIQUE,
    description text NOT NULL DEFAULT '',
    os          text NOT NULL DEFAULT '',   -- vide = tous
    enforce     boolean NOT NULL DEFAULT true,
    items       jsonb NOT NULL DEFAULT '[]',
    targets     jsonb NOT NULL DEFAULT '{}',
    enabled     boolean NOT NULL DEFAULT true,
    revision    int NOT NULL DEFAULT 1,
    created_by  text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE policy_compliance (
    policy_id   uuid NOT NULL REFERENCES policies(id) ON DELETE CASCADE,
    machine_id  uuid NOT NULL REFERENCES machines(id) ON DELETE CASCADE,
    compliant   boolean NOT NULL,
    results     jsonb NOT NULL,
    updated_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (policy_id, machine_id)
);

CREATE TABLE admin_passwords (
    machine_id   uuid NOT NULL REFERENCES machines(id) ON DELETE CASCADE,
    account      text NOT NULL,
    password_enc bytea NOT NULL,
    pending_enc  bytea,             -- mot de passe en cours de rotation
    pending_job  uuid,
    rotated_at   timestamptz,
    PRIMARY KEY (machine_id, account)
);

CREATE TABLE laps_settings (
    id              int PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    enabled         boolean NOT NULL DEFAULT false,
    account_windows text NOT NULL DEFAULT 'Administrator',
    account_unix    text NOT NULL DEFAULT 'root',
    length          int NOT NULL DEFAULT 20,
    rotate_days     int NOT NULL DEFAULT 30
);
INSERT INTO laps_settings DEFAULT VALUES;
