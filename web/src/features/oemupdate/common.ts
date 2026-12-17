import { api } from '@/lib/api'

export interface OEMTargets {
  machine_ids?: string[]
  group_ids?: string[]
}

export const oemActions = {
  status: 'Vérifier l’outil',
  install_tool: 'Installer l’outil',
  scan: 'Analyser',
  apply: 'Installer les mises à jour',
} as const

export type OEMAction = keyof typeof oemActions

export const runOEM = (action: OEMAction, targets: OEMTargets) =>
  api.post<{ job_id: string; machines: number; skipped: number }>('/api/oemupdate', { action, targets })
