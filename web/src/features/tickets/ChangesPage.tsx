import { useMemo, useState } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router-dom'
import { api, qs, type Paged } from '@/lib/api'
import { useApi, useDebounced } from '@/lib/hooks'
import { dateTime } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { DataTable, Pager } from '@/components/DataTable'
import { Badge, Button, Check, Confirm, ErrorBox, Field, IconButton, Input, Modal, PageHeader, Panel, SearchBox, Select, Tabs, Textarea, useAction } from '@/components/ui'
import { CIPicker, cssColor, riskLabel, TicketStatus, useTicketConfig, useTicketUsers, Variant } from '@/components/itsm'
import { NewTicket } from './NewTicket'
import { statusOptions } from './TicketsPage'

/** Types planifiés : ceux de l'écran des changements. */
const usePlanned = () => (useTicketConfig()?.types ?? []).filter((t) => t.planned && !t.archived)

function ChangeList() {
  const nav = useNavigate()
  const cfg = useTicketConfig()
  const types = usePlanned().map((t) => t.key).join(',') || 'change'
  const [q, setQ] = useState('')
  const dq = useDebounced(q)
  const [status, setStatus] = useState('open')
  const [page, setPage] = useState(1)
  const r = useApi<Paged<any>>(`/api/tickets${qs({ type: types, q: dq, status, page, per_page: 50, sort: 'planned_start', dir: 'asc' })}`)
  return (
    <Panel flush>
      <div className="panel-body toolbar">
        <SearchBox value={q} onChange={setQ} placeholder="Référence ou titre" />
        <Select
          aria-label="Statut"
          style={{ width: 'auto' }}
          value={status}
          onChange={(e) => { setStatus(e.target.value); setPage(1) }}
          options={statusOptions(cfg, types)}
        />
      </div>
      <ErrorBox error={r.error} />
      <DataTable
        dense
        rows={r.data?.items ?? []}
        rowKey={(t) => t.id}
        onRowClick={(t) => nav(`/tickets/${t.id}`)}
        empty={r.loading ? 'Chargement…' : 'Aucun changement.'}
        columns={[
          { key: 'ref', label: 'Réf.', render: (t) => <span className="mono small">{t.ref}</span> },
          { key: 'change_type', label: 'Type', render: (t) => <Variant t={t} /> },
          { key: 'title', label: 'Titre', render: (t) => <span className="cell-main">{t.title}</span> },
          { key: 'risk', label: 'Risque', render: (t) => riskLabel[t.risk] ?? '—' },
          { key: 'planned_start', label: 'Fenêtre', render: (t) => (t.planned_start ? <span className="small">{dateTime(t.planned_start)} → {dateTime(t.planned_end)}</span> : <span className="muted">à planifier</span>) },
          { key: 'status', label: 'Statut', render: (t) => <TicketStatus s={t.status} t={t} /> },
          { key: 'ci_count', label: 'CI', align: 'right' },
        ]}
      />
      {r.data && <Pager page={page} perPage={r.data.per_page} total={r.data.total} onPage={setPage} />}
    </Panel>
  )
}

const dayNames = ['Lun', 'Mar', 'Mer', 'Jeu', 'Ven', 'Sam', 'Dim']

