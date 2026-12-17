# Console web de Régie

React 19 + React Router 7 + Vite 8 + TypeScript. Le build est écrit dans
`../server/internal/webui/dist` et embarqué dans le binaire `regie-server`
(`go:embed`) : la console ne demande aucun serveur web séparé.

```
npm install
npm run dev        # http://localhost:5173, /api relayé vers 127.0.0.1:8080
npm run typecheck
npm run build      # puis reconstruire regie-server
```

La politique CSP du serveur interdit tout chargement externe : polices
(Atkinson Hyperlegible, Barlow Condensed) et icônes sont embarquées.

## Ajouter une fonctionnalité

Chaque fonctionnalité vit dans `src/features/<nom>/` et exporte par défaut, depuis
`index.tsx`, un objet `defineFeature({...})`. Il n'y a **aucune liste centrale à
modifier** : `src/app/registry.ts` découvre les dossiers avec
`import.meta.glob('../features/*/index.tsx', { eager: true })`.

```tsx
// src/features/exemple/index.tsx
import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

export default defineFeature({
  id: 'exemple',
  // Entrées du menu latéral : section parc | actions | surveillance | administration
  nav: [{ path: 'exemple', label: 'Exemple', section: 'actions', icon: 'scripts', order: 50, perm: 'scripts.read' }],
  // Routes (chargées à la demande). `perm` : la page affiche « Accès refusé » sans ce droit.
  routes: [{ path: 'exemple', component: lazy(() => import('./ExemplePage')), perm: 'scripts.read' }],
  // Onglets ajoutés à la fiche machine (reçoivent la prop `machine`).
  machineTabs: [{ id: 'exemple', label: 'Exemple', order: 60, perm: 'scripts.read', os: ['windows'], component: lazy(() => import('./ExempleTab')) }],
})
```

Les permissions sont celles du serveur (`machines.read`, `scripts.run`…, `*` pour
l'administrateur) ; `useAuth().can(perm)` sert à masquer les boutons d'action.
Le serveur reste seul juge : masquer un bouton n'est pas un contrôle d'accès.

## Briques partagées

| Fichier | Rôle |
|---|---|
| `lib/api.ts` | client typé : cookie de session, en-tête CSRF, erreurs `ApiError`, `qs()`, `upload()` avec progression |
| `lib/hooks.ts` | `useApi(url, {interval})`, `useDebounced`, `useStored` |
| `lib/format.ts` | dates, durées, tailles, libellés OS (français) |
| `components/ui.tsx` | boutons, badges, champs, `Modal`, `Confirm` (saisie du nom pour les actions sensibles), `Tabs`, notifications (`useToast`, `useAction`) |
| `components/DataTable.tsx` | tableau triable, sélection multiple, `Pager` pour la pagination serveur |
| `components/TargetPicker.tsx` | sélecteur de cibles machines / groupes / sites / tout le parc (structure `core.Targets` du serveur) |
| `components/JobOutput.tsx` | suivi d'un job en direct (SSE `/api/jobs/{id}/events`) |
| `components/LineChart.tsx` | courbes SVG des métriques |

## Identité visuelle

Thème « régie de théâtre » : navigation bleu encre (le rideau), plateau gris
clair, ambre « projecteur » pour l'action principale et le focus clavier, vert
scène et rouge alarme pour l'état des machines. Le tableau de bord représente le
parc en **plan de feu** : un projecteur par machine, regroupé par groupe.
Thème sombre automatique (préférence système) ou forcé depuis la barre du haut.
Les variables sont en tête de `src/styles.css`.
