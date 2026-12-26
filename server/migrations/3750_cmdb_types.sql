-- 1.6.2 : classes et types homogènes. Chaque classe de matériel a un champ
-- « Type » livré, et le NAS passe de Périphérique à Serveur. Les champs ajoutés
-- par l'utilisateur et les valeurs saisies sont conservés.

-- Les NAS gardent les champs propres aux périphériques qu'ils ont remplis
-- (firmware, champs ajoutés à la main) : la classe Serveur les reçoit.
UPDATE cmdb_classes s SET fields = s.fields || add.fields
FROM (
  SELECT jsonb_agg(e.f ORDER BY e.n) AS fields
  FROM cmdb_classes p, jsonb_array_elements(p.fields) WITH ORDINALITY AS e(f, n)
  WHERE p.id = 'peripheral' AND e.f->>'key' <> 'device_type'
    AND NOT EXISTS (SELECT 1 FROM cmdb_classes k, jsonb_array_elements(k.fields) x WHERE k.id = 'server' AND x->>'key' = e.f->>'key')
    AND (e.f->>'key' = 'firmware' OR EXISTS (
      SELECT 1 FROM cis c WHERE c.class_id = 'peripheral' AND c.attrs->>'device_type' = 'NAS' AND c.attrs ? (e.f->>'key')))
) add
WHERE s.id = 'server' AND add.fields IS NOT NULL;

INSERT INTO ci_history(ci_id, action, field, old_value, new_value, source)
SELECT c.id, 'update', 'class_id', p.label, s.label, 'migration 1.6.2'
FROM cis c, cmdb_classes p, cmdb_classes s
WHERE c.class_id = 'peripheral' AND c.attrs->>'device_type' = 'NAS' AND p.id = 'peripheral' AND s.id = 'server';

UPDATE cis SET class_id = 'server' WHERE class_id = 'peripheral' AND attrs->>'device_type' = 'NAS';

-- Champ « Type » en tête de chaque classe. Une valeur déjà utilisée hors de la
-- liste livrée (champ créé à la main) reste proposée, sinon la fiche serait bloquée.
WITH std(class_id, options) AS (VALUES
  ('workstation', ARRAY['fixe','portable','mini PC','station de travail','tablette','autre']),
  ('server', ARRAY['serveur physique','machine virtuelle','hyperviseur','conteneur','NAS','autre']),
  ('network', ARRAY['switch','routeur','pare-feu','borne Wi-Fi','répéteur Wi-Fi','contrôleur Wi-Fi','box opérateur','modem/ONT',
    'point d''accès 4G/5G','lien WAN','passerelle VPN','répartiteur de charge','convertisseur de média','panneau de brassage','autre']),
  ('peripheral', ARRAY['imprimante','scanner','écran','téléphone','onduleur','autre'])
)
UPDATE cmdb_classes k SET fields =
  jsonb_build_array(jsonb_build_object('key', 'device_type', 'label', 'Type', 'type', 'select', 'builtin', true, 'options',
    to_jsonb(std.options || ARRAY(
      SELECT DISTINCT c.attrs->>'device_type' FROM cis c
      WHERE c.class_id = k.id AND coalesce(c.attrs->>'device_type', '') <> '' AND NOT (c.attrs->>'device_type' = ANY(std.options))))))
  || coalesce((SELECT jsonb_agg(e.f ORDER BY e.n) FROM jsonb_array_elements(k.fields) WITH ORDINALITY AS e(f, n) WHERE e.f->>'key' <> 'device_type'), '[]')
FROM std WHERE k.id = std.class_id;
