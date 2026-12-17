import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

export default defineFeature({
  id: 'agents',
  nav: [{ path: 'agents', label: 'Installer l’agent', module: 'parc', icon: 'enroll', order: 6, perm: 'agents.enroll' }],
  routes: [{ path: 'agents', component: lazy(() => import('./AgentsPage')), perm: 'agents.enroll' }],
})
