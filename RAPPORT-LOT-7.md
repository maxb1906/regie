# Rapport — Lot 7 : Recette et notes de version

## Statut
Terminé. La recette `v170.mjs` passe, `v150` et `v151` passent sans modification, et le studio a été parcouru dans un navigateur avec la vraie route `/simulate`. Une réserve : `rbac-sweep.mjs` signale 1 écart attendu (la simulation, ouverte à la lecture seule). Il disparaît avec une ligne à ajouter au balayage, demandée plus bas.

## Périmètre effectivement touché
- `tests/e2e/v170.mjs` (créé)
- `docs/releases/1.7.0.md` (créé)
- `RAPPORT-LOT-7.md` (créé)

Branche `lot/7`, partie de `c1ab617`. Les fichiers communs ont été posés pour les essais, puis retirés : la migration, `all.go`, le diff de `TopologyPage.tsx` et `api.ts` du lot 6. Ils ne sont pas commités.

## Livré
- **`tests/e2e/v170.mjs`** : 160 vérifications sur une instance déjà peuplée, 162 sur une instance vide. Chaque route du §4.2 y est couverte.
  - **`GET /api/topology/studio`** :
    - listes jamais `null` ; instance vide ; site vierge ; site inconnu ;
    - filtre par site ; exclusion des VM hébergées, des CI retirés, des services et des locaux ;
    - façades déduites (commutateur 8 ports, onduleur 1 entrée et 6 prises, serveur à deux alimentations, NAS, box, poste) ;
    - droits : 403 sans `cmdb.read`, 401 sans session, lecture seule autorisée.
  - **`PUT …/placement/{ci}`** :
    - nominal en baie et sur le plan de travail, retrait (`null`) ;
    - fiche CI : `rack_u`, `rack_height`, une seule relation « situé dans » vers une baie, relation vers un local gardée ;
    - historique de la fiche ; événement `cmdb` reçu sur `/api/live`.
    - **409** sur des U occupés, occupant nommé.
    - **400** : dépassement, U 0, zone inconnue, x négatif, corps sans `placement`, champ inconnu, « baie » qui n'en est pas une, VM hébergée, CI retiré, classe non dessinée.
    - **404** : CI inconnu, baie inconnue, CI hors du groupe du compte.
    - **Double droit** : 403 pour la lecture seule, pour `topology.edit` sans `cmdb.write` (`cableur170`) et pour `cmdb.write` sans `topology.edit` (`fiche170`). La fiche CI reste inchangée après ces refus.
  - **`PUT …/items/{ci}`** :
    - valeurs, façade manuelle relue (`source: manual`), retour à la façade déduite ;
    - 400 : valeur négative, hors bornes, champ inconnu, forme inconnue, port en double, VM ;
    - 404 : CI inconnu, CI hors du groupe ;
    - 403 : lecture seule, `cmdb.write` seul. Accepté pour `topology.edit` seul.
  - **`POST …/power`** :
    - nominal, entrée par défaut `alim1`, câble posé par le câbleur ;
    - **409** : prise déjà utilisée, entrée déjà alimentée, boucle ;
    - **400** : mauvais type de port (dans les deux sens), même appareil, prise manquante, champ inconnu, CI retiré ;
    - **404** : CI inconnu, CI hors du groupe ;
    - **403** : lecture seule, `cmdb.write` seul.
  - **`DELETE …/power/{id}`** : nominal (câbleur) ; 404 au second appel et pour un id inconnu ; 403 pour la lecture seule et pour `cmdb.write` seul.
  - **`POST …/simulate`** :
    - **Erreurs** : 403 sans `cmdb.read`, 401 sans session ; 404 pour un appareil inconnu, une VM, un CI retiré, un câble inconnu ; 400 pour un champ inconnu et pour plus de 500 appareils.
    - **Secteur coupé** : rien ne tombe derrière l'onduleur. Charge de 260 W et autonomie de 138 min (600 Wh / 260 W × 60). Surcharge signalée, autonomie `null` sans batterie. Avertissement pour la box sans source déclarée.
    - **Onduleur coupé** : pertes par l'alimentation, avec l'onduleur comme cause. VM perdue par dépendance. Service touché, listé seulement dans `services`. Poste isolé du réseau, box gardée. Tri par criticité.
    - **Commutateur coupé** : isolement réseau seulement, sans propagation.
    - **Câbles coupés** : câble réseau, câble d'alimentation, double alimentation (une seule suffit), doublons, lien masqué sans effet.
    - **N'écrit rien** : un instantané est pris en SQL avant et après chaque bloc de simulations, quatre blocs en tout. Il couvre le contenu de `studio_items` et de `studio_power_links`, les `cis`, les `ci_relations`, le nombre de lignes de `ci_history`, les `topo_links` et le dernier id d'`audit_log`. Il est identique à chaque fois. Aucune entrée d'audit `studio.*` pour une simulation.
  - **Liens réseau (route existante)** : 4 liens manuels relus dans la scène (cuivre, clés de port égales), un lien masqué rendu avec `hidden: true`, aucun câble sans port sur sa façade.
  - **Audit** :
    - `studio.placement` : CI, compte et baie, dont un placement fait par un technicien limité à un groupe ;
    - `studio.item` : valeurs, compte et résumé de façade ;
    - `studio.power_create` : source → cible ;
    - `studio.power_delete` ;
    - aucun placement refusé n'est journalisé.
  - Relançable sur la même instance : les données sont rangées dans un site propre à chaque passage, et les comptes sont créés une fois puis réinitialisés.
  - Aucun mot de passe dans le fichier : ceux des comptes de test sont tirés au hasard à chaque passage, le reste vient de l'environnement.
