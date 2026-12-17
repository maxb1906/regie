import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

export default defineFeature({
  id: 'power',
  machineTabs: [{ id: 'power', label: 'Alimentation', order: 85, perm: 'power.use', component: lazy(() => import('./MachinePower')) }],
})
