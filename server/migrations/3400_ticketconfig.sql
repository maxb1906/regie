-- 1.6 / T1 : configuration versionnée du ticketing. Chaque domaine est un
-- document JSON ; les versions publiées ne sont jamais réécrites.

CREATE TABLE ticket_config_versions (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    domain            text NOT NULL,             -- types | workflow | priorities | sla | queues | routing | …
    key               text NOT NULL DEFAULT '',  -- clé du workflow, vide pour les autres domaines
    version           int  NOT NULL DEFAULT 0,   -- 0 pour un brouillon
    state             text NOT NULL CHECK (state IN ('draft','published','previous','retired')),
    doc               jsonb NOT NULL,
    comment           text NOT NULL DEFAULT '',
    rev               int  NOT NULL DEFAULT 1,   -- révision du brouillon (verrou optimiste)
    base_version      int  NOT NULL DEFAULT 0,   -- version publiée dont part le brouillon
    author            text NOT NULL DEFAULT '',
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    published_by      uuid REFERENCES users(id) ON DELETE SET NULL,
    published_by_name text NOT NULL DEFAULT '',
    published_at      timestamptz
);
CREATE UNIQUE INDEX ticket_config_draft_idx ON ticket_config_versions(domain, key) WHERE state = 'draft';
CREATE UNIQUE INDEX ticket_config_published_idx ON ticket_config_versions(domain, key) WHERE state = 'published';
CREATE UNIQUE INDEX ticket_config_version_idx ON ticket_config_versions(domain, key, version) WHERE version > 0;

-- Groupes LDAP relevés à la connexion (membres de file, approbateurs).
ALTER TABLE users ADD COLUMN ldap_groups text[] NOT NULL DEFAULT '{}';

-- Qui administrait les réglages du ticketing (settings.admin) garde la main.
UPDATE roles SET permissions = permissions || ARRAY['tickets.config.workflows','tickets.config.priorities','tickets.config.queues','tickets.config.forms','tickets.config.publish']
 WHERE 'settings.admin' = ANY(permissions) AND NOT ('tickets.config.workflows' = ANY(permissions));
INSERT INTO roles(name, label, permissions) VALUES
 ('ticket_config', 'Paramétreur tickets', ARRAY['tickets.read','cmdb.read','kb.read','tickets.config.workflows','tickets.config.priorities','tickets.config.queues','tickets.config.forms','tickets.config.publish'])
ON CONFLICT (name) DO NOTHING;
