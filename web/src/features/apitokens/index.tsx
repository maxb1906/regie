import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

export default defineFeature({
  id: 'apitokens',
  nav: [{ path: 'api', label: 'API', module: 'administration', icon: 'api', order: 4 }],
  routes: [{ path: 'api', component: lazy(() => import('./ApiPage')) }],
})
