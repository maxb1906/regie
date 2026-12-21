-- 1.7 : studio de topologie.
CREATE TABLE studio_items (
    ci_id       uuid PRIMARY KEY REFERENCES cis(id) ON DELETE CASCADE,
    bench_x     int,               -- position sur le plan de travail (mm) ; NULL : pas sur le plan
    face        jsonb,             -- façade choisie à la main ; NULL : déduite
    power_w     int,               -- consommation déclarée
    capacity_w  int,               -- puissance maximale (onduleur, multiprise)
    battery_wh  int,               -- énergie utile de la batterie (onduleur)
    updated_by  text NOT NULL DEFAULT '',
    updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE studio_power_links (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    source_ci   uuid NOT NULL REFERENCES cis(id) ON DELETE CASCADE,  -- onduleur, multiprise
    source_port text NOT NULL,
    target_ci   uuid NOT NULL REFERENCES cis(id) ON DELETE CASCADE,  -- appareil alimenté
    target_port text NOT NULL DEFAULT 'alim1',
    created_by  text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    CHECK (source_ci <> target_ci)
);
CREATE UNIQUE INDEX studio_power_source_idx ON studio_power_links(source_ci, source_port);
CREATE UNIQUE INDEX studio_power_target_idx ON studio_power_links(target_ci, target_port);
