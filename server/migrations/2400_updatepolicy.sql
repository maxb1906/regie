-- L24 : politique de mise à jour. Anneaux de déploiement, applications tierces
-- suivies (winget, Homebrew, Chocolatey), référentiel de versions de firmware.

CREATE TABLE update_rings (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name             text NOT NULL UNIQUE,
    position         int NOT NULL DEFAULT 0,
    group_ids        uuid[] NOT NULL DEFAULT '{}',
    delay_days       int NOT NULL DEFAULT 0,                    -- délai après la première détection
    auto_categories  text[] NOT NULL DEFAULT '{security,critical}',
    deadline_days    int NOT NULL DEFAULT 7,                    -- installation forcée après approbation
    reboot           text NOT NULL DEFAULT 'if_required',       -- never | if_required | always
    window_id        uuid REFERENCES maintenance_windows(id) ON DELETE SET NULL,
    min_success_pct  int NOT NULL DEFAULT 90,                   -- seuil de l'anneau précédent
    require_cab      boolean NOT NULL DEFAULT false,            -- changement normal soumis au CAB
    enabled          boolean NOT NULL DEFAULT true,
    created_at       timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE update_apps (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    manager        text NOT NULL,       -- winget | brew | choco
    package_id     text NOT NULL,
    name           text NOT NULL DEFAULT '',
    pinned_version text NOT NULL DEFAULT '',  -- non vide : la mise à jour automatique est bloquée
    enabled        boolean NOT NULL DEFAULT true,
    created_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (manager, package_id)
);

CREATE TABLE firmware_targets (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    manufacturer   text NOT NULL DEFAULT '',   -- motif (* accepté)
    model          text NOT NULL,              -- motif (* accepté)
    kind           text NOT NULL DEFAULT 'firmware', -- bios | firmware
    target_version text NOT NULL,
    notes          text NOT NULL DEFAULT '',
    created_at     timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE firmware_notices (
    ci_id       uuid NOT NULL REFERENCES cis(id) ON DELETE CASCADE,
    target_id   uuid NOT NULL REFERENCES firmware_targets(id) ON DELETE CASCADE,
    version     text NOT NULL,
    notified_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (ci_id, target_id, version)
);