- **`docs/releases/1.7.0.md`** : notes de version dans le ton des précédentes. Elles couvrent le studio, le rangement et le câblage, « Et si ça tombe ? » (estimation), les droits, les limites connues et la mise à jour (migration `3800`, aucune dépendance, agents compatibles).

## Tests
Instance isolée : binaire `bin/regie-l7.exe` (console reconstruite avec `vite build`, puis serveur reconstruit), port 8107, schéma `regie17_l7`. Préparation : `migrate`, `create-admin -username admin -password-stdin`, puis `v141-seed.sql` avec le `search_path` corrigé.

- Build avec les fichiers communs posés :
  - `npm ci`, `npx tsc --noEmit` : passé ;
  - `npx vite build` : passé ;
  - `node --test "src/features/topology/studio/**/*.test.ts"` : 101 passés, 0 échec ;
  - `go vet ./...` et `go test ./...` du serveur : passés.
- **Première instance**, avec la graine :
  - `v150.mjs` : 249 OK, « Tout est vert » (code 0) ;
  - `v151.mjs` : 33 OK, « Tout est vert » (code 0) ;
  - `v170.mjs`, deux passages de suite : 160 OK chacun, code 0.
  - `rbac-sweep.mjs`, avec une session portail de test (`REGIE_PORTAL_EMAIL` / `REGIE_PORTAL_PASSWORD`) : **444 routes, 1 écart**, `lecture seule POST /api/topology/studio/simulate → 200`.
- **Seconde instance**, schéma recréé sans graine, donc vraiment vide :
  - `v170.mjs` : 162 OK, dont « instance vide : scène vide » et « instance vide : secteur coupé, rien de perdu ». Code 0.
  - `rbac-sweep.mjs` : 444 routes, 1 écart, le même.
  - Contrôle sur une copie temporaire du balayage (supprimée), avec `POST /api/topology/studio/simulate` ajouté à `SELF` : **444 routes, 0 écart**.
