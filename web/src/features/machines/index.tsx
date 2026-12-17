import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

export default defineFeature({
  id: 'machines',
  nav: [
    { path: 'machines', label: 'Machines', module: 'parc', icon: 'machines', order: 1, perm: 'machines.read' },
    { path: 'groups', label: 'Sites et groupes', module: 'parc', icon: 'groups', order: 2, perm: 'machines.read' },
    { path: 'software', label: 'Logiciels installés', module: 'parc', icon: 'catalog', order: 3, perm: 'machines.read' },
  ],
  routes: [
    { path: 'machines', component: lazy(() => import('./MachinesPage')), perm: 'machines.read' },
    { path: 'machines/:id', component: lazy(() => import('./MachineDetail')), perm: 'machines.read' },
    { path: 'groups', component: lazy(() => import('./GroupsPage')), perm: 'machines.read' },
    { path: 'software', component: lazy(() => import('./SoftwarePage')), perm: 'machines.read' },
  ],
  machineTabs: [
    { id: 'overview', label: 'Vue d’ensemble', order: 0, component: lazy(() => import('./tabs/Overview')) },
    { id: 'software', label: 'Logiciels', order: 10, component: lazy(() => import('./tabs/Software')) },
    { id: 'changes', label: 'Historique', order: 90, component: lazy(() => import('./tabs/Changes')) },
  ],
})
