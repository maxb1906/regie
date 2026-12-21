# Régie

Console auto-hébergée d'administration de parc (RMM) pour une organisation jusqu'à ~500 machines Windows, Linux et macOS : inventaire, scripts et planification, terminal et explorateur de fichiers à distance, déploiement de logiciels, configurations et politiques, mots de passe administrateur locaux (LAPS), prise en main RustDesk, supervision et alertes, patchs, découverte réseau et SNMP, comptes locaux ou Active Directory, journal d'audit infalsifiable.

Depuis la **1.1** : CMDB (éléments de configuration, relations, impact, contacts, licences et contrats), support ITIL (incidents, demandes, délais de service, changements et CAB), portail utilisateur avec catalogue de demandes (`/portal`), topologie du réseau (collecte SNMP, vues physique, logique et services éditables), politique de mise à jour par anneaux (applications tierces winget/Homebrew, firmware) adossée aux changements.

Depuis la **1.2** : détection des nouvelles versions publiées sur GitHub et mise à jour du serveur depuis la console, archives signées par l'éditeur.

Depuis la **1.3** : installation sur Proxmox VE en une commande (conteneur LXC Debian 13 dimensionné et vérifié, voir [docs/installation.md](docs/installation.md)) ; dépôt public, mises à jour depuis la console sans jeton.

Depuis la **1.6** : ticketing entièrement paramétrable (types, workflows, approbations, priorités, SLA, files, champs, règles), avec brouillons, versions, simulateur et export.

Depuis la **1.7** : studio de topologie : baies, plan de travail, façades, ports et câbles dessinés avec l'état réel du parc, rangement et câblage à la souris (la position en baie est écrite dans la CMDB), et simulation « Et si ça tombe ? » des coupures et de l'autonomie des onduleurs.

Depuis la **1.5** : base de connaissances et erreurs connues, annonces au portail, rapports PDF planifiés ; CVE Windows (MSRC) et des logiciels tiers (NVD) priorisées par KEV et EPSS, regroupées par correctif, avec exceptions à échéance ; séquestre des clés BitLocker / FileVault ; sondes ping, TCP, HTTP, TLS et SNMP avec dépendances, maintenance et remédiation automatique ; API publique (OpenAPI, jetons à portées) et webhooks ; assistant IA facultatif ; winget dans la session de l'utilisateur ; Wake-on-LAN et alimentation ; pilotes et BIOS Dell, HP, Lenovo ; tickets en Kanban ; tableau de bord en widgets.

- **Installer** : [docs/installation.md](docs/installation.md)
- **Exploiter** (sauvegarde, sécurité, dépannage) : [docs/exploitation.md](docs/exploitation.md)
- **Développer** : [CLAUDE.md](CLAUDE.md), [web/README.md](web/README.md), [docs/adr/](docs/adr/)
- **État des lots** : [docs/CHANGELOG-lots.md](docs/CHANGELOG-lots.md)

## Architecture

```
navigateur ──HTTPS──▶ nginx ──▶ regie-server :8080 (API + console embarquée) ──▶ PostgreSQL
postes     ──mTLS WebSocket──▶ regie-server :8443 (passerelle agents)
postes     ──────────────────▶ hbbs/hbbr (RustDesk, prise en main)
```

| Dossier | Contenu |
|---|---|
| `proto/` | protocole agent ↔ serveur (types partagés) |
| `server/` | serveur Go : `internal/{core,auth,rbac,audit,pki,agentgw,jobs}` + `internal/features/*`, migrations SQL |
| `agent/` | agent Go multiplateforme : `internal/core`, `internal/modules/*`, `internal/platform` |
| `web/` | console React + Vite et portail utilisateur (`portal.html`), embarqués dans le binaire serveur |
| `tools/` | `genfeatures` (registre des fonctionnalités), `agentsim` (simulateur de charge) |
| `tests/e2e/` | scénario bout en bout et balayage des droits (Node, sans dépendance) |
| `installer/`, `scripts/`, `deploy/` | installation Linux et Proxmox VE (`installer/proxmox`), construction des archives, environnement de dev |

## Démarrer en développement

Prérequis : Go 1.27+, Node 22+, PostgreSQL 15+ (ou `docker compose -f deploy/dev/docker-compose.yml up -d`).

```sh
createuser regie -P   # mot de passe « regie » en dev uniquement
createdb -O regie regie
cd web && npm install && npm run build && cd ..
go run ./server/cmd/regie-server -config deploy/dev/regie.dev.yaml create-admin --username admin
go run ./server/cmd/regie-server -config deploy/dev/regie.dev.yaml serve
```

Console sur http://localhost:8080. Pour un agent local : créer un jeton dans **Installer l'agent**, puis
`go run ./agent/cmd/regie-agent enroll --server https://localhost:8443 --token <jeton> --dir .devdata/agent` et `… run --dir .devdata/agent`.

Construire les archives d'installation : `scripts/release.sh 1.2.0` (ou `make release`). Publier une version (archives, `SHA256SUMS` signé, étiquette, version GitHub) : `scripts/publish.sh 1.2.0` ; la clé privée de l'éditeur reste hors du dépôt (`~/.regie/release.key`, à conserver dans le gestionnaire de mots de passe) et la clé publique est dans `server/internal/selfupdate/publisher.go`. Les serveurs installés proposent la nouvelle version dans **Mise à jour de Régie**.

Essais de bout en bout contre une instance de test vide (ils créent des données) :

```sh
REGIE_URL=http://localhost:8080 REGIE_ADMIN_PASSWORD=… node tests/e2e/v11.mjs        # scénario CMDB → support → portail
REGIE_URL=http://localhost:8080 REGIE_ADMIN_PASSWORD=… node tests/e2e/rbac-sweep.mjs # droits sur toutes les routes
```

Installeur Proxmox (nœud simulé, aucune machine requise) : `bash tests/proxmox/regie-lxc.test.sh`.
