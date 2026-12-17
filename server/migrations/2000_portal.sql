-- L20 : portail utilisateur (comptes locaux des contacts), catalogue de demandes,
-- approbations et tâches enfants.

ALTER TABLE contacts
    ADD COLUMN portal_enabled boolean NOT NULL DEFAULT false,
    ADD COLUMN password_hash  text,
    ADD COLUMN totp_secret    bytea,            -- chiffré (clé maître)
    ADD COLUMN totp_enabled   boolean NOT NULL DEFAULT false,
    ADD COLUMN failed_logins  int NOT NULL DEFAULT 0,
    ADD COLUMN locked_until   timestamptz,
    ADD COLUMN last_login     timestamptz,
    ADD COLUMN reset_hash     text,             -- sha256 du jeton d'activation / réinitialisation
    ADD COLUMN reset_expires  timestamptz;

CREATE TABLE portal_sessions (
    id_hash    text PRIMARY KEY,
    contact_id uuid NOT NULL REFERENCES contacts(id) ON DELETE CASCADE,
    csrf_token text NOT NULL,
    mfa_ok     boolean NOT NULL DEFAULT false,
    ip         text NOT NULL DEFAULT '',
    user_agent text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL
);
CREATE INDEX portal_sessions_contact_idx ON portal_sessions(contact_id);

CREATE TABLE catalog_items (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name              text NOT NULL UNIQUE,
    description       text NOT NULL DEFAULT '',
    category          text NOT NULL DEFAULT '',
    form              jsonb NOT NULL DEFAULT '[]',   -- [{key,label,type,required,options,help}]
    requires_approval boolean NOT NULL DEFAULT false,
    approver_ids      uuid[] NOT NULL DEFAULT '{}',  -- vide = tout compte ayant tickets.assign
    queue_id          uuid REFERENCES ticket_queues(id) ON DELETE SET NULL,
    priority          int NOT NULL DEFAULT 3,
    tasks             jsonb NOT NULL DEFAULT '[]',   -- [{title, queue_id}]
    action            jsonb NOT NULL DEFAULT '{}',   -- {"kind":"deploy_app","app_id":"…"}
    portal_visible    boolean NOT NULL DEFAULT true,
    enabled           boolean NOT NULL DEFAULT true,
    position          int NOT NULL DEFAULT 100,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now()
);

INSERT INTO catalog_items(name, description, category, position, requires_approval, form, tasks) VALUES
('Nouvel arrivant', 'Préparer le poste, les comptes et les accès d''une nouvelle personne.', 'Personnel', 10, true,
 '[{"key":"full_name","label":"Nom et prénom","type":"text","required":true},
   {"key":"start_date","label":"Date d''arrivée","type":"date","required":true},
   {"key":"department","label":"Service","type":"text"},
   {"key":"equipment","label":"Équipement","type":"select","options":["Portable","Fixe","Aucun"],"required":true},
   {"key":"notes","label":"Accès particuliers","type":"textarea"}]',
 '[{"title":"Créer le compte utilisateur"},{"title":"Préparer le poste de travail"},{"title":"Donner les accès aux applications"}]'),
('Demande d''accès', 'Accès à un dossier partagé, une application ou un service.', 'Accès', 20, true,
 '[{"key":"resource","label":"Ressource demandée","type":"text","required":true},
   {"key":"level","label":"Niveau","type":"select","options":["Lecture","Modification"],"required":true},
   {"key":"reason","label":"Justification","type":"textarea","required":true}]', '[]'),
('Matériel', 'Commander un équipement (souris, écran, casque…).', 'Matériel', 30, true,
 '[{"key":"item","label":"Équipement","type":"text","required":true},
   {"key":"quantity","label":"Quantité","type":"number","required":true},
   {"key":"reason","label":"Motif","type":"textarea"}]', '[]'),
('Logiciel', 'Installer un logiciel sur l''un de vos postes.', 'Logiciel', 40, false,
 '[{"key":"software","label":"Logiciel","type":"text","required":true},
   {"key":"machine","label":"Poste","type":"my_machine","required":true},
   {"key":"reason","label":"Motif","type":"textarea"}]', '[]');

CREATE TABLE ticket_approvals (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    ticket_id   uuid NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    approver_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind        text NOT NULL,                      -- request | cab
    decision    text NOT NULL DEFAULT 'pending',    -- pending | approved | rejected
    comment     text NOT NULL DEFAULT '',
    decided_at  timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (ticket_id, approver_id, kind)
);
CREATE INDEX ticket_approvals_pending_idx ON ticket_approvals(approver_id) WHERE decision = 'pending';

CREATE TABLE ticket_tasks (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    ticket_id   uuid NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    title       text NOT NULL,
    queue_id    uuid REFERENCES ticket_queues(id) ON DELETE SET NULL,
    assignee_id uuid REFERENCES users(id) ON DELETE SET NULL,
    status      text NOT NULL DEFAULT 'open',       -- open | done | cancelled
    position    int NOT NULL DEFAULT 0,
    done_by     text NOT NULL DEFAULT '',
    done_at     timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ticket_tasks_ticket_idx ON ticket_tasks(ticket_id);
