-- 1.5 : rapports PDF (parc, patchs, CVE, SLA, licences), planifiés ou à la demande.
CREATE TABLE report_schedules (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name         text NOT NULL,
    kind         text NOT NULL,                      -- fleet | patches | cves | sla | licenses
    group_id     uuid REFERENCES groups(id) ON DELETE CASCADE,
    frequency    text NOT NULL CHECK (frequency IN ('daily','weekly','monthly')),
    weekday      int NOT NULL DEFAULT 1,             -- 0 = dimanche (hebdomadaire)
    monthday     int NOT NULL DEFAULT 1,             -- 1..31, ramené au dernier jour du mois (mensuel)
    hour         int NOT NULL DEFAULT 7,
    recipients   text[] NOT NULL DEFAULT '{}',
    enabled      boolean NOT NULL DEFAULT true,
    next_run_at  timestamptz NOT NULL,
    last_run_at  timestamptz,
    last_error   text NOT NULL DEFAULT '',
    created_by   text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX report_schedules_due_idx ON report_schedules(next_run_at) WHERE enabled;

CREATE TABLE report_runs (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    schedule_id  uuid REFERENCES report_schedules(id) ON DELETE CASCADE,
    kind         text NOT NULL,
    title        text NOT NULL,
    group_id     uuid REFERENCES groups(id) ON DELETE CASCADE,
    period_from  timestamptz,
    period_to    timestamptz,
    pdf          bytea NOT NULL,
    size_bytes   int NOT NULL,
    emailed_to   text[] NOT NULL DEFAULT '{}',
    error        text NOT NULL DEFAULT '',
    created_by   text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX report_runs_created_idx ON report_runs(created_at DESC);
