-- 1.7 : « connecté à » devient « branché sur ». La source est branchée sur la
-- cible, qui est l'amont (ce qui fournit le réseau).
ALTER TABLE ci_relations ADD COLUMN verify_dir boolean NOT NULL DEFAULT false; -- sens non garanti, à confirmer
ALTER TABLE topo_links ADD COLUMN up_side text NOT NULL DEFAULT '' CHECK (up_side IN ('', 'a', 'b')); -- amont choisi à la main
ALTER TABLE topo_containers ADD COLUMN enabled boolean NOT NULL DEFAULT true; -- faux : cadre automatique refusé

-- Rang réseau : plus petit = plus en amont. -1 : équipement réseau de rôle inconnu.
-- NULL : ce CI n'a pas de place dans le réseau (service, baie, contrat…).
CREATE FUNCTION cmdb_net_rank(class_id text, device_type text) RETURNS int
LANGUAGE sql IMMUTABLE AS $$
  SELECT CASE
    WHEN class_id = 'network' THEN CASE btrim(coalesce(device_type, ''))
      WHEN 'lien WAN' THEN 10
      WHEN 'modem/ONT' THEN 20 WHEN 'box opérateur' THEN 20 WHEN 'point d''accès 4G/5G' THEN 20
      WHEN 'routeur' THEN 30
      WHEN 'pare-feu' THEN 40 WHEN 'passerelle VPN' THEN 40
      WHEN 'switch' THEN 50
      WHEN 'borne Wi-Fi' THEN 60 WHEN 'répéteur Wi-Fi' THEN 60
      ELSE -1 END
    WHEN class_id IN ('workstation', 'server', 'peripheral') THEN 90
  END $$;

-- 1 : b est en amont de a. -1 : a est en amont de b. 0 : indécidable.
CREATE FUNCTION cmdb_net_upstream(a uuid, b uuid) RETURNS int
LANGUAGE sql STABLE AS $$
  SELECT coalesce((SELECT CASE
      WHEN x.r IS NULL OR y.r IS NULL OR x.r = y.r THEN 0
      WHEN x.r = -1 THEN CASE WHEN y.r = 90 THEN -1 ELSE 0 END
      WHEN y.r = -1 THEN CASE WHEN x.r = 90 THEN 1 ELSE 0 END
      WHEN y.r < x.r THEN 1 ELSE -1 END
    FROM (SELECT cmdb_net_rank(class_id, attrs->>'device_type') AS r FROM cis WHERE id = a) x,
         (SELECT cmdb_net_rank(class_id, attrs->>'device_type') AS r FROM cis WHERE id = b) y), 0) $$;

DO $$
DECLARE
  p record;
  keep ci_relations;
  gone ci_relations;
  x ci_relations;
  y ci_relations;
  dir int;
BEGIN
  -- Doublons A → B et B → A : même câble (ports identiques une fois échangés)
  -- ou l'un des deux sans aucun port. Deux câbles aux ports différents restent.
  FOR p IN
    SELECT a.id AS a_id, b.id AS b_id FROM ci_relations a
    JOIN ci_relations b ON b.type = a.type AND b.source_id = a.target_id AND b.target_id = a.source_id
    WHERE a.type = 'connected_to' AND (a.created_at, a.id) < (b.created_at, b.id)
      AND ((a.source_port = b.target_port AND a.target_port = b.source_port)
        OR (a.source_port = '' AND a.target_port = '') OR (b.source_port = '' AND b.target_port = ''))
    -- Les paires aux ports identiques d'abord : un lien sans port ne chasse pas l'autre.
    ORDER BY (a.source_port = b.target_port AND a.target_port = b.source_port) DESC, a.created_at, a.id, b.created_at, b.id
  LOOP
    SELECT * INTO x FROM ci_relations WHERE id = p.a_id;
    CONTINUE WHEN NOT FOUND;
    SELECT * INTO y FROM ci_relations WHERE id = p.b_id;
    CONTINUE WHEN NOT FOUND;
    IF x.source_port = '' AND x.target_port = '' AND (y.source_port <> '' OR y.target_port <> '') THEN
      keep := y; gone := x;
    ELSE
      keep := x; gone := y;
    END IF;
    UPDATE ci_relations SET note = gone.note WHERE id = keep.id AND note = '';
    DELETE FROM ci_relations WHERE id = gone.id;
    INSERT INTO ci_history(ci_id, action, field, old_value, source)
    SELECT s.ci, 'relation', 'relation retirée : doublon de connexion', 'CI-' || lpad(o.number::text, 6, '0') || ' ' || o.name, 'migration 1.7'
    FROM (VALUES (gone.source_id, gone.target_id), (gone.target_id, gone.source_id)) s(ci, other) JOIN cis o ON o.id = s.other;
  END LOOP;

  FOR x IN SELECT * FROM ci_relations WHERE type = 'connected_to' LOOP
    dir := cmdb_net_upstream(x.source_id, x.target_id);
    IF dir = 0 THEN
      UPDATE ci_relations SET verify_dir = true WHERE id = x.id;
    ELSIF dir = -1 THEN
      UPDATE ci_relations SET source_id = x.target_id, target_id = x.source_id, source_port = x.target_port, target_port = x.source_port WHERE id = x.id;
      INSERT INTO ci_history(ci_id, action, field, new_value, source)
      SELECT s.ci, 'relation', 'sens corrigé : ' || s.label, 'CI-' || lpad(o.number::text, 6, '0') || ' ' || o.name, 'migration 1.7'
      FROM (VALUES (x.target_id, x.source_id, 'branché sur'), (x.source_id, x.target_id, 'alimente en réseau')) s(ci, other, label) JOIN cis o ON o.id = s.other;
    END IF;
  END LOOP;
END $$;
