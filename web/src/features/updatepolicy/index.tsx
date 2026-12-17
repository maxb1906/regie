import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

export default defineFeature({
  id: 'updatepolicy',
  nav: [{ path: 'updates', label: 'Politique de mise à jour', section: 'surveillance', icon: 'rings', order: 3, perm: 'updatepolicy.read' }],
  routes: [{ path: 'updates', component: lazy(() => import('./UpdatePolicyPage')), perm: 'updatepolicy.read' }],
})
