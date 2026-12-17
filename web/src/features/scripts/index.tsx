import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

export default defineFeature({
  id: 'scripts',
  nav: [
    { path: 'scripts', label: 'Scripts', section: 'actions', icon: 'scripts', order: 10, perm: 'scripts.read' },
    { path: 'schedules', label: 'Planifications', section: 'actions', icon: 'jobs', order: 11, perm: 'scripts.read' },
  ],
  routes: [
    { path: 'scripts', component: lazy(() => import('./ScriptsPage')), perm: 'scripts.read' },
    { path: 'schedules', component: lazy(() => import('./SchedulesPage')), perm: 'scripts.read' },
  ],
  machineTabs: [{ id: 'scripts', label: 'Scripts', order: 40, perm: 'scripts.run', component: lazy(() => import('./MachineScripts')) }],
})
