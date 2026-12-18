-- 1.6 / T4 : approbations par étapes (statut, transition ou règle).

CREATE TABLE ticket_approval_requests (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    ticket_id    uuid NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    origin       text NOT NULL DEFAULT 'status',   -- status | transition:<clé> | rule
    label        text NOT NULL DEFAULT '',
    spec         jsonb NOT NULL,                   -- étapes, figées à la demande
    step         int  NOT NULL DEFAULT 0,
    state        text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','approved','rejected','cancelled')),
    approved_to  text NOT NULL DEFAULT '',
    rejected_to  text NOT NULL DEFAULT '',
    due_at       timestamptz,
    requested_by text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    decided_at   timestamptz
);
CREATE UNIQUE INDEX ticket_approval_pending_idx ON ticket_approval_requests(ticket_id) WHERE state = 'pending';
CREATE INDEX ticket_approval_due_idx ON ticket_approval_requests(due_at) WHERE state = 'pending' AND due_at IS NOT NULL;

ALTER TABLE ticket_approvals
    ADD COLUMN request_id uuid REFERENCES ticket_approval_requests(id) ON DELETE CASCADE,
    ADD COLUMN step int NOT NULL DEFAULT 0;
ALTER TABLE ticket_approvals DROP CONSTRAINT ticket_approvals_ticket_id_approver_id_kind_key;
CREATE UNIQUE INDEX ticket_approvals_request_idx ON ticket_approvals(request_id, step, approver_id);

-- Approbations en cours au moment de la mise à jour.
INSERT INTO ticket_approval_requests(ticket_id, origin, label, spec, approved_to, rejected_to, requested_by, created_at)
SELECT t.id, 'status', CASE WHEN t.type = 'change' THEN 'CAB' ELSE 'Approbation' END,
       jsonb_build_object('steps', jsonb_build_array(jsonb_build_object(
           'label', CASE WHEN t.type = 'change' THEN 'CAB' ELSE 'Approbation' END,
           'approvers', '[]'::jsonb,
           'rule', CASE WHEN t.type = 'change' THEN 'quorum' ELSE 'one' END,
           'quorum', greatest(1, coalesce((SELECT (value->>CASE WHEN t.change_type = 'emergency' THEN 'emergency_quorum' ELSE 'quorum' END)::int FROM settings WHERE key = 'cab'), 1)),
           'veto', t.type <> 'change' OR coalesce((SELECT (value->>'veto')::boolean FROM settings WHERE key = 'cab'), true)))),
       CASE WHEN t.type = 'change' THEN 'approved' ELSE 'new' END, 'rejected', t.created_by_name, t.updated_at
FROM tickets t WHERE t.status IN ('pending_approval','assessment');
UPDATE ticket_approvals a SET request_id = r.id FROM ticket_approval_requests r WHERE r.ticket_id = a.ticket_id;
