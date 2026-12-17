import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

export default defineFeature({
  id: 'probes',
  nav: [{ path: 'probes', label: 'Sondes', module: 'surveillance', icon: 'pulse', order: 2, perm: 'monitoring.read' }],
  routes: [
    { path: 'probes', component: lazy(() => import('./ProbesPage')), perm: 'monitoring.read' },
    { path: 'probes/:id', component: lazy(() => import('./ProbeDetail')), perm: 'monitoring.read' },
  ],
  machineTabs: [{ id: 'supervision', label: 'Maintenance', order: 26, perm: 'machines.read', component: lazy(() => import('./MachineSupervision')) }],
})
