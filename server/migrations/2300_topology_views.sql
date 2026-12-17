-- L23 : vues de schéma (physique, logique, services, baies) et leur mise en forme.
CREATE TABLE topo_views (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    kind        text NOT NULL,                 -- physical | logical | services
    name        text NOT NULL,
    site_id     uuid REFERENCES sites(id) ON DELETE CASCADE,
    positions   jsonb NOT NULL DEFAULT '{}',   -- id de nœud -> {x, y}
    groups      jsonb NOT NULL DEFAULT '[]',   -- [{id,label,x,y,w,h,color}]
    annotations jsonb NOT NULL DEFAULT '[]',   -- [{id,text,x,y}]
    hidden      jsonb NOT NULL DEFAULT '[]',   -- ids de nœuds masqués
    updated_by  text NOT NULL DEFAULT '',
    updated_at  timestamptz NOT NULL DEFAULT now(),
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX topo_views_uniq ON topo_views(kind, coalesce(site_id, '00000000-0000-0000-0000-000000000000'::uuid));

UPDATE roles SET permissions = permissions || ARRAY['topology.edit']
 WHERE name = 'technician' AND NOT ('topology.edit' = ANY(permissions));
