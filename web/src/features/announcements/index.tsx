import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

export default defineFeature({
  id: 'announcements',
  nav: [{ path: 'announcements', label: 'Annonces', module: 'ticketing', icon: 'megaphone', order: 1.6, perm: 'tickets.read' }],
  routes: [{ path: 'announcements', component: lazy(() => import('./AnnouncementsPage')), perm: 'tickets.read' }],
  banners: [{ id: 'outages', perm: 'tickets.read', component: lazy(() => import('./panels')) }],
  ticketPanels: [{ id: 'announcements', order: 1, perm: 'tickets.read', component: lazy(() => import('./panels').then((m) => ({ default: m.TicketAnnouncements }))) }],
  ciPanels: [{ id: 'announcements', perm: 'tickets.read', component: lazy(() => import('./panels').then((m) => ({ default: m.CIAnnouncements }))) }],
  widgets: [{ id: 'announcements.current', label: 'Annonces', description: 'Pannes en cours et maintenances à venir.', perm: 'tickets.read', size: 2, order: 22, component: lazy(() => import('./widgets').then((m) => ({ default: m.CurrentAnnouncements }))) }],
})
