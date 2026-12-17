import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

export default defineFeature({
  id: 'admin',
  nav: [
    { path: 'users', label: 'Utilisateurs', section: 'administration', icon: 'users', order: 1, perm: 'users.admin' },
    { path: 'audit', label: 'Journal d’audit', section: 'administration', icon: 'audit', order: 2, perm: 'audit.read' },
    { path: 'settings', label: 'Réglages', section: 'administration', icon: 'settings', order: 3, perm: 'settings.admin' },
  ],
  routes: [
    { path: 'users', component: lazy(() => import('./UsersPage')), perm: 'users.admin' },
    { path: 'audit', component: lazy(() => import('./AuditPage')), perm: 'audit.read' },
    { path: 'settings', component: lazy(() => import('./SettingsPage')), perm: 'settings.admin' },
  ],
  machineTabs: [{ id: 'audit', label: 'Journal', order: 95, perm: 'audit.read', component: lazy(() => import('./MachineAudit')) }],
})
