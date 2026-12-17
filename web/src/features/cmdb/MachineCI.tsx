import type { Machine } from '@/app/registry'
import { useApi } from '@/lib/hooks'
import { Empty, Loading } from '@/components/ui'
import { CIView } from './CIDetail'

export default function MachineCI({ machine }: { machine: Machine }) {
  const r = useApi<any>(`/api/cmdb/machines/${machine.id}/ci`)
  if (r.loading) return <Loading />
  if (!r.data) return <Empty title="Pas encore de CI">Le CI de cette machine est créé à la prochaine synchronisation de la CMDB (après inventaire).</Empty>
  return <CIView id={r.data.id} embedded />
}
