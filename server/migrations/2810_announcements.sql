-- 1.5 : annonces du portail (panne en cours, maintenance prévue, information),
-- éventuellement liées à des CI de service de la CMDB.
CREATE TABLE announcements (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    kind        text NOT NULL DEFAULT 'info' CHECK (kind IN ('outage','maintenance','info')),
    title       text NOT NULL,
    body        text NOT NULL DEFAULT '',
    starts_at   timestamptz NOT NULL DEFAULT now(),
    ends_at     timestamptz,                      -- vide : sans fin prévue
    published   boolean NOT NULL DEFAULT true,
    created_by  text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX announcements_window_idx ON announcements(starts_at, ends_at);

CREATE TABLE announcement_cis (
    announcement_id uuid NOT NULL REFERENCES announcements(id) ON DELETE CASCADE,
    ci_id           uuid NOT NULL REFERENCES cis(id) ON DELETE CASCADE,
    PRIMARY KEY (announcement_id, ci_id)
);
CREATE INDEX announcement_cis_ci_idx ON announcement_cis(ci_id);
