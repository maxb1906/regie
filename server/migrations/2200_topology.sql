-- L22 : collecte de topologie (SNMP LLDP/CDP/FDB/ARP/VLAN, ENTITY-MIB) et graphe de liens.

CREATE TABLE topo_devices (
    ci_id         uuid PRIMARY KEY REFERENCES cis(id) ON DELETE CASCADE,
    ip            text NOT NULL,
    credential_id uuid REFERENCES credentials(id) ON DELETE SET NULL,
    sys_name      text NOT NULL DEFAULT '',
    sys_descr     text NOT NULL DEFAULT '',
    chassis_id    text NOT NULL DEFAULT '',   -- LLDP (souvent une MAC)
    entity        jsonb NOT NULL DEFAULT '[]', -- modules : modèle, numéro de série, firmware
    enabled       boolean NOT NULL DEFAULT true,
    last_poll     timestamptz,
    last_error    text NOT NULL DEFAULT ''
);

CREATE TABLE topo_ports (
    ci_id      uuid NOT NULL REFERENCES cis(id) ON DELETE CASCADE,
    if_index   int NOT NULL,
    name       text NOT NULL DEFAULT '',
    alias      text NOT NULL DEFAULT '',
    mac        text NOT NULL DEFAULT '',
    speed_mbps bigint NOT NULL DEFAULT 0,
    oper_up    boolean NOT NULL DEFAULT false,
    pvid       int,
    is_uplink  boolean NOT NULL DEFAULT false,
    mac_count  int NOT NULL DEFAULT 0,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (ci_id, if_index)
);

CREATE TABLE topo_fdb (
    ci_id     uuid NOT NULL REFERENCES cis(id) ON DELETE CASCADE,
    mac       text NOT NULL,
    vlan      int NOT NULL DEFAULT 0,
    if_index  int NOT NULL,
    last_seen timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (ci_id, mac, vlan)
);
CREATE INDEX topo_fdb_mac_idx ON topo_fdb(mac);

CREATE TABLE topo_arp (
    ip        text NOT NULL,
    mac       text NOT NULL,
    ci_id     uuid NOT NULL REFERENCES cis(id) ON DELETE CASCADE,
    last_seen timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (ip, mac)
);

CREATE TABLE topo_vlans (
    ci_id   uuid NOT NULL REFERENCES cis(id) ON DELETE CASCADE,
    vlan_id int NOT NULL,
    name    text NOT NULL DEFAULT '',
    PRIMARY KEY (ci_id, vlan_id)
);

CREATE TABLE topo_neighbors (
    ci_id            uuid NOT NULL REFERENCES cis(id) ON DELETE CASCADE,
    if_index         int NOT NULL,
    protocol         text NOT NULL,     -- lldp | cdp
    remote_chassis   text NOT NULL DEFAULT '',
    remote_port      text NOT NULL DEFAULT '',
    remote_port_desc text NOT NULL DEFAULT '',
    remote_name      text NOT NULL DEFAULT '',
    remote_addr      text NOT NULL DEFAULT '',
    remote_ci_id     uuid REFERENCES cis(id) ON DELETE SET NULL,
    last_seen        timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (ci_id, if_index, protocol, remote_chassis, remote_port)
);

-- Graphe de liens. a_ci < b_ci (ordre canonique) pour dédupliquer.
CREATE TABLE topo_links (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    a_ci       uuid NOT NULL REFERENCES cis(id) ON DELETE CASCADE,
    a_port     text NOT NULL DEFAULT '',
    b_ci       uuid NOT NULL REFERENCES cis(id) ON DELETE CASCADE,
    b_port     text NOT NULL DEFAULT '',
    kind       text NOT NULL,                 -- lldp | cdp | fdb | manual
    manual     boolean NOT NULL DEFAULT false,
    hidden     boolean NOT NULL DEFAULT false, -- masqué par un opérateur (survit aux collectes)
    conflict   text NOT NULL DEFAULT '',       -- lien manuel contredit par la collecte
    note       text NOT NULL DEFAULT '',
    created_by text NOT NULL DEFAULT '',
    first_seen timestamptz NOT NULL DEFAULT now(),
    last_seen  timestamptz NOT NULL DEFAULT now(),
    CHECK (a_ci <> b_ci)
);
CREATE UNIQUE INDEX topo_links_uniq ON topo_links(a_ci, a_port, b_ci, b_port);
CREATE INDEX topo_links_b_idx ON topo_links(b_ci);
