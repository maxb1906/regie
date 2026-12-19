import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { useApi } from '@/lib/hooks'
import { ago, dateTime } from '@/lib/format'
import { DataTable } from '@/components/DataTable'
import { Button, ErrorBox, PageHeader, Panel } from '@/components/ui'
import { TicketType, Variant } from '@/components/itsm'
import { DecisionModal } from './parts'

export default function ApprovalsPage() {
  const nav = useNavigate()
  const [decide, setDecide] = useState<{ t: any; d: 'approved' | 'rejected' } | null>(null)
  const r = useApi<any[]>('/api/approvals/mine', { interval: 60000 })
  return (
    <div className="page">
      <PageHeader title="Mes approbations" subtitle="Demandes du catalogue et changements qui attendent votre décision." />
      <Panel flush>
        <ErrorBox error={r.error} />
        <DataTable
          rows={r.data ?? []}
          rowKey={(a) => a.id}
          onRowClick={(a) => nav(`/tickets/${a.id}`)}
          empty={r.loading ? 'Chargement…' : 'Rien à approuver pour l’instant.'}
          columns={[
            { key: 'ref', label: 'Réf.', render: (a) => <span className="mono small">{a.ref}</span> },
            { key: 'step', label: 'Étape', render: (a) => a.step_label || <TicketType t={a} /> },
            { key: 'title', label: 'Titre', render: (a) => <span className="cell-main">{a.title}</span> },
            { key: 'change_type', label: 'Type', render: (a) => <span className="row"><TicketType t={a} /> <Variant t={a} /></span> },
            { key: 'planned_start', label: 'Fenêtre', render: (a) => (a.planned_start ? dateTime(a.planned_start) : '') },
            { key: 'requester', label: 'Demandé par' },
            { key: 'due_at', label: 'Avant le', render: (a) => (a.due_at ? dateTime(a.due_at) : '') },
            { key: 'since', label: 'Depuis', render: (a) => <span className="muted small">{ago(a.since)}</span> },
            {
              key: 'act',
              label: '',
              align: 'right',
              render: (a) => (
                <span className="row" style={{ justifyContent: 'flex-end', flexWrap: 'nowrap' }} onClick={(e) => e.stopPropagation()}>
                  <Button onClick={() => setDecide({ t: a, d: 'approved' })}>Approuver</Button>
                  <Button variant="ghost" onClick={() => setDecide({ t: a, d: 'rejected' })}>
                    Refuser
                  </Button>
                </span>
              ),
            },
          ]}
        />
      </Panel>
      {decide && <DecisionModal ticket={decide.t} decision={decide.d} onClose={() => setDecide(null)} onDone={r.reload} />}
    </div>
  )
}
