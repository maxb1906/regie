import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

export default defineFeature({
  id: 'scripts',
  nav: [
    { path: 'scripts', label: 'Scripts', module: 'automatisation', icon: 'scripts', order: 1, perm: 'scripts.read' },
    { path: 'schedules', label: 'Planifications', module: 'automatisation', icon: 'jobs', order: 2, perm: 'scripts.read' },
  ],
  routes: [
    { path: 'scripts', component: lazy(() => import('./ScriptsPage')), perm: 'scripts.read' },
    { path: 'schedules', component: lazy(() => import('./SchedulesPage')), perm: 'scripts.read' },
  ],
  machineTabs: [{ id: 'scripts', label: 'Scripts', order: 40, perm: 'scripts.run', component: lazy(() => import('./MachineScripts')) }],
})
