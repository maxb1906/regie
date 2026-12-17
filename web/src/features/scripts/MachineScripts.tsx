import { useState } from 'react'
import type { Machine } from '@/app/registry'
import { qs, type Paged } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { dateTime } from '@/lib/format'
import { DataTable } from '@/components/DataTable'
import { JobOutput } from '@/components/JobOutput'
import { Button, JobStatus, Modal, Panel } from '@/components/ui'
import { RunScriptModal } from './RunScriptModal'

export default function MachineScripts({ machine }: { machine: Machine }) {
  const [run, setRun] = useState(false)
  const [open, setOpen] = useState<string | null>(null)
  const jobs = useApi<Paged<any>>(`/api/jobs${qs({ machine_id: machine.id, per_page: 30 })}`, { interval: 10000 })
  return (
    <Panel
      flush
      title="Actions récentes sur cette machine"
      actions={
        <Button variant="primary" icon="play" onClick={() => setRun(true)} disabled={!machine.online}>
          Exécuter un script
        </Button>
      }
    >
      <DataTable
        dense
        rows={jobs.data?.items ?? []}
        rowKey={(j) => j.id}
        onRowClick={(j) => setOpen(j.id)}
        empty="Aucune action lancée sur cette machine."
        columns={[
          { key: 'created_at', label: 'Date', render: (j) => dateTime(j.created_at) },
          { key: 'description', label: 'Action' },
          { key: 'created_by', label: 'Par' },
          { key: 'status', label: 'État', render: (j) => <JobStatus status={j.status} /> },
        ]}
      />
      {run && (
        <RunScriptModal
          targets={{ machine_ids: [machine.id] }}
          onClose={() => {
            setRun(false)
            jobs.reload()
          }}
        />
      )}
      {open && (
        <Modal title="Détail de l’action" size="lg" onClose={() => setOpen(null)}>
          <JobOutput jobId={open} compact />
        </Modal>
      )}
    </Panel>
  )
}
