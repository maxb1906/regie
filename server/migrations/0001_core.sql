-- L0 : socle. Sites, groupes, machines, utilisateurs, rôles, jobs, audit.
CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE sites (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name        text NOT NULL UNIQUE,
    description text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE groups (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    site_id     uuid REFERENCES sites(id) ON DELETE SET NULL,
    name        text NOT NULL,
    description text NOT NULL DEFAULT '',
    require_remote_consent boolean NOT NULL DEFAULT false,
    created_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (site_id, name)
);

CREATE TABLE machines (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    machine_key    text,
    hostname       text NOT NULL,
    group_id       uuid REFERENCES groups(id) ON DELETE SET NULL,
    os             text NOT NULL DEFAULT '',
    os_name        text NOT NULL DEFAULT '',
    os_version     text NOT NULL DEFAULT '',
    arch           text NOT NULL DEFAULT '',
    agent_version  text NOT NULL DEFAULT '',
    ip             text NOT NULL DEFAULT '',
    logged_user    text NOT NULL DEFAULT '',
    online         boolean NOT NULL DEFAULT false,
    last_seen      timestamptz,
    cpu_pct        real,
    mem_pct        real,
    cert_serial    text,
    cert_not_after timestamptz,
    revoked        boolean NOT NULL DEFAULT false,
    notes          text NOT NULL DEFAULT '',
    enrolled_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX machines_group_idx ON machines(group_id);
CREATE UNIQUE INDEX machines_key_idx ON machines(machine_key) WHERE machine_key IS NOT NULL AND NOT revoked;
CREATE INDEX machines_hostname_idx ON machines(lower(hostname));

CREATE TABLE roles (
    name        text PRIMARY KEY,
    label       text NOT NULL,
    permissions text[] NOT NULL
);

INSERT INTO roles(name, label, permissions) VALUES
 ('admin', 'Administrateur', ARRAY['*']),
 ('technician', 'Technicien', ARRAY['machines.read','machines.write','jobs.read','jobs.run','scripts.read','scripts.write','scripts.run','terminal.use','files.read','files.write','discovery.read','discovery.run','catalog.read','catalog.write','catalog.deploy','config.read','config.write','config.apply','laps.read','remote.use','monitoring.read','alerts.read','alerts.write','patch.read','patch.approve','audit.read']),
 ('readonly', 'Lecture seule', ARRAY['machines.read','jobs.read','scripts.read','discovery.read','catalog.read','config.read','monitoring.read','alerts.read','patch.read']);

CREATE TABLE users (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    username       text NOT NULL,
    display_name   text NOT NULL DEFAULT '',
    email          text NOT NULL DEFAULT '',
    source         text NOT NULL DEFAULT 'local', -- local | ldap
    password_hash  text,
    role           text NOT NULL REFERENCES roles(name),
    all_groups     boolean NOT NULL DEFAULT false,
    totp_secret    bytea,          -- chiffré (AES-GCM, clé maître)
    totp_enabled   boolean NOT NULL DEFAULT false,
    recovery_codes text[] NOT NULL DEFAULT '{}', -- hachés (sha256)
    disabled       boolean NOT NULL DEFAULT false,
    failed_logins  int NOT NULL DEFAULT 0,
    locked_until   timestamptz,
    last_login     timestamptz,
    created_at     timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX users_username_idx ON users(lower(username));

CREATE TABLE user_groups (
    user_id  uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    PRIMARY KEY (user_id, group_id)
);

CREATE TABLE sessions (
    id_hash    text PRIMARY KEY,           -- sha256 du jeton de session
    user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    csrf_token text NOT NULL,
    mfa_ok     boolean NOT NULL DEFAULT false,
    ip         text NOT NULL DEFAULT '',
    user_agent text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL
);
CREATE INDEX sessions_user_idx ON sessions(user_id);

CREATE TABLE jobs (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    module          text NOT NULL,
    action          text NOT NULL,
    description     text NOT NULL DEFAULT '',
    payload         jsonb NOT NULL DEFAULT '{}',
    target_spec     jsonb NOT NULL DEFAULT '{}', -- {machine_ids, group_ids, site_ids}
    timeout_seconds int NOT NULL DEFAULT 600,
    expires_at      timestamptz,                 -- au-delà, les cibles hors ligne passent en échec
    created_by      uuid REFERENCES users(id) ON DELETE SET NULL,
    created_by_name text NOT NULL DEFAULT 'system',
    source          text NOT NULL DEFAULT '',    -- script:<id>, schedule:<id>, deploy:<id>…
    status          text NOT NULL DEFAULT 'pending',
    created_at      timestamptz NOT NULL DEFAULT now(),
    finished_at     timestamptz
);
CREATE INDEX jobs_created_idx ON jobs(created_at DESC);

CREATE TABLE job_targets (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    job_id      uuid NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
    machine_id  uuid NOT NULL REFERENCES machines(id) ON DELETE CASCADE,
    status      text NOT NULL DEFAULT 'pending',
    exit_code   int,
    output      text NOT NULL DEFAULT '',
    error       text NOT NULL DEFAULT '',
    data        jsonb,
    secret      bytea,            -- payload sensible chiffré, fusionné à l'envoi, jamais exposé
    sent_at     timestamptz,
    started_at  timestamptz,
    finished_at timestamptz
);
CREATE INDEX job_targets_job_idx ON job_targets(job_id);
CREATE INDEX job_targets_pending_idx ON job_targets(machine_id) WHERE status IN ('pending','sent','running');

CREATE TABLE audit_log (
    id         bigserial PRIMARY KEY,
    ts         timestamptz NOT NULL DEFAULT now(),
    user_id    uuid,
    username   text NOT NULL DEFAULT 'system',
    ip         text NOT NULL DEFAULT '',
    action     text NOT NULL,
    target     text NOT NULL DEFAULT '',
    machine_id uuid,
    detail     jsonb NOT NULL DEFAULT '{}',
    prev_hash  text NOT NULL,
    hash       text NOT NULL
);
CREATE INDEX audit_ts_idx ON audit_log(ts DESC);
CREATE INDEX audit_machine_idx ON audit_log(machine_id);

CREATE TABLE settings (
    key        text PRIMARY KEY,
    value      jsonb NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);
