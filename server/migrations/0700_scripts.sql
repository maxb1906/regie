-- L7 : bibliothèque de scripts et planification côté serveur.
CREATE TABLE scripts (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name        text NOT NULL UNIQUE,
    description text NOT NULL DEFAULT '',
    language    text NOT NULL,            -- powershell | bash | zsh | sh | cmd
    content     text NOT NULL,
    params      jsonb NOT NULL DEFAULT '[]', -- [{name,label,type,required,default,options}]
    context     text NOT NULL DEFAULT 'system',
    timeout_seconds int NOT NULL DEFAULT 600,
    os_filter   text[] NOT NULL DEFAULT '{}',
    created_by  text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE schedules (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name        text NOT NULL,
    script_id   uuid NOT NULL REFERENCES scripts(id) ON DELETE CASCADE,
    params      jsonb NOT NULL DEFAULT '{}',
    targets     jsonb NOT NULL,            -- {machine_ids, group_ids, site_ids}
    kind        text NOT NULL,             -- cron | once
    cron        text NOT NULL DEFAULT '',
    run_at      timestamptz,
    enabled     boolean NOT NULL DEFAULT true,
    last_run    timestamptz,
    last_job_id uuid,
    created_by  text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now()
);
