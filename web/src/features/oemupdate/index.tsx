import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

export default defineFeature({
  id: 'oemupdate',
  machineTabs: [{ id: 'oem', label: 'Pilotes et BIOS', order: 46, perm: 'patch.read', os: ['windows'], component: lazy(() => import('./MachineOEM')) }],
})
