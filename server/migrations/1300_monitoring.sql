-- L13 : supervision et alertes.
CREATE TABLE metrics (
    machine_id  uuid NOT NULL REFERENCES machines(id) ON DELETE CASCADE,
    ts          timestamptz NOT NULL,
    cpu         real NOT NULL,
    cpu_max     real NOT NULL DEFAULT 0,
    mem         real NOT NULL,
    disk        real NOT NULL,
    temp        real,
    PRIMARY KEY (machine_id, ts)
);

CREATE TABLE machine_status (
    machine_id  uuid PRIMARY KEY REFERENCES machines(id) ON DELETE CASCADE,
    services    jsonb NOT NULL DEFAULT '[]',
    security    jsonb NOT NULL DEFAULT '{}',
    updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE machine_events (
    id          bigserial PRIMARY KEY,
    machine_id  uuid NOT NULL REFERENCES machines(id) ON DELETE CASCADE,
    ts          timestamptz NOT NULL,
    source      text NOT NULL,
    level       text NOT NULL,
    event_id    int,
    log         text NOT NULL DEFAULT '',
    message     text NOT NULL
);
CREATE INDEX machine_events_idx ON machine_events(machine_id, ts DESC);

CREATE TABLE watch_configs (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name        text NOT NULL,
    targets     jsonb NOT NULL DEFAULT '{}',
    services    text[] NOT NULL DEFAULT '{}',
    event_level text NOT NULL DEFAULT 'error',
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE alert_channels (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name        text NOT NULL UNIQUE,
    kind        text NOT NULL,     -- email | webhook | teams | ntfy | homeassistant
    config_enc  bytea NOT NULL,    -- JSON chiffré (URL, jeton, destinataires)
    enabled     boolean NOT NULL DEFAULT true,
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE alert_rules (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name        text NOT NULL,
    kind        text NOT NULL,     -- metric | offline | service | security | event
    metric      text NOT NULL DEFAULT '',  -- cpu | mem | disk | temp
    operator    text NOT NULL DEFAULT '>',
    threshold   real NOT NULL DEFAULT 0,
    duration_minutes int NOT NULL DEFAULT 5,   -- anti-rebond
    param       text NOT NULL DEFAULT '',      -- nom de service, clé de sécurité, motif d'événement
    severity    text NOT NULL DEFAULT 'warning',
    targets     jsonb NOT NULL DEFAULT '{}',
    channel_ids uuid[] NOT NULL DEFAULT '{}',
    enabled     boolean NOT NULL DEFAULT true,
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE alerts (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    rule_id     uuid REFERENCES alert_rules(id) ON DELETE CASCADE,
    machine_id  uuid REFERENCES machines(id) ON DELETE CASCADE,
    severity    text NOT NULL,
    message     text NOT NULL,
    state       text NOT NULL DEFAULT 'open',  -- open | resolved
    acknowledged boolean NOT NULL DEFAULT false,
    acknowledged_by text NOT NULL DEFAULT '',
    opened_at   timestamptz NOT NULL DEFAULT now(),
    resolved_at timestamptz
);
CREATE UNIQUE INDEX alerts_open_idx ON alerts(rule_id, machine_id) WHERE state = 'open';
