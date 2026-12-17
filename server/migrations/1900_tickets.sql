-- L19 : ticketing cœur. Modèle commun (incidents, demandes, changements),
-- files, SLA et calendriers ouvrés, fil, pièces jointes, actions Régie, alertes → incidents.

CREATE SEQUENCE ticket_inc_seq;
CREATE SEQUENCE ticket_dem_seq;
CREATE SEQUENCE ticket_chg_seq;

CREATE TABLE ticket_queues (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name        text NOT NULL UNIQUE,
    description text NOT NULL DEFAULT '',
    email       text NOT NULL DEFAULT '',   -- notifiée à chaque nouveau ticket de la file
    created_at  timestamptz NOT NULL DEFAULT now()
);
INSERT INTO ticket_queues(name, description) VALUES ('Support', 'File par défaut');

CREATE TABLE ticket_queue_members (
    queue_id uuid NOT NULL REFERENCES ticket_queues(id) ON DELETE CASCADE,
    user_id  uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    PRIMARY KEY (queue_id, user_id)
);

CREATE TABLE sla_calendars (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name             text NOT NULL UNIQUE,
    timezone         text NOT NULL DEFAULT 'Europe/Brussels',
    hours            jsonb NOT NULL,        -- {"1":[["08:30","12:30"],["13:30","17:00"]], ...} 0 = dimanche
    belgian_holidays boolean NOT NULL DEFAULT true,
    extra_holidays   date[] NOT NULL DEFAULT '{}',
    created_at       timestamptz NOT NULL DEFAULT now()
);
INSERT INTO sla_calendars(name, hours, belgian_holidays) VALUES
 ('Heures ouvrées', '{"1":[["08:30","12:30"],["13:30","17:00"]],"2":[["08:30","12:30"],["13:30","17:00"]],"3":[["08:30","12:30"],["13:30","17:00"]],"4":[["08:30","12:30"],["13:30","17:00"]],"5":[["08:30","12:30"],["13:30","17:00"]]}', true),
 ('24 h / 24, 7 j / 7', '{"0":[["00:00","24:00"]],"1":[["00:00","24:00"]],"2":[["00:00","24:00"]],"3":[["00:00","24:00"]],"4":[["00:00","24:00"]],"5":[["00:00","24:00"]],"6":[["00:00","24:00"]]}', false);

CREATE TABLE sla_targets (
    type             text NOT NULL,   -- incident | request
    priority         int NOT NULL,    -- 1 critique … 4 basse
    respond_minutes  int NOT NULL,
    resolve_minutes  int NOT NULL,
    calendar_id      uuid REFERENCES sla_calendars(id) ON DELETE SET NULL,
    PRIMARY KEY (type, priority)
);
INSERT INTO sla_targets(type, priority, respond_minutes, resolve_minutes, calendar_id)
SELECT t, p, r, s, (SELECT id FROM sla_calendars WHERE name = CASE WHEN t = 'incident' AND p = 1 THEN '24 h / 24, 7 j / 7' ELSE 'Heures ouvrées' END)
FROM (VALUES ('incident',1,30,240), ('incident',2,60,480), ('incident',3,240,1440), ('incident',4,480,2400),
             ('request',1,60,960), ('request',2,240,1440), ('request',3,480,2400), ('request',4,960,4800)) AS v(t,p,r,s);

