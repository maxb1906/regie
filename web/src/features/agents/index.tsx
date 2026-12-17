import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

export default defineFeature({
  id: 'agents',
  nav: [{ path: 'agents', label: 'Installer l’agent', section: 'parc', icon: 'enroll', order: 5, perm: 'agents.enroll' }],
  routes: [{ path: 'agents', component: lazy(() => import('./AgentsPage')), perm: 'agents.enroll' }],
})
