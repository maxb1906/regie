-- L6 : inventaire.
CREATE TABLE inventory (
    machine_id  uuid PRIMARY KEY REFERENCES machines(id) ON DELETE CASCADE,
    data        jsonb NOT NULL,
    hash        text NOT NULL DEFAULT '',
    updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE inventory_software (
    machine_id uuid NOT NULL REFERENCES machines(id) ON DELETE CASCADE,
    name       text NOT NULL,
    version    text NOT NULL DEFAULT '',
    publisher  text NOT NULL DEFAULT '',
    PRIMARY KEY (machine_id, name, version)
);
CREATE INDEX inventory_software_name_idx ON inventory_software(lower(name));

CREATE TABLE inventory_changes (
    id         bigserial PRIMARY KEY,
    machine_id uuid NOT NULL REFERENCES machines(id) ON DELETE CASCADE,
    ts         timestamptz NOT NULL DEFAULT now(),
    category   text NOT NULL,  -- software, hardware, os, disk, network, security
    change     text NOT NULL,  -- added, removed, modified
    item       text NOT NULL,
    old_value  text NOT NULL DEFAULT '',
    new_value  text NOT NULL DEFAULT ''
);
CREATE INDEX inventory_changes_machine_idx ON inventory_changes(machine_id, ts DESC);
