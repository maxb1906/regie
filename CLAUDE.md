# Régie — consignes pour travailler dans ce dépôt

Console RMM auto-hébergée. Cadrage d'origine : coffre Obsidian, `VPS Oracle/Dev/Régie/Structure projet.md` et `Découpage dev.md`. État des lots : `docs/CHANGELOG-lots.md`.

## Construire et vérifier

Sous Windows (Git Bash), ajouter au PATH : `/c/Program Files/Go/bin`, `/c/Program Files/nodejs`, `/c/Program Files/PostgreSQL/17/bin`. `make` n'est pas installé : lancer les commandes du `Makefile` à la main.

```sh
cd web && npx tsc -p tsconfig.json --noEmit && npx vite build     # console → server/internal/webui/dist
cd server && go vet ./... && go test ./... && go build -o ../bin/regie-server.exe ./cmd/regie-server
cd agent && for os in windows linux darwin; do GOOS=$os go vet ./...; done
./bin/regie-server.exe -config deploy/dev/regie.dev.yaml serve    # http://localhost:8080
```

La console est embarquée par `go:embed` : reconstruire le serveur après chaque `vite build`.

## Règles

- **Ajouter une fonctionnalité sans toucher aux autres** (ADR 0003) :
  - serveur : `server/internal/features/<nom>/`, `deps.Add(...)` dans `init()`, puis `go run ./tools/genfeatures` ;
  - agent : `agent/internal/modules/<nom>/`, `modules.Register(...)` dans `init()`, import dans `agent/internal/modules/all` ;
  - console : `web/src/features/<nom>/index.tsx` avec `defineFeature(...)` (voir `web/README.md`) ;
  - protocole : nouveau fichier `proto/<nom>.go`, jamais de changement incompatible des types existants ;
  - migrations : `server/migrations/NNNN_<nom>.sql` dans la plage du lot, jamais modifier une migration publiée.
- **Toute route** passe par `rbac.Require(perm)` et, si elle vise des machines, par le contrôle de périmètre de groupe (`rbac.CheckMachine`, `Principal.Scope`). Toute action qui modifie un poste ou lit un secret appelle `Audit.Record`.
- **Secrets** : chiffrés en base par `core.Secrets` (clé `master.key`), jamais renvoyés en clair par l'API (sauf LAPS, consultation auditée). Jamais de secret dans les journaux ni dans le dépôt.
- API : JSON, erreurs `{error:{code,message}}` via `core.Fail`, `core.Decode` refuse les champs inconnus, listes paginées `Paged`.
- Textes de l'interface en français, phrases courtes, casse de phrase, pas de majuscules intégrales.
- Go : `gofmt`. Ne jamais écrire `﻿` littéral dans une chaîne Go (utiliser `"\xEF\xBB\xBF"`).

## Tester sans parc

`tools/agentsim` enrôle et connecte N agents simulés (`-n 500`) qui répondent « succès » à tout job. Utiliser un jeton lié à un groupe dédié, puis supprimer ces machines.
