-- L17 : CMDB socle. Classes de CI, CI, relations typées, source par champ,
-- contacts (utilisateurs du client), historique et doublons à traiter.

CREATE TABLE cmdb_classes (
    id        text PRIMARY KEY,
    label     text NOT NULL,
    family    text NOT NULL,              -- materiel | logiciel | contrat | service | emplacement | tiers
    builtin   boolean NOT NULL DEFAULT false,
    fields    jsonb NOT NULL DEFAULT '[]', -- [{key,label,type,options,required,builtin}]
    position  int NOT NULL DEFAULT 100
);

INSERT INTO cmdb_classes(id, label, family, builtin, position, fields) VALUES
('workstation', 'Poste de travail', 'materiel', true, 10, '[
  {"key":"cpu","label":"Processeur","type":"text","builtin":true},
  {"key":"memory_gb","label":"Mémoire (Go)","type":"number","builtin":true},
  {"key":"os","label":"Système","type":"text","builtin":true},
  {"key":"bios","label":"BIOS / UEFI","type":"text","builtin":true},
  {"key":"purchase_date","label":"Date d''achat","type":"date","builtin":true},
  {"key":"warranty_end","label":"Fin de garantie","type":"date","builtin":true}]'),
('server', 'Serveur', 'materiel', true, 20, '[
  {"key":"cpu","label":"Processeur","type":"text","builtin":true},
  {"key":"memory_gb","label":"Mémoire (Go)","type":"number","builtin":true},
  {"key":"os","label":"Système","type":"text","builtin":true},
  {"key":"bios","label":"BIOS / UEFI","type":"text","builtin":true},
  {"key":"virtual","label":"Machine virtuelle","type":"bool","builtin":true},
  {"key":"purchase_date","label":"Date d''achat","type":"date","builtin":true},
  {"key":"warranty_end","label":"Fin de garantie","type":"date","builtin":true}]'),
('network', 'Équipement réseau', 'materiel', true, 30, '[
  {"key":"device_type","label":"Type","type":"select","options":["switch","routeur","pare-feu","borne Wi-Fi","box opérateur","lien WAN","autre"],"builtin":true},
  {"key":"managed","label":"Administrable (SNMP)","type":"bool","builtin":true},
  {"key":"firmware","label":"Firmware","type":"text","builtin":true},
  {"key":"ports","label":"Nombre de ports","type":"number","builtin":true},
  {"key":"purchase_date","label":"Date d''achat","type":"date","builtin":true},
  {"key":"warranty_end","label":"Fin de garantie","type":"date","builtin":true}]'),
('peripheral', 'Périphérique', 'materiel', true, 40, '[
  {"key":"device_type","label":"Type","type":"select","options":["imprimante","écran","téléphone","onduleur","NAS","scanner","autre"],"builtin":true},
  {"key":"firmware","label":"Firmware","type":"text","builtin":true},
  {"key":"purchase_date","label":"Date d''achat","type":"date","builtin":true},
  {"key":"warranty_end","label":"Fin de garantie","type":"date","builtin":true}]'),
('rack', 'Baie', 'emplacement', true, 50, '[
  {"key":"units","label":"Hauteur (U)","type":"number","builtin":true}]'),
('location', 'Emplacement', 'emplacement', true, 55, '[
  {"key":"loc_type","label":"Type","type":"select","options":["bâtiment","étage","local","armoire"],"builtin":true},
  {"key":"address","label":"Adresse","type":"text","builtin":true}]'),
('software', 'Logiciel', 'logiciel', true, 60, '[
  {"key":"publisher","label":"Éditeur","type":"text","builtin":true},
  {"key":"version","label":"Version","type":"text","builtin":true}]'),
('service', 'Service métier', 'service', true, 80, '[
  {"key":"service_owner","label":"Responsable","type":"text","builtin":true},
  {"key":"hours","label":"Plage de service","type":"text","builtin":true}]'),
('application', 'Application', 'service', true, 85, '[
  {"key":"version","label":"Version","type":"text","builtin":true},
  {"key":"url","label":"Adresse","type":"url","builtin":true}]');