CREATE TABLE tickets (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    type             text NOT NULL CHECK (type IN ('incident','request','change')),
    ref              text NOT NULL UNIQUE,          -- INC-000001, DEM-000001, CHG-000001
    title            text NOT NULL,
    description      text NOT NULL DEFAULT '',
    status           text NOT NULL,
    impact           int NOT NULL DEFAULT 2,        -- 1 élevé, 2 moyen, 3 faible
    urgency          int NOT NULL DEFAULT 2,
    priority         int NOT NULL DEFAULT 3,        -- calculée (matrice)
    category         text NOT NULL DEFAULT '',
    requester_contact_id uuid REFERENCES contacts(id) ON DELETE SET NULL,
    requester_name   text NOT NULL DEFAULT '',
    created_by_user  uuid REFERENCES users(id) ON DELETE SET NULL,
    created_by_name  text NOT NULL DEFAULT '',
    queue_id         uuid REFERENCES ticket_queues(id) ON DELETE SET NULL,
    assignee_id      uuid REFERENCES users(id) ON DELETE SET NULL,
    parent_id        uuid REFERENCES tickets(id) ON DELETE SET NULL,
    source           text NOT NULL DEFAULT 'console', -- console | portal | alert | catalog | policy
    alert_rule_id    uuid,
    alert_machine_id uuid,
    -- SLA
    respond_due      timestamptz,
    resolve_due      timestamptz,
    responded_at     timestamptz,
    resolved_at      timestamptz,
    closed_at        timestamptz,
    paused_at        timestamptz,
    paused_minutes   int NOT NULL DEFAULT 0,       -- minutes ouvrées en attente (exclues du SLA)
    sla_respond_breached boolean NOT NULL DEFAULT false,
    sla_resolve_breached boolean NOT NULL DEFAULT false,
    sla_warned       boolean NOT NULL DEFAULT false,
    resolution       text NOT NULL DEFAULT '',
    -- demandes (L20)
    catalog_item_id  uuid,
    form_data        jsonb NOT NULL DEFAULT '{}',
    approval_state   text NOT NULL DEFAULT 'none',  -- none | pending | approved | rejected
    -- changements (L21)
    change_type      text NOT NULL DEFAULT '',      -- standard | normal | emergency
    justification    text NOT NULL DEFAULT '',
    impl_plan        text NOT NULL DEFAULT '',
    backout_plan     text NOT NULL DEFAULT '',
    test_plan        text NOT NULL DEFAULT '',
    risk             text NOT NULL DEFAULT '',      -- low | medium | high
    planned_start    timestamptz,
    planned_end      timestamptz,
    impact_analysis  jsonb,
    review           text NOT NULL DEFAULT '',
    review_result    text NOT NULL DEFAULT '',      -- success | partial | failed
    template_id      uuid,
    freeze_override  boolean NOT NULL DEFAULT false,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX tickets_type_status_idx ON tickets(type, status);
CREATE INDEX tickets_assignee_idx ON tickets(assignee_id);
CREATE INDEX tickets_requester_idx ON tickets(requester_contact_id);
CREATE INDEX tickets_created_idx ON tickets(created_at DESC);
-- Déduplication des incidents de supervision : un seul ouvert par règle × machine.
CREATE UNIQUE INDEX tickets_alert_open_idx ON tickets(alert_rule_id, alert_machine_id)
 WHERE alert_rule_id IS NOT NULL AND status NOT IN ('resolved','closed');

CREATE TABLE ticket_cis (
    ticket_id uuid NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    ci_id     uuid NOT NULL REFERENCES cis(id) ON DELETE CASCADE,
    PRIMARY KEY (ticket_id, ci_id)
);
CREATE INDEX ticket_cis_ci_idx ON ticket_cis(ci_id);

CREATE TABLE ticket_links (
    a    uuid NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    b    uuid NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    kind text NOT NULL DEFAULT 'related',   -- related | fix (changement correctif) | failure (échec de déploiement)
    PRIMARY KEY (a, b),
    CHECK (a <> b)
);

CREATE TABLE ticket_comments (
    id                bigserial PRIMARY KEY,
    ticket_id         uuid NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    ts                timestamptz NOT NULL DEFAULT now(),
    author_user_id    uuid REFERENCES users(id) ON DELETE SET NULL,
    author_contact_id uuid REFERENCES contacts(id) ON DELETE SET NULL,
    author_name       text NOT NULL DEFAULT '',
    kind              text NOT NULL DEFAULT 'public',  -- public | internal | system | action
    body              text NOT NULL,
    data              jsonb
);
CREATE INDEX ticket_comments_ticket_idx ON ticket_comments(ticket_id, ts);

CREATE TABLE ticket_attachments (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    ticket_id    uuid NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    file_name    text NOT NULL,
    size_bytes   bigint NOT NULL,
    sha256       text NOT NULL,
    storage_path text NOT NULL,
    internal     boolean NOT NULL DEFAULT false,
    uploaded_by  text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now()
);

-- Actions Régie lancées depuis un ticket (script, déploiement, configuration, prise de main…).
CREATE TABLE ticket_actions (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    ticket_id   uuid NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    kind        text NOT NULL,      -- script | deploy | config | remote | patch | other
    job_id      uuid REFERENCES jobs(id) ON DELETE SET NULL,
    machine_id  uuid REFERENCES machines(id) ON DELETE SET NULL,
    label       text NOT NULL DEFAULT '',
    created_by  text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ticket_actions_ticket_idx ON ticket_actions(ticket_id);

-- Supervision → incidents (option par règle).
ALTER TABLE alert_rules
    ADD COLUMN create_incident       boolean NOT NULL DEFAULT false,
    ADD COLUMN incident_priority     int NOT NULL DEFAULT 3,
    ADD COLUMN incident_auto_resolve boolean NOT NULL DEFAULT true;

UPDATE roles SET permissions = permissions || ARRAY['tickets.read','tickets.write','tickets.assign']
 WHERE name = 'technician' AND NOT ('tickets.read' = ANY(permissions));
UPDATE roles SET permissions = permissions || ARRAY['tickets.read']
 WHERE name = 'readonly' AND NOT ('tickets.read' = ANY(permissions));
