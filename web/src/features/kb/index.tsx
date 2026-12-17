import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

export default defineFeature({
  id: 'kb',
  nav: [{ path: 'kb', label: 'Base de connaissances', module: 'ticketing', icon: 'book', order: 1.5, perm: 'kb.read' }],
  routes: [
    { path: 'kb', component: lazy(() => import('./KbPage')), perm: 'kb.read' },
    { path: 'kb/new', component: lazy(() => import('./KbEditor')), perm: 'kb.write' },
    { path: 'kb/:id/edit', component: lazy(() => import('./KbEditor')), perm: 'kb.write' },
    { path: 'kb/:id', component: lazy(() => import('./KbArticle')), perm: 'kb.read' },
  ],
  ticketPanels: [{ id: 'kb', order: 10, perm: 'kb.read', component: lazy(() => import('./TicketKbPanel')) }],
})
