-- 1.5.1 : la CMDB ne contient que le parc (machines avec agent) et les ajouts
-- manuels. Les CI créés automatiquement depuis la découverte réseau et jamais
-- touchés à la main sont supprimés ; ceux qui ont reçu une saisie, un ticket,
-- une relation, un contact, une collecte SNMP ou un lien de topologie restent.

DELETE FROM cis c
 WHERE c.machine_id IS NULL
   AND c.device_id IS NOT NULL
   AND EXISTS (SELECT 1 FROM ci_history h WHERE h.ci_id = c.id AND h.action = 'create' AND h.source = 'auto:decouverte')
   AND NOT EXISTS (SELECT 1 FROM ci_history h WHERE h.ci_id = c.id AND h.source = 'manuel')
   AND NOT EXISTS (SELECT 1 FROM jsonb_each_text(c.sources) s WHERE s.value = 'manuel')
   AND c.owner_contact_id IS NULL
   AND c.asset_tag = ''
   AND c.description = ''
   AND NOT EXISTS (SELECT 1 FROM ci_relations r WHERE r.source_id = c.id OR r.target_id = c.id)
   AND NOT EXISTS (SELECT 1 FROM ci_contacts x WHERE x.ci_id = c.id)
   AND NOT EXISTS (SELECT 1 FROM ticket_cis x WHERE x.ci_id = c.id)
   AND NOT EXISTS (SELECT 1 FROM kb_article_cis x WHERE x.ci_id = c.id)
   AND NOT EXISTS (SELECT 1 FROM announcement_cis x WHERE x.ci_id = c.id)
   AND NOT EXISTS (SELECT 1 FROM topo_devices x WHERE x.ci_id = c.id)
   AND NOT EXISTS (SELECT 1 FROM topo_links x WHERE x.a_ci = c.id OR x.b_ci = c.id);
