-- L25 : patchs ↔ changements. Chaque vague de déploiement est rattachée à un
-- changement ; les approbations ne sont écrites qu'une fois le changement approuvé.

CREATE TABLE update_waves (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    kind        text NOT NULL DEFAULT 'ring',    -- ring | manual
    ring_id     uuid REFERENCES update_rings(id) ON DELETE SET NULL,
    ring_name   text NOT NULL DEFAULT '',
    group_ids   uuid[] NOT NULL DEFAULT '{}',
    patch_ids   text[] NOT NULL,
    change_id   uuid REFERENCES tickets(id) ON DELETE SET NULL,
    state       text NOT NULL DEFAULT 'awaiting_change', -- awaiting_change | approved | done | rejected | cancelled
    reboot      text NOT NULL DEFAULT 'if_required',
    deadline_at timestamptz,
    forced_at   timestamptz,
    created_by  text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    approved_at timestamptz,
    finished_at timestamptz
);
CREATE INDEX update_waves_state_idx ON update_waves(state);
CREATE INDEX update_waves_patches_idx ON update_waves USING gin(patch_ids);

CREATE TABLE update_wave_results (
    wave_id     uuid NOT NULL REFERENCES update_waves(id) ON DELETE CASCADE,
    machine_id  uuid NOT NULL REFERENCES machines(id) ON DELETE CASCADE,
    patch_id    text NOT NULL,
    status      text NOT NULL,     -- installed | failed
    job_id      uuid,
    incident_id uuid REFERENCES tickets(id) ON DELETE SET NULL,
    ts          timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (wave_id, machine_id, patch_id)
);

UPDATE roles SET permissions = permissions || ARRAY['updatepolicy.read']
 WHERE name IN ('technician','readonly') AND NOT ('updatepolicy.read' = ANY(permissions));
