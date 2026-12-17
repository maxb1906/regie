import { useState } from 'react'
import type { Machine } from '@/app/registry'
import { qs, type Paged } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { Pager } from '@/components/DataTable'
import { ErrorBox, Panel } from '@/components/ui'
import { AuditTable, type AuditEntry } from './AuditPage'

export default function MachineAudit({ machine }: { machine: Machine }) {
  const [page, setPage] = useState(1)
  const r = useApi<Paged<AuditEntry>>(`/api/audit${qs({ machine_id: machine.id, page, per_page: 50 })}`)
  return (
    <Panel flush title="Actions menées sur cette machine">
      <ErrorBox error={r.error} />
      <AuditTable rows={r.data?.items ?? []} showMachine={false} />
      {r.data && <Pager page={page} perPage={50} total={r.data.total} onPage={setPage} />}
    </Panel>
  )
}
