-- L9 : découverte sans agent, SNMP, identifiants de déploiement.
CREATE TABLE credentials (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name        text NOT NULL UNIQUE,
    kind        text NOT NULL,    -- windows | ssh | snmp
    username    text NOT NULL DEFAULT '',
    secret_enc  bytea NOT NULL,   -- JSON chiffré (mot de passe, clé, communauté, v3…)
    created_by  text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE discovery_scans (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    cidr        text NOT NULL,
    snmp_credential_id uuid REFERENCES credentials(id) ON DELETE SET NULL,
    status      text NOT NULL DEFAULT 'running',
    progress    int NOT NULL DEFAULT 0,
    found       int NOT NULL DEFAULT 0,
    created_by  text NOT NULL DEFAULT '',
    started_at  timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz,
    error       text NOT NULL DEFAULT ''
);

CREATE TABLE discovered_devices (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    ip          inet NOT NULL UNIQUE,
    mac         text NOT NULL DEFAULT '',
    hostname    text NOT NULL DEFAULT '',
    netbios     text NOT NULL DEFAULT '',
    os_guess    text NOT NULL DEFAULT '',
    device_type text NOT NULL DEFAULT '',  -- windows, linux, macos, printer, network, nas, unknown
    open_ports  int[] NOT NULL DEFAULT '{}',
    machine_id  uuid REFERENCES machines(id) ON DELETE SET NULL,
    snmp        jsonb,
    first_seen  timestamptz NOT NULL DEFAULT now(),
    last_seen   timestamptz NOT NULL DEFAULT now(),
    last_scan_id uuid
);

CREATE TABLE agent_pushes (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    device_id   uuid REFERENCES discovered_devices(id) ON DELETE CASCADE,
    ip          text NOT NULL,
    method      text NOT NULL,    -- winrm | ssh
    status      text NOT NULL DEFAULT 'running',
    output      text NOT NULL DEFAULT '',
    created_by  text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz
);
