-- 1.4.1 : préférences d'affichage propres à chaque utilisateur (ex. colonnes de la liste des machines).
CREATE TABLE user_prefs (
    user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    key        text NOT NULL,
    value      jsonb NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, key)
);