- **Navigateur** (navigateur intégré, 1009 × 768 puis 1440 × 1000) :
  - **Instance vide**, en clair puis en sombre : `?tab=racks` mène à `?tab=studio` ; catalogue « Rien à placer » ; scène « Aucune baie dans le studio » avec « Créer une baie dans la CMDB ».
  - **Presque vide** (site avec une baie de 9 U et un commutateur à placer), en clair puis en sombre :
    - glisser le commutateur du catalogue vers la baie : `PUT placement` 200, posé au U 1, inspecteur avec 24 ports ;
    - « Et si ça tombe ? » sur ce commutateur, avec la vraie route : coupé, « Rien d'autre ne tombe », façade marquée « Perdu ».
  - **Baie remplie** (données de `v170`), en sombre puis en clair :
    - 2 baies, commutateur, serveur 2 U, NAS, box, onduleur et poste ; câbles réseau et d'alimentation ; bandeau « 8 / 18 ports, 260 W ».
    - Simulation réelle, onduleur coupé : `POST /simulate` 200. Affichage : « 1 service touché, 5 autres appareils touchés », causes « à cause de UPS / SRV / SW », appareils et câbles marqués dans la scène.
    - **Aucun rechargement de la scène après le calcul** : le changement d'`api.ts` fonctionne.
    - Secteur coupé : « Charge estimée : 260 W sur 1 000 W », « Autonomie : environ 2 h 18 », avertissement des 3 appareils sans alimentation.
    - Glisser un serveur du catalogue vers le U 8 : `PUT` 200, « U 8 à 9 ». Annuler : second `PUT` 200, appareil revenu « à placer ».
  - Console du navigateur : aucune erreur hors l'avertissement de police décrit plus bas.
- **Nettoyage** :
  - serveur arrêté, schéma `regie17_l7` supprimé ;
  - binaire, données et mots de passe de test effacés ;
  - fichiers communs remis dans l'état de `c1ab617`.
  - Aucune commande SQL globale, le schéma `public` n'a pas été touché.

