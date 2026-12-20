# Rapport — Lot 3 : Console, façades

## Statut
Terminé — les 13 formes sont dessinées à l'avant et à l'arrière, avec ports et états, et vérifiées dans un navigateur.

## Périmètre effectivement touché
Tout est créé, rien d'existant n'est modifié.
- `web/src/features/topology/studio/faces/Faceplate.tsx` : composant exposé, nom, voyant, marques et pastilles
- `web/src/features/topology/studio/faces/PortShape.tsx` : un port, sa souris et son clavier
- `web/src/features/topology/studio/faces/chassis.tsx` : carrosserie et décor des 13 formes
- `web/src/features/topology/studio/faces/parts.tsx` : grilles, ventilateurs, disques, prises USB
- `web/src/features/topology/studio/faces/layout.ts` et `layout.test.ts` : logique pure et ses tests
- `web/src/features/topology/studio/faces/faces.css`
- `RAPPORT-LOT-3.md`

## Livré
- **Formes** : chacune a un signe propre (mur de briques du pare-feu, verre noir de la box, ondes de la borne, disques, écran d'onduleur, prises rondes, cassettes d'imprimante, cube de l'appareil générique…). Trois teintes de carrosserie. Oreilles et trous de fixation en baie.
- **Ports** : actif = prise verte remplie et voyants pleins ; inactif = trou vide barré ; inconnu = contour en tirets. Triangle bleu pour la liaison montante. Repère court dans la prise. Infobulle : nom, état, débit, VLAN.
- **États** : pastilles d'alertes (triangle rouge) et d'incidents (rond orange) ; hors ligne = décor et ports atténués, contour en tirets, marque « Hors ligne » ; perdu = hachures et contour rouges, marque « Perdu ».
- **Clavier** : Tab, Entrée et Espace sur les ports quand `onPort` est fourni, avec anneau de focus visible.
- **Nom** : réduit, puis tronqué avec « … ». Le nom complet est dans l'infobulle. L'adresse IP s'affiche entière ou pas du tout.
- **Calques** : les ports de l'autre calque s'estompent.
- Clair et sombre corrects. Aucun logo, aucune image, aucune dépendance.

## Tests
- `npx tsc -p tsconfig.json --noEmit` : passé.
- `node --test "src/features/topology/studio/**/*.test.ts"` : 28 passés, 0 échec, dont 11 pour ce lot. Un test vérifie que nom, décor et ports ne se chevauchent jamais, pour chaque forme, de 0 à 52 ports, sur les deux faces, en baie et sur le plan.
- **Rendu regardé dans Chrome sans fenêtre**, sur une page d'essai temporaire (supprimée) :
  - les 13 formes, avant et arrière : plan de travail et baie, en clair et en sombre ;
  - les états en ligne, hors ligne, perdu, sélectionné, port actif et les trois calques, en clair et en sombre, sur cinq formes : serveur, commutateur 48 ports, panneau, mini PC et box, plus la borne ;
  - `demoScene` : avant en clair, arrière en sombre.
- **Vraies touches et vrais clics** sur `demoScene` : Tab, Entrée et clic appellent `onPort` avec la bonne clé, sans erreur dans la console. La touche Espace n'a pas été essayée.
- Page d'essai construite par Vite hors du dépôt : passé. Le `vite build` complet n'a pas été lancé : rien n'importe encore `Faceplate`.
- Non testé : l'export PNG, un lecteur d'écran, Firefox et Safari, la fluidité avec 10 baies.

## Changements partagés demandés
- Aucun. `layout.test.ts` est déjà couvert par le motif `"src/features/topology/studio/**/*.test.ts"` demandé par le lot 0 pour `ci.yml`.

## Interfaces et stubs
- **Exposé** : `import { Faceplate } from './faces/Faceplate'`, props exactes du §4.5. La feuille de style est importée par le composant. Type `FaceplateProps` exporté.
- **Pour le lot 6** :
  - Un port cliquable arrête `pointerdown` et `click` : ni glisser ni sélection d'appareil ne partent d'un port. Sans `onPort`, tout remonte.
  - Un port estompé par le calque n'est ni cliquable ni atteint par Tab ; l'événement remonte à l'appareil.
  - Repères dans le DOM : `data-ci` sur la façade, `data-port` sur chaque port.
  - `selected` dessine un contour de 2,5 px à l'écran, quel que soit le zoom, à l'intérieur de la boîte.
  - `Faceplate` est mémorisé (`memo`) : garder `box` et `onPort` stables entre deux rendus pour en profiter.
  - Le SVG parent ne doit pas avoir `role="img"`, sinon les ports disparaissent pour un lecteur d'écran.
- **Consommé** : `portRects` et `portZone` de `geometry.ts`. `portPoint` est le centre des mêmes cadres : câbles et ports coïncident.

## Hypothèses et écarts au cadrage
- **Prise d'alimentation sans état** : contour plein et non en tirets, car c'est le cas courant. Son infobulle n'affiche ni débit ni VLAN.
- **Décor dans la zone des ports** : quand les ports n'occupent qu'une partie de `portZone`, ou n'existent pas sur cette face, le décor prend la place restante. Il ne passe jamais sous un port.
- **Rien d'inventé** : voyants de disques éteints, aucun niveau de charge sur l'onduleur. L'écran montre seulement la puissance maximale, si elle est saisie.
- **Place très réduite** (mini PC vu de l'arrière) : la marque perd son texte, puis disparaît si deux pastilles prennent la ligne. Le contour et l'atténuation restent.
- **Perdu et hors ligne à la fois** : seule la marque « Perdu » s'affiche ; l'infobulle dit les deux.
- **Trois teintes fixes** hors variables : brique, cristaux liquides, contacts dorés. Les variables d'accent et d'état auraient laissé croire à un état.
- Les correctifs en attente (`patches`) n'ont pas de pastille : le cadrage ne demande que les alertes et les incidents.

## Reste à faire
- Rien dans le périmètre du lot. Contrôler l'export PNG au lot 6.
