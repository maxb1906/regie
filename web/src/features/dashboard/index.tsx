import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

export default defineFeature({
  id: 'dashboard',
  nav: [{ path: '', label: 'Tableau de bord', section: 'parc', icon: 'dashboard', order: 1, perm: 'monitoring.read' }],
  routes: [{ path: '', component: lazy(() => import('./Dashboard')), perm: 'monitoring.read' }],
})
