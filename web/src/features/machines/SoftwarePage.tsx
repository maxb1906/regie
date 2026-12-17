import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { qs } from '@/lib/api'
import { useApi, useDebounced } from '@/lib/hooks'
import { DataTable } from '@/components/DataTable'
import { ErrorBox, PageHeader, Panel, SearchBox } from '@/components/ui'

export default function SoftwarePage() {
  const [q, setQ] = useState('')
  const dq = useDebounced(q)
  const navigate = useNavigate()
  const r = useApi<any[]>(`/api/software${qs({ q: dq })}`)
  return (
    <div className="page">
      <PageHeader title="Logiciels installés" subtitle="Tous les logiciels relevés par l’inventaire, avec le nombre de machines concernées par version." />
      <Panel flush>
        <div className="panel-body toolbar">
          <SearchBox value={q} onChange={setQ} placeholder="Nom ou éditeur" />
        </div>
        <ErrorBox error={r.error} />
        <DataTable
          dense
          rows={r.data ?? []}
          rowKey={(s) => `${s.name}|${s.version}|${s.publisher}`}
          onRowClick={(s) => navigate(`/machines?software=${encodeURIComponent(s.name)}`)}
          empty={r.loading ? 'Chargement…' : 'Aucun logiciel trouvé.'}
          columns={[
            { key: 'name', label: 'Logiciel', sortable: true, render: (s) => <span className="cell-main">{s.name}</span> },
            { key: 'version', label: 'Version', sortable: true, render: (s) => <span className="mono">{s.version || '—'}</span> },
            { key: 'publisher', label: 'Éditeur', sortable: true },
            { key: 'machines', label: 'Machines', sortable: true, align: 'right' },
          ]}
        />
      </Panel>
    </div>
  )
}
