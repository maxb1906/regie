-- 1.5.1 : topologie éditable.
--  * parents : appartenance d'un nœud à une zone, un sous-réseau ou un CI-groupe,
--    décidée par l'opérateur en glissant le nœud (id de nœud -> id de groupe).
--  * added   : CI placés à la main sur la vue (pour les relier).
--  * topo_containers : CI affichés comme des groupes contenant les CI qu'ils
--    hébergent (relation « héberge »), par exemple un hôte Proxmox et ses VM/LXC.
ALTER TABLE topo_views ADD COLUMN parents jsonb NOT NULL DEFAULT '{}';
ALTER TABLE topo_views ADD COLUMN added jsonb NOT NULL DEFAULT '[]';

CREATE TABLE topo_containers (
    ci_id      uuid PRIMARY KEY REFERENCES cis(id) ON DELETE CASCADE,
    created_by text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);
