-- L10 : catalogue d'applications et déploiements.
CREATE TABLE packages (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    file_name   text NOT NULL,
    size_bytes  bigint NOT NULL,
    sha256      text NOT NULL,
    storage_path text NOT NULL,
    uploaded_by text NOT NULL DEFAULT '',
    uploaded_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE apps (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name           text NOT NULL,
    version        text NOT NULL DEFAULT '',
    publisher      text NOT NULL DEFAULT '',
    os             text NOT NULL,          -- windows | linux | darwin
    package_id     uuid REFERENCES packages(id) ON DELETE SET NULL,
    installer_type text NOT NULL,          -- msi | exe | pkg | deb | rpm | sh | zip
    install_args   text NOT NULL DEFAULT '',
    uninstall_cmd  text NOT NULL DEFAULT '',
    detection      jsonb NOT NULL DEFAULT '{}',
    success_codes  int[] NOT NULL DEFAULT '{0,3010}',
    notes          text NOT NULL DEFAULT '',
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (name, version, os)
);

-- État par machine : dernier résultat connu (déploiement ou détection).
CREATE TABLE app_status (
    app_id      uuid NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    machine_id  uuid NOT NULL REFERENCES machines(id) ON DELETE CASCADE,
    state       text NOT NULL,   -- installed | not_installed | failed | pending
    detail      text NOT NULL DEFAULT '',
    job_id      uuid,
    updated_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (app_id, machine_id)
);

-- Affectations « doit être installé » (conformité).
CREATE TABLE app_assignments (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    app_id     uuid NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    targets    jsonb NOT NULL,
    intent     text NOT NULL DEFAULT 'install', -- install | uninstall
    created_by text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);
