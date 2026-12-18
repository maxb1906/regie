-- 1.6 / T5 : priorités configurables et compteurs SLA multiples.

ALTER TABLE tickets
    ADD COLUMN priority_key    text NOT NULL DEFAULT '',     -- niveau ; « priority » garde son rang
    ADD COLUMN priority_forced boolean NOT NULL DEFAULT false,
    ADD COLUMN priority_reason text NOT NULL DEFAULT '',
    ADD COLUMN sla_policy      text NOT NULL DEFAULT '',
    ADD COLUMN sla_reason      text NOT NULL DEFAULT '';
UPDATE tickets SET priority_key = 'p' || priority;

-- Les compteurs système (prise en charge, résolution) restent projetés sur les
-- colonnes historiques de tickets (listes, rapports, API).
CREATE TABLE ticket_sla (
    ticket_id      uuid NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    counter        text NOT NULL,
    minutes        int  NOT NULL DEFAULT 0,
    calendar       text NOT NULL DEFAULT '',
    started_at     timestamptz,
    paused_at      timestamptz,
    paused_minutes int  NOT NULL DEFAULT 0,
    stopped_at     timestamptz,
    due            timestamptz,
    breached       boolean NOT NULL DEFAULT false,
    fired          int[] NOT NULL DEFAULT '{}',
    next_at        timestamptz,                  -- prochain seuil à surveiller
    PRIMARY KEY (ticket_id, counter)
);
CREATE INDEX ticket_sla_next_idx ON ticket_sla(next_at) WHERE next_at IS NOT NULL;
