# Rapport — Lot 0 : Fondation

## Statut
Terminé — types, géométrie, scène de démonstration et inscription des routes sont en place et testés.

## Périmètre effectivement touché
- `server/internal/features/studio/studio.go` (créé)
- `server/internal/features/studio/types.go` (créé)
- `web/src/features/topology/studio/types.ts` (créé)
- `web/src/features/topology/studio/geometry.ts` (créé)
- `web/src/features/topology/studio/geometry.test.ts` (créé)
- `web/src/features/topology/studio/demo.ts` (créé)
- `RAPPORT-LOT-0.md` (créé)

## Livré
- Le paquet Go `studio` compile sans route inscrite (fonctionnalité `studio`, ordre 61).
- Les champs JSON de `types.go` sont ceux de `types.ts`.
- `geometry.ts` : toutes les constantes et fonctions du §4.4, aux signatures exactes.
- `demo.ts` : `demoScene` conforme (baie 12U, plan de travail, 6 câbles réseau, 5 câbles d'alimentation, 2 CI à placer).
- Tous les tests demandés par le cadrage existent : U 1 en bas, chevauchement refusé, déplacement sur sa propre place, aimantation au U, dépassement refusé, `portPoint` dans la boîte pour chaque port de `demoScene`.

## Tests
- `npx tsc -p tsconfig.json --noEmit` : passé.
- `node --test "src/features/topology/studio/**/*.test.ts"` : 17 passés, 0 échec.
- `gofmt -l internal/features/studio` : rien. `go vet` et `go build` du paquet : passés.
- Avec `all.go` régénéré localement (non commité) : `go build ./...`, `go vet ./...` et `go test ./...` passés.
- Parité JSON, par un test Go temporaire non commité : `demoScene` relue en Go avec les champs inconnus refusés, puis réécrite à l'identique. Les types de simulation, absents de `demoScene`, ont été comparés à l'œil.
- Non testé : la migration `3800_studio.sql`, le démarrage du serveur et le rendu à l'écran (aucun dessin dans ce lot).

## Changements partagés demandés
- `server/migrations/3800_studio.sql` → nouveau fichier, contenu exact du §3.1 du cadrage. Aucun code du lot 0 ne s'en sert.
- `server/internal/features/all/all.go` → lancer `go run ./tools/genfeatures` **depuis la racine du dépôt**. Seul ajout attendu, après `shell` : `_ "github.com/maxb1906/regie/server/internal/features/studio"`. La commande réécrit aussi `agent/internal/modules/all/all.go` sans en changer le contenu (fins de ligne) : le restaurer.
- `.github/workflows/ci.yml`, ligne `node --test` → ajouter `"src/features/topology/studio/**/*.test.ts"`, avec les guillemets.

## Interfaces et stubs
**Go (lots 1 et 2)**
- Types : `Scene`, `Device`, `Rack`, `Cable`, `CableEnd`, `Port`, `FaceSpec`, `Placement`, `SimulationInput`, `SimulationLoss`, `SimulationUPS`, `SimulationResult`. Les valeurs « inconnu » sont des pointeurs (`Up`, `VLAN`, `Online`, `MachineID`, `PowerW`…).
- Constantes déjà définies, à ne pas redéclarer : `Side*`, `Media*`, `Form*`, `Source*`, `Zone*`, `Layer*`, `Cable*` (média), `Reason*`.
- `Placement` est une structure plate dont `MarshalJSON` n'écrit que les champs de la zone. En lecture, tous ses champs sont acceptés : le lot 1 valide la zone et les valeurs.
- Les listes ne sont pas protégées par les types : `core.NonNil` reste à la charge des lots 1 et 2, y compris pour `FaceSpec.Ports`.
- Routes : `routes = append(routes, func(r chi.Router, d *deps.Deps) {…})` dans `init()`. Le routeur est partagé : `r.With` ou `r.Group`, jamais `r.Use` directement.

**Géométrie (lots 3, 4, 5 et 6)**, en plus du §4.4
- `portRects(d, box, side): Map<string, Rect>` : cadre de chaque port. `portPoint` en est le centre. Le lot 3 dessine les ports avec ces cadres.
- `portZone(box): Rect` : zone des ports, la même sur les deux faces. Le reste est libre pour le nom, les voyants et les disques. Boîte plate (largeur ≥ 2,5 × hauteur) : les 32 % de gauche sont libres. Boîte haute : le haut est libre, les ports occupent la bande du bas.
- `placementRect(d, place, g): Rect | null` : boîte à une place donnée, pour le fantôme d'un glisser (lot 6).
- `rackUnits(d)` : hauteur en U, actuelle ou proposée selon la forme.
- Tables et constantes : `BENCH_SIZE` (largeur et hauteur par forme sur le plan), `RACK_UNITS` (hauteur proposée en baie), `RACK_FRAME` (30 mm, cadre à dessiner autour du rectangle de la baie), `BENCH_MIN_W`, `BENCH_PAD`, `BENCH_STEP`.
- `racks[id]` est l'espace utile des U, sans le cadre. `bench` va de la surface (bord haut) au sol (bord bas).
- `dropTarget(p, …)` : `p` est le **centre de la boîte de l'appareil**, pas le pointeur. Une place occupée est rendue, pour l'afficher refusée : le lot 6 appelle `fits` avant d'enregistrer.

**Clés de port de `demoScene`** : `alim1`, `alim2` (entrées), `prise1`… (sorties). `alim1` est la valeur par défaut de la migration ; `prise<n>` est une proposition pour le lot 1.

## Hypothèses et écarts au cadrage
- `dropTarget` rend `null` hors zone ou en cas de dépassement de la baie, mais ne vérifie pas le chevauchement : c'est le rôle de `fits`.
- À gauche du plan de travail, l'appareil lâché est calé à `x = 0` au lieu d'être refusé.
- `fits` exige un `x` entier, car le champ est un entier en base et en Go.
- Hauteur en baie d'un CI à placer : `StudioDevice` ne porte pas le `rack_height` de la CMDB, la hauteur vient donc de `RACK_UNITS`. Un appareil passé de la baie au plan de travail perd aussi sa hauteur d'origine. À valider.
- Le commutateur de `demoScene` a 8 ports RJ45 plus un port SFP, pour disposer d'un câble en fibre. Le mini PC n'a pas de source d'alimentation déclarée et `net5` porte un conflit, afin de couvrir ces cas.
- Les tailles de `BENCH_SIZE` et de `RACK_UNITS` sont des ordres de grandeur, modifiables sans toucher au reste.

## Reste à faire
- Rien dans le périmètre du lot.
