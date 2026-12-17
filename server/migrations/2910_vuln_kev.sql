-- 1.5 : priorisation (catalogue CISA KEV, scores EPSS de FIRST) et exceptions à échéance.
CREATE TABLE vuln_kev (
    cve        text PRIMARY KEY,
    name       text NOT NULL DEFAULT '',
    date_added date,
    due_date   date,
    ransomware boolean NOT NULL DEFAULT false
);

CREATE TABLE vuln_epss (
    cve        text PRIMARY KEY,
    epss       real NOT NULL,
    percentile real NOT NULL
);

CREATE TABLE vuln_exceptions (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    kind       text NOT NULL CHECK (kind IN ('cve','fix')),
    value      text NOT NULL,                  -- CVE-… ou identifiant de correctif (pkg:…, kb:…, winget:…)
    group_id   uuid REFERENCES groups(id) ON DELETE CASCADE,
    reason     text NOT NULL,
    expires_at timestamptz NOT NULL,
    created_by text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX vuln_exceptions_value_idx ON vuln_exceptions(kind, value);
