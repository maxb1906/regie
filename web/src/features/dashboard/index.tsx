import { lazy } from 'react'
import { defineFeature } from '@/app/registry'

const w = (name: 'Plot' | 'Figures' | 'Disks' | 'Absent' | 'Breakdown') => lazy(() => import('./widgets').then((m) => ({ default: m[name] })))

export default defineFeature({
  id: 'dashboard',
  nav: [{ path: '', label: 'Tableau de bord', module: 'dashboard', icon: 'dashboard', order: 1, perm: 'monitoring.read' }],
  routes: [{ path: '', component: lazy(() => import('./Dashboard')), perm: 'monitoring.read' }],
  widgets: [
    { id: 'plot', label: 'Plan de feu du parc', description: 'Chaque machine, en ligne ou en alerte, regroupée par groupe.', size: 4, byDefault: true, order: 0, component: w('Plot') },
    { id: 'figures', label: 'Chiffres clés', description: 'Alertes, machines hors ligne, mises à jour, politiques et jobs en échec.', size: 4, byDefault: true, order: 1, component: w('Figures') },
    { id: 'disks', label: 'Disques presque pleins', description: 'Volumes remplis à plus de 85 %.', size: 1, byDefault: true, order: 10, component: w('Disks') },
    { id: 'absent', label: 'Machines absentes', description: 'Pas de nouvelles depuis plus de 7 jours.', size: 1, byDefault: true, order: 11, component: w('Absent') },
    { id: 'breakdown', label: 'Répartition', description: 'Systèmes d’exploitation et jobs du jour.', size: 2, byDefault: true, order: 12, component: w('Breakdown') },
  ],
})
