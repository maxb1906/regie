# Rapport — Lot 2 : Serveur, « Et si ça tombe ? »

## Statut
Terminé. La route de simulation fonctionne. Elle est testée en Go et par de vrais appels sur une instance isolée, et elle n'écrit rien.

## Périmètre effectivement touché
- `server/internal/features/studio/simulate.go` (créé)
- `server/internal/features/studio/simulate_test.go` (créé)
- `RAPPORT-LOT-2.md` (créé)

Branche `lot/2`, partie de `1bdf3da`.

## Livré
- **Route** `POST /api/topology/studio/simulate`, droit `cmdb.read`. Corps `SimulationInput`, réponse `SimulationResult`. Elle est inscrite par `routes = append(…)` dans `init()`.
  - La simulation porte toujours sur le parc entier (`loadScene(ctx, d, "")`) : une panne traverse les sites.
  - Demande vide (ou listes à `null`) : résultat vide, sans erreur et sans lecture en base.
  - CI ou câble absent de la scène : 404. Champ inconnu : 400 (`core.Decode`).
  - Plus de 500 appareils ou de 500 câbles : 400. Le corps est aussi limité à 1 Mio par `core.Decode`.
  - Toutes les listes sortent en `[]`. Ordre stable : criticité (critique, haute, moyenne, basse, autre), puis nom, puis identifiant.
- **Cœur pur** : `simulate(s Scene, rels []Relation, infos []ciInfo, in SimulationInput) SimulationResult`.
- **Critères d'acceptation** :
  - **Alimentation** : un appareil tombe si toutes ses sources déclarées tombent, câble coupé compris. Avec deux alimentations, une seule suffit. Sans source déclarée, il n'est jamais perdu par l'alimentation, et un avertissement le nomme.
  - **Secteur coupé** : ce qui est derrière un onduleur tient. La tête d'une chaîne déclarée (branchée au mur) tombe, et ce qu'elle alimente aussi. Un onduleur coupé ne protège rien.
  - **Onduleur sans batterie renseignée** : il est considéré comme tenant, avec un avertissement et `runtime_min: null`.
  - **Réseau** : un appareil est isolé s'il atteignait une sortie avant la coupure et ne l'atteint plus après. Les sorties sont les box opérateur et les liens WAN, sinon les routeurs et les pare-feu. Les câbles masqués sont ignorés.
  - **Propagation** : `depends_on`, `hosts`, `installed_on` et `located_in`, dans le sens de `impactEdges` (règle recopiée dans `dependencyEdge`). Couper un appareil ne touche, par `located_in`, que les CI situés dans lui. Une baie n'est jamais touchée. Un isolement réseau ne propage pas. Une perte d'alimentation propage comme une coupure.
  - **VM, LXC, applications, services** : ces CI n'appartiennent pas à la scène. Ils apparaissent comme pertes par dépendance, avec leur libellé, leur classe et leur criticité lus en base.
  - **`services`** : CI de classe `service` et `application` touchés. Ils ne sont pas répétés dans `lost`.
  - **Charge d'un onduleur** : elle suit les multiprises en cascade et compte chaque appareil une seule fois. Un appareil à deux alimentations répartit sa charge entre ses sources encore actives.
  - **Autonomie** : `battery_wh / charge × 60`, arrondie à la minute. Elle vaut `null` si la batterie, la charge ou la consommation d'un appareil alimenté manque ; un avertissement nomme alors ces appareils. La surcharge est signalée par `overload`.
  - **Boucles** : un cycle de relations se termine. Une boucle d'alimentation sans source extérieure reste éteinte avant comme après la coupure ; elle n'est donc pas comptée comme perte, mais elle est signalée.
  - **Aucune écriture en base** : vérifié sur l'instance réelle (voir Tests).

## Tests
- `go test ./internal/features/studio/` : 16 tests de ce lot, tous passés. Il y a un test par règle, plus des cas de boucle, d'ordre, de demande vide et de 404.
  - Contrôle des tests : en inversant le sens de `depends_on`, 3 tests échouent ; en retirant la règle « un onduleur tient », 5 tests échouent.
- Avec la migration `3800_studio.sql` et `all.go` posés localement :
  - `gofmt -l` sur mes deux fichiers : rien ;
  - `go vet ./...`, `go build ./...` et `go test ./...` : passés.
