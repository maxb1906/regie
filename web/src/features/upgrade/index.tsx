import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

export default defineFeature({
  id: 'upgrade',
  nav: [{ path: 'upgrade', label: 'Mise à jour de Régie', section: 'administration', icon: 'download', order: 4, perm: 'settings.admin' }],
  routes: [{ path: 'upgrade', component: lazy(() => import('./UpgradePage')), perm: 'settings.admin' }],
  banners: [{ id: 'upgrade', perm: 'settings.admin', component: lazy(() => import('./UpgradeBanner')) }],
})
