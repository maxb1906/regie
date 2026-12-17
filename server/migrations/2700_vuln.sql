-- 1.4.1 : CVE des paquets Linux d'après la base OSV (osv.dev).

-- Paquets source de chaque machine (tirés de l'inventaire), dans l'écosystème OSV.
CREATE TABLE vuln_machine_pkgs (
    machine_id uuid NOT NULL REFERENCES machines(id) ON DELETE CASCADE,
    ecosystem  text NOT NULL,
    name       text NOT NULL,
    version    text NOT NULL,
    PRIMARY KEY (machine_id, ecosystem, name, version)
);
CREATE INDEX vuln_machine_pkgs_pkg_idx ON vuln_machine_pkgs(ecosystem, name, version);

-- Inventaire déjà pris en compte pour chaque machine.
CREATE TABLE vuln_machine_state (
    machine_id   uuid PRIMARY KEY REFERENCES machines(id) ON DELETE CASCADE,
    inventory_at timestamptz NOT NULL
);

-- Dernière interrogation d'OSV pour un paquet.
CREATE TABLE vuln_pkg_checks (
    ecosystem  text NOT NULL,
    name       text NOT NULL,
    version    text NOT NULL,
    checked_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (ecosystem, name, version)
);

-- CVE touchant un paquet ; fixed = version corrective ('' : pas encore de correctif).
CREATE TABLE vuln_matches (
    ecosystem text NOT NULL,
    name      text NOT NULL,
    version   text NOT NULL,
    cve       text NOT NULL,
    osv_id    text NOT NULL,
    fixed     text NOT NULL DEFAULT '',
    PRIMARY KEY (ecosystem, name, version, cve)
);
CREATE INDEX vuln_matches_cve_idx ON vuln_matches(cve);

-- Fiches OSV en cache (rechargées quand « modified » change).
CREATE TABLE vuln_osv (
    id         text PRIMARY KEY,
    modified   text NOT NULL DEFAULT '',
    data       jsonb NOT NULL,
    fetched_at timestamptz NOT NULL DEFAULT now()
);

-- Description et gravité de chaque CVE.
CREATE TABLE vuln_cves (
    cve        text PRIMARY KEY,
    summary    text NOT NULL DEFAULT '',
    score      real,
    severity   text NOT NULL DEFAULT '', -- critical | high | medium | low | ''
    updated_at timestamptz NOT NULL DEFAULT now()
);
