-- 1.5 : remédiation automatique à l'ouverture d'une alerte.
ALTER TABLE alert_rules ADD COLUMN remediation_script_id uuid REFERENCES scripts(id) ON DELETE SET NULL;
ALTER TABLE alert_rules ADD COLUMN remediation_max_runs int NOT NULL DEFAULT 1 CHECK (remediation_max_runs BETWEEN 1 AND 5);
ALTER TABLE alert_rules ADD COLUMN remediation_delay_seconds int NOT NULL DEFAULT 0 CHECK (remediation_delay_seconds BETWEEN 0 AND 3600);

CREATE TABLE remediation_runs (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    rule_id     uuid NOT NULL REFERENCES alert_rules(id) ON DELETE CASCADE,
    machine_id  uuid NOT NULL REFERENCES machines(id) ON DELETE CASCADE,
    alert_id    uuid REFERENCES alerts(id) ON DELETE SET NULL,
    job_id      uuid,
    skipped     boolean NOT NULL DEFAULT false,  -- plafond atteint : rien lancé
    exit_code   int,
    output      text NOT NULL DEFAULT '',
    ran_at      timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz
);
CREATE INDEX remediation_runs_idx ON remediation_runs(rule_id, machine_id, ran_at DESC);
