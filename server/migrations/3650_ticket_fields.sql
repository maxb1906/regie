-- 1.6 / T7 : champs personnalisés, brouillons du catalogue, workflow par élément.

ALTER TABLE tickets ADD COLUMN custom jsonb NOT NULL DEFAULT '{}';
CREATE INDEX tickets_custom_idx ON tickets USING gin(custom jsonb_path_ops);

ALTER TABLE catalog_items
    ADD COLUMN workflow_key text NOT NULL DEFAULT '',  -- vide = workflow du type « catalogue »
    ADD COLUMN approval     jsonb,                     -- étapes propres à l'élément (sinon approver_ids)
    ADD COLUMN draft        jsonb,                     -- modification non publiée
    ADD COLUMN draft_by     text NOT NULL DEFAULT '',
    ADD COLUMN draft_at     timestamptz;
