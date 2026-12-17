-- 1.5 : sondes (ping, port TCP, HTTP, certificat TLS, débit SNMP), dépendances,
-- maintenances, alertes masquées.
CREATE TABLE probes (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name               text NOT NULL,
    kind               text NOT NULL CHECK (kind IN ('ping','tcp','http','tls','snmp_if')),
    target             text NOT NULL,                 -- hôte, adresse ou URL
    port               int NOT NULL DEFAULT 0,
    params             jsonb NOT NULL DEFAULT '{}',   -- expect_status, keyword, warn_days, if_index, credential_id, max_pct
    interval_seconds   int NOT NULL DEFAULT 60 CHECK (interval_seconds BETWEEN 30 AND 3600),
    timeout_ms         int NOT NULL DEFAULT 5000 CHECK (timeout_ms BETWEEN 500 AND 30000),
    failures_to_alert  int NOT NULL DEFAULT 3 CHECK (failures_to_alert BETWEEN 1 AND 10),
    severity           text NOT NULL DEFAULT 'warning',
    channel_ids        uuid[] NOT NULL DEFAULT '{}',
    create_incident    boolean NOT NULL DEFAULT false,
    incident_priority  int NOT NULL DEFAULT 3,
    machine_id         uuid REFERENCES machines(id) ON DELETE SET NULL, -- machine concernée (facultatif)
    group_id           uuid REFERENCES groups(id) ON DELETE SET NULL,   -- périmètre (facultatif)
    enabled            boolean NOT NULL DEFAULT true,
    status             text NOT NULL DEFAULT 'unknown', -- ok | fail | unknown
    last_value         real,
    last_message       text NOT NULL DEFAULT '',
    last_check         timestamptz,
    failures           int NOT NULL DEFAULT 0,
    state              jsonb NOT NULL DEFAULT '{}',     -- compteurs SNMP précédents
    created_by         text NOT NULL DEFAULT '',
    created_at         timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE probe_results (
    probe_id uuid NOT NULL REFERENCES probes(id) ON DELETE CASCADE,
    at       timestamptz NOT NULL DEFAULT now(),
    ok       boolean NOT NULL,
    value    real,
    message  text NOT NULL DEFAULT ''
);
CREATE INDEX probe_results_idx ON probe_results(probe_id, at DESC);

ALTER TABLE alerts ADD COLUMN probe_id uuid REFERENCES probes(id) ON DELETE CASCADE;
ALTER TABLE alerts ADD COLUMN masked boolean NOT NULL DEFAULT false;
ALTER TABLE alerts ADD COLUMN masked_reason text NOT NULL DEFAULT '';
CREATE UNIQUE INDEX alerts_probe_open_idx ON alerts(probe_id) WHERE state = 'open' AND probe_id IS NOT NULL;

-- Dépendance : l'enfant (machine ou sonde) dépend d'un parent (machine ou sonde).
CREATE TABLE monitor_dependencies (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    child_kind  text NOT NULL CHECK (child_kind IN ('machine','probe')),
    child_id    uuid NOT NULL,
    parent_kind text NOT NULL CHECK (parent_kind IN ('machine','probe')),
    parent_id   uuid NOT NULL,
    created_by  text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (child_kind, child_id, parent_kind, parent_id),
    CHECK (NOT (child_kind = parent_kind AND child_id = parent_id))
);

-- Maintenance : aucune alerte levée pendant la période.
CREATE TABLE maintenances (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    scope_kind  text NOT NULL CHECK (scope_kind IN ('machine','group','probe')),
    scope_id    uuid NOT NULL,
    reason      text NOT NULL,
    starts_at   timestamptz NOT NULL DEFAULT now(),
    ends_at     timestamptz NOT NULL,
    created_by  text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    CHECK (ends_at > starts_at)
);
CREATE INDEX maintenances_active_idx ON maintenances(scope_kind, scope_id, ends_at);
