import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

export default defineFeature({
  id: 'jobs',
  nav: [{ path: 'jobs', label: 'Historique des actions', module: 'automatisation', icon: 'jobs', order: 5, perm: 'jobs.read' }],
  routes: [
    { path: 'jobs', component: lazy(() => import('./JobsPage')), perm: 'jobs.read' },
    { path: 'jobs/:id', component: lazy(() => import('./JobPage')), perm: 'jobs.read' },
  ],
})