- Après retrait de ces fichiers communs : `go vet` du paquet, `go build ./...` et `go test` du paquet passés.
- Essai réel : binaire `regie-l2-new.exe`, port 8102, schéma `regie17_l2` (13 CI, 5 câbles réseau dont 1 masqué, 5 câbles d'alimentation, 7 relations).
  - Secteur coupé : charge de 390 W, autonomie de 92 min, avertissement pour BOX et PC-01.
  - Onduleur coupé : serveur, commutateur, NAS et multiprise perdus par l'alimentation ; VM par dépendance ; poste isolé ; « Site web », « nginx » et « Sauvegardes » dans `services`.
  - Commutateur coupé : isolements seulement, sans propagation. Câble coupé : poste isolé, le lien masqué ne le sauve pas. Une seule alimentation du serveur coupée : rien ne tombe.
  - Réponses 404 (CI inconnu, CI retiré, VM, câble inconnu), 400 (champ inconnu, 501 éléments), 401 sans session, 403 sans CSRF, 403 sans `cmdb.read`, 200 avec le rôle `readonly`.
  - **Aucune écriture** : `pg_stat_user_tables` et les comptes de lignes du schéma sont identiques avant et après 9 simulations, avec 12 s d'attente de chaque côté. Les sessions ne changent pas non plus.
- Volume, par un test temporaire non commité : 3 301 appareils, 6 300 câbles et 6 000 relations simulés en 22 ms.
- Nettoyage : serveur arrêté, schéma `regie17_l2` supprimé, fichiers temporaires effacés. Aucune commande SQL globale. Le schéma `public` n'a pas été touché.

## Changements partagés demandés
- Aucun pour ce lot. `3800_studio.sql` et `all.go` sont déjà demandés par les lots 0 et 1.
- Je rappelle la demande du lot 5 : ajouter `topology/studio/simulate` à la constante `readOnly` de `web/src/lib/api.ts`. Sinon chaque calcul recharge la scène.

## Interfaces et stubs
- **Écart de signature à valider** : le cadrage prévoit `simulate(s Scene, rels []Relation, in SimulationInput)`. J'ai ajouté le paramètre `infos []ciInfo`, avec `type ciInfo struct{ ID, Label, ClassID, ClassLabel, Criticality string }`. Ce sont les CI hors scène (VM, LXC, applications, services) que les relations relient. Sans eux, le cœur pur ne pourrait ni nommer ces pertes ni repérer les services. `Relation` est conforme : `struct{ Type, Source, Target string }`.
- **Autres noms ajoutés au paquet `studio`** (à ne pas redéclarer) : `maxSimTargets`, `mainsCause`, `warnNames`, `simRelationTypes`, `serviceClasses`, `dependencyEdge`, `emptySimulation`, `simInputEmpty`, `runSimulation`, `checkSimInput`, `loadSimGraph`, `simScene`, `newSimScene`, `networkExits`, `isUPS`, `passive`, `needsPower`, `livePower`, `netHop`, `union`, `critRank`, `rankOf`, `byCriticality`, `plural`, `setOf`.
  - Dans les tests : `ip`, `sdev`, `snet`, `spow`, `offDevices`, `offCables`, `lossOf`, `expectLoss`, `expectKept`, `upsOf`, `warned`, `netScene`, `depScene`.
- **Pour le lot 6 et la console** :
  - `lost` contient les appareils de la scène (coupés compris, raison `cut`) et les CI hors scène touchés, sauf les services et les applications.
  - `via` donne la cause immédiate : la source d'alimentation, le CI dont il dépend, ou le premier élément tombé sur le chemin vers la sortie. Pour un appareil coupé, c'est son propre libellé. Pour le secteur, c'est « la coupure du secteur », pour que la console affiche « à cause de la coupure du secteur ». Un câble est libellé comme dans `cableLabel` de la console : « SW-01 · 3 → PC-01 · Eth 1 ».

## Hypothèses et écarts au cadrage
- **Source déclarée** : un appareil qui alimente d'autres appareils sans être lui-même alimenté est la tête d'une chaîne, branchée au mur. Il tombe avec le secteur, sauf si c'est un onduleur. La règle « sans source déclarée, jamais perdu » ne vaut que pour un appareil hors de toute chaîne d'alimentation. Sans cette lecture, couper le secteur n'aurait aucun effet.
- **Onduleur** : forme `ups`, ou batterie renseignée. S'il n'est pas coupé, il tient toujours : sur le réseau électrique ou sur batterie. Il passe sur batterie quand son entrée tombe, quelle qu'en soit la cause : secteur, multiprise coupée ou câble coupé.
- **Liste `ups`** : seulement les onduleurs sur batterie après la coupure. Couper un commutateur ne fait donc pas apparaître la section « Onduleurs ».
- **Comparaison avec l'état sans coupure** : elle vaut aussi pour l'alimentation. Ce qui est déjà éteint avant la coupure, comme une boucle sans source, n'est jamais « perdu ».
- **Consommation** : les formes `ups`, `pdu` et `patch` ne comptent jamais. Une multiprise restée en forme générique (le lot 1 ne déduit pas la forme `pdu`) et sans consommation saisie n'est pas comptée comme manquante.
- **Avertissements d'alimentation** (appareils sans source déclarée, boucles) : ils ne sortent que si la coupure touche l'alimentation : secteur coupé, ou coupure d'une source d'alimentation ou d'un câble d'alimentation. Les appareils sans prise d'alimentation sur leur façade (lien WAN) ne sont pas cités. Un avertissement cite au plus 5 noms, puis « et N autres ».
- **Réseau** :
  - tout appareil alimenté laisse passer le trafic (aucune simulation de VLAN ni de filtrage, hors périmètre) ;
  - sans aucun câble réseau visible, l'isolement n'est pas évalué et rien n'est signalé ;
  - avec des câbles mais sans sortie, un avertissement le dit.
- **Priorité des causes** : coupé, alimentation, dépendance, réseau. Un CI n'apparaît qu'une fois.
- **Effet d'une dépendance** : un appareil perdu par dépendance n'est pas retiré du réseau ni de l'alimentation, car l'effet est logique et non physique.
- **CI retirés** : les relations vers un CI retiré sont ignorées, la propagation ne les traverse pas. L'analyse d'impact de la CMDB les traverse mais les masque. Ici, un CI retiré ne tourne pas.
- **Ce que l'on peut couper** : seulement les appareils et les câbles de la scène (comme le panneau du lot 5). Une VM ou un CI retiré donne 404. Un câble masqué est accepté, sans effet sur le réseau. Les doublons sont acceptés.
- **Périmètre de groupe** : comme `GET /api/topology/studio` (lot 1), la route demande `cmdb.read` sans filtre par groupe de machines.
- **Audit** : aucun appel à `Audit.Record`. La route ne modifie aucun poste et ne lit aucun secret.

## Reste à faire
- Rien dans le périmètre du lot. L'essai de bout en bout avec le panneau de la console reste à faire après la fusion (lot 6 et recette du lot 7).
