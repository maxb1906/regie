import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

export default defineFeature({
  id: 'probes',
  nav: [{ path: 'probes', label: 'Sondes', module: 'surveillance', icon: 'pulse', order: 2, perm: 'monitoring.read' }],
  routes: [
    { path: 'probes', component: lazy(() => import('./ProbesPage')), perm: 'monitoring.read' },
    { path: 'probes/:id', component: lazy(() => import('./ProbeDetail')), perm: 'monitoring.read' },
  ],
  widgets: [{ id: 'probes.down', label: 'Sondes en échec', description: 'Ping, TCP, HTTP, TLS et SNMP qui ne répondent plus.', perm: 'monitoring.read', size: 1, order: 31, component: lazy(() => import('./widgets').then((m) => ({ default: m.ProbesDown }))) }],
  machineTabs: [{ id: 'supervision', label: 'Maintenance', order: 26, perm: 'machines.read', component: lazy(() => import('./MachineSupervision')) }],
})
