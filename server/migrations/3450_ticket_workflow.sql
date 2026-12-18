-- 1.6 / T2 : types et statuts libres. Chaque statut a une catégorie d'état et,
-- au besoin, un rôle technique ; le ticket reste sur sa version de workflow.

ALTER TABLE tickets DROP CONSTRAINT tickets_type_check;
ALTER TABLE tickets
    ADD COLUMN status_category     text NOT NULL DEFAULT 'new' CHECK (status_category IN ('new','open','waiting','resolved','closed')),
    ADD COLUMN status_purpose      text NOT NULL DEFAULT '',
    ADD COLUMN status_since        timestamptz NOT NULL DEFAULT now(),
    ADD COLUMN workflow_key        text NOT NULL DEFAULT '',
    ADD COLUMN workflow_version_id uuid REFERENCES ticket_config_versions(id);

UPDATE tickets SET
    status_since = updated_at,
    status_category = CASE
        WHEN status IN ('new','draft') THEN 'new'
        WHEN status IN ('in_progress','approved','review') THEN 'open'
        WHEN status IN ('pending_approval','waiting_requester','waiting_third','assessment') THEN 'waiting'
        WHEN status = 'resolved' THEN 'resolved'
        ELSE 'closed' END,
    status_purpose = CASE
        WHEN status IN ('pending_approval','assessment') THEN 'approval'
        WHEN status IN ('rejected','cancelled') THEN status
        WHEN type = 'change' AND status IN ('approved','review') THEN status
        WHEN type = 'change' AND status = 'in_progress' THEN 'implementation'
        ELSE '' END,
    workflow_key = CASE
        WHEN type = 'incident' THEN 'incident'
        WHEN type = 'request' THEN 'demande'
        WHEN change_type = 'standard' THEN 'changement_standard'
        WHEN change_type = 'emergency' THEN 'changement_urgent'
        ELSE 'changement_normal' END;

CREATE INDEX tickets_category_idx ON tickets(status_category, type);
CREATE INDEX tickets_workflow_version_idx ON tickets(workflow_version_id);
DROP INDEX tickets_alert_open_idx;
CREATE UNIQUE INDEX tickets_alert_open_idx ON tickets(alert_rule_id, alert_machine_id)
 WHERE alert_rule_id IS NOT NULL AND status_category NOT IN ('resolved','closed');
