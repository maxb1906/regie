import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

export default defineFeature({
  id: 'topology',
  nav: [{ path: 'topology', label: 'Topologie', module: 'cmdb', icon: 'topology', order: 4, perm: 'cmdb.read' }],
  routes: [{ path: 'topology', component: lazy(() => import('./TopologyPage')), perm: 'cmdb.read' }],
})
