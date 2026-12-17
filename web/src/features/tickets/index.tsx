import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

export default defineFeature({
  id: 'tickets',
  nav: [
    { path: 'tickets', label: 'Tickets', section: 'support', icon: 'ticket', order: 1, perm: 'tickets.read' },
    { path: 'changes', label: 'Changements', section: 'support', icon: 'change', order: 2, perm: 'tickets.read' },
    { path: 'approvals', label: 'Mes approbations', section: 'support', icon: 'approval', order: 3, perm: 'tickets.read' },
    { path: 'tickets/catalog', label: 'Catalogue de demandes', section: 'support', icon: 'catalog', order: 4, perm: 'settings.admin' },
    { path: 'tickets/settings', label: 'Réglages du support', section: 'support', icon: 'settings', order: 5, perm: 'settings.admin' },
  ],
  routes: [
    { path: 'tickets', component: lazy(() => import('./TicketsPage')), perm: 'tickets.read' },
    { path: 'tickets/catalog', component: lazy(() => import('./CatalogAdmin')), perm: 'settings.admin' },
    { path: 'tickets/settings', component: lazy(() => import('./SupportSettings')), perm: 'settings.admin' },
    { path: 'tickets/:id', component: lazy(() => import('./TicketDetail')), perm: 'tickets.read' },
    { path: 'changes', component: lazy(() => import('./ChangesPage')), perm: 'tickets.read' },
    { path: 'approvals', component: lazy(() => import('./ApprovalsPage')), perm: 'tickets.read' },
  ],
  machineTabs: [{ id: 'tickets', label: 'Tickets', order: 61, perm: 'tickets.read', component: lazy(() => import('./MachineTickets')) }],
})
