-- L12 : prise de main RustDesk.
CREATE TABLE remote_clients (
    machine_id   uuid PRIMARY KEY REFERENCES machines(id) ON DELETE CASCADE,
    rustdesk_id  text NOT NULL DEFAULT '',
    password_enc bytea,
    configured_at timestamptz,
    updated_at   timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE remote_sessions (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    machine_id  uuid NOT NULL REFERENCES machines(id) ON DELETE CASCADE,
    user_id     uuid,
    username    text NOT NULL,
    reason      text NOT NULL DEFAULT '',
    consent     boolean NOT NULL DEFAULT false,
    started_at  timestamptz NOT NULL DEFAULT now()
);
