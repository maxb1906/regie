import { useNavigate } from 'react-router-dom'
import { useApi } from '@/lib/hooks'
import { ago, dateTime } from '@/lib/format'
import { DataTable } from '@/components/DataTable'
import { Badge, ErrorBox, PageHeader, Panel } from '@/components/ui'
import { changeType, ticketType } from '@/components/itsm'

export default function ApprovalsPage() {
  const nav = useNavigate()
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
            { key: 'type', label: 'Nature', render: (a) => (a.kind === 'cab' ? 'Décision CAB' : ticketType[a.type]) },
            { key: 'title', label: 'Titre', render: (a) => <span className="cell-main">{a.title}</span> },
            { key: 'change_type', label: 'Type', render: (a) => a.change_type && (() => { const [t, l] = changeType[a.change_type] ?? ['muted', a.change_type]; return <Badge tone={t}>{l}</Badge> })() },
            { key: 'planned_start', label: 'Fenêtre', render: (a) => (a.planned_start ? dateTime(a.planned_start) : '') },
            { key: 'requester', label: 'Demandé par' },
            { key: 'since', label: 'Depuis', render: (a) => <span className="muted small">{ago(a.since)}</span> },
          ]}
        />
      </Panel>
    </div>
  )
}
