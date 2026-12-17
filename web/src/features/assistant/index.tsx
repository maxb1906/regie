import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

export default defineFeature({
  id: 'assistant',
  nav: [{ path: 'assistant', label: 'Assistant IA', module: 'administration', icon: 'sparkle', order: 5, perm: 'settings.admin' }],
  routes: [{ path: 'assistant', component: lazy(() => import('./SettingsPage')) }],
  ticketPanels: [{ id: 'assistant', order: 50, perm: 'tickets.read', component: lazy(() => import('./TicketAssistant')) }],
})
