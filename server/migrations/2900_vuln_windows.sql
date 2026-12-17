-- 1.5 : CVE Windows (MSRC) et logiciels tiers (NVD), vue unifiée des CVE par machine.

-- Documents CVRF mensuels de Microsoft déjà lus.
CREATE TABLE vuln_msrc_docs (
    id              text PRIMARY KEY,          -- ex. 2026-Nov
    current_release text NOT NULL DEFAULT '',
    kbs             int NOT NULL DEFAULT 0,
    fetched_at      timestamptz NOT NULL DEFAULT now()
);

-- KB Windows → CVE corrigées (d'après MSRC).
CREATE TABLE vuln_kb_cves (
    kb     text NOT NULL,                      -- numéro sans « KB »
    cve    text NOT NULL,
    doc_id text NOT NULL,
    PRIMARY KEY (kb, cve)
);
CREATE INDEX vuln_kb_cves_cve_idx ON vuln_kb_cves(cve);

-- Produits CPE suivis sur NVD (vendor:product) et dernière synchronisation.
CREATE TABLE vuln_nvd_products (
    cpe        text PRIMARY KEY,
    synced_at  timestamptz,
    cves       int NOT NULL DEFAULT 0,
    last_error text NOT NULL DEFAULT ''
);

-- Critères de version vulnérables d'un produit pour une CVE (configurations NVD).
CREATE TABLE vuln_nvd_matches (
    cpe        text NOT NULL,
    cve        text NOT NULL,
    version    text NOT NULL DEFAULT '*',      -- version exacte, ou * pour une plage
    start_incl text NOT NULL DEFAULT '',
    start_excl text NOT NULL DEFAULT '',
    end_incl   text NOT NULL DEFAULT '',
    end_excl   text NOT NULL DEFAULT ''
);
CREATE INDEX vuln_nvd_matches_idx ON vuln_nvd_matches(cpe, cve);

-- CVE probables des logiciels tiers d'une machine (calculées par le serveur).
CREATE TABLE vuln_machine_nvd (
    machine_id uuid NOT NULL REFERENCES machines(id) ON DELETE CASCADE,
    cve        text NOT NULL,
    cpe        text NOT NULL,
    software   text NOT NULL,
    version    text NOT NULL,
    fix_id     text NOT NULL DEFAULT '',       -- winget:<Id> si la mise à jour est proposée sur la machine
    fix_label  text NOT NULL DEFAULT '',
    PRIMARY KEY (machine_id, cve, software)
);
CREATE INDEX vuln_machine_nvd_cve_idx ON vuln_machine_nvd(cve);

-- Vue unifiée : une ligne par machine, CVE et produit touché.
-- fix_id : pkg:<paquet source> | kb:<numéro> | winget:<Id> | '' (pas de correctif).
CREATE VIEW vuln_machine_cves AS
SELECT p.machine_id, mt.cve, 'osv'::text AS source, p.name AS product, p.version,
       CASE WHEN mt.fixed <> '' THEN 'pkg:' || p.name ELSE '' END AS fix_id,
       CASE WHEN mt.fixed <> '' THEN p.name || ' ' || mt.fixed ELSE '' END AS fix_label,
       mt.fixed, false AS probable
  FROM vuln_machine_pkgs p
  JOIN vuln_matches mt ON mt.ecosystem = p.ecosystem AND mt.name = p.name AND mt.version = p.version
UNION ALL
SELECT pm.machine_id, k.cve, 'msrc', pm.title, '', 'kb:' || k.kb, 'KB' || k.kb, 'KB' || k.kb, false
  FROM patches_missing pm
  JOIN vuln_kb_cves k ON k.kb = regexp_replace(pm.kb, '^[Kk][Bb]', '')
 WHERE pm.kb <> ''
UNION ALL
SELECT n.machine_id, n.cve, 'nvd', n.software, n.version, n.fix_id, n.fix_label, n.fix_label, true
  FROM vuln_machine_nvd n;
