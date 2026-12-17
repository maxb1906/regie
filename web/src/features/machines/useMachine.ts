import { useApi } from '@/lib/hooks'
import type { MachineFull } from './MachineDetail'

/** Fiche complète (inventaire inclus) d'une machine, partagée par les onglets. */
export function useMachineFull(id: string) {
  return useApi<MachineFull>(`/api/machines/${id}`)
}
