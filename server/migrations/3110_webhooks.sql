-- 1.5 : webhooks signés (HMAC-SHA256) sur les événements tickets et CMDB.
CREATE TABLE webhooks (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name        text NOT NULL,
    url         text NOT NULL,
    events      text[] NOT NULL,
    secret_enc  bytea NOT NULL,
    enabled     boolean NOT NULL DEFAULT true,
    created_by  text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE webhook_deliveries (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    webhook_id  uuid NOT NULL REFERENCES webhooks(id) ON DELETE CASCADE,
    event       text NOT NULL,
    status      int NOT NULL DEFAULT 0,      -- code HTTP de la dernière tentative (0 : pas de réponse)
    ok          boolean NOT NULL DEFAULT false,
    attempts    int NOT NULL DEFAULT 0,
    error       text NOT NULL DEFAULT '',
    duration_ms int NOT NULL DEFAULT 0,
    created_at  timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz
);
CREATE INDEX webhook_deliveries_idx ON webhook_deliveries(webhook_id, created_at DESC);
