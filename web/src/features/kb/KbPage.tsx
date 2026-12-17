import { useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { qs, type Paged } from '@/lib/api'
import { useApi, useDebounced } from '@/lib/hooks'
import { ago } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { DataTable, Pager } from '@/components/DataTable'
import { Badge, Button, ErrorBox, PageHeader, Panel, SearchBox, Select } from '@/components/ui'

export function KindBadge({ a }: { a: { kind: string; ke_status?: string } }) {
  if (a.kind !== 'known_error') return null
  return <Badge tone={a.ke_status === 'fixed' ? 'ok' : 'warn'}>{a.ke_status === 'fixed' ? 'erreur connue corrigée' : 'erreur connue'}</Badge>
}

export function Visibility({ a }: { a: { public: boolean; status: string } }) {
  return (
    <>
      {a.status === 'draft' && <Badge tone="muted">brouillon</Badge>} <Badge tone={a.public ? 'info' : 'muted'}>{a.public ? 'portail' : 'interne'}</Badge>
    </>
  )
}

export default function KbPage() {
  const { can } = useAuth()
  const nav = useNavigate()
  const [sp, setSp] = useSearchParams()
  const [q, setQ] = useState(sp.get('q') ?? '')
  const dq = useDebounced(q)
  const [page, setPage] = useState(1)
  const kind = sp.get('kind') ?? ''
  const status = sp.get('status') ?? ''
  const pub = sp.get('public') ?? ''
  const settings = useApi<any>('/api/tickets/settings')
  const category = sp.get('category') ?? ''
  const r = useApi<Paged<any>>(`/api/kb${qs({ q: dq, kind, status, public: pub, category, page, per_page: 50 })}`)
  const set = (k: string, v: string) => {
    const n = new URLSearchParams(sp)
    if (v) n.set(k, v)
    else n.delete(k)
    setSp(n, { replace: true })
    setPage(1)
  }
  return (
    <div className="page">
      <PageHeader
        title="Base de connaissances"
        subtitle="Procédures pour les techniciens, articles publiés sur le portail et erreurs connues."
        actions={
          can('kb.write') && (
            <>
              <Button icon="warning" onClick={() => nav('/kb/new?kind=known_error')}>
                Nouvelle erreur connue
              </Button>
              <Button variant="primary" icon="plus" onClick={() => nav('/kb/new')}>
                Nouvel article
              </Button>
            </>
          )
        }
      />
      <Panel flush>
        <div className="panel-body toolbar">
          <SearchBox value={q} onChange={(v) => { setQ(v); setPage(1) }} placeholder="Mots-clés, référence KB-…" />
          <Select
            aria-label="Type"
            style={{ width: 'auto' }}
            value={kind}
            onChange={(e) => set('kind', e.target.value)}
            options={[
              { value: '', label: 'Articles et erreurs connues' },
              { value: 'article', label: 'Articles' },
              { value: 'known_error', label: 'Erreurs connues' },
            ]}
          />
          <Select
            aria-label="Visibilité"
            style={{ width: 'auto' }}
            value={pub}
            onChange={(e) => set('public', e.target.value)}
            options={[
              { value: '', label: 'Portail et interne' },
              { value: '1', label: 'Publiés sur le portail' },
              { value: '0', label: 'Internes' },
            ]}
          />
          <Select
            aria-label="Statut"
            style={{ width: 'auto' }}
            value={status}
            onChange={(e) => set('status', e.target.value)}
            options={[
              { value: '', label: 'Tous les statuts' },
              { value: 'published', label: 'Publiés' },
              { value: 'draft', label: 'Brouillons' },
            ]}
          />
          <Select
            aria-label="Catégorie"
            style={{ width: 'auto' }}
            value={category}
            onChange={(e) => set('category', e.target.value)}
            options={[{ value: '', label: 'Toutes les catégories' }, ...((settings.data?.categories ?? []) as string[]).map((c) => ({ value: c, label: c }))]}
          />
        </div>
        <ErrorBox error={r.error} onRetry={r.reload} />
        <DataTable
          dense
          rows={r.data?.items ?? []}
          rowKey={(a: any) => a.id}
          onRowClick={(a: any) => nav(`/kb/${a.id}`)}
          empty={r.loading ? 'Chargement…' : dq ? 'Aucun article ne correspond.' : 'Aucun article pour l’instant.'}
          columns={[
            { key: 'ref', label: 'Réf.', render: (a: any) => <span className="mono small">{a.ref}</span> },
            {
              key: 'title',
              label: 'Titre',
              render: (a: any) => (
                <span>
                  <span className="cell-main">{a.title}</span> <KindBadge a={a} />
                  <div className="cell-sub">{a.body || a.symptoms}</div>
                </span>
              ),
            },
            { key: 'category', label: 'Catégorie', render: (a: any) => a.category || <span className="muted">—</span> },
            { key: 'visibility', label: 'Visibilité', render: (a: any) => <Visibility a={a} /> },
            {
              key: 'tickets',
              label: 'Tickets',
              render: (a: any) => (a.ticket_count ? <span>{a.ticket_count}{a.open_ticket_count ? <span className="muted small"> ({a.open_ticket_count} ouverts)</span> : null}</span> : <span className="muted">—</span>),
            },
            { key: 'helpful', label: 'Avis', render: (a: any) => (a.helpful || a.unhelpful ? <span className="small">👍 {a.helpful} · 👎 {a.unhelpful}</span> : <span className="muted">—</span>) },
            { key: 'updated_at', label: 'Mis à jour', render: (a: any) => <span className="muted small">{ago(a.updated_at)}</span> },
          ]}
        />
        {r.data && <Pager page={page} perPage={r.data.per_page} total={r.data.total} onPage={setPage} />}
      </Panel>
    </div>
  )
}
