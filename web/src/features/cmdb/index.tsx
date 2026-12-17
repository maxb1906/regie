import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

export default defineFeature({
  id: 'cmdb',
  nav: [
    { path: 'cmdb', label: 'CMDB', section: 'parc', icon: 'cmdb', order: 20, perm: 'cmdb.read' },
    { path: 'cmdb/contacts', label: 'Contacts', section: 'parc', icon: 'contacts', order: 21, perm: 'cmdb.read' },
    { path: 'cmdb/assets', label: 'Licences et contrats', section: 'parc', icon: 'license', order: 22, perm: 'cmdb.read' },
  ],
  routes: [
    { path: 'cmdb', component: lazy(() => import('./CMDBPage')), perm: 'cmdb.read' },
    { path: 'cmdb/ci/:id', component: lazy(() => import('./CIDetail')), perm: 'cmdb.read' },
    { path: 'cmdb/contacts', component: lazy(() => import('./ContactsPage')), perm: 'cmdb.read' },
    { path: 'cmdb/contacts/:id', component: lazy(() => import('./ContactDetail')), perm: 'cmdb.read' },
    { path: 'cmdb/assets', component: lazy(() => import('./AssetsPage')), perm: 'cmdb.read' },
  ],
  machineTabs: [{ id: 'cmdb', label: 'CMDB', order: 60, perm: 'cmdb.read', component: lazy(() => import('./MachineCI')) }],
})
