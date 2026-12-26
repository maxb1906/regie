# État des lots (référence : « Découpage dev.md »)

Version 1.0 livrée le 2026-12-17. Les écarts avec les fiches sont indiqués ; les points non vérifiés sont dans la dernière section.

| Lot | Contenu livré | Écarts |
|---|---|---|
| L0 Socle | `go.work` (proto, server, agent, tools), enveloppe de protocole, modèle de jobs, schéma de base, conventions d'API (erreurs, pagination `Paged`), `slog`, ADR | Pas de génération OpenAPI → TS ni de mocks MSW : le client TS est écrit à la main (`web/src/lib/api.ts`) |
| L1 Auth, RBAC, audit | Comptes locaux argon2id, TOTP + codes de secours, sessions cookie HttpOnly + CSRF, verrouillage après échecs, rôles limités à des groupes, `rbac.Require`, audit chaîné SHA-256 avec vérification et export CSV | Escalade vérifiée par un balayage des 147 routes (voir ci-dessous) ; tests unitaires du périmètre d'audit et de la chaîne, pas de test d'intégration avec base |
| L2 Agent | Service natif (kardianos), enrôlement jeton → certificat, WebSocket mTLS, reconnexion exponentielle, heartbeat, jobs avec timeout/annulation, modules par `init()`, mise à jour signée, journal tournant | macOS et Linux compilés et vérifiés statiquement, pas exécutés |
| L3 Passerelle, PKI, jobs | AC interne, renouvellement, révocation, jetons (durée, usages, groupe), hub, file persistée avec mise en attente hors ligne, flux multiplexés, suivi en direct (SSE) | — |
| L4 Front shell | Coquille React/Vite, routage et menu par `import.meta.glob`, composants partagés, thème clair/sombre, recherche globale, liste des machines | Pas de mocks MSW : la console se teste contre un serveur de dev |
| L5 Installeur, dev, CI | `installer/install.sh` (Debian/Ubuntu/RHEL : PostgreSQL, compte système, systemd durci, TLS, nginx, hbbs/hbbr, mise à jour avec sauvegarde, désinstallation), `scripts/release.sh`, `Makefile`, CI GitHub Actions, `deploy/dev/docker-compose.yml` | Installeur non exécuté sur une VM Linux (vérifié syntaxiquement) ; pas de VM/LXC Proxmox de dev scriptée |
| L6 Inventaire | Matériel, OS, logiciels, disques, réseau, sécurité ; différentiel et historique ; recherche multicritère, export CSV | — |
| L7 Scripts | Bibliothèque PowerShell, cmd, Bash, sh, zsh, paramètres typés (`REGIE_PARAM_<NOM>`), sortie en direct, contexte système ou utilisateur connecté, planification cron/ponctuelle | Contexte « utilisateur connecté » non testé |
| L8 Terminal, fichiers | ConPTY/PTY + xterm.js, explorateur complet, envois par blocs, sessions dans l'audit | — |
| L9 Découverte | Balayage TCP/ping/ARP, NetBIOS, rapprochement, SNMP v2c/v3, identifiants chiffrés, push de l'agent par WinRM et SSH | Push par SMB non implémenté (WinRM couvre Windows) ; mDNS non implémenté |
| L10 Catalogue | Fiches, paquets SHA-256, téléchargement vérifié, installation/désinstallation, règles de détection, conformité et remédiation | — |
| L11 Configurations | Providers registre, services, imprimantes, utilisateurs/groupes locaux, fichiers, tâches planifiées, pare-feu ; politiques avec réconciliation ; LAPS chiffré et audité | Imprimante par défaut par utilisateur (Windows) non gérée |
| L12 RustDesk | Déploiement/config silencieuse du client, association ID, lancement avec motif obligatoire, consentement par groupe, audit | Testé jusqu'à la génération de l'URI ; pas de session réelle de bout en bout |
| L13 Supervision | Métriques agrégées côté agent, services, journaux, sécurité, règles avec anti-rebond, e-mail/Teams/ntfy/Home Assistant/webhook, tableau de bord « plan de feu » | — |
| L14 Patchs | Windows Update, apt/dnf, softwareupdate ; approbation par mise à jour ou catégorie ; fenêtres et redémarrage ; conformité | — |
| L15 LDAP | LDAPS, correspondance groupes → rôles, MFA conservé, test depuis la console | Non testé contre un vrai Active Directory |
| L16 Intégration | E2E manuel sur un poste Windows (connexion, inventaire, terminal, fichiers, scripts, config, patchs, métriques), charge 500 agents, documentation | Pas de suite e2e automatisée dans `tests/e2e/` |

## Vérifications faites

