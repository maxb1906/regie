import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

export default defineFeature({
  id: 'shell',
  machineTabs: [
    { id: 'terminal', label: 'Terminal', order: 50, perm: 'terminal.use', component: lazy(() => import('./Terminal')) },
    { id: 'files', label: 'Fichiers', order: 55, perm: 'files.read', component: lazy(() => import('./Files')) },
  ],
})
