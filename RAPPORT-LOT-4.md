# Rapport — Lot 4 : Console, câbles

## Statut
Terminé — tous les critères d'acceptation sont couverts. Le rendu a été vérifié dans Chrome avec des façades provisoires, pas encore avec celles du lot 3.

## Périmètre effectivement touché
- `web/src/features/topology/studio/cables/route.ts` (créé) : tracé pur, sans React
- `web/src/features/topology/studio/cables/route.test.ts` (créé)
- `web/src/features/topology/studio/cables/CableLayer.tsx` (créé)
- `web/src/features/topology/studio/cables/cables.css` (créé)
- `RAPPORT-LOT-4.md` (créé)

## Livré
- **Tracé** : orthogonal, à coins arrondis. En baie, le câble longe le bord de son propre appareil, puis le montant. Il passe sous la surface du plan de travail. Deux baies voisines sont reliées par leur intervalle, deux baies éloignées par le sol.
- **Parallèles décalés** : chaque câble a sa voie. Quand un montant est trop chargé, les voies se resserrent et tous les câbles de la scène s'affinent.
- **Types** : cuivre bleu, fibre verte à cœur clair, alimentation orange et plus épaisse.
- **Conflit** : rouge, tirets longs et repère « ! ». **Perte** : pointillé atténué et croix. Les deux figurent aussi dans le libellé et l'infobulle.
- **Faces** : un câble branché uniquement de l'autre côté est atténué. S'il relie les deux faces, seul le morceau posé sur l'appareil branché de l'autre côté l'est.
- **Survol, sélection, focus** : le câble passe au premier plan avec un halo, les autres s'estompent.
- **Clic** : zone de 12 px à tout zoom. Les ports de la face affichée y sont percés, ils restent donc cliquables sous un câble.
- **Clavier** : Tab, puis Entrée ou Espace. Libellé : « SW-BAIE-01 · 2 → NAS-01 · lan1. Cuivre ».
- Câble masqué, appareil absent ou à placer, port introuvable : rien n'est dessiné, sans erreur.

## Tests
- `npx tsc -p tsconfig.json --noEmit` : passé.
- `node --test "src/features/topology/studio/**/*.test.ts"` : 31 passés (14 pour ce lot, 17 du lot 0), 0 échec.
- Les tests couvrent notamment les extrémités exactes, l'absence de segment diagonal et l'absence de superposition, sur la scène de démonstration et sur une scène de 200 câbles.
- Chrome sans fenêtre, page d'essai temporaire (port 5184, supprimée, serveur arrêté) :
  - avant et arrière, clair et sombre, calque alimentation, simulation, 4 baies et 200 câbles ;
  - ports : 5 points testés par port, aucun masqué par un câble, y compris dézoomé ;
  - zone cliquable mesurée : 13 px. Clic, second clic, Tab et Entrée : corrects. Aucune erreur dans la console ;
  - 200 câbles : calcul du tracé d'environ 6 ms (mesuré sous Node) ; en survol continu, 6 ms par image en médiane, 17 ms au 95e centile.
- `npx vite build` n'a pas été lancé : aucun écran n'importe encore ces fichiers.

## Changements partagés demandés
- `.github/workflows/ci.yml` → `src/features/topology/studio/cables/route.test.ts` dans la ligne `node --test`. Déjà couvert si `studio/**/*.test.ts` y est ajouté, comme prévu au §3.
- Aucune dépendance, aucun ajout à `styles.css`.

## Interfaces et stubs
- `import { CableLayer } from './cables/CableLayer'` : export **nommé**, props exactes du §4.5.
- À savoir pour le lot 6 :
  - poser `<CableLayer>` **après** les façades, dans le même repère ;
  - garder `scene`, `geometry` et `lost` stables d'un rendu à l'autre (`useMemo`) : en changer recalcule les câbles ;
  - cliquer le câble déjà sélectionné appelle `onSelect(null)` ;
  - le clic sur un câble ne remonte pas au SVG parent, mais `pointerdown` remonte : un déplacement de la vue commencé sur un câble peut finir en clic ;
  - `selected` attend un identifiant de câble. Un identifiant d'appareil est sans effet ;
  - Échap n'est pas géré ici.
- `route.ts` exporte aussi `routeCables`, `splitBySide`, `portHoles`, `inLayer`, `isLost` et `allocateLanes`.

## Hypothèses et écarts au cadrage
- Les câbles sortent à droite des baies, sauf si la gauche évite un long détour : le nom de l'appareil est à gauche.
- Les câbles reliant des baies éloignées occupent jusqu'à 210 mm sous le sol, dans la marge de `RACK_GAP`. Ne rien y écrire.
- Un port avant et un port arrière peuvent être au même endroit, puisque la vue n'est pas en miroir. Leurs câbles partent alors du même point, puis se séparent.
- Le calque ne change pas le tracé : masquer l'alimentation laisse des voies vides, mais aucun câble ne bouge.

## Reste à faire
- Rien dans le périmètre du lot.
- Limites connues : sur un commutateur 48 ports en 1U, les câbles se chevauchent le long de la façade, faute de place, et se distinguent au survol. Les repères de deux câbles voisins peuvent se toucher.
- À l'assemblage (lot 6) : revoir le rendu par-dessus les vraies façades du lot 3.
