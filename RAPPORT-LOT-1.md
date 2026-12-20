# Rapport — Lot 1 : Serveur, scène et édition

## Statut
Terminé — les cinq routes du lot fonctionnent, testées en Go et par de vrais appels sur une instance isolée.

## Périmètre effectivement touché
- `server/internal/features/studio/scene.go`, `scene_test.go` (créés)
- `server/internal/features/studio/faces.go`, `faces_test.go` (créés)
- `server/internal/features/studio/edit.go`, `edit_test.go` (créés)
- `RAPPORT-LOT-1.md` (créé)

## Livré
- **Scène** (`GET /api/topology/studio?site=`) : classes `workstation`, `server`, `network`, `peripheral`, sans les CI retirés ni hébergés (relation `hosts`). Aucune liste à `null`.
- **Placement** : `rack_u`, `rack_height` et une seule relation `located_in` vers une baie, dans une transaction. Les relations vers un local sont gardées. Retirer ou poser sur le plan de travail efface la position en baie, hauteur comprise.
- **Trace** : mêmes lignes d'historique qu'une édition de fiche (champs et relations, des deux côtés), audit, puis `ci.updated`. Le flux `/api/live` a bien reçu `cmdb`.
- **Façade et valeurs** (`PUT items`) : façade manuelle, watts, capacité, batterie.
- **Alimentation** : création et suppression, avec refus d'une prise ou d'une entrée déjà prise et d'une boucle, même indirecte.
- **Périmètre** : `cmdb.LoadCI` sur chaque CI modifié. Hors du groupe du compte : 404.
- **Accès simultanés** : deux poses sur les mêmes U ne passent pas toutes les deux (testé). Les créations de câbles d'alimentation sont sérialisées par un verrou de table (non testé en parallèle).

### Déduction des façades
Ordre de priorité :
1. **Manuelle** : façade de `studio_items`. L'état (actif, débit, VLAN, montant) vient du relevé SNMP pour les ports de même nom.
2. **SNMP** : ports de `topo_ports`. Les interfaces sans prise physique sont écartées d'après leur nom (VLAN, boucles, agrégats, ponts, tunnels, sous-interfaces). Les emplacements SFP sont aussi reconnus au nom. Forme, disques et alimentation restent déduits.
3. **Déduite** : classe, `device_type` et attribut `ports` (512 au maximum).

| CI | Forme | Ports réseau | Alimentation |
|---|---|---|---|
| switch | `switch` | `1`…`N` ; **aucun** si le nombre n'est pas saisi | `alim1` |
| routeur, box opérateur | `router` | `lan1`…, `wan` ; 4 + 1 par défaut | `alim1` |
| pare-feu | `firewall` | idem | `alim1` |
| borne Wi-Fi | `ap` | `eth1` | `alim1` |
| lien WAN | `generic` | `eth1` | aucune |
| réseau, autre type | `generic` | `1`…`N`, sinon `eth1` | `alim1` |
| serveur | `server`, 8 disques | `eth1`, `eth2` | `alim1`, `alim2` |
| poste | `tower` | `eth1` | `alim1` |
| NAS | `nas`, 4 disques | `lan1`, `lan2` | `alim1` |
| onduleur | `ups` | aucun | `alim1`, `prise1`…`prise6` |
| imprimante | `printer` | `eth1` | `alim1` |
| écran | `generic` | aucun | `alim1` |
| autre périphérique | `generic` | `eth1` | `alim1` |

Ensuite, tout port cité par un lien et absent de la façade est ajouté.

### Clés de ports
- Port SNMP : nom de l'interface, donc égal à `a_port` / `b_port`.
- **Lien sans nom de port** (fréquent pour un poste vu par table MAC) : premier port réseau libre, hors port montant. Sur un commutateur, un panneau de brassage ou un équipement relevé, un port `auto1`, `auto2`… libellé « ? » est ajouté, car en choisir un vrai serait faux.
- La clé rendue pour un tel lien n'est pas enregistrée dans `topo_links` : le port y reste vide.