CREATE TABLE contacts (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name        text NOT NULL,
    email       text NOT NULL DEFAULT '',
    phone       text NOT NULL DEFAULT '',
    department  text NOT NULL DEFAULT '',
    job_title   text NOT NULL DEFAULT '',
    username    text NOT NULL DEFAULT '',   -- identifiant de session Windows / annuaire (suggestion d'utilisateur principal)
    site_id     uuid REFERENCES sites(id) ON DELETE SET NULL,
    notes       text NOT NULL DEFAULT '',
    active      boolean NOT NULL DEFAULT true,
    anonymized_at timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX contacts_email_idx ON contacts(lower(email)) WHERE email <> '';
CREATE INDEX contacts_username_idx ON contacts(lower(username)) WHERE username <> '';
CREATE INDEX contacts_name_idx ON contacts(lower(name));

CREATE SEQUENCE ci_number_seq;

CREATE TABLE cis (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    number        bigint NOT NULL DEFAULT nextval('ci_number_seq') UNIQUE,
    class_id      text NOT NULL REFERENCES cmdb_classes(id),
    name          text NOT NULL,
    status        text NOT NULL DEFAULT 'in_service', -- ordered | stock | in_service | maintenance | retired
    to_check      boolean NOT NULL DEFAULT false,     -- disparu de l'inventaire depuis N jours
    site_id       uuid REFERENCES sites(id) ON DELETE SET NULL,
    owner_contact_id uuid REFERENCES contacts(id) ON DELETE SET NULL, -- utilisateur principal
    suggested_user text NOT NULL DEFAULT '',          -- dernier utilisateur connecté (à confirmer)
    criticality   text NOT NULL DEFAULT 'medium',     -- low | medium | high | critical
    manufacturer  text NOT NULL DEFAULT '',
    model         text NOT NULL DEFAULT '',
    serial        text NOT NULL DEFAULT '',
    asset_tag     text NOT NULL DEFAULT '',
    ip            text NOT NULL DEFAULT '',
    macs          text[] NOT NULL DEFAULT '{}',
    machine_id    uuid UNIQUE REFERENCES machines(id) ON DELETE SET NULL,
    device_id     uuid UNIQUE REFERENCES discovered_devices(id) ON DELETE SET NULL,
    machine_key   text NOT NULL DEFAULT '',           -- UUID de l'agent (clé forte)
    rack_u        int,                                -- position (U du bas) dans la baie
    rack_height   int,                                -- hauteur en U
    attrs         jsonb NOT NULL DEFAULT '{}',
    sources       jsonb NOT NULL DEFAULT '{}',        -- champ -> auto:inventaire | auto:snmp | auto:decouverte | manuel
    description   text NOT NULL DEFAULT '',
    last_auto_at  timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX cis_class_idx ON cis(class_id);
CREATE INDEX cis_name_idx ON cis(lower(name));
CREATE INDEX cis_serial_idx ON cis(lower(serial)) WHERE serial <> '';
CREATE INDEX cis_macs_idx ON cis USING gin(macs);
CREATE INDEX cis_owner_idx ON cis(owner_contact_id);

CREATE TABLE ci_relations (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    type        text NOT NULL,  -- hosts | depends_on | connected_to | installed_on | covered_by | located_in | provided_by
    source_id   uuid NOT NULL REFERENCES cis(id) ON DELETE CASCADE,
    target_id   uuid NOT NULL REFERENCES cis(id) ON DELETE CASCADE,
    source_port text NOT NULL DEFAULT '',
    target_port text NOT NULL DEFAULT '',
    note        text NOT NULL DEFAULT '',
    created_by  text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    CHECK (source_id <> target_id)
);
CREATE UNIQUE INDEX ci_relations_uniq ON ci_relations(type, source_id, target_id, source_port, target_port);
CREATE INDEX ci_relations_target_idx ON ci_relations(target_id);

-- « Utilisé par » : contacts secondaires d'un CI.
CREATE TABLE ci_contacts (
    ci_id      uuid NOT NULL REFERENCES cis(id) ON DELETE CASCADE,
    contact_id uuid NOT NULL REFERENCES contacts(id) ON DELETE CASCADE,
    PRIMARY KEY (ci_id, contact_id)
);

CREATE TABLE ci_history (
    id        bigserial PRIMARY KEY,
    ci_id     uuid NOT NULL REFERENCES cis(id) ON DELETE CASCADE,
    ts        timestamptz NOT NULL DEFAULT now(),
    username  text NOT NULL DEFAULT 'system',
    action    text NOT NULL,       -- create | update | status | relation | sync | merge
    field     text NOT NULL DEFAULT '',
    old_value text NOT NULL DEFAULT '',
    new_value text NOT NULL DEFAULT '',
    source    text NOT NULL DEFAULT 'manuel'
);
CREATE INDEX ci_history_ci_idx ON ci_history(ci_id, ts DESC);

CREATE TABLE ci_duplicates (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    ci_a       uuid NOT NULL REFERENCES cis(id) ON DELETE CASCADE,
    ci_b       uuid NOT NULL REFERENCES cis(id) ON DELETE CASCADE,
    reason     text NOT NULL,
    state      text NOT NULL DEFAULT 'open',  -- open | ignored | merged
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (ci_a, ci_b)
);

UPDATE roles SET permissions = permissions || ARRAY['cmdb.read','cmdb.write']
 WHERE name = 'technician' AND NOT ('cmdb.read' = ANY(permissions));
UPDATE roles SET permissions = permissions || ARRAY['cmdb.read']
 WHERE name = 'readonly' AND NOT ('cmdb.read' = ANY(permissions));
