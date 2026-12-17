-- L21 : changements (standard, normal, urgent), CAB, modèles, fenêtres de gel.

CREATE TABLE change_templates (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name             text NOT NULL UNIQUE,
    description      text NOT NULL DEFAULT '',
    impl_plan        text NOT NULL DEFAULT '',
    backout_plan     text NOT NULL DEFAULT '',
    test_plan        text NOT NULL DEFAULT '',
    risk             text NOT NULL DEFAULT 'low',
    duration_minutes int NOT NULL DEFAULT 60,
    category         text NOT NULL DEFAULT '',
    enabled          boolean NOT NULL DEFAULT true,
    created_at       timestamptz NOT NULL DEFAULT now()
);
INSERT INTO change_templates(name, description, impl_plan, backout_plan, test_plan, risk, duration_minutes, category) VALUES
('Patchs mensuels', 'Déploiement des mises à jour approuvées par la politique de mise à jour (anneaux).',
 'Installation par Régie dans les fenêtres de maintenance des groupes de l''anneau.',
 'Désinstallation de la mise à jour fautive (wusa /uninstall, apt) puis refus de la mise à jour dans Régie.',
 'Contrôle du taux de réussite de l''anneau et des alertes de supervision le lendemain.', 'low', 240, 'Mises à jour'),
('Redémarrage planifié d''un serveur', 'Redémarrage hors heures ouvrées.', 'Redémarrer depuis Régie ou la console de virtualisation.',
 'Aucun (redémarrage).', 'Services critiques démarrés, supervision au vert.', 'low', 30, 'Exploitation');

CREATE TABLE change_freezes (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name       text NOT NULL,
    starts_at  timestamptz NOT NULL,
    ends_at    timestamptz NOT NULL,
    reason     text NOT NULL DEFAULT '',
    created_by text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (ends_at > starts_at)
);

INSERT INTO roles(name, label, permissions) VALUES
 ('cab_approver', 'Approbateur CAB', ARRAY['changes.approve','tickets.read','cmdb.read'])
ON CONFLICT (name) DO NOTHING;
