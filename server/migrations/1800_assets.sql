-- L18 : actifs, licences, contrats, garanties, fournisseurs.
INSERT INTO cmdb_classes(id, label, family, builtin, position, fields) VALUES
('license', 'Licence', 'contrat', true, 65, '[
  {"key":"software_match","label":"Logiciel détecté (motif, * accepté)","type":"text","builtin":true,"required":true},
  {"key":"seats","label":"Droits achetés","type":"number","builtin":true,"required":true},
  {"key":"license_type","label":"Type","type":"select","options":["par poste","par utilisateur","site","abonnement","OEM"],"builtin":true},
  {"key":"reference","label":"Référence de commande","type":"text","builtin":true},
  {"key":"start_date","label":"Début","type":"date","builtin":true},
  {"key":"end_date","label":"Expiration","type":"date","builtin":true},
  {"key":"cost","label":"Coût annuel (€)","type":"number","builtin":true}]'),
('contract', 'Contrat', 'contrat', true, 70, '[
  {"key":"contract_type","label":"Type","type":"select","options":["maintenance","garantie","support","location","abonnement","assurance"],"builtin":true,"required":true},
  {"key":"reference","label":"Référence","type":"text","builtin":true},
  {"key":"start_date","label":"Début","type":"date","builtin":true},
  {"key":"end_date","label":"Fin","type":"date","builtin":true,"required":true},
  {"key":"notice_days","label":"Préavis (jours)","type":"number","builtin":true},
  {"key":"renewal","label":"Renouvellement","type":"select","options":["tacite","manuel"],"builtin":true},
  {"key":"cost","label":"Coût annuel (€)","type":"number","builtin":true}]'),
('supplier', 'Fournisseur', 'tiers', true, 75, '[
  {"key":"phone","label":"Téléphone","type":"text","builtin":true},
  {"key":"email","label":"E-mail","type":"text","builtin":true},
  {"key":"support_phone","label":"Numéro du support","type":"text","builtin":true},
  {"key":"support_email","label":"E-mail du support","type":"text","builtin":true},
  {"key":"customer_number","label":"Numéro client","type":"text","builtin":true},
  {"key":"website","label":"Site web","type":"url","builtin":true}]');

-- Alertes d'expiration déjà envoyées (une par CI, échéance et palier).
CREATE TABLE ci_expiry_notices (
    ci_id       uuid NOT NULL REFERENCES cis(id) ON DELETE CASCADE,
    end_date    date NOT NULL,
    threshold   int NOT NULL,     -- jours avant échéance (60, 30, 7, 0)
    notified_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (ci_id, end_date, threshold)
);
