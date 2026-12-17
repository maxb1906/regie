import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

export default defineFeature({
  id: 'patch',
  nav: [{ path: 'patches', label: 'Mises à jour système', module: 'surveillance', icon: 'patch', order: 2, perm: 'patch.read' }],
  routes: [{ path: 'patches', component: lazy(() => import('./PatchesPage')), perm: 'patch.read' }],
  widgets: [{ id: 'patch.kev', label: 'CVE exploitées (KEV)', description: 'Vulnérabilités activement exploitées présentes sur le parc.', perm: 'patch.read', size: 2, order: 30, component: lazy(() => import('./widgets').then((m) => ({ default: m.KevCves }))) }],
  machineTabs: [{ id: 'patches', label: 'Mises à jour', order: 30, perm: 'patch.read', component: lazy(() => import('./MachinePatches')) }],
})
