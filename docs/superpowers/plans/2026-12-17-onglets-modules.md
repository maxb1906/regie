# Navigation par onglets de module — plan d'implémentation

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** remplacer la colonne de navigation de la console par des onglets de module en haut et une rangée de pages du module actif.

**Architecture:** `registry.ts` déclare la liste ordonnée des modules ; chaque `NavItem` porte un `module`. Une fonction pure (`web/src/app/modules.ts`) déduit l'entrée et le module actifs de l'adresse ; `Layout.tsx` affiche les deux rangées et mémorise la dernière page par module.

**Tech Stack:** React 19, react-router-dom 7, TypeScript, CSS maison ; tests de la logique pure avec `node --test` (Node 26 lit le TypeScript sans compilation).

**Spec:** `docs/superpowers/specs/2026-12-17-onglets-modules-design.md`

## Global Constraints

- Aucune adresse de page ne change.
- Modules, dans cet ordre : `dashboard` « Tableau de bord », `parc` « Parc », `ticketing` « Ticketing », `cmdb` « CMDB », `automatisation` « Automatisation », `surveillance` « Surveillance », `administration` « Administration ».
- Rien côté serveur, agent, base ni portail.

## Review Focus

- Adresse d'une fiche (`/machines/abc`) → onglet Parc et page Machines allumés, pas « Tableau de bord » (chemin vide `''` préfixe de tout).
- `/tickets/catalog` → « Catalogue de demandes », pas « Tickets » (plus long préfixe gagne).
- `/machinesX` ne doit pas correspondre à `machines` (préfixe par segment entier).
- Dernière page mémorisée devenue interdite ou disparue → retomber sur la première page visible du module.
- `/account` et adresse inconnue → aucun onglet allumé, pas de plantage.

---

### Task 1: Résolution du module actif

**Files:** Create `web/src/app/modules.ts`, `web/src/app/modules.test.ts`

**Interfaces — Produces:**
- `matchNav<T extends { path: string }>(items: T[], pathname: string): T | undefined` — entrée dont le chemin est le plus long préfixe **par segments** de `pathname` (`''` ne correspond qu'à `/`).

- [ ] Tests (`node --test web/src/app/modules.test.ts`) : `/` → `''` ; `/machines/abc` → `machines` ; `/tickets/catalog` → `tickets/catalog` ; `/tickets/42` → `tickets` ; `/machinesX` → undefined ; `/account` → undefined.
- [ ] Implémenter, tests verts.

### Task 2: Registre et déclarations des fonctionnalités

**Files:** Modify `web/src/app/registry.ts`, les 16 `web/src/features/*/index.tsx` qui déclarent `nav`.

- `export type Module = 'dashboard' | 'parc' | 'ticketing' | 'cmdb' | 'automatisation' | 'surveillance' | 'administration'`
- `export const modules: { id: Module; label: string; icon: IconName }[]` (icônes : dashboard, machines, ticket, cmdb, scripts, alerts, settings).
- `NavItem.section` → `NavItem.module: Module`. Répartition et ordre conformes à la spec (Prise en main dans Parc ; Topologie dans CMDB ; Catalogue logiciel, Configuration, Historique dans Automatisation).
- [ ] `npx tsc -p tsconfig.json --noEmit` sans erreur.

### Task 3: Coquille à onglets

**Files:** Modify `web/src/app/Layout.tsx`, `web/src/styles.css`

- Barre du haut : marque, recherche, thème, compte ; dessous `nav[aria-label="Modules"]` (onglets visibles selon `can`), puis `nav[aria-label="Pages du module"]` si le module a plus d'une page.
- Clic sur un onglet → dernière page du module (`useStored('regie.lastPage', {})`, chemin complet avec `search`) si elle est encore visible pour l'utilisateur, sinon première page visible.
- `aria-current="page"` sur l'onglet et la page actifs ; suppression de `.sidebar`, `.menu-btn`, `.scrim`, `menu-open`.
- Mobile : rangées en `overflow-x: auto`, sans retour à la ligne.
- [ ] Typage + build ; parcours dans le navigateur (clair/sombre, 375 px, fiche machine, rôle restreint si possible).

### Task 4: Version 1.4.0

**Files:** Create `docs/releases/1.4.0.md` ; Modify `docs/CHANGELOG-lots.md` ; note vault `Réalisation v1.4.md`.
- [ ] Rebuild du serveur embarquant la console (`server/internal/webui/dist`), `git checkout web/tsconfig.tsbuildinfo`.