function Calendar() {
  const planned = usePlanned()
  const color = (c: any) => cssColor(planned.find((t) => t.key === c.type || planned.length === 1)?.variants?.find((v) => v.key === c.change_type)?.color)
  const [month, setMonth] = useState(() => {
    const d = new Date()
    return new Date(d.getFullYear(), d.getMonth(), 1)
  })
  const start = new Date(month)
  start.setDate(1 - ((month.getDay() + 6) % 7))
  const end = new Date(start)
  end.setDate(start.getDate() + 42)
  const r = useApi<any>(`/api/changes/calendar${qs({ from: start.toISOString(), to: end.toISOString() })}`)
  const days = useMemo(() => Array.from({ length: 42 }, (_, i) => new Date(start.getFullYear(), start.getMonth(), start.getDate() + i)), [start.getTime()])
  const sameDay = (a: Date, b: Date) => a.toDateString() === b.toDateString()
  const covers = (d: Date, s: string, e: string) => {
    const a = new Date(d)
    a.setHours(0, 0, 0, 0)
    const b = new Date(a)
    b.setDate(b.getDate() + 1)
    return new Date(s) < b && new Date(e) > a
  }
  return (
    <Panel
      title={month.toLocaleDateString('fr-FR', { month: 'long', year: 'numeric' })}
      actions={
        <>
          <IconButton icon="chevron" label="Mois précédent" onClick={() => setMonth(new Date(month.getFullYear(), month.getMonth() - 1, 1))} />
          <Button variant="ghost" onClick={() => setMonth(new Date(new Date().getFullYear(), new Date().getMonth(), 1))}>
            Aujourd’hui
          </Button>
          <IconButton icon="chevron" label="Mois suivant" onClick={() => setMonth(new Date(month.getFullYear(), month.getMonth() + 1, 1))} />
        </>
      }
    >
      <ErrorBox error={r.error} />
      <div className="cal">
        {dayNames.map((d) => (
          <div key={d} className="cal-head">
            {d}
          </div>
        ))}
        {days.map((d) => {
          const fr = (r.data?.freezes ?? []).filter((f: any) => covers(d, f.starts_at, f.ends_at))
          const ch = (r.data?.changes ?? []).filter((c: any) => c.planned_start && covers(d, c.planned_start, c.planned_end))
          return (
            <div key={d.toISOString()} className={`cal-day ${d.getMonth() !== month.getMonth() ? 'cal-out' : ''} ${sameDay(d, new Date()) ? 'cal-today' : ''} ${fr.length ? 'cal-freeze' : ''}`}>
              <div className="cal-num">{d.getDate()}</div>
              {fr.map((f: any) => (
                <div key={f.id} className="cal-item cal-item-freeze" title={f.reason}>
                  ❄ {f.name}
                </div>
              ))}
              {ch.map((c: any) => (
                <Link key={c.id} to={`/tickets/${c.id}`} className="cal-item" style={{ borderLeftColor: color(c) }} title={`${c.ref} · ${c.title}`}>
                  {new Date(c.planned_start).toLocaleTimeString('fr-FR', { hour: '2-digit', minute: '2-digit' })} {c.title}
                </Link>
              ))}
            </div>
          )
        })}
      </div>
      <p className="muted small" style={{ marginTop: 8 }}>
        Les périodes de gel bloquent la soumission des changements normaux sur leur fenêtre (sauf dérogation ou urgence).
      </p>
    </Panel>
  )
}

function TemplateForm({ tpl, onClose, onSaved }: { tpl?: any; onClose: () => void; onSaved: () => void }) {
  const [v, setV] = useState<any>(tpl ?? { name: '', description: '', impl_plan: '', backout_plan: '', test_plan: '', risk: 'low', duration_minutes: 60, category: '', enabled: true })
  const { run, busy } = useAction()
  const set = (k: string, x: any) => setV((o: any) => ({ ...o, [k]: x }))
  return (
    <Modal
      title={tpl ? `Modèle ${tpl.name}` : 'Nouveau modèle de changement standard'}
      size="lg"
      onClose={onClose}
      footer={
        <Button
          variant="primary"
          busy={busy}
          onClick={() =>
            run(async () => {
              const { uses: _u, id: _i, ...body } = v
              if (tpl) await api.put(`/api/changes/templates/${tpl.id}`, body)
              else await api.post('/api/changes/templates', body)
              onSaved()
              onClose()
            }, 'Modèle enregistré')
          }
        >
          Enregistrer
        </Button>
      }
    >
      <div className="form-grid">
        <Field label="Nom">
          <Input value={v.name} onChange={(e) => set('name', e.target.value)} />
        </Field>
        <Field label="Catégorie">
          <Input value={v.category} onChange={(e) => set('category', e.target.value)} />
        </Field>
        <Field label="Risque">
          <Select value={v.risk} onChange={(e) => set('risk', e.target.value)} options={Object.entries(riskLabel).map(([value, label]) => ({ value, label }))} />
        </Field>
        <Field label="Durée (minutes)">
          <Input type="number" min={5} value={v.duration_minutes} onChange={(e) => set('duration_minutes', Number(e.target.value))} />
        </Field>
        <div className="field">
          <Check label="Actif" checked={v.enabled} onChange={(x) => set('enabled', x)} />
        </div>
        <Field label="Description" wide>
          <Textarea value={v.description} onChange={(e) => set('description', e.target.value)} />
        </Field>
        <Field label="Plan de mise en œuvre" wide>
          <Textarea value={v.impl_plan} onChange={(e) => set('impl_plan', e.target.value)} />
        </Field>
        <Field label="Plan de retour arrière" wide>
          <Textarea value={v.backout_plan} onChange={(e) => set('backout_plan', e.target.value)} />
        </Field>
        <Field label="Plan de test" wide>
          <Textarea value={v.test_plan} onChange={(e) => set('test_plan', e.target.value)} />
        </Field>
      </div>
    </Modal>
  )
}

