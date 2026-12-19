import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

const perm = ['tickets.config.workflows', 'tickets.config.priorities', 'tickets.config.queues', 'tickets.config.forms', 'tickets.config.publish']
const page = lazy(() => import('./ConfigPage'))

export default defineFeature({
  id: 'ticketconfig',
  nav: [{ path: 'tickets/config', label: 'Configuration du ticketing', module: 'ticketing', icon: 'settings', order: 5, perm }],
  routes: [
    { path: 'tickets/config', component: page, perm },
    { path: 'tickets/config/:section', component: page, perm },
    { path: 'tickets/config/:section/:key', component: page, perm },
  ],
})
