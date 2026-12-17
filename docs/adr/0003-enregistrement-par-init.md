# ADR 0003 — Fonctionnalités enregistrées sans fichier central

## Contexte

Le découpage prévoit des lots développés en parallèle. Un fichier central (routeur, menu, liste de modules) deviendrait un point de conflit permanent.

## Décision

- **Serveur** : chaque fonctionnalité appelle `deps.Add(deps.Feature{...})` dans un `init()` (routes authentifiées, routes publiques, routes agent, tâches de fond, ordre). `tools/genfeatures` (`make gen`) régénère `internal/features/all/all.go`, qui importe tous les paquets.
- **Agent** : chaque module appelle `modules.Register(nom, handler)` et éventuellement `modules.RegisterTask` dans un `init()`.
- **Console** : chaque dossier `web/src/features/<nom>/index.tsx` exporte `defineFeature(...)` ; `import.meta.glob` les découvre (voir `web/README.md`).
- **Migrations** : une plage de numéros par lot (`0300` PKI, `0600` inventaire, `1500` LDAP… ; le socle, l’authentification et l’audit sont dans `0001`), appliquées dans l'ordre sous verrou consultatif PostgreSQL.

## Conséquences

Ajouter une fonctionnalité ne modifie aucun fichier existant (hors `all.go` régénéré). L'ordre d'initialisation est explicite (`Order`) plutôt que dépendant de l'ordre des imports.