function UseTemplate({ tpl, onClose }: { tpl: any; onClose: () => void }) {
  const nav = useNavigate()
  const [title, setTitle] = useState(tpl.name)
  const [start, setStart] = useState('')
  const [normal, setNormal] = useState(false)
  const [cis, setCis] = useState<{ id: string; name: string }[]>([])
  const { run, busy } = useAction()
  return (
    <Modal
      title={`Nouveau changement : ${tpl.name}`}
      onClose={onClose}
      footer={
        <Button
          variant="primary"
          busy={busy}
          onClick={() =>
            run(() => api.post('/api/changes/from-template', { template_id: tpl.id, title, planned_start: start ? new Date(start).toISOString() : null, ci_ids: cis.map((c) => c.id), normal }), 'Changement créé').then(
              (t: any) => t && nav(`/tickets/${t.id}`),
            )
          }
        >
          Créer
        </Button>
      }
    >
      <div className="stack">
        <Field label="Titre">
          <Input value={title} onChange={(e) => setTitle(e.target.value)} />
        </Field>
        <Field label="Début prévu" hint={`Durée du modèle : ${tpl.duration_minutes} min`}>
          <Input type="datetime-local" value={start} onChange={(e) => setStart(e.target.value)} />
        </Field>
        <Field label="CI concernés">
          <div className="stack">
            <div className="chips">
              {cis.map((c) => (
                <span key={c.id} className="chip">
                  {c.name}
                </span>
              ))}
            </div>
            <CIPicker value={null} exclude={cis.map((c) => c.id)} onChange={(c) => c && setCis([...cis, c])} />
          </div>
        </Field>
        <Check label="Soumettre au CAB (changement normal) plutôt que standard pré-approuvé" checked={normal} onChange={setNormal} />
      </div>
    </Modal>
  )
}

function Templates() {
  const { can } = useAuth()
  const r = useApi<any[]>('/api/changes/templates')
  const [edit, setEdit] = useState<any>(null)
  const [use, setUse] = useState<any>(null)
  const [del, setDel] = useState<any>(null)
  const admin = can('settings.admin')
  return (
    <Panel
      flush
      title="Modèles de changements standard"
      actions={
        admin && (
          <Button icon="plus" onClick={() => setEdit({})}>
            Nouveau modèle
          </Button>
        )
      }
    >
      <DataTable
        dense
        rows={r.data ?? []}
        rowKey={(t) => t.id}
        empty="Aucun modèle."
        columns={[
          { key: 'name', label: 'Modèle', render: (t) => <span className="cell-main">{t.name}</span> },
          { key: 'category', label: 'Catégorie' },
          { key: 'risk', label: 'Risque', render: (t) => riskLabel[t.risk] },
          { key: 'duration_minutes', label: 'Durée', align: 'right', render: (t) => `${t.duration_minutes} min` },
          { key: 'uses', label: 'Utilisations', align: 'right' },
          { key: 'enabled', label: '', render: (t) => !t.enabled && <Badge>inactif</Badge> },
          {
            key: 'act',
            label: '',
            align: 'right',
            render: (t) => (
              <span className="row" style={{ justifyContent: 'flex-end', flexWrap: 'nowrap' }}>
                {can('tickets.write') && t.enabled && (
                  <Button variant="ghost" onClick={() => setUse(t)}>
                    Utiliser
                  </Button>
                )}
                {admin && <IconButton icon="edit" label="Modifier" onClick={() => setEdit(t)} />}
                {admin && <IconButton icon="trash" label="Supprimer" onClick={() => setDel(t)} />}
              </span>
            ),
          },
        ]}
      />
      {edit && <TemplateForm tpl={edit.id ? edit : undefined} onClose={() => setEdit(null)} onSaved={r.reload} />}
      {use && <UseTemplate tpl={use} onClose={() => setUse(null)} />}
      {del && (
        <Confirm title="Supprimer le modèle" danger confirmLabel="Supprimer" onClose={() => setDel(null)} onConfirm={() => api.del(`/api/changes/templates/${del.id}`).then(r.reload)}>
          Le modèle « {del.name} » sera supprimé (désactivé s’il a déjà servi).
        </Confirm>
      )}
    </Panel>
  )
}

