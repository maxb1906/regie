-- 1.6 / T8 : journal des règles, des transitions automatiques et des seuils SLA.

CREATE TABLE ticket_rule_runs (
    id         bigserial PRIMARY KEY,
    ticket_id  uuid NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    source     text NOT NULL DEFAULT 'rule',   -- rule | transition | sla
    rule_key   text NOT NULL DEFAULT '',
    rule_label text NOT NULL DEFAULT '',
    version_id uuid REFERENCES ticket_config_versions(id) ON DELETE SET NULL,
    event      text NOT NULL DEFAULT '',
    depth      int  NOT NULL DEFAULT 0,
    facts      jsonb NOT NULL DEFAULT '{}',    -- valeurs évaluées par les conditions
    actions    jsonb NOT NULL DEFAULT '[]',    -- [{kind,ok,detail}]
    error      text NOT NULL DEFAULT '',
    run_as     text NOT NULL DEFAULT '',
    anchor     timestamptz,                    -- règles à délai : instant de référence
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ticket_rule_runs_ticket_idx ON ticket_rule_runs(ticket_id, created_at DESC);
CREATE INDEX ticket_rule_runs_rule_idx ON ticket_rule_runs(rule_key, created_at DESC);
CREATE UNIQUE INDEX ticket_rule_runs_delay_idx ON ticket_rule_runs(ticket_id, rule_key, anchor) WHERE anchor IS NOT NULL;
