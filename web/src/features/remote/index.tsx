import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

export default defineFeature({
  id: 'remote',
  nav: [{ path: 'remote', label: 'Prise en main', section: 'actions', icon: 'remote', order: 40, perm: 'remote.use' }],
  routes: [{ path: 'remote', component: lazy(() => import('./RemotePage')), perm: 'remote.use' }],
  machineTabs: [{ id: 'remote', label: 'Prise en main', order: 45, perm: 'machines.read', component: lazy(() => import('./MachineRemote')) }],
})
