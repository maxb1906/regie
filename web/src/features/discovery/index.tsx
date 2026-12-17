import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

export default defineFeature({
  id: 'discovery',
  nav: [{ path: 'discovery', label: 'Découverte réseau', module: 'parc', icon: 'discovery', order: 5, perm: 'discovery.read' }],
  routes: [{ path: 'discovery', component: lazy(() => import('./DiscoveryPage')), perm: 'discovery.read' }],
})
