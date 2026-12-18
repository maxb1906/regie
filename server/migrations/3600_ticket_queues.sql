-- 1.6 / T6 : files, catégories, étiquettes, motifs et numérotation.

ALTER TABLE ticket_queues
    ADD COLUMN key         text UNIQUE,            -- clé de la configuration
    ADD COLUMN ldap_groups text[] NOT NULL DEFAULT '{}',
    ADD COLUMN archived    boolean NOT NULL DEFAULT false;

-- Membres effectifs d'une file : comptes nommés et groupes LDAP.
CREATE VIEW ticket_queue_people AS
    SELECT queue_id, user_id FROM ticket_queue_members
    UNION
    SELECT q.id, u.id FROM ticket_queues q JOIN users u ON u.ldap_groups && q.ldap_groups WHERE NOT u.disabled;

ALTER TABLE tickets
    ADD COLUMN category_key  text NOT NULL DEFAULT '',   -- « category » garde le libellé
    ADD COLUMN tags          text[] NOT NULL DEFAULT '{}',
    ADD COLUMN closure_code  text NOT NULL DEFAULT '',
    ADD COLUMN hold_reason   text NOT NULL DEFAULT '',
    ADD COLUMN reject_reason text NOT NULL DEFAULT '',
    ADD COLUMN reminded_at   timestamptz;
CREATE INDEX tickets_tags_idx ON tickets USING gin(tags);

-- Numérotation par type (et par année si remise à zéro).
CREATE TABLE ticket_counters (
    scope text PRIMARY KEY,
    value bigint NOT NULL
);
INSERT INTO ticket_counters(scope, value) SELECT 'incident', CASE WHEN is_called THEN last_value ELSE 0 END FROM ticket_inc_seq;
INSERT INTO ticket_counters(scope, value) SELECT 'request', CASE WHEN is_called THEN last_value ELSE 0 END FROM ticket_dem_seq;
INSERT INTO ticket_counters(scope, value) SELECT 'change', CASE WHEN is_called THEN last_value ELSE 0 END FROM ticket_chg_seq;
DROP SEQUENCE ticket_inc_seq;
DROP SEQUENCE ticket_dem_seq;
DROP SEQUENCE ticket_chg_seq;
