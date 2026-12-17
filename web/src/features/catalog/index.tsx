import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

export default defineFeature({
  id: 'catalog',
  nav: [{ path: 'catalog', label: 'Catalogue logiciel', section: 'actions', icon: 'catalog', order: 15, perm: 'catalog.read' }],
  routes: [{ path: 'catalog', component: lazy(() => import('./CatalogPage')), perm: 'catalog.read' }],
})
