-- L8 : sessions de terminal (journal de session sur disque, référence ici).
CREATE TABLE terminal_sessions (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    machine_id  uuid NOT NULL REFERENCES machines(id) ON DELETE CASCADE,
    user_id     uuid,
    username    text NOT NULL,
    started_at  timestamptz NOT NULL DEFAULT now(),
    ended_at    timestamptz,
    bytes_in    bigint NOT NULL DEFAULT 0,
    bytes_out   bigint NOT NULL DEFAULT 0,
    transcript  text NOT NULL DEFAULT ''   -- chemin du fichier de transcription
);
