import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

export default defineFeature({
  id: 'monitoring',
  nav: [{ path: 'alerts', label: 'Alertes', module: 'surveillance', icon: 'alerts', order: 1, perm: 'alerts.read' }],
  routes: [{ path: 'alerts', component: lazy(() => import('./AlertsPage')), perm: 'alerts.read' }],
  machineTabs: [
    { id: 'metrics', label: 'Performances', order: 20, perm: 'monitoring.read', component: lazy(() => import('./tabs/Metrics')) },
    { id: 'services', label: 'Services', order: 22, perm: 'monitoring.read', component: lazy(() => import('./tabs/Services')) },
    { id: 'events', label: 'Journaux', order: 24, perm: 'monitoring.read', component: lazy(() => import('./tabs/Events')) },
  ],
  widgets: [{ id: 'alerts.open', label: 'Alertes ouvertes', description: 'Alertes en cours, les critiques d’abord.', perm: 'alerts.read', size: 2, order: 15, component: lazy(() => import('./widgets').then((m) => ({ default: m.OpenAlerts }))) }],
})
