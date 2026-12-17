import { useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { api, qs, type Paged } from '@/lib/api'
import { useApi, useDebounced } from '@/lib/hooks'
import { ago, osLabel } from '@/lib/format'
import type { Machine } from '@/app/registry'
import { useAuth } from '@/app/auth'
import { DataTable, Pager, type Column, type Sort } from '@/components/DataTable'
import { Button, ErrorBox, Meter, OnlineDot, PageHeader, Panel, SearchBox, Select, useAction } from '@/components/ui'
import { RunScriptModal } from '@/features/scripts/RunScriptModal'

export default function MachinesPage() {
  const [params, setParams] = useSearchParams()
  const navigate = useNavigate()
  const { can } = useAuth()
  const [q, setQ] = useState(params.get('q') ?? '')
  const dq = useDebounced(q)
  const [page, setPage] = useState(1)
  const [sort, setSort] = useState<Sort>({ key: 'hostname', dir: 'asc' })
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [runOpen, setRunOpen] = useState(false)
  const { run, busy } = useAction()
  const filters = {
    group_id: params.get('group_id') ?? '',
    os: params.get('os') ?? '',
    online: params.get('online') ?? '',
    software: params.get('software') ?? '',
  }
  const setFilter = (k: string, v: string) => {
    const p = new URLSearchParams(params)
    if (v) p.set(k, v)
    else p.delete(k)
    setParams(p, { replace: true })
    setPage(1)
  }
  const groups = useApi<any[]>('/api/groups')
  const query = qs({ q: dq, ...filters, page, per_page: 50, sort: sort.key, dir: sort.dir })
  const list = useApi<Paged<Machine>>(`/api/machines${query}`, { interval: 30000 })

  const cols: Column<Machine>[] = [
    {
      key: 'hostname',
      label: 'Machine',
      sortable: true,
      render: (m) => (
        <div>
          <div className="cell-main">{m.hostname}</div>
          <div className="cell-sub">{m.model ?? ''}</div>
        </div>
      ),
    },
    { key: 'online', label: 'État', sortable: true, render: (m) => <OnlineDot online={m.online} /> },
    { key: 'group', label: 'Groupe', sortable: true, render: (m) => m.group_name ?? <span className="muted">—</span> },
    {
      key: 'os',
      label: 'Système',
      sortable: true,
      render: (m) => (
        <div>
          <div>{m.os_name || osLabel[m.os]}</div>
          <div className="cell-sub">{m.os_version}</div>
        </div>
      ),
    },
    { key: 'ip', label: 'Adresse IP', sortable: true, render: (m) => <span className="mono">{m.ip || '—'}</span> },
    { key: 'user', label: 'Utilisateur', sortable: true, render: (m) => m.logged_user || <span className="muted">—</span> },
    { key: 'cpu', label: 'CPU', sortable: true, render: (m) => (m.online ? <Meter value={m.cpu_pct} /> : <span className="muted">—</span>) },
    { key: 'mem', label: 'Mémoire', sortable: true, render: (m) => (m.online ? <Meter value={m.mem_pct} /> : <span className="muted">—</span>) },
    { key: 'last_seen', label: 'Dernier contact', sortable: true, render: (m) => (m.online ? <span className="muted">maintenant</span> : ago(m.last_seen)) },
  ]

  const ids = [...selected]
  return (
    <div className="page">
      <PageHeader
        title="Machines"
        subtitle={list.data ? `${list.data.total.toLocaleString('fr-FR')} machine(s) dans votre périmètre` : undefined}
        actions={
          <>
            <a className="btn" href={`/api/machines/export.csv${qs({ q: dq, ...filters })}`}>
              Exporter en CSV
            </a>
            {can('agents.enroll') && (
              <Button variant="primary" icon="plus" onClick={() => navigate('/agents')}>
                Ajouter des machines
              </Button>
            )}
          </>
        }
      />
      <Panel flush>
        <div className="panel-body toolbar">
          <SearchBox
            value={q}
            onChange={(v) => {
              setQ(v)
              setPage(1)
            }}
            placeholder="Nom, IP, utilisateur, numéro de série…"
          />
          <Select
            aria-label="Groupe"
            value={filters.group_id}
            onChange={(e) => setFilter('group_id', e.target.value)}
            options={[{ value: '', label: 'Tous les groupes' }, ...(groups.data ?? []).map((g) => ({ value: g.id, label: g.name }))]}
            style={{ width: 'auto' }}
          />
          <Select
            aria-label="Système"
            value={filters.os}
            onChange={(e) => setFilter('os', e.target.value)}
            options={[
              { value: '', label: 'Tous les systèmes' },
              { value: 'windows', label: 'Windows' },
              { value: 'linux', label: 'Linux' },
              { value: 'darwin', label: 'macOS' },
            ]}
            style={{ width: 'auto' }}
          />
          <Select
            aria-label="État"
            value={filters.online}
            onChange={(e) => setFilter('online', e.target.value)}
            options={[
              { value: '', label: 'En ligne et hors ligne' },
              { value: 'true', label: 'En ligne' },
              { value: 'false', label: 'Hors ligne' },
            ]}
            style={{ width: 'auto' }}
          />
          {filters.software && (
            <button className="chip" onClick={() => setFilter('software', '')}>
              Logiciel : {filters.software} ✕
            </button>
          )}
        </div>
        {selected.size > 0 && (
          <div className="panel-body toolbar" style={{ borderTop: '1px solid var(--line)', background: 'var(--surface-2)' }}>
            <strong>{selected.size} sélectionnée(s)</strong>
            {can('scripts.run') && (
              <Button icon="play" onClick={() => setRunOpen(true)}>
                Exécuter un script
              </Button>
            )}
            {can('machines.write') && (
              <Button
                icon="refresh"
                busy={busy}
                onClick={() =>
                  run(async () => {
                    for (const id of ids) await api.post(`/api/machines/${id}/inventory/refresh`)
                  }, 'Actualisation de l’inventaire demandée')
                }
              >
                Actualiser l’inventaire
              </Button>
            )}
            <Button variant="ghost" onClick={() => setSelected(new Set())}>
              Désélectionner
            </Button>
          </div>
        )}
        <ErrorBox error={list.error} onRetry={list.reload} />
        <DataTable
          rows={list.data?.items ?? []}
          columns={cols}
          rowKey={(m) => m.id}
          onRowClick={(m) => navigate(`/machines/${m.id}`)}
          sort={sort}
          onSort={(s) => {
            setSort(s)
            setPage(1)
          }}
          selectable
          selected={selected}
          onSelect={setSelected}
          empty={list.loading ? 'Chargement…' : 'Aucune machine ne correspond à ces critères.'}
        />
        {list.data && <Pager page={page} perPage={50} total={list.data.total} onPage={setPage} />}
      </Panel>
      {runOpen && <RunScriptModal targets={{ machine_ids: ids }} onClose={() => setRunOpen(false)} />}
    </div>
  )
}
