import { useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { api, qs, type Paged } from '@/lib/api'
import { useApi, useDebounced } from '@/lib/hooks'
import { ago } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { DataTable, Pager, type Sort } from '@/components/DataTable'
import { Badge, Button, Check, ErrorBox, FilterPills, PageHeader, Panel, SearchBox, Select, useAction } from '@/components/ui'
import { CIStatus, ciStatus, Crit, criticality, Figure, Figures } from '@/components/itsm'
import { CIForm, familyLabel, ImportCSV, KindFilter, useClasses } from './common'
import { kindLabel, kindValue, parseKind } from './kind'
import { CIPreview } from './CIPreview'

export default function CMDBPage() {
  const { can } = useAuth()
  const nav = useNavigate()
  const [sp, setSp] = useSearchParams()
  const [q, setQ] = useState(sp.get('q') ?? '')
  const dq = useDebounced(q)
  const cls = sp.get('class') ?? ''
  const type = sp.get('type') ?? ''
  const family = sp.get('family') ?? ''
  const status = sp.get('status') ?? ''
  const crit = sp.get('criticality') ?? ''
  const toCheck = sp.get('to_check') === '1'
  const [page, setPage] = useState(1)
  const [sort, setSort] = useState<Sort>({ key: 'name', dir: 'asc' })
  const [creating, setCreating] = useState(sp.get('new') === '1')
  const [importing, setImporting] = useState(false)
  const [peek, setPeek] = useState<string | null>(null)
  const classes = useClasses()
  const summary = useApi<any>('/api/cmdb/summary')
  const url = `/api/cmdb/cis${qs({ q: dq, class: cls, type, family, status, criticality: crit, to_check: toCheck ? '1' : '', page, per_page: 50, sort: sort.key, dir: sort.dir })}`
  const r = useApi<Paged<any>>(url)
  const { run, busy } = useAction()
  const setParam = (k: string, v: string) => setParams({ [k]: v })
  const setParams = (o: Record<string, string>) => {
    const n = new URLSearchParams(sp)
    for (const [k, v] of Object.entries(o)) {
      if (v) n.set(k, v)
      else n.delete(k)
    }
    setSp(n, { replace: true })
    setPage(1)
  }
  const s = summary.data
  const write = can('cmdb.write')

  return (
    <div className="page">
      <PageHeader
        title="CMDB"
        subtitle="Éléments de configuration du parc, leurs relations et leurs propriétaires."
        actions={
          <>
            <Button icon="download" onClick={() => (window.location.href = `/api/cmdb/cis/export.csv${qs({ q: dq, class: cls, type, family, status })}`)}>
              Exporter
            </Button>
            {write && (
              <>
                <Button icon="refresh" busy={busy} onClick={() => run(() => api.post('/api/cmdb/sync'), 'Synchronisation lancée').then(() => r.reload())}>
                  Synchroniser
                </Button>
                <Button icon="upload" onClick={() => setImporting(true)}>
                  Importer
                </Button>
                <Button variant="primary" icon="plus" onClick={() => setCreating(true)}>
                  Nouveau CI
                </Button>
              </>
            )}
          </>
        }
      />
      {s && (
        <Figures>
          <Figure label="CI actifs" value={s.total} />
          <Figure label="À vérifier" value={s.to_check} tone="warn" to="/cmdb?to_check=1" />
          <Figure label="Postes sans propriétaire" value={s.without_owner} tone="warn" />
          <Figure label="Doublons à traiter" value={s.duplicates} tone="warn" to="/cmdb/assets?tab=duplicates" />
          <Figure label="Échéances à 60 jours" value={s.expiring} tone="warn" to="/cmdb/assets?tab=expiring" />
          <Figure label="Licences dépassées" value={s.licenses_over} tone="bad" to="/cmdb/assets" />
        </Figures>
      )}
      <Panel flush>
        <div className="panel-body toolbar">
          <SearchBox value={q} onChange={(v) => { setQ(v); setPage(1) }} placeholder="Nom, référence, série, IP, MAC" />
          <Select
            aria-label="Famille"
            style={{ width: 'auto' }}
            value={family}
            onChange={(e) => setParam('family', e.target.value)}
            options={[{ value: '', label: 'Toutes familles' }, ...Object.entries(familyLabel).map(([value, label]) => ({ value, label }))]}
          />
          <KindFilter
            classes={classes.data ?? []}
            value={cls && kindValue(cls, type)}
            onChange={(v) => {
              const k = parseKind(v)
              setParams({ class: k.classId, type: k.type })
            }}
          />
          <Select
            aria-label="Statut"
            style={{ width: 'auto' }}
            value={status}
            onChange={(e) => setParam('status', e.target.value)}
            options={[{ value: '', label: 'Hors retirés' }, { value: 'all', label: 'Tous statuts' }, ...Object.entries(ciStatus).map(([value, [, label]]) => ({ value, label }))]}
          />
          <Select
            aria-label="Criticité"
            style={{ width: 'auto' }}
            value={crit}
            onChange={(e) => setParam('criticality', e.target.value)}
            options={[{ value: '', label: 'Toute criticité' }, ...Object.entries(criticality).map(([value, [, label]]) => ({ value, label }))]}
          />
          <Check label="À vérifier" checked={toCheck} onChange={(v) => setParam('to_check', v ? '1' : '')} />
        </div>
        <div className="panel-body pills-bar">
          <FilterPills
            items={[
              ...(family ? [{ key: 'family', label: <>Famille : {familyLabel[family] ?? family}</>, onRemove: () => setParam('family', '') }] : []),
              ...(cls ? [{ key: 'class', label: <>Classe : {kindLabel((classes.data ?? []).find((c) => c.id === cls)?.label ?? cls, type)}</>, onRemove: () => setParams({ class: '', type: '' }) }] : []),
              ...(status ? [{ key: 'status', label: <>Statut : {status === 'all' ? 'tous' : (ciStatus[status]?.[1] ?? status)}</>, onRemove: () => setParam('status', '') }] : []),
              ...(crit ? [{ key: 'crit', label: <>Criticité : {criticality[crit]?.[1] ?? crit}</>, onRemove: () => setParam('criticality', '') }] : []),
              ...(toCheck ? [{ key: 'check', label: 'À vérifier', onRemove: () => setParam('to_check', '') }] : []),
            ]}
            onClear={() => setSp(new URLSearchParams(), { replace: true })}
          />
        </div>
        <ErrorBox error={r.error} onRetry={r.reload} />
        <DataTable
          dense
          rows={r.data?.items ?? []}
          rowKey={(c) => c.id}
          onRowClick={(c) => setPeek(c.id)}
          activeKey={peek}
          sort={sort}
          onSort={(x) => { setSort(x); setPage(1) }}
          empty={r.loading ? 'Chargement…' : 'Aucun CI ne correspond.'}
          columns={[
            { key: 'ref', label: 'Réf.', sortable: true, render: (c) => <span className="mono small">{c.ref}</span> },
            {
              key: 'name',
              label: 'Nom',
              sortable: true,
              render: (c) => (
                <span>
                  <span className="cell-main">{c.name}</span> {c.to_check && <Badge tone="warn">à vérifier</Badge>}
                  {c.online != null && <span className={`dot dot-${c.online ? 'ok' : 'muted'}`} title={c.online ? 'En ligne' : 'Hors ligne'} style={{ marginLeft: 6 }} />}
                  <div className="cell-sub">{[c.manufacturer, c.model].filter(Boolean).join(' ')}</div>
                </span>
              ),
            },
            { key: 'class', label: 'Classe', sortable: true, render: (c) => <span className="nowrap">{c.class_label}</span> },
            { key: 'status', label: 'Statut', sortable: true, render: (c) => <CIStatus s={c.status} /> },
            { key: 'criticality', label: 'Criticité', sortable: true, render: (c) => <Crit c={c.criticality} /> },
            { key: 'site', label: 'Site', sortable: true, render: (c) => c.site_name ?? '—' },
            { key: 'owner', label: 'Propriétaire', sortable: true, render: (c) => c.owner_name ?? (c.suggested_user ? <span className="muted">{c.suggested_user} ?</span> : '—') },
            { key: 'open_tickets', label: 'Tickets', align: 'right', render: (c) => (c.open_tickets ? <Badge tone="info">{c.open_tickets}</Badge> : '') },
            { key: 'updated_at', label: 'Modifié', sortable: true, render: (c) => <span className="muted small">{ago(c.updated_at)}</span> },
          ]}
        />
        {r.data && <Pager page={page} perPage={r.data.per_page} total={r.data.total} onPage={setPage} />}
      </Panel>
      {peek && <CIPreview id={peek} onClose={() => setPeek(null)} />}
      {creating && <CIForm defaultClass={cls || undefined} defaultType={type || undefined} onClose={() => setCreating(false)} onSaved={(id) => nav(`/cmdb/ci/${id}`)} />}
      {importing && (
        <ImportCSV
          url="/api/cmdb/cis/import"
          title="Importer des CI"
          help="Fichier CSV (séparateur virgule ou point-virgule) avec au moins les colonnes « classe » et « nom ». Colonnes facultatives : ref, statut, criticite, site, fabricant, modele, numero_serie, etiquette, ip, utilisateur (e-mail du contact), description, puis les champs de la classe par leur clé. La classe se donne par son identifiant (workstation, server…). Une ligne avec une référence ou un numéro de série connu met le CI à jour."
          onClose={() => setImporting(false)}
          onDone={() => { r.reload(); summary.reload() }}
        />
      )}
    </div>
  )
}
