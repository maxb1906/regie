import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

export default defineFeature({
  id: 'diag',
  nav: [{ path: 'diag', label: 'Diagnostic', module: 'administration', icon: 'pulse', order: 6, perm: 'settings.admin' }],
  routes: [{ path: 'diag', component: lazy(() => import('./DiagPage')), perm: 'settings.admin' }],
})