## Changements partagés demandés
1. **`tests/e2e/rbac-sweep.mjs`**, constante `SELF` (indispensable pour « 0 écart ») : ajouter `'POST /api/topology/studio/simulate'` à la fin de l'ensemble. La ligne devient :
   ```js
   const SELF = new Set(['PUT /api/prefs/{key}', 'DELETE /api/prefs/{key}', 'POST /api/tokens', 'POST /api/reports/generate', 'POST /api/assistant/tickets/{id}/summary', 'POST /api/topology/studio/simulate'])
   ```
   Et compléter le commentaire au-dessus : « …résumé IA d'un ticket lisible (rien n'est écrit ; droit tickets.read voulu), simulation « Et si ça tombe ? » du studio (rien n'est écrit ; droit cmdb.read voulu, cadrage 1.7 §4.2). »
   Ce n'est pas un trou de droits : la route ne demande que `cmdb.read` et n'écrit rien, ce que `v170` vérifie. Le balayage prend tout `POST` pour une écriture.
2. Les fichiers communs déjà demandés par les lots 0, 1, 5 et 6 ont été essayés tels quels : `3800_studio.sql`, `all.go`, le diff de `TopologyPage.tsx` et `api.ts`. Les retraits `.rack*` de `styles.css` n'ont pas été posés pour l'essai : ce sont des règles CSS mortes, sans effet sur la recette.
3. **`docs/CHANGELOG-lots.md`**, à ajouter à la fin :
   ```markdown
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
   ```
4. **`docs/exploitation.md`**, nouvelle section après « Ticketing paramétrable (1.6) » :
   ```markdown
   ## Studio de topologie (1.7)

   - **Où** : **CMDB > Topologie > Studio**, qui remplace l'onglet « Baies ». Les baies sont les CI de classe « Baie », avec leur champ « Hauteur (U) » (42 U si vide).
   - **Droits** : voir et simuler demande `cmdb.read` ; câbler et saisir façades ou watts, `topology.edit` ; poser, déplacer ou retirer un appareil, `topology.edit` **et** `cmdb.write`, car le geste écrit la fiche CI (U, hauteur, relation « situé dans »). Le technicien a les deux ; pour un compte qui câble sans toucher aux fiches, créer un rôle avec `topology.edit` sans `cmdb.write`.
   - **Traces** : chaque placement apparaît dans l'historique de la fiche CI et dans l'audit (`studio.placement`) ; façades et valeurs : `studio.item` ; câbles d'alimentation : `studio.power_create`, `studio.power_delete`. Les câbles réseau restent ceux de la topologie (`topology.link_*`).
   - **Commutateurs sans SNMP** : renseigner « Nombre de ports » dans la fiche CI, sinon la façade n'a pas de port réseau.
   - **« Et si ça tombe ? »** : estimation sur tout le parc, rien n'est coupé ni écrit. Autonomie = batterie (Wh) / charge (W) × 60 : elle ne vaut que ce qui est saisi. Un appareil sans alimentation déclarée est supposé rester alimenté et le résultat le signale.
   - **Tables** : `studio_items` (position sur le plan de travail, façade manuelle, watts, batterie) et `studio_power_links`. Supprimer un CI supprime ses lignes. La position en baie reste dans `cis` et `ci_relations`.
   ```
5. **`README.md`**, nouveau paragraphe à insérer après celui de la **1.6** :
   ```markdown
   Depuis la **1.7** : studio de topologie : baies, plan de travail, façades, ports et câbles dessinés avec l'état réel du parc, rangement et câblage à la souris (la position en baie est écrite dans la CMDB), et simulation « Et si ça tombe ? » des coupures et de l'autonomie des onduleurs.
   ```

## Interfaces et stubs
- Consommées sans modification : toutes les routes du §4.2 (lots 1 et 2), plus `POST/PUT /api/topology/links`. Consommés aussi `/api/users`, `/api/groups`, `/api/sites`, `/api/cmdb/*`, `/api/audit` et `/api/live`.
- Aucun stub.
- Nouveaux comptes et rôles de recette dans l'instance de test :
  - comptes `lecteur170`, `cableur170`, `fiche170`, `aveugle170`, `perimetre170` ;
  - rôles `cableur170`, `fiche170`, `aveugle170` (insérés en SQL, comme `v160` le fait) ;
  - groupes « Recette 170 A » et « Recette 170 B » ;
  - machine `a1700000-…0001`.

## Hypothèses et écarts au cadrage
- **« 409 » par route** : le cadrage n'en prévoit pas pour `PUT items`, `DELETE power`, `simulate` ni `GET`. La recette couvre les 409 là où ils existent : U occupés, prise prise, entrée prise, boucle.
- **Instance vide** : si l'instance contient déjà du matériel, la recette fait le contrôle de la scène vide sur un site vierge et l'indique par une ligne `--`. Le cas réellement vide a aussi été joué, sur un schéma recréé.
- **« N'écrit rien »** : la preuve est un instantané SQL, pas `pg_stat_user_tables`, qui se met à jour en différé. L'instantané couvre le contenu des tables du studio, les CI, les relations, le nombre de lignes d'historique, les liens et le dernier id d'audit. Avant chaque bloc, la recette attend que la reconstruction de topologie lancée par un lien manuel soit finie.
- **`v150` / `v151`** : jouées sur une instance neuve avec la graine `v141-seed.sql`, comme en 1.6 ; `v170` a été lancée ensuite sur la même instance.

### Défauts ou remarques sur les autres lots (signalés, non corrigés)
- **Lot 2 / lot 5**, mineur : l'avertissement « aucune alimentation déclarée » cite aussi des appareils **à placer**, comme `srv-perimetre-170`, car la simulation porte sur tout le parc. Comportement documenté par le lot 2, mais surprenant à l'écran.
- **Lot 6**, à vérifier : après un agrandissement de la fenêtre, la vue est restée à 74 % jusqu'au clic sur « ajuster ». Une molette a peut-être été prise par la scène pendant mon essai, ce qui serait le comportement voulu. Non reproduit avec certitude.
- **Hors 1.7, antérieur** : la console charge des polices en `data:` (`@fontsource-variable/jetbrains-mono`, intégrées par Vite dans `hooks-*.css`) que la CSP `default-src 'self'` refuse. Le navigateur affiche une erreur à chaque chargement et la police de repli est utilisée. Le lot 6 l'a vu aussi pour le PNG.
- **Hors 1.7** : un bandeau « Régie 1.6.0 est disponible (version installée : dev) » s'affiche sur l'instance de test. C'est sans rapport, mais il apparaît sur les captures.

## Reste à faire
- Appliquer la ligne `SELF` de `rbac-sweep.mjs` (point 1 ci-dessus) : sans elle, le balayage rapporte 1 écart.
- Rien d'autre dans le périmètre du lot.
