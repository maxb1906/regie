# Régie 1.4 — Navigation par onglets de module

## Intention

La console présente toutes ses pages (24) dans une seule colonne à gauche, découpée en 5 rubriques. L'utilisateur veut des **onglets bien distincts**, un par domaine (gestion du parc, ticketing, CMDB…), pour travailler dans un domaine à la fois sans voir tout le reste.

## Objectifs

- Une rangée d'onglets de module dans la barre du haut ; sous elle, une seconde rangée avec les pages du module actif.
- Plus de colonne latérale : le contenu prend toute la largeur.
- Découpage :
  - **Tableau de bord** : l'accueil, seul (pas de seconde rangée).
  - **Parc** : Machines, Sites et groupes, Logiciels installés, Prise en main, Découverte réseau, Installer l'agent.
  - **Ticketing** : Tickets, Changements, Mes approbations, Catalogue de demandes, Réglages du support.
  - **CMDB** : Éléments de configuration, Contacts, Licences et contrats, Topologie.
  - **Automatisation** : Scripts, Planifications, Catalogue logiciel, Configuration, Historique des actions.
  - **Surveillance** : Alertes, Mises à jour système, Politique de mise à jour.
  - **Administration** : Utilisateurs, Journal d'audit, Réglages, Mise à jour de Régie.
- Cliquer sur un onglet ramène à la dernière page visitée dans ce module (mémorisée dans le navigateur), sinon à sa première page.
- Une fiche détaillée (`machines/:id`, `tickets/:id`, `cmdb/ci/:id`, `jobs/:id`…) allume l'onglet de son module et la page parente.
- Un onglet dont l'utilisateur ne voit aucune page disparaît ; les pages refusées restent masquées comme aujourd'hui.
- Mobile : les deux rangées défilent horizontalement ; le bouton menu et le voile disparaissent.

## Non-objectifs

- Aucune adresse ne change (favoris et liens partagés restent valides).
- Rien côté serveur, agent ou base ; le portail libre-service n'est pas touché.
- Les onglets de la fiche machine ne changent pas.

## Contraintes

- Le mécanisme d'extension reste : chaque fonctionnalité déclare ses entrées de menu dans son `index.tsx`, sans liste centrale de pages. Seule la liste des modules (`registry.ts`) est centrale, comme l'était celle des rubriques.
- Accessibilité : navigation au clavier, `aria-current` sur l'onglet et la page actifs, lien d'évitement conservé.

## Approches envisagées

1. **Onglets de module en haut + pages en seconde rangée, sans colonne** — retenue : c'est la séparation nette demandée, et le contenu gagne la largeur de la colonne.
2. Onglets en haut + colonne gauche réduite aux pages du module : moins de changement visuel, mais garde une colonne pour 3 à 6 entrées.
3. Page d'accueil par module (tuiles) : un clic de plus pour chaque page.

## Réalisation (choix du constructeur)

- `Section` devient `Module` (`dashboard`, `parc`, `ticketing`, `cmdb`, `automatisation`, `surveillance`, `administration`) avec libellé et icône ; chaque `NavItem` déclare son module.
- Le module actif se déduit de l'adresse : entrée de menu dont le chemin est le plus long préfixe de l'adresse courante.
- Versions : 1.4.0, notes dans `docs/releases/1.4.0.md` et `docs/CHANGELOG-lots.md`.
