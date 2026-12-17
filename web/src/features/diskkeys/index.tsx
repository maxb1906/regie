import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

export default defineFeature({
  id: 'diskkeys',
  machineTabs: [{ id: 'encryption', label: 'Chiffrement', order: 36, perm: 'machines.read', component: lazy(() => import('./MachineEncryption')) }],
})
