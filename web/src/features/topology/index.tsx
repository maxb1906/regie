import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

export default defineFeature({
  id: 'topology',
  nav: [{ path: 'topology', label: 'Topologie', section: 'parc', icon: 'topology', order: 23, perm: 'cmdb.read' }],
  routes: [{ path: 'topology', component: lazy(() => import('./TopologyPage')), perm: 'cmdb.read' }],
})
