-- 1.5 : séquestre des clés BitLocker / FileVault.
CREATE TABLE disk_state (
    machine_id  uuid PRIMARY KEY REFERENCES machines(id) ON DELETE CASCADE,
    os          text NOT NULL DEFAULT '',
    supported   boolean NOT NULL DEFAULT false,
    error       text NOT NULL DEFAULT '',
    reported_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE disk_volumes (
    machine_id uuid NOT NULL REFERENCES machines(id) ON DELETE CASCADE,
    mount      text NOT NULL,
    kind       text NOT NULL DEFAULT '',
    status     text NOT NULL DEFAULT '',
    method     text NOT NULL DEFAULT '',
    protection text NOT NULL DEFAULT '',
    percent    real NOT NULL DEFAULT 0,
    PRIMARY KEY (machine_id, mount)
);

-- Clés de récupération chiffrées (core.Secrets). Une clé remplacée reste
-- consultable 90 jours (retired_at), puis est effacée.
CREATE TABLE disk_keys (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    machine_id   uuid NOT NULL REFERENCES machines(id) ON DELETE CASCADE,
    mount        text NOT NULL,
    key_id       text NOT NULL,
    password_enc bytea NOT NULL,
    first_seen   timestamptz NOT NULL DEFAULT now(),
    last_seen    timestamptz NOT NULL DEFAULT now(),
    retired_at   timestamptz,
    UNIQUE (machine_id, mount, key_id)
);
CREATE INDEX disk_keys_machine_idx ON disk_keys(machine_id);
