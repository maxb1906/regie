-- 1.6.4 : jusqu'à la 1.5.0, la découverte marquait « automatique » le type des
-- CI qu'elle créait. Plus rien ne l'alimente depuis la 1.5.1, mais la marque
-- interdisait encore de changer la classe de ces fiches.
UPDATE cis SET sources = sources - 'attrs.device_type' WHERE sources->>'attrs.device_type' LIKE 'auto:%';
