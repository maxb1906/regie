import { useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { qs, type Paged } from '@/lib/api'
import { useApi, useDebounced } from '@/lib/hooks'
import { dateTime } from '@/lib/format'
import { DataTable, Pager } from '@/components/DataTable'
import { ErrorBox, JobStatus, PageHeader, Panel, SearchBox, Select } from '@/components/ui'

export const moduleLabel: Record<string, string> = {
  exec: 'Script',
  inventory: 'Inventaire',
  software: 'Logiciel',
  config: 'Configuration',
  patch: 'Mises à jour',
  remote: 'Prise en main',
  monitor: 'Surveillance',
  files: 'Fichiers',
  discovery: 'Découverte',
  echo: 'Test',
}

export default function JobsPage() {
  const [params, setParams] = useSearchParams()
  const navigate = useNavigate()
  const [q, setQ] = useState('')
  const dq = useDebounced(q)
  const [page, setPage] = useState(1)
  const status = params.get('status') ?? ''
  const module = params.get('module') ?? ''
  const set = (k: string, v: string) => {
    const p = new URLSearchParams(params)
    if (v) p.set(k, v)
    else p.delete(k)
    setParams(p, { replace: true })
    setPage(1)
  }
  const r = useApi<Paged<any>>(`/api/jobs${qs({ q: dq, status, module, page, per_page: 50 })}`, { interval: 10000 })
  return (
    <div className="page">
      <PageHeader title="Historique des actions" subtitle="Chaque action lancée sur le parc : scripts, déploiements, mises à jour, configuration." />
      <Panel flush>
        <div className="panel-body toolbar">
          <SearchBox value={q} onChange={setQ} placeholder="Description ou auteur" />
          <Select
            aria-label="Type"
            style={{ width: 'auto' }}
            value={module}
            onChange={(e) => set('module', e.target.value)}
            options={[{ value: '', label: 'Tous les types' }, ...Object.entries(moduleLabel).map(([value, label]) => ({ value, label }))]}
          />
          <Select
            aria-label="État"
            style={{ width: 'auto' }}
            value={status}
            onChange={(e) => set('status', e.target.value)}
            options={[
              { value: '', label: 'Tous les états' },
              { value: 'running', label: 'En cours' },
              { value: 'success', label: 'Réussi' },
              { value: 'partial', label: 'Partiel' },
              { value: 'failed', label: 'Échec' },
              { value: 'cancelled', label: 'Annulé' },
            ]}
          />
        </div>
        <ErrorBox error={r.error} />
        <DataTable
          rows={r.data?.items ?? []}
          rowKey={(j) => j.id}
          onRowClick={(j) => navigate(`/jobs/${j.id}`)}
          empty={r.loading ? 'Chargement…' : 'Aucune action.'}
          columns={[
            { key: 'created_at', label: 'Date', render: (j) => dateTime(j.created_at) },
            {
              key: 'description',
              label: 'Action',
              render: (j) => (
                <div>
                  <div className="cell-main">{j.description}</div>
                  <div className="cell-sub">
                    {moduleLabel[j.module] ?? j.module}
                    {j.source && j.source !== 'console' ? ` · ${j.source}` : ''}
                  </div>
                </div>
              ),
            },
            { key: 'created_by', label: 'Par' },
            {
              key: 'progress',
              label: 'Machines',
              render: (j) => (
                <span>
                  {j.succeeded}/{j.total}
                  {j.failed > 0 && <span style={{ color: 'var(--alarme)' }}> · {j.failed} échec(s)</span>}
                  {j.pending > 0 && <span className="muted"> · {j.pending} en attente</span>}
                </span>
              ),
            },
            { key: 'status', label: 'État', render: (j) => <JobStatus status={j.status} /> },
          ]}
        />
        {r.data && <Pager page={page} perPage={50} total={r.data.total} onPage={setPage} />}
      </Panel>
    </div>
  )
}
