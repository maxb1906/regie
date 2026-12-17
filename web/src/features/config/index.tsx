import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

export default defineFeature({
  id: 'config',
  nav: [{ path: 'config', label: 'Configuration', module: 'automatisation', icon: 'config', order: 4, perm: 'config.read' }],
  routes: [{ path: 'config', component: lazy(() => import('./ConfigPage')), perm: 'config.read' }],
  machineTabs: [{ id: 'policies', label: 'Configuration', order: 35, perm: 'config.read', component: lazy(() => import('./MachinePolicies')) }],
})
