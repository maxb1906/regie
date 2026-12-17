-- L14 : patchs.
CREATE TABLE patch_state (
    machine_id     uuid PRIMARY KEY REFERENCES machines(id) ON DELETE CASCADE,
    source         text NOT NULL DEFAULT '',
    pending_reboot boolean NOT NULL DEFAULT false,
    scanned_at     timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE patches_missing (
    machine_id  uuid NOT NULL REFERENCES machines(id) ON DELETE CASCADE,
    patch_id    text NOT NULL,
    title       text NOT NULL,
    kb          text NOT NULL DEFAULT '',
    category    text NOT NULL DEFAULT 'other',
    severity    text NOT NULL DEFAULT '',
    reboot      boolean NOT NULL DEFAULT false,
    first_seen  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (machine_id, patch_id)
);

-- Approbation : par mise à jour (patch_id) ou par catégorie, éventuellement limitée à un groupe.
CREATE TABLE patch_approvals (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    scope       text NOT NULL,      -- patch | category
    value       text NOT NULL,      -- patch_id ou catégorie
    group_id    uuid REFERENCES groups(id) ON DELETE CASCADE,
    decision    text NOT NULL DEFAULT 'approved', -- approved | declined
    created_by  text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX patch_approvals_uniq ON patch_approvals(scope, value, coalesce(group_id, '00000000-0000-0000-0000-000000000000'::uuid));

CREATE TABLE maintenance_windows (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name         text NOT NULL,
    targets      jsonb NOT NULL DEFAULT '{}',
    days         int[] NOT NULL DEFAULT '{1,2,3,4,5,6,0}',  -- 0 = dimanche
    start_time   text NOT NULL DEFAULT '22:00',            -- HH:MM heure locale serveur
    duration_minutes int NOT NULL DEFAULT 180,
    reboot       text NOT NULL DEFAULT 'if_required',      -- never | if_required | always
    enabled      boolean NOT NULL DEFAULT true,
    last_run     timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now()
);