function Freezes() {
  const { can } = useAuth()
  const r = useApi<any[]>('/api/changes/freezes')
  const [edit, setEdit] = useState<any>(null)
  const { run, busy } = useAction()
  const admin = can('settings.admin')
  const toLocal = (s?: string) => (s ? new Date(new Date(s).getTime() - new Date(s).getTimezoneOffset() * 60000).toISOString().slice(0, 16) : '')
  return (
    <Panel
      flush
      title="Périodes de gel"
      actions={
        admin && (
          <Button icon="plus" onClick={() => setEdit({ name: '', starts_at: '', ends_at: '', reason: '' })}>
            Nouvelle période
          </Button>
        )
      }
    >
      <DataTable
        dense
        rows={r.data ?? []}
        rowKey={(f) => f.id}
        empty="Aucune période de gel."
        columns={[
          { key: 'name', label: 'Nom', render: (f) => <span className="cell-main">{f.name}</span> },
          { key: 'starts_at', label: 'Début', render: (f) => dateTime(f.starts_at) },
          { key: 'ends_at', label: 'Fin', render: (f) => dateTime(f.ends_at) },
          { key: 'reason', label: 'Motif' },
          {
            key: 'act',
            label: '',
            align: 'right',
            render: (f) =>
              admin && (
                <span className="row" style={{ justifyContent: 'flex-end', flexWrap: 'nowrap' }}>
                  <IconButton icon="edit" label="Modifier" onClick={() => setEdit({ ...f, starts_at: toLocal(f.starts_at), ends_at: toLocal(f.ends_at) })} />
                  <IconButton icon="trash" label="Supprimer" onClick={() => run(() => api.del(`/api/changes/freezes/${f.id}`), 'Période supprimée').then(r.reload)} />
                </span>
              ),
          },
        ]}
      />
      {edit && (
        <Modal
          title={edit.id ? 'Modifier la période de gel' : 'Nouvelle période de gel'}
          onClose={() => setEdit(null)}
          footer={
            <Button
              variant="primary"
              busy={busy}
              disabled={!edit.name || !edit.starts_at || !edit.ends_at}
              onClick={() =>
                run(async () => {
                  const body = { name: edit.name, reason: edit.reason, starts_at: new Date(edit.starts_at).toISOString(), ends_at: new Date(edit.ends_at).toISOString() }
                  if (edit.id) await api.put(`/api/changes/freezes/${edit.id}`, body)
                  else await api.post('/api/changes/freezes', body)
                  setEdit(null)
                  r.reload()
                }, 'Période enregistrée')
              }
            >
              Enregistrer
            </Button>
          }
        >
          <div className="form-grid">
            <Field label="Nom" wide>
              <Input value={edit.name} onChange={(e) => setEdit({ ...edit, name: e.target.value })} />
            </Field>
            <Field label="Début">
              <Input type="datetime-local" value={edit.starts_at} onChange={(e) => setEdit({ ...edit, starts_at: e.target.value })} />
            </Field>
            <Field label="Fin">
              <Input type="datetime-local" value={edit.ends_at} onChange={(e) => setEdit({ ...edit, ends_at: e.target.value })} />
            </Field>
            <Field label="Motif" wide>
              <Input value={edit.reason} onChange={(e) => setEdit({ ...edit, reason: e.target.value })} />
            </Field>
          </div>
        </Modal>
      )}
    </Panel>
  )
}

