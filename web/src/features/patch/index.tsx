import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

export default defineFeature({
  id: 'patch',
  nav: [{ path: 'patches', label: 'Mises à jour système', section: 'surveillance', icon: 'patch', order: 2, perm: 'patch.read' }],
  routes: [{ path: 'patches', component: lazy(() => import('./PatchesPage')), perm: 'patch.read' }],
  machineTabs: [{ id: 'patches', label: 'Mises à jour', order: 30, perm: 'patch.read', component: lazy(() => import('./MachinePatches')) }],
})
