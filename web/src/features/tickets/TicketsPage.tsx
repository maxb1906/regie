import { useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { qs, type Paged } from '@/lib/api'
import { useApi, useDebounced } from '@/lib/hooks'
import { ago } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { DataTable, Pager, type Sort } from '@/components/DataTable'
import { Button, Check, ErrorBox, FilterPills, Notice, PageHeader, Panel, SearchBox, Select } from '@/components/ui'
import { Figure, Figures, Priority, Sla, TicketStatus, TicketType, useTicketConfig, useTicketUsers, type TicketConfig } from '@/components/itsm'
import { NewTicket } from './NewTicket'
import { Kanban } from './Kanban'
import { TicketPreview } from './TicketPreview'
import { Tags } from './parts'

export function TicketTable({ rows, loading, onOpen, activeKey }: { rows: any[]; loading?: boolean; onOpen: (t: any) => void; activeKey?: string | null }) {
  return (
    <DataTable
      dense
      rows={rows}
      rowKey={(t) => t.id}
      onRowClick={onOpen}
      activeKey={activeKey}
      empty={loading ? 'Chargement…' : 'Aucun ticket.'}
      columns={[
        { key: 'ref', label: 'Réf.', render: (t) => <span className="mono small">{t.ref}</span> },
        { key: 'priority', label: 'Prio.', render: (t) => <Priority p={t.priority} t={t} /> },
        {
          key: 'title',
          label: 'Titre',
          render: (t) => (
            <span>
              <span className="cell-main">{t.title}</span>
              {t.tags?.length > 0 && <Tags tags={t.tags} />}
              <div className="cell-sub">
                <TicketType t={t} />
                {t.category && ` · ${t.category}`}
                {t.requester_name && ` · ${t.requester_name}`}
              </div>
            </span>
          ),
        },
        { key: 'status', label: 'Statut', render: (t) => <TicketStatus s={t.status} t={t} /> },
        { key: 'sla', label: 'SLA', render: (t) => <Sla s={t.sla} due={t.resolve_due} /> },
        { key: 'assignee', label: 'Assigné', render: (t) => t.assignee_name ?? <span className="muted">{t.queue_name ?? '—'}</span> },
        { key: 'updated_at', label: 'Activité', render: (t) => <span className="muted small">{ago(t.updated_at)}</span> },
      ]}
    />
  )
}

/** Intitulé d'un chiffre : accord connu pour les types livrés, neutre pour les autres. */
export const openLabel = (t: { key: string; label: string; plural?: string }) =>
  t.label === 'Incident' ? 'Incidents ouverts' : t.label === 'Demande' ? 'Demandes ouvertes' : `${t.plural || t.label} en cours`

/** Filtres de statut : regroupements, puis statuts des workflows des types affichés. Un même libellé ne paraît qu'une fois. */
export function statusOptions(cfg: TicketConfig | null, type: string) {
  const keys = type.split(',')
  const flows = new Set((cfg?.types ?? []).filter((t) => keys.includes(t.key)).flatMap((t) => (t.variants?.length ? t.variants.map((v) => v.workflow) : [t.workflow ?? ''])))
  const byLabel = new Map<string, Set<string>>()
  for (const k of flows) for (const st of cfg?.workflows[k]?.statuses ?? []) byLabel.set(st.label, (byLabel.get(st.label) ?? new Set()).add(st.key))
  return [
    { value: 'open', label: 'Ouverts' },
    { value: 'done', label: 'Terminés' },
    { value: 'all', label: 'Tous' },
    ...[...byLabel].map(([label, set]) => ({ value: [...set].join(','), label })),
  ]
}

export default function TicketsPage() {
  const { can } = useAuth()
  const nav = useNavigate()
  const [sp, setSp] = useSearchParams()
  const [q, setQ] = useState('')
  const dq = useDebounced(q)
  const [page, setPage] = useState(1)
  const [peek, setPeek] = useState<string | null>(null)
  const [sort, setSort] = useState<Sort>({ key: 'priority', dir: 'asc' })
  const cfg = useTicketConfig()
  const types = (cfg?.types ?? []).filter((t) => !t.archived)
  // Par défaut, tout sauf les types planifiés : les changements ont leur propre écran.
  const planned = types.filter((t) => t.planned).map((t) => t.key)
  const base = types.length ? types.filter((t) => !t.planned).map((t) => t.key).join(',') : 'incident,request'
  const type = sp.get('type') ?? base
  const status = sp.get('status') ?? 'open'
  const assignee = sp.get('assignee') ?? ''
  const queue = sp.get('queue_id') ?? ''
  const breached = sp.get('sla') === 'breached'
  const board = sp.get('view') === 'kanban'
  const boardType = type.split(',').filter((x) => !planned.includes(x)).join(',')
  const stats = useApi<any>('/api/tickets/stats', { interval: 60000 })
  const tag = sp.get('tag') ?? ''
  const statuses = statusOptions(cfg, type)
  const queues = useApi<any[]>('/api/tickets/queues')
  const users = useTicketUsers()
  const r = useApi<Paged<any>>(
    board ? null : `/api/tickets${qs({ q: dq, type, status, assignee, queue_id: queue, tag, sla: breached ? 'breached' : '', page, per_page: 50, sort: sort.key, dir: sort.dir })}`,
    { interval: 60000 },
  )
  const setParam = (k: string, v: string) => {
    const n = new URLSearchParams(sp)
    if (v) n.set(k, v)
    else n.delete(k)
    if (k !== 'new') n.delete('new')
    setSp(n, { replace: true })
    setPage(1)
  }
  const s = stats.data
  const creating = sp.get('new')

  return (
    <div className="page">
      <PageHeader
        title="Tickets"
        subtitle="Incidents et demandes, avec leurs délais de service."
        actions={
          <>
            <div className="row" style={{ gap: 2 }} role="group" aria-label="Affichage">
              <Button variant={board ? 'ghost' : 'default'} aria-pressed={!board} onClick={() => setParam('view', '')}>
                Liste
              </Button>
              <Button variant={board ? 'default' : 'ghost'} aria-pressed={board} onClick={() => setParam('view', 'kanban')}>
                Tableau
              </Button>
            </div>
            {can('tickets.write') && (
              <Button variant="primary" icon="plus" onClick={() => setParam('new', base.split(',')[0])}>
                Nouveau ticket
              </Button>
            )}
          </>
        }
      />
      {s && (
        <Figures>
          {types.filter((t) => !t.planned && t.active).slice(0, 4).map((t) => (
            <Figure key={t.key} label={openLabel(t)} value={s.by_type?.[t.key] ?? 0} to={`/tickets?type=${t.key}`} />
          ))}
          <Figure label="Non assignés" value={s.unassigned} tone="warn" to="/tickets?assignee=none" />
          <Figure label="Pour moi" value={s.mine} to="/tickets?assignee=me" />
          <Figure label="SLA dépassés" value={s.breached} tone="bad" to="/tickets?sla=breached" />
          <Figure label="À approuver" value={s.my_approvals} tone="warn" to="/approvals" />
          <Figure label="Résolus sur 7 jours" value={s.resolved_week} />
        </Figures>
      )}
      <Panel flush>
        <div className="panel-body toolbar">
          <SearchBox value={q} onChange={(v) => { setQ(v); setPage(1) }} placeholder="Référence, titre, demandeur" />
          <Select
            aria-label="Type"
            style={{ width: 'auto' }}
            value={type}
            onChange={(e) => setParam('type', e.target.value)}
            options={[
              ...(planned.length ? [{ value: base, label: types.filter((t) => !t.planned).length === 2 ? types.filter((t) => !t.planned).map((t, i) => (i ? (t.plural || t.label).toLowerCase() : t.plural || t.label)).join(' et ') : 'Hors changements' }] : []),
              ...types.filter((t) => t.key !== base).map((t) => ({ value: t.key, label: t.plural || t.label })),
              { value: types.map((t) => t.key).join(','), label: 'Tous les types' },
            ].filter((o, i, l) => l.findIndex((x) => x.value === o.value) === i)}
          />
          {!board && <Select
            aria-label="Statut"
            style={{ width: 'auto' }}
            value={status}
            onChange={(e) => setParam('status', e.target.value)}
            options={statuses}
          />}
          <Select
            aria-label="Assigné"
            style={{ width: 'auto' }}
            value={assignee}
            onChange={(e) => setParam('assignee', e.target.value)}
            options={[
              { value: '', label: 'Tous les techniciens' },
              { value: 'me', label: 'Moi' },
              { value: 'none', label: 'Non assignés' },
              ...(users.data ?? []).filter((u: any) => u.can_assign).map((u: any) => ({ value: u.id, label: u.display_name || u.username })),
            ]}
          />
          <Select
            aria-label="File"
            style={{ width: 'auto' }}
            value={queue}
            onChange={(e) => setParam('queue_id', e.target.value)}
            options={[{ value: '', label: 'Toutes les files' }, ...(queues.data ?? []).map((x) => ({ value: x.id, label: `${x.name} (${x.open})` }))]}
          />
          {(cfg?.tags.length ?? 0) > 0 && (
            <Select aria-label="Étiquette" style={{ width: 'auto' }} value={tag} onChange={(e) => setParam('tag', e.target.value)} options={[{ value: '', label: 'Toutes les étiquettes' }, ...(cfg?.tags ?? []).map((x) => ({ value: x.key, label: x.label }))]} />
          )}
          <Check label="SLA dépassé" checked={breached} onChange={(v) => setParam('sla', v ? 'breached' : '')} />
          {!board && <Select
            aria-label="Tri"
            style={{ width: 'auto' }}
            value={`${sort.key}|${sort.dir}`}
            onChange={(e) => {
              const [key, dir] = e.target.value.split('|')
              setSort({ key, dir: dir as 'asc' | 'desc' })
            }}
            options={[
              { value: 'priority|asc', label: 'Priorité' },
              { value: 'due|asc', label: 'Échéance SLA' },
              { value: 'created_at|desc', label: 'Plus récents' },
              { value: 'updated_at|desc', label: 'Dernière activité' },
            ]}
          />}
        </div>
        <div className="panel-body pills-bar">
          <FilterPills
            items={[
              ...(type !== base ? [{ key: 'type', label: <>Type : {type.split(',').map((x) => types.find((t) => t.key === x)?.label ?? x).join(', ')}</>, onRemove: () => setParam('type', '') }] : []),
              ...(status !== 'open' && !board ? [{ key: 'status', label: <>Statut : {statuses.find((x) => x.value === status)?.label.toLowerCase() ?? status}</>, onRemove: () => setParam('status', '') }] : []),
              ...(assignee
                ? [{ key: 'assignee', label: <>Assigné : {assignee === 'me' ? 'moi' : assignee === 'none' ? 'personne' : ((users.data ?? []).find((u: any) => u.id === assignee)?.display_name ?? '…')}</>, onRemove: () => setParam('assignee', '') }]
                : []),
              ...(queue ? [{ key: 'queue', label: <>File : {(queues.data ?? []).find((x) => x.id === queue)?.name ?? '…'}</>, onRemove: () => setParam('queue_id', '') }] : []),
              ...(tag ? [{ key: 'tag', label: <>Étiquette : {cfg?.tags.find((x) => x.key === tag)?.label ?? tag}</>, onRemove: () => setParam('tag', '') }] : []),
              ...(breached ? [{ key: 'sla', label: 'SLA dépassé', onRemove: () => setParam('sla', '') }] : []),
            ]}
            onClear={() => {
              const n = new URLSearchParams()
              if (board) n.set('view', 'kanban')
              setSp(n, { replace: true })
            }}
          />
        </div>
        {!board && (
          <>
            <ErrorBox error={r.error} onRetry={r.reload} />
            <TicketTable rows={r.data?.items ?? []} loading={r.loading} onOpen={(t) => setPeek(t.id)} activeKey={peek} />
            {r.data && <Pager page={page} perPage={r.data.per_page} total={r.data.total} onPage={setPage} />}
          </>
        )}
      </Panel>
      {board &&
        (boardType ? (
          <Kanban filters={{ q: dq, type: boardType, assignee, queue_id: queue, tag, sla: breached ? 'breached' : '' }} />
        ) : (
          <Notice>Le tableau ne couvre pas les tickets planifiés : les changements suivent leur propre circuit (CAB).</Notice>
        ))}
      {peek && <TicketPreview id={peek} onClose={() => setPeek(null)} />}
      {creating && (
        <NewTicket
          type={creating}
          ciId={sp.get('ci')}
          requesterId={sp.get('requester')}
          onClose={() => setParam('new', '')}
          onCreated={(t) => nav(`/tickets/${t.id}`)}
        />
      )}
    </div>
  )
}
