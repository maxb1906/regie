# Rapport — Lot 5 : Console, panneaux

## Statut
Terminé — les quatre composants sont livrés et vérifiés dans un navigateur, mais seulement contre des réponses de serveur simulées : les routes des lots 1 et 2 n'existent pas encore.

## Périmètre effectivement touché
Tout est créé, dans `web/src/features/topology/studio/` :
- `panels/Catalogue.tsx`, `panels/Inspector.tsx`, `panels/PortGrid.tsx`, `panels/DeviceForm.tsx`, `panels/LiveBar.tsx`, `panels/panels.css`
- `panels/model.ts`, `panels/model.test.ts` (logique pure)
- `simulate/SimulationPanel.tsx`, `simulate/simulate.css`
- `simulate/group.ts`, `simulate/group.test.ts` (logique pure)
- `RAPPORT-LOT-5.md`, à la racine du dépôt

## Livré
- **Catalogue** : recherche sans accents sur nom, IP, classe, type, fabricant et modèle ; quatre familles avec compteur ; états vides (rien à placer, aucun résultat) avec lien vers la CMDB. 100 lignes à la fois, puis « Afficher plus ».
- **Inspecteur d'appareil** : état, IP, emplacement, liens vers la fiche CI et la machine, grille de ports numérotés, liste « port → appareil · port », énergie et façade modifiables.
  - `face` part à `null` tant que l'opérateur n'a rien choisi. « Revenir à la façade automatique » est proposé.
  - Les clés des ports gardés ne changent pas ; un port ajouté poursuit la numérotation (`gi8` → `gi9`). Un avertissement liste les ports câblés qui disparaîtraient.
- **Inspecteur de câble** : extrémités, type, origine, note, conflit. « Supprimer » pour un câble manuel ou d'alimentation, « Masquer » pour un câble déduit.
- **Bandeau** : en ligne / suivis, alertes, incidents, ports utilisés / total, watts déclarés et nombre d'appareils sans valeur.
- **Simulation** : appareils, câbles ou secteur. Résultat groupé : services, onduleurs avec autonomie, appareils par cause, avertissements. Mention permanente « Estimation, rien n'est coupé pour de vrai ». Fermer appelle `onResult(null)`.
- **Lecture seule** : aucun champ ni bouton d'écriture ; la simulation reste disponible.

## Tests
- `npx tsc -p tsconfig.json --noEmit` : passé.
- `node --test "src/features/topology/studio/**/*.test.ts"` : 42 passés, 0 échec (dont 25 de ce lot).
- Rendu contrôlé dans Chrome sans interface, sur une page d'essai temporaire (port 5185, supprimée depuis) :
  - clair et sombre, édition et lecture seule, scène vide, commutateur de 48 ports, 232 appareils à placer ; à 380 px de large, seuls le bandeau et le catalogue ont été regardés ;
  - corps des `PUT` et `POST`, erreur du serveur, retour à la façade automatique, clic et glisser à la souris ;
  - aucune erreur de console.
- Non vérifié : le vrai serveur, le toucher, un lecteur d'écran, `vite build`.

## Changements partagés demandés
- `web/src/lib/api.ts`, constante `readOnly` : la simulation n'écrit rien, mais tout `POST` réussi annonce un changement et recharge la scène. Remplacer la ligne par :
  ```ts
  const readOnly = /\/(ticket-config\/(check|simulate|import\/preview)|topology\/studio\/simulate)$/
  ```
  Sans cela tout fonctionne, avec un rechargement inutile de la scène à chaque calcul.
- `.github/workflows/ci.yml`, ligne `node --test` : le motif `"src/features/topology/studio/**/*.test.ts"` déjà prévu au §3 couvre les deux fichiers de test de ce lot.

## Interfaces et stubs
Props du §4.5 respectées à l'identique. À savoir pour le **lot 6** :
- **`onRemoveCable` sur un câble déduit déjà masqué** : le bouton s'appelle « Réafficher le câble ». L'appel doit donc envoyer `hidden: !cable.hidden`, et pas toujours `true`.
- **Grille de ports** : un port câblé appelle `onSelectCable` ; un port libre appelle `onPort`, en édition seulement. `activePort` est une clé de port de l'appareil affiché : ne la passer que si le câblage en cours part de cet appareil.
- **`Inspector`** : le câble l'emporte si `device` et `cable` sont fournis. Il ne rend rien si les deux sont `null`.
- **`Catalogue`** : accepte toute la liste et ne garde que `placement === null`. `onDragStart` part dès l'appui (souris ou stylet, bouton gauche) : le lot 6 fixe le seuil de déplacement. Un clic sans déplacement appelle `onDragStart` puis `onPick`. Au doigt, seul `onPick` est appelé, pour laisser défiler la liste.
- **`SimulationPanel`** : appelle aussi `onResult(null)` quand il est démonté. Le garder monté pour conserver le résultat. `selected` peut être un CI ou un câble ; il est présélectionné à l'ouverture, puis proposé par un bouton.
- **Mise en page** : chaque panneau remplit la hauteur de son conteneur (`height: 100%`). Largeur, position et tiroir reviennent à `StudioView`. Essayé à 280 px (catalogue) et 340 px (autres).

Pour le **lot 1** :
- Une `face` saisie part avec `up: null`, `speed_mbps: 0` et `vlan: null`, pour ne pas figer un relevé. Si le serveur ne rajoute pas l'état SNMP par clé de port à la lecture, une façade manuelle n'affiche plus l'état de ses ports.
- Bornes de saisie de la console : 96 RJ45, 32 SFP, 4 alimentations, 48 prises, 60 baies, 100 000 W, 1 000 000 Wh. Le serveur doit les accepter.
- Les clés envoyées à défaut d'existantes sont `port1`, `sfp1`, `alim1`, `prise1`.

## Hypothèses et écarts au cadrage
- **« En ligne / total »** : le total ne compte que les appareils dont l'état est connu ; les autres sont indiqués « sans suivi ». À valider.
- **Bandeau limité aux appareils placés** : des centaines de postes à placer fausseraient les totaux.
- **Watts « sans valeur »** : panneau de brassage, multiprise et onduleur ne sont pas comptés comme des manques.
- **Ports utilisés** : ports réseau seulement, câblés (hors câbles masqués) ou relevés actifs.
- **Avertissement de port câblé** : il n'empêche pas d'enregistrer.
- **Simulation** : recalculée à chaque choix, pas quand la scène change ; le bouton « Recalculer » sert à cela. Un service présent dans `services` et `lost` n'est affiché qu'une fois.
- **Brouillon non enregistré** : sélectionner un autre appareil l'abandonne sans demander.

## Reste à faire
- Rien dans le périmètre. Essai avec les vraies routes à faire une fois les lots 1 et 2 fusionnés.