## Tests
- `go vet ./...`, `go build ./...`, `go test ./...` : passés, avec migration et `all.go` posés localement puis retirés.
- `gofmt -l` : rien sur les fichiers du lot. `studio.go` et `types.go` (lot 0) ressortent sous Windows, uniquement à cause des fins de ligne CRLF de la copie de travail ; ils sont en LF dans git.
- Tests purs : déduction, tri des ports SNMP, façade manuelle, chevauchement, dépassement, boucle, ports des câbles, filtre par site.
- Instance réelle (port 8101, schéma `regie17_l1`) : scène vide puis remplie, 400, 404, 409, droits, périmètre de groupe, historique, audit, événement en direct. Le script d'essai s'est d'abord arrêté sur une erreur d'insertion de rôle dans le script lui-même ; corrigé, la suite est passée.
- Volume : 3 007 CI, 77 baies et 2 696 câbles lus en 0,45 s environ, en local.
- Serveur arrêté, schéma de test supprimé.
- À savoir : un `ANALYZE` lancé sans nom de schéma a aussi recalculé les statistiques de `public` dans la base de développement. Aucune donnée n'y a été modifiée.
- Non testé : la console contre ces routes.

## Changements partagés demandés
- `server/migrations/3800_studio.sql` → nouveau fichier, contenu exact du §3.1 du cadrage. Appliqué sans erreur.
- `server/internal/features/all/all.go` → `go run ./tools/genfeatures` depuis la racine. Seul ajout : `studio`. Restaurer ensuite `agent/internal/modules/all/all.go`.

## Interfaces et stubs
- **Lot 2** : `loadScene(ctx context.Context, d *deps.Deps, site string) (Scene, error)`. `site` vide rend tout le parc. Les liens masqués sont dans la scène avec `hidden: true`.
- **Lot 2** : noms déjà pris dans le paquet : `member`, `ciRow`, `powerLink`, `snmpPort`, `slot`, `change`, `editor`, `place`, `series`, `assemble`, `occupant`, `systemPrincipal`, `forms`, `medias`.
- **Lots 5 et 6, `PUT items`** : remplace les quatre valeurs. Un champ absent vaut `null`, donc effacé.
- **Lots 5 et 6, façade enregistrée** : `source` devient `manual` ; `up`, `speed_mbps` et les ports `auto<n>` ne sont pas gardés. `vlan` et `uplink` le sont.
- **Lot 6, `PUT placement`** : `{"placement": null}` retire ; un corps sans `placement` est refusé (400).
- **Lot 6, `POST power`** : `target_port` vide vaut `alim1`. Un port inconnu est accepté et ajouté à la façade ; un port connu du mauvais type donne 400.

## Hypothèses et écarts au cadrage
- **Filtre par site** : une baie est toujours montrée entière. Elle apparaît si elle ou un de ses appareils est du site, avec tous ses appareils. Sinon des U occupés paraîtraient libres. Des CI d'un autre site peuvent donc apparaître.
- **U occupés par une classe non dessinée** (classe personnalisée) : le serveur refuse (409) et nomme l'occupant, alors que la console ne le voit pas.
- Un CI « situé dans » une baie sans U reste à placer. S'il est déclaré dans plusieurs baies, la relation la plus récente compte.
- Un CI hébergé, retiré ou d'une autre classe ne se place pas et ne se câble pas (400). Le retirer reste possible.
- `PUT items` et les câbles d'alimentation ne publient pas `ci.updated`, car la fiche ne change pas. Les autres consoles ouvertes ne les voient qu'au rechargement suivant. À valider.
- `ci.updated` part aussi pour un simple déplacement sur le plan de travail : les webhooks abonnés le reçoivent.
- Multiprise et panneau de brassage n'ont pas de `device_type` : ils sont « generic » tant que la forme n'est pas choisie à la main.
- Une VM sans relation `hosts` dans la CMDB apparaît comme un serveur à placer.

## Reste à faire
- Rien dans le périmètre du lot.