function CAB() {
  const { can } = useAuth()
  const r = useApi<any>('/api/changes/settings')
  const users = useTicketUsers()
  const [v, setV] = useState<any>(null)
  const { run, busy } = useAction()
  const s = v ?? r.data
  const admin = can('settings.admin')
  if (!s) return <ErrorBox error={r.error} />
  const approvers = (users.data ?? []).filter((u: any) => u.can_approve)
  return (
    <Panel title="Comité consultatif des changements (CAB)">
      <div className="stack">
        <Field label="Membres du CAB" hint="Aucun coché : tous les comptes ayant la permission d’approuver les changements">
          <div className="stack">
            {approvers.map((u: any) => (
              <Check
                key={u.id}
                label={u.display_name || u.username}
                checked={(s.approver_ids ?? []).includes(u.id)}
                onChange={(x) => admin && setV({ ...s, approver_ids: x ? [...(s.approver_ids ?? []), u.id] : s.approver_ids.filter((y: string) => y !== u.id) })}
              />
            ))}
            {approvers.length === 0 && <span className="muted small">Aucun compte n’a la permission « changes.approve ».</span>}
          </div>
        </Field>
        <div className="form-grid">
          <Field label="Accords nécessaires (changement normal)">
            <Input type="number" min={1} value={s.quorum} disabled={!admin} onChange={(e) => setV({ ...s, quorum: Number(e.target.value) })} />
          </Field>
          <Field label="Accords nécessaires (urgence)">
            <Input type="number" min={1} value={s.emergency_quorum} disabled={!admin} onChange={(e) => setV({ ...s, emergency_quorum: Number(e.target.value) })} />
          </Field>
        </div>
        <Check label="Un seul refus rejette le changement (veto)" checked={s.veto} onChange={(x) => admin && setV({ ...s, veto: x })} />
        {admin && (
          <div className="row">
            <Button variant="primary" busy={busy} disabled={!v} onClick={() => run(() => api.put('/api/changes/settings', s), 'Réglages du CAB enregistrés').then(() => { setV(null); r.reload() })}>
              Enregistrer
            </Button>
            <Link className="link small" to="/tickets/config/workflow/changement_normal">
              Étapes, délais et autres réglages du workflow →
            </Link>
          </div>
        )}
      </div>
    </Panel>
  )
}

type Tab = 'list' | 'calendar' | 'templates' | 'freezes' | 'cab'

export default function ChangesPage() {
  const { can } = useAuth()
  const nav = useNavigate()
  const [sp, setSp] = useSearchParams()
  const tab = (sp.get('tab') as Tab) || 'list'
  const [creating, setCreating] = useState(false)
  const planned = usePlanned()
  return (
    <div className="page">
      <PageHeader
        title="Changements"
        subtitle="Modifications planifiées du parc : standard pré-approuvés, normaux et urgents évalués par le CAB."
        actions={
          can('tickets.write') && (
            <>
              <Button onClick={() => setSp({ tab: 'templates' })}>Depuis un modèle</Button>
              <Button variant="primary" icon="plus" onClick={() => setCreating(true)}>
                Nouveau changement
              </Button>
            </>
          )
        }
      />
      <Tabs
        value={tab}
        onChange={(t) => setSp({ tab: t }, { replace: true })}
        tabs={[
          { id: 'list', label: 'Changements' },
          { id: 'calendar', label: 'Calendrier' },
          { id: 'templates', label: 'Modèles' },
          { id: 'freezes', label: 'Périodes de gel' },
          { id: 'cab', label: 'CAB' },
        ]}
      />
      {tab === 'list' && <ChangeList />}
      {tab === 'calendar' && <Calendar />}
      {tab === 'templates' && <Templates />}
      {tab === 'freezes' && <Freezes />}
      {tab === 'cab' && <CAB />}
      {creating && <NewTicket type={planned[0]?.key ?? 'change'} onClose={() => setCreating(false)} onCreated={(t) => nav(`/tickets/${t.id}`)} />}
    </div>
  )
}
