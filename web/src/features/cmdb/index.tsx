import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

export default defineFeature({
  id: 'cmdb',
  nav: [
    { path: 'cmdb', label: 'Éléments de configuration', module: 'cmdb', icon: 'cmdb', order: 1, perm: 'cmdb.read' },
    { path: 'cmdb/contacts', label: 'Contacts', module: 'cmdb', icon: 'contacts', order: 2, perm: 'cmdb.read' },
    { path: 'cmdb/assets', label: 'Licences et contrats', module: 'cmdb', icon: 'license', order: 3, perm: 'cmdb.read' },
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
