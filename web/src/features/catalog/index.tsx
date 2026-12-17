import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

export default defineFeature({
  id: 'catalog',
  nav: [{ path: 'catalog', label: 'Catalogue logiciel', module: 'automatisation', icon: 'catalog', order: 3, perm: 'catalog.read' }],
  routes: [{ path: 'catalog', component: lazy(() => import('./CatalogPage')), perm: 'catalog.read' }],
})
