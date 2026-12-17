import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

export default defineFeature({
  id: 'reports',
  nav: [{ path: 'reports', label: 'Rapports', module: 'surveillance', icon: 'report', order: 9, perm: 'reports.read' }],
  routes: [{ path: 'reports', component: lazy(() => import('./ReportsPage')), perm: 'reports.read' }],
})
