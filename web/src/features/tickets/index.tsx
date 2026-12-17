import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

export default defineFeature({
  id: 'tickets',
  nav: [
    { path: 'tickets', label: 'Tickets', module: 'ticketing', icon: 'ticket', order: 1, perm: 'tickets.read' },
    { path: 'changes', label: 'Changements', module: 'ticketing', icon: 'change', order: 2, perm: 'tickets.read' },
    { path: 'approvals', label: 'Mes approbations', module: 'ticketing', icon: 'approval', order: 3, perm: 'tickets.read' },
    { path: 'tickets/catalog', label: 'Catalogue de demandes', module: 'ticketing', icon: 'catalog', order: 4, perm: 'settings.admin' },
    { path: 'tickets/settings', label: 'Réglages du support', module: 'ticketing', icon: 'settings', order: 5, perm: 'settings.admin' },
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
  widgets: [
    { id: 'tickets.mine', label: 'Mes tickets', description: 'Vos tickets ouverts, par priorité.', perm: 'tickets.read', size: 2, order: 20, component: lazy(() => import('./widgets').then((m) => ({ default: m.MyTickets }))) },
    { id: 'tickets.figures', label: 'Support', description: 'Incidents, demandes, non assignés et SLA dépassés.', perm: 'tickets.read', size: 2, order: 21, component: lazy(() => import('./widgets').then((m) => ({ default: m.TicketFigures }))) },
  ],
})