- `go vet` et `go test` sur tous les modules ; agent vérifié pour Windows, Linux et macOS ; `tsc` sans erreur.
- Poste Windows 11 réel : enrôlement, inventaire, terminal interactif, explorateur, script PowerShell avec sortie en direct, configuration (test/application), scan de patchs, métriques, toutes les pages de la console sans erreur.
- Charge : 500 agents simulés connectés en continu, 0 erreur ; un script envoyé au groupe de 500 machines terminé en moins de 3 s avec un statut par machine ; mémoire du serveur ≈ 125 Mo.
- Droits (147 routes de l'API) : sans session, toutes refusées sauf les 4 publiques ; compte lecture seule, toutes les écritures refusées ; technicien limité à un groupe, aucune machine, job ou action hors périmètre accessible, jeton CSRF exigé.
- Correctifs issus de ces essais : limite d'enrôlement qui bloquait un site derrière une seule IP NAT (seuls les échecs comptent désormais), plan de feu limité à 500 machines (nouvelle route `/api/machines/plot`), journal d'audit lisible en entier par un technicien limité à un groupe (désormais restreint à son périmètre et à ses propres actions), archive construite sous Windows sans bit exécutable.

## Version 1.1 (cadrage v2)

Référence : « Cadrage v2.md ». Migrations `1700` à `2500`, toutes additives : une base 1.0 se met à jour par `migrate` sans perte.

| Lot | Contenu livré | Écarts |
|---|---|---|
| L17 CMDB | 12 classes (dont 6 familles : matériel, emplacement, logiciel, service, contrat, tiers) avec champs propres, CI numérotés `CI-000001`, 7 types de relations, analyse d'impact, historique des changements, contacts, synchronisation automatique machines → CI, suggestion du propriétaire à partir de l'utilisateur connecté, doublons (détection, fusion, ignorer), import/export CSV, étiquettes QR, export RGPD et anonymisation d'un contact | — |
| L18 Actifs | Licences (comptage des installations par motif de logiciel, dépassements), échéances de garanties et contrats avec avis par e-mail, baies (`rack_u`, hauteur) | — |
| L19 Ticketing ITIL | Incidents et demandes, matrice impact × urgence → priorité P1–P4, files, calendriers ouvrés (horaires, jours fériés belges, jours ajoutés), délais de prise en charge et de résolution, pause pendant les attentes, alerte à X % du délai, notes internes, réponses publiques, pièces jointes, liens, tâches, actions sur les machines liées ; une règle de supervision peut ouvrir un incident (priorité choisie) et le résoudre au retour à la normale | — |
| L20 Portail et catalogue | Application séparée sous `/portal` (session, cookie et CSRF propres, aucune route de la console accessible), invitation par lien valable 7 jours, mot de passe oublié, double authentification TOTP (exigible), mes demandes, réponses, pièces jointes, clôture, mon matériel ; catalogue avec formulaire configurable (dont « mon poste »), approbations, tâches, action « déployer une application du catalogue » | Envoi réel des e-mails non testé (pas de SMTP sur l'instance d'essai) |
| L21 Changements et CAB | Changements standard, normal, urgent ; modèles ; plans (mise en œuvre, retour arrière, tests) ; risque ; impact calculé depuis la CMDB ; conflits de fenêtre ; périodes de gel (dérogation réservée aux approbateurs) ; vote du CAB ; calendrier mensuel ; revue post-implémentation ; changement créé depuis un incident | — |
| L22 Collecte de topologie | Équipements SNMP (identifiants chiffrés), ports, voisins LLDP/CDP, tables FDB et ARP, VLAN, déduction des liens, passerelles et préfixes remontés par les agents | Testé sur des réponses SNMP simulées (tests unitaires), pas sur un vrai commutateur |
| L23 Éditeur de topologie | Vues physique, logique (sous-réseaux, passerelles) et services (relations CMDB) avec React Flow + ELK : disposition automatique, positions enregistrées par vue et par site, zones, notes, liens manuels, masquage, surcouches état/alertes/incidents/mises à jour, export PNG ; baies ; recherche « où est ? » (IP ou MAC → port) | ELK chargé à la demande (1,4 Mo) |
| L24 Politique de mise à jour | Anneaux (groupes, catégories, délai, redémarrage, fenêtre, taux de réussite minimal, CAB exigé), applications tierces via winget et Homebrew (formules et casks) avec règles par application, référentiel de versions de firmware et de BIOS avec conformité par CI et avis | winget et Homebrew compilés et vérifiés statiquement, pas exécutés sur un vrai poste ; firmware : suivi de conformité et avis, pas de mise à jour automatique |
| L25 Patchs ↔ changements | Chaque vague est portée par un changement (standard pré-approuvé, ou normal soumis au CAB) ; les approbations ne sont écrites qu'après accord ; vague manuelle avec justification, vague urgente ; échec → incident lié | — |
| L26 Intégration | Scénario bout en bout `tests/e2e/v11.mjs`, balayage des droits `tests/e2e/rbac-sweep.mjs`, simulateur enrichi (passerelles), essai de mise à jour d'une base 1.0, documentation | — |

### Vérifications faites (1.1)

- `go vet` et `go test` sur tous les modules (dont tests SLA, matrice, versions, inférence de topologie, motifs de logiciels) ; agent vérifié pour Windows, Linux et macOS ; `tsc` sans erreur ; build Vite à deux entrées (console, portail).
- Scénario bout en bout sur une base vide (`tests/e2e/v11.mjs`, 96 contrôles) : CMDB, impact, QR, CSV, incident P1 avec échéances, pause du délai, note interne invisible du portail, changement depuis l'incident, CAB, calendrier, catalogue avec approbation et tâches, invitation et connexion au portail, demande et incident depuis le portail, compte lecture seule.
- Double authentification du portail : activation (mauvais code refusé), connexion en deux étapes, accès bloqué tant que le code n'est pas saisi.
- Droits sur les 306 routes de l'API (`tests/e2e/rbac-sweep.mjs`) : sans session, tout refusé sauf 13 routes publiques assumées (connexion, version, bannière, portail anonyme) ; lecture seule, toute écriture refusée ; session du portail, aucune route de la console accessible.
- Mise à jour : copie d'une base 1.0 réelle migrée en 1.1 (9 migrations, relance sans effet), machine existante transformée en CI, rôle technicien enrichi des nouvelles permissions.
- 20 agents simulés : 20 CI créés, vue logique avec sous-réseau et passerelle.
- Console et portail parcourus dans un navigateur (CMDB, tickets, calendrier, topologie, portail : accueil, catalogue).
- Correctifs issus de ces essais : requête du calendrier des changements invalide (`AND` manquant), mot de passe du portail trop faible renvoyé en erreur 500 au lieu de 400, incident du portail refusé sans description (le titre suffit désormais), disposition illisible d'un sous-réseau de nombreuses machines (grille), zoom excessif d'une vue à peu de nœuds, case « SLA dépassé » tronquée.

## Version 1.2

| Contenu livré | Écarts |
|---|---|
| Détection des nouvelles versions publiées sur le dépôt GitHub (privé : jeton à granularité fine en lecture, chiffré en base), vérification toutes les 6 heures ou à la demande, notes de version, préversions au choix, bandeau « Régie X disponible » pour les administrateurs | — |
| Mise à jour depuis la console : téléchargement par le serveur, signature de l'éditeur (ed25519) vérifiée, demande déposée pour le service root `regie-update` (unité `.path`) qui revérifie tout, refuse une version plus ancienne, sauvegarde la base, installe, et remet l'ancien binaire en place en cas d'échec ; avancement suivi dans la console, audit | Le service root n'existe qu'à partir d'une installation 1.2 : passage 1.1 → 1.2 à faire une fois à la main |
| Publication signée : `scripts/publish.sh` (archives, `SHA256SUMS` signé, étiquette, version GitHub), outil `tools/releasekey` (clé de l'éditeur hors du dépôt) ; la CI ne publie plus de version non signée | — |
| Correctifs : scripts du dépôt rendus exécutables (la publication par la CI de la 1.1.0 échouait), `genfeatures` produit un fichier conforme à `gofmt` | — |

### Vérifications faites (1.2)

- Tests unitaires `selfupdate` : comparaison de versions (préversions), signature valide, `SHA256SUMS` modifié, archive modifiée, signature d'une autre clé, archive d'une autre version, chemins `..`, absolus et liens refusés à l'extraction, refus d'une version égale ou plus ancienne, d'une autre architecture, d'un numéro invalide, d'une archive substituée après vérification ; sous Linux (CI) : installation complète puis échec de l'installeur avec retour à l'ancien binaire.
- API contre un faux GitHub (21 contrôles) : dépôt privé sans jeton, jeton enregistré et jamais renvoyé, version détectée, préversion proposée seulement si demandée, brouillon ignoré, mauvais jeton, installation refusée hors Linux, version non proposée refusée, quatre routes refusées au rôle lecture seule, audit sans le jeton.
- Téléchargement réel d'un fichier de la version 1.1.0 du dépôt privé avec le même client : redirection vers le stockage GitHub sans transmettre le jeton, contenu identique.
- Page et bandeau parcourus dans un navigateur.

## Version 1.3

| Contenu livré | Écarts |
|---|---|
| Installation sur Proxmox VE en une commande (`installer/proxmox/regie-lxc.sh`, lancée depuis `raw.githubusercontent.com`) : conteneur LXC Debian 13 non privilégié, imbrication, démarrage automatique ; menus « par défaut » (2 vCPU, 4 Go, 512 Mo de swap, 40 Go, `vmbr0` en DHCP) ou « avancés » (numéro, nom, ressources, stockage, IP fixe, DNS, VLAN, nom de console, RustDesk) ; mode sans menu (`--yes` et options) et hors ligne (`--from`) | Proxmox VE 8.4+ et amd64 seulement |
| Contrôles avant création : root, version de Proxmox VE, architecture, numéro libre dans le cluster, nom, minimum (1 vCPU, 2 Go, 20 Go) et maximum du nœud (processeurs, RAM totale, espace libre du stockage), pont, IP/passerelle/DNS/VLAN ; avertissement à confirmer sous les valeurs conseillées ou au-delà de la RAM disponible | — |
| Signature de l'éditeur et empreinte de l'archive vérifiées sur le nœud (openssl) avant toute création ; clé publique du script tenue identique à celle du serveur par un test Go | — |
| Dépôt GitHub public : la mise à jour depuis la console n'a plus besoin de jeton (facultatif, pour un fork privé) | Un jeton 1.2 expiré bloque la vérification : le supprimer |
| CI : banc d'essai de l'installeur Proxmox, actions GitHub passées à Node 24 (`checkout@v5`, `setup-go@v6`, `setup-node@v5`) | — |

### Vérifications faites (1.3)

- Banc d'essai `tests/proxmox/regie-lxc.test.sh` (54 contrôles) sur un nœud simulé : arguments de `pct create` par défaut et avec options, choix du modèle Debian 13 le plus récent ou réutilisation, archive vérifiée copiée dans le conteneur, `install.sh` lancé avec l'IP ou le nom de console, locale propre dans le conteneur ; refus (non root, PVE 8.2, RAM, vCPU, disque, stockage inactif, numéro pris, pont, IP, passerelle, VLAN, sans terminal) sans rien créer ; archive modifiée, `SHA256SUMS` modifié, autre clé, version absente refusés ; conteneur conservé et commande de suppression affichée si l'installation échoue.
- Vérification de la vraie version 1.2.0 avec la vraie clé de l'éditeur par la fonction du script (acceptée ; copie modifiée refusée).
- Pas encore exécuté sur un vrai nœud Proxmox.

## Version 1.3.1

| Correctif | Cause |
|---|---|
| Installeur téléchargé depuis la console (page Installer l'agent, bouton « Installeur ») : un jeton d'enrôlement est créé pour lui (groupe, utilisations, validité au choix, 7 jours par défaut) et ajouté avec l'adresse du serveur et l'empreinte de l'AC à la fin du binaire (`proto/installer.go`). Lancé d'un double-clic, l'agent demande l'élévation (UAC), s'installe en service, s'enrôle et garde la fenêtre ouverte sur le résultat. La configuration est retirée du binaire installé ; le lien « binaire seul » reste pour la ligne de commande | Le lien « Télécharger » servait le binaire nu : lancé sans argument, il affichait l'aide et se fermait, sans rien installer |
| Découverte réseau : les adresses présentes dans la table ARP du serveur (relevée pendant et après le scan) sont retenues même sans réponse TCP ni ping | Un poste Windows au pare-feu par défaut ignore TCP et ICMP mais répond toujours en ARP ; il n'était pas découvert (même segment réseau que le serveur seulement) |

### Vérifications faites (1.3.1)

- Tests Go : format de la configuration embarquée (aller-retour, absence, longueur et JSON abîmés, jeton manquant), copie du binaire installé sans le jeton, envoi de l'installeur (en-têtes, `no-store`, binaire intact), hôtes vus seulement en ARP.
- `tests/e2e/installer.mjs` (19 contrôles) sur une instance vide : refus sans session, système invalide, binaire absent, plus de 1000 utilisations ; fichier téléchargé exécuté sous Windows (`enroll`, sans service) : il s'enrôle avec son jeton, la machine apparaît dans la console, une utilisation consommée.
- Balayage des droits : 310 routes, aucun écart.
- Page et fenêtre de téléchargement parcourues dans un navigateur.
- Non vérifié ici : double-clic réel avec invite UAC et installation du service (évité sur le PC de développement), détection ARP sur le vrai réseau.

## Version 1.4

| Contenu livré | Écarts |
|---|---|
| Console organisée en onglets de module (Tableau de bord, Parc, Ticketing, CMDB, Automatisation, Surveillance, Administration) dans la barre du haut, avec une seconde rangée pour les pages du module actif ; la colonne latérale disparaît et le contenu prend toute la largeur. Chaque entrée de menu déclare son `module` (`web/src/app/registry.ts`) | — |
| Onglet actif déduit de l'adresse (plus long préfixe par segments, `web/src/app/modules.ts`) : une fiche allume le module et la page parente ; retour à la dernière page vue du module (mémorisée dans le navigateur, ignorée si le compte connecté n'y a pas droit) ; l'onglet déjà actif ramène à la première page ; onglets sans page accessible masqués | — |
| Écran étroit : rangées défilantes, onglet et page actifs amenés en vue ; plus de menu latéral escamotable | — |
| Adresses des pages inchangées ; rien côté serveur, agent, base ni portail | — |

### Vérifications faites (1.4)

- `node --test web/src/app/modules.test.ts` (10 cas, lancé aussi par la CI) : accueil, fiche → page parente, plus long préfixe (`tickets/catalog`), préfixe par segment entier (`machinesX`), barre finale, page hors menu.
- Typage et build de la console, serveur reconstruit.
- Parcours dans un navigateur sur une instance vide : les 7 onglets, retour à la dernière page, onglet actif recliqué, fiches machine, ticket, CI et action, `/account` et adresse inconnue (aucun onglet allumé), thème sombre, téléphone (375 px).
- Comptes de test : « approbateur CAB » (Ticketing et CMDB seulement ; une dernière page réservée aux administrateurs renvoie à la première page du module) et « lecture seule » (pas d'onglet Administration).

## Version 1.4.1

| Contenu livré | Écarts |
|---|---|
| Correctif : tableau Réseau de la vue d'ensemble contenu dans son panneau (une adresse par ligne, coupure des IPv6 longues ; plus aucun panneau de grille ne déborde de sa colonne) | — |
| Préférences d'affichage par utilisateur, côté serveur : fonctionnalité `prefs`, table `user_prefs` (migration `2600`), `GET/PUT/DELETE /api/prefs/{clé}` limitées au compte connecté | — |
| Liste des machines : 13 colonnes facultatives tirées de l'inventaire (site, architecture, domaine, fabricant, modèle, série, type, processeur, mémoire installée, disque le plus plein, démarrage, version d'agent, enrôlement), toutes triables ; bouton « Colonnes », choix enregistré dans la préférence `machines.columns` (`web/src/features/machines/columns.ts`) | — |
| Agent Linux : paquet source dans l'inventaire (`source_name`, `source_version` : dpkg `${source:*}`, rpm `%{SOURCERPM}` + époque) ; retour au format 1.4.0 si dpkg ne connaît pas ces champs | Agents antérieurs : nom du paquet binaire, correspondance partielle |
| CVE : fonctionnalité `vuln` (migration `2700`), paquets source par machine tirés de `inventory.data`, interrogation d'OSV (`/v1/querybatch` par lots de 500 avec pagination, fiches en cache rechargées si modifiées), version corrective, score CVSS 3 calculé ; passage toutes les 10 min, chaque paquet revérifié après 24 h ; réglage `vuln.settings` (administrateur) | Debian, Ubuntu, Rocky, Alma seulement ; Windows et macOS non couverts par OSV ; CVSS 4 non calculé |
| Mises à jour : parties « Logiciels » (liste existante) et « CVE » dans l'onglet de la machine et dans la page du parc (onglet CVE : filtres, machines par CVE, lancement manuel, activation) | — |

### Vérifications faites (1.4.1)

- Tests Go : `vuln` (écosystèmes, CVSS 3, lecture d'une fiche Debian réelle, paquets d'un inventaire, client OSV avec pagination et erreurs HTTP sur un faux serveur), `prefs` (clés), agent `ParseSourceRPM` ; `node --test` des colonnes (8 cas, ajouté à la CI) ; typage et build de la console ; vet de l'agent pour Windows, Linux et macOS.
- `tests/e2e/v141.mjs` (44 vérifications) sur une instance de test vide garnie de `tests/e2e/v141-seed.sql`, avec le vrai OSV : préférences isolées entre comptes, nouvelles colonnes et tri, droits (lecture seule), analyse complète (128 CVE sur la Debian 13 de test, dont 96 corrigeables ; CVE-2024-6387 trouvée, corrigée en `1:9.7p1-7`, score 8,1), Windows signalé non couvert, désactivation.
- Navigateur : tableau Réseau mesuré dans son panneau, sélecteur de colonnes et conservation après rechargement, parties Logiciels et CVE de la machine, onglet CVE du parc.


## Version 1.5

| Contenu livré | Écarts |
|---|---|
| Base de connaissances : fonctionnalité `kb` (migration `2800`), articles et erreurs connues, recherche plein texte, suggestions sur le ticket et au portail, vote « utile » ; droits `kb.read`, `kb.write` | — |
| Annonces : fonctionnalité `announcements` (migration `2810`), bandeaux portail et console, liens CI, affichage sur les tickets touchés | — |
| Rapports PDF : fonctionnalité `reports` (migration `2820`), générateur PDF maison (WinAnsi), cinq rapports, planification et envoi en pièce jointe | — |
| CVE Windows (MSRC CVRF, 24 mois) et tiers (NVD 2.0, règles CPE modifiables), KEV / EPSS, vue Correctifs avec déploiement, exceptions à échéance (migrations `2900`, `2910`) | Correspondances tierces « probables » ; CVSS 4 non calculé |
| Séquestre BitLocker / FileVault : fonctionnalité `diskkeys` (migration `2920`), clés chiffrées, historique 90 jours, activation à distance | Linux non couvert |
| Sondes ping / TCP / HTTP / TLS / débit SNMP, dépendances, maintenance (migration `3000`), remédiation plafonnée (migration `3020`) | — |
| API publique : jetons `rg_` à portées (migration `3100`), OpenAPI 3.1 relevée du routeur ; webhooks signés (migration `3110`) | Description détaillée pour les routes principales seulement |
| Assistant IA : fonctionnalité `assistant` (réglage seul) ; Ollama, Anthropic (SDK Go officiel, repli côté serveur), OpenAI, compatible OpenAI | — |
| winget en session utilisateur (`winget-user:`), exécution « utilisateur » déplacée dans `platform/userrun.go` ; prise en main sans accord (`approve-mode=password`, `allow-hide-cm`) ; module `indicator` (logo pendant `rustdesk --cm`) | macOS / Linux : pas d'indicateur |
| Alimentation : module et fonctionnalité `power` (WoL relayé, redémarrage, arrêt ; droit `power.use`) ; pilotes et BIOS : module et fonctionnalité `oemupdate` (migration `3200`, Dell / HP / Lenovo, 3 scripts modèles) | Nombre de mises à jour non fourni par Lenovo System Update |
| Console : tickets en Kanban, tableau de bord en widgets (`defineFeature({ widgets })`, préférence `dashboard.widgets`), page Diagnostic (`diag`) | — |

### Vérifications faites (1.5)

- Tests Go de chaque fonctionnalité (PDF, MSRC sur un document réel, KEV / EPSS, HMAC, jetons, dépendances, plafond de remédiation, fournisseurs IA sur faux serveurs, paquet magique et plan de relais, commandes d'arrêt, rapports Dell et HP, script de diagnostic en lecture seule) ; agent compilé et vérifié pour Windows, Linux et macOS ; `node --test` de la console (26 cas).
- `tests/e2e/v150.mjs` : 249 vérifications, toutes vertes, sur une instance vide (schéma isolé, `v141-seed.sql`) avec faux SMTP, faux fournisseur IA et écouteurs locaux.
- `tests/e2e/rbac-sweep.mjs` : 390 routes, 0 écart, session du portail comprise. Les écritures personnelles d'un compte en lecture seule sont documentées dans le script : préférences, jeton personnel, rapport PDF.
- Navigateur : chaque nouvelle page, assistant (résumé, catégorie, brouillon inséré, script), Kanban (glisser-déposer et menu clavier, résolution demandée), widgets (ajout, ordre, retrait, conservation), alimentation, pilotes et BIOS, diagnostic.
- Indicateur de prise en main affiché et refermé sur ce PC Windows 11 ; tout ce qui demande le vrai parc est listé dans `docs/validation-terrain.md` avec la colonne « Ici ».

## Version 1.5.1

| Contenu livré | Écarts |
|---|---|
| CMDB limitée au parc : `syncDevices` ne crée plus de CI pour un équipement découvert ; `GET/POST /api/cmdb/device-cis` (correspondances, « Ajouter à la CMDB ») ; migration `3300` qui supprime les CI de découverte jamais touchés | Le réglage `sync_unknown_devices` reste accepté par l'API mais n'a plus d'effet |
| Flux en direct : fonctionnalité `live` (`GET /api/live`, Server-Sent Events, domaine seul, filtré par droit) ; `useApi` se recharge quand son domaine (ou un domaine lié) change, y compris après une écriture locale | Un seul processus serveur : pas de diffusion entre plusieurs instances |
| Topologie : glisser-déposer dans les zones, sous-réseaux et CI-groupes (parents enregistrés dans la mise en forme, positions absolues) ; « Relier » (lien physique manuel ou relation CMDB) ; CI-groupes (`topo_containers`, relation `hosts`, 4 niveaux) ; CI ajoutés à la main ; relations entre CI affichés ; migration `3310` | Un groupe ne rétrécit pas tout seul quand un élément en sort |
| Console : jetons « Clean Enterprise » / « Ops Command Center », Inter + JetBrains Mono, icônes Lucide, barre latérale repliable par module, palette Ctrl+K, tiroir d'aperçu (tickets, CI, machines), filtres en pilules, copie au survol, fil d'Ariane des relations d'un CI | — |

### Vérifications faites (1.5.1)

- `go vet` et `go test` du serveur et de l'agent ; `tsc` sans erreur ; `node --test` de la console (36 cas, dont `topology/groups` et `cmdb/trail`).
- Migration `3300` vérifiée sur des lignes réelles : un CI de découverte intact supprimé, un CI modifié à la main conservé.
- `tests/e2e/v151.mjs` : 33 vérifications, toutes vertes, sur une instance vide. Elles couvrent la synchronisation sans création, l'ajout depuis la découverte (droits, 404, 409, champ inconnu), les CI-groupes, la mise en forme et le flux en direct (401 sans session, événement reçu par l'administrateur et par la lecture seule).
- `tests/e2e/v150.mjs` : 249 vérifications, toutes vertes. `tests/e2e/rbac-sweep.mjs` : 395 routes, 0 écart, session du portail comprise.
- Navigateur, en thème clair et sombre :
  - barre latérale, palette Ctrl+K et tiroirs ;
  - compteurs de tickets mis à jour sans recharger, avec un ticket créé hors de la console ;
  - « Ajouter à la CMDB » et fil d'Ariane VM › hôte › switch › onduleur ;
  - topologie : CI-groupe Proxmox, sortie d'une VM enregistrée, « Relier » en vue des services.

## Version 1.6

Référence : « Cadrage v1.6 - Tickets ». Plan : `docs/superpowers/plans/2026-12-19-regie-1.6.md`. Migrations `3400` à `3700`.

| Lot | Contenu livré | Écarts |
|---|---|---|
| T1 Socle | Fonctionnalité `ticketconfig` : documents JSON versionnés par domaine (`ticket_config_versions`), brouillon, publication avec différences, historique, retour arrière, archivage avec remplaçant ; droits `tickets.config.*` dont `publish` ; rôle `ticket_config` ; préréglage « ITIL Régie » repris des réglages de la 1.5 | — |
| T2 Types et workflows | Types, statuts rattachés à 5 catégories d'état, transitions (rôles, conditions, champs exigés, actions, automatiques), version du workflow mémorisée par ticket ; Kanban, SLA, portail, rapports, API et webhooks rebranchés sur la catégorie | — |
| T3 Éditeur | Graphe React Flow + ELK et tableaux sur le même brouillon, vue du demandeur, problèmes signalés avant publication | Le graphe se zoome avec Ctrl + molette |
| T4 Approbations | Étapes successives, un seul / tous / quorum, délai et issue, groupe LDAP, file, propriétaire du CI ; CAB et variantes de changement en workflows | Un changement refusé ne passe plus à « approuvé » à la main : il faut redemander l'approbation |
| T5 Priorités et SLA | Niveaux libres, matrice par type, forçage motivé, calendriers et fériés belges, compteurs, politiques, actions de seuil | Pas d'import iCal (prévu en option) |
| T6 Files, routage, listes | Files avec groupes LDAP et responsable, règles de routage, arbre de catégories, codes de clôture, étiquettes, sources, motifs, numérotation, délais | Pas de fenêtre de maintenance par défaut ; les périodes de gel restent dans **Changements** |
| T7 Champs et formulaires | 11 types de champs, sections, affichage conditionnel, portail ; éditeur du catalogue avec aperçu, workflow par élément | Champs personnalisés absents des rapports PDF |
| T8 Règles | 11 déclencheurs, 21 actions, chaîne coupée à 5, plafond horaire, journal ; actions sur le parc avec les droits de la personne qui a publié, relus à chaque exécution | — |
| T9 Transport et simulateur | Export / import JSON (schéma versionné, champs inconnus refusés, correspondance des références, brouillons seulement), simulateur avec étapes, réinitialisation | — |

### Vérifications faites (1.6)

- `go vet` et `go test` du serveur ; `tsc` sans erreur ; 54 tests de la console.
- **Non-régression : `v150.mjs` (249) et `v151.mjs` (33) passent sans modification** sur le préréglage. `v11.mjs` : 84, une seule ligne adaptée (l'ancienne route des réglages n'existe plus).
- `v160.mjs` : 224 vérifications, toutes vertes, sur une instance vide.
- `rbac-sweep.mjs` : 438 routes, 0 écart, session du portail comprise. Le balayage voit maintenant les routes déclarées avec `.With(…)`, ignorées jusqu'ici.
- Mise à niveau d'une base 1.5.1 remplie : réglages et tickets identiques avant et après.
- Navigateur : tous les écrans des réglages, graphe à la souris, catalogue, import, simulateur, portail ; thème sombre et largeur mobile sur une partie des écrans.
- Correctifs issus de ces essais : import qui n'importait rien, écran Catégories blanc sans article, choix de type ajouté à tort au formulaire du portail.
- Non essayé : envoi réel des e-mails, groupes LDAP sur un vrai annuaire, action sur une vraie machine lancée par une règle.

## Version 1.7

Référence : « Cadrage v1.7 - Topologie ». Migration `3800`.

| Lot | Contenu livré | Écarts |
|---|---|---|
| 0 Fondation | Fonctionnalité `studio` (ordre 61), types Go et TypeScript en miroir, géométrie en millimètres (`sceneGeometry`, `portPoint`, `dropTarget`, `fits`), scène de démonstration | Hauteur en baie d'un CI à placer tirée de la forme, pas de la CMDB |
| 1 Scène et édition | `GET /api/topology/studio`, placement (double droit, transaction, une seule relation « situé dans » vers une baie, historique, audit, `ci.updated`), façade et valeurs, câbles d'alimentation (prise prise, entrée prise, boucle) ; façades manuelles, SNMP ou déduites | Une baie filtrée par site est montrée entière ; façades et câbles d'alimentation ne publient pas d'événement |
| 2 « Et si ça tombe ? » | `POST /api/topology/studio/simulate` : alimentation, secteur, onduleurs (charge, autonomie, surcharge), isolement réseau, propagation `depends_on` / `hosts` / `installed_on` / `located_in` ; n'écrit rien | Simulation sur tout le parc ; cœur pur avec un paramètre `infos` en plus du cadrage |
| 3 Façades | 13 formes SVG, ports actif / inactif / inconnu (couleur et forme), pastilles, hors ligne et perdu, clavier | Pas de pastille pour les correctifs en attente |
| 4 Câbles | Tracé orthogonal arrondi le long des montants et sous le plan de travail, voies décalées, cuivre / fibre / alimentation, conflit, face opposée atténuée | Sur un commutateur 48 ports en 1U, les câbles se chevauchent le long de la façade |
| 5 Panneaux | Catalogue « À placer », inspecteur d'appareil (grille de ports, énergie, façade) et de câble, bandeau, panneau « Et si ça tombe ? » | Bandeau limité aux appareils placés |
| 6 Assemblage | Onglet **Studio** à la place de « Baies » (`?tab=racks` redirigé), glisser avec aimantation, câblage en deux clics, annuler / rétablir, enregistrement immédiat, PNG, consultation seule sans droit ou sous 768 px | Police système dans le PNG (CSP) |
| 7 Recette | `tests/e2e/v170.mjs`, notes `docs/releases/1.7.0.md` | — |

### Vérifications faites (1.7)

- `go vet` et `go test` du serveur ; `tsc` sans erreur ; `vite build` ; 101 tests `node --test` du studio.
- **Non-régression : `v150.mjs` (249) et `v151.mjs` (33) passent sans modification.**
- `v170.mjs` : 162 vérifications sur une instance vide, 160 sur une instance déjà peuplée, toutes vertes. Chaque route du studio y est couverte : nominal, 400, 404, 409, refus sans droit (dont `topology.edit` sans `cmdb.write`), périmètre de groupe, audit, instance vide. Un instantané SQL avant et après prouve que la simulation n'écrit rien.
- `rbac-sweep.mjs` : 444 routes, 0 écart, session du portail comprise (la simulation est ajoutée aux écritures permises en lecture seule : elle n'écrit rien).
- Navigateur, en clair et en sombre : instance vide, site presque vide (une baie), baie remplie. Glisser vers une baie, annuler, et « Et si ça tombe ? » sur la vraie route : onduleur coupé, secteur coupé avec autonomie.
- Non essayé : façades issues d'un vrai relevé SNMP, 10 baies et 200 câbles sur de vraies données, lecteur d'écran.

### Sens et lisibilité des schémas (1.7)

Référence : « Cadrage v1.7 - Sens et lisibilité de la topologie ». Migration `3810`.

| Lot | Contenu livré | Écarts |
|---|---|---|
| Base | Migration `3810` : `connected_to` se lit « source branchée sur cible », relations existantes réorientées d'après le type des appareils, doublons dans les deux sens supprimés, historique tenu ; `cmdb_net_upstream`, seule définition du sens | — |
| 1 Serveur | `GET /api/cmdb/relations/direction`, `PUT /api/cmdb/relations/{id}` (inverser, confirmer), doublon refusé (409) ; vues avec côté amont, « à vérifier », hôte et emplacement | La vue Services ne suit plus « situé dans » ; un lien collecté disparu perd son sens choisi |
| 2 Fiche CI | Phrase complète, sens proposé, **Inverser**, **Le sens est bon**, fil « branché sur » | — |
| 3 Schémas | Traits orientés, cadres d'hébergement, légende filtrante, panneau d'un lien, amont en haut | Dans Services, un câble peut passer derrière le cadre d'un hôte |
| Assemblage | Un hôte ajouté après coup n'encadre pas ses invités déjà placés ; marges d'ajustement de la vue corrigées | — |

Vérifications : `go vet`, `go test`, `tsc`, `vite build`, tests `node --test` ; `v151`, `v165`, `v170`, `v171` toutes vertes ; `rbac-sweep` 446 routes, 0 écart (session du portail non testée). Navigateur sur le vrai serveur : les trois vues, un schéma rangé en 1.6.5 rouvert sans mouvement, disposition automatique, inversion, confirmation, doublon refusé, compte en lecture seule, export PNG en sombre, instance vide et à un seul lien. Non essayé : migration sur une copie de la base de production, grand parc, téléphone, lecteur d'écran.
