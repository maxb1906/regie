import { useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { api, qs } from '@/lib/api'
import { useApi, useDebounced } from '@/lib/hooks'
import { dateTime } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { DataTable } from '@/components/DataTable'
import { describeTargets, TargetPicker, targetsEmpty, type Targets } from '@/components/TargetPicker'
import { Badge, Button, Check, Confirm, ErrorBox, Field, IconButton, Input, Meter, Modal, PageHeader, Panel, SearchBox, Select, Tabs, useAction } from '@/components/ui'
import { categoryLabel, Decision, InstallModal, rebootOptions } from './common'
import { FleetCves } from './cves'
import { Exceptions, FleetFixes } from './fixes'

const days = ['Dim', 'Lun', 'Mar', 'Mer', 'Jeu', 'Ven', 'Sam']

function useGroups() {
  return useApi<any[]>('/api/groups')
}

// ---------- Conformité ----------

function Compliance() {
  const { can } = useAuth()
  const r = useApi<any[]>('/api/patches/compliance', { interval: 60000 })
  const [install, setInstall] = useState<{ targets: Targets; label: string } | null>(null)
  const { run } = useAction()
  return (
    <Panel flush title="Conformité par groupe" actions={<span className="muted small">Pourcentage de machines sans mise à jour approuvée manquante</span>}>
      <ErrorBox error={r.error} />
      <DataTable
        rows={r.data ?? []}
        rowKey={(g) => g.group_id ?? 'none'}
        empty="Aucune machine inventoriée."
        columns={[
          { key: 'group', label: 'Groupe', sortable: true, render: (g) => <span className="cell-main">{g.group ?? 'Sans groupe'}</span> },
          { key: 'compliance_pct', label: 'Conformité', sortable: true, render: (g) => <Meter value={g.compliance_pct} higherIsBetter /> },
          { key: 'machines', label: 'Machines', align: 'right', sortable: true },
          { key: 'scanned', label: 'Analysées', align: 'right' },
          { key: 'up_to_date', label: 'À jour', align: 'right' },
          { key: 'missing_approved', label: 'Approuvées manquantes', align: 'right', render: (g) => (g.missing_approved ? <strong style={{ color: 'var(--alarme)' }}>{g.missing_approved}</strong> : 0) },
          { key: 'reboot_pending', label: 'Redémarrage attendu', align: 'right' },
          {
            key: 'actions',
            label: '',
            align: 'right',
            render: (g) =>
              can('patch.approve') &&
              g.group_id && (
                <span className="row" style={{ justifyContent: 'flex-end', flexWrap: 'nowrap' }}>
                  <Button variant="ghost" onClick={() => run(() => api.post('/api/patches/scan', { targets: { group_ids: [g.group_id] } }), 'Recherche lancée sur le groupe')}>
                    Rechercher
                  </Button>
                  <Button variant="ghost" onClick={() => setInstall({ targets: { group_ids: [g.group_id] }, label: `Toutes les mises à jour approuvées manquantes du groupe ${g.group}.` })}>
                    Installer
                  </Button>
                </span>
              ),
          },
        ]}
      />
      {install && <InstallModal targets={install.targets} label={install.label} onClose={() => { setInstall(null); r.reload() }} />}
    </Panel>
  )
}

// ---------- Liste des mises à jour ----------

function Updates() {
  const { can } = useAuth()
  const groups = useGroups()
  const [q, setQ] = useState('')
  const dq = useDebounced(q)
  const [group, setGroup] = useState('')
  const [category, setCategory] = useState('')
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [machinesOf, setMachinesOf] = useState<any>(null)
  const r = useApi<any[]>(`/api/patches${qs({ q: dq, group_id: group, category })}`)
  const { run, busy } = useAction()
  const approve = can('patch.approve')

  const decide = (decision: 'approved' | 'declined') =>
    run(async () => {
      await api.post('/api/patches/approvals', { scope: 'patch', values: [...selected], group_id: group || null, decision })
      setSelected(new Set())
      r.reload()
    }, decision === 'approved' ? 'Mises à jour approuvées' : 'Mises à jour refusées')

  return (
    <Panel flush>
      <div className="panel-body toolbar">
        <SearchBox value={q} onChange={setQ} placeholder="Titre ou KB" />
        <Select aria-label="Groupe" style={{ width: 'auto' }} value={group} onChange={(e) => setGroup(e.target.value)} options={[{ value: '', label: 'Tout le parc' }, ...(groups.data ?? []).map((g) => ({ value: g.id, label: g.name }))]} />
        <Select
          aria-label="Catégorie"
          style={{ width: 'auto' }}
          value={category}
          onChange={(e) => setCategory(e.target.value)}
          options={[{ value: '', label: 'Toutes catégories' }, ...Object.entries(categoryLabel).map(([value, label]) => ({ value, label }))]}
        />
        {approve && selected.size > 0 && (
          <>
            <strong>{selected.size} sélectionnée(s)</strong>
            <Button variant="primary" icon="check" busy={busy} onClick={() => decide('approved')}>
              Approuver {group ? 'pour ce groupe' : 'pour tout le parc'}
            </Button>
            <Button busy={busy} onClick={() => decide('declined')}>
              Refuser
            </Button>
          </>
        )}
      </div>
      <ErrorBox error={r.error} />
      <DataTable
        dense
        rows={r.data ?? []}
        rowKey={(p) => p.id}
        selectable={approve}
        selected={selected}
        onSelect={setSelected}
        empty={r.loading ? 'Chargement…' : 'Aucune mise à jour manquante dans ce périmètre.'}
        columns={[
          {
            key: 'title',
            label: 'Mise à jour',
            sortable: true,
            render: (p) => (
              <div>
                <div>{p.title}</div>
                {p.kb && <div className="cell-sub">{p.kb}</div>}
              </div>
            ),
          },
          { key: 'category', label: 'Catégorie', sortable: true, render: (p) => categoryLabel[p.category] ?? p.category },
          { key: 'severity', label: 'Sévérité', sortable: true, render: (p) => p.severity || <span className="muted">—</span> },
          {
            key: 'machines',
            label: 'Machines',
            sortable: true,
            align: 'right',
            render: (p) => (
              <button className="link" style={{ border: 0, background: 'none', cursor: 'pointer', font: 'inherit' }} onClick={() => setMachinesOf(p)}>
                {p.machines}
              </button>
            ),
          },
          { key: 'reboot', label: 'Redémarrage', render: (p) => (p.reboot ? <Badge tone="warn">Requis</Badge> : '') },
          { key: 'decision', label: 'Décision', render: (p) => <Decision d={p.decision} /> },
          { key: 'first_seen', label: 'Détectée', sortable: true, render: (p) => <span className="muted">{dateTime(p.first_seen)}</span> },
        ]}
      />
      {machinesOf && <PatchMachines patch={machinesOf} onClose={() => setMachinesOf(null)} />}
    </Panel>
  )
}

function PatchMachines({ patch, onClose }: { patch: any; onClose: () => void }) {
  const r = useApi<any[]>(`/api/patches/${encodeURIComponent(patch.id)}/machines`)
  return (
    <Modal title={patch.title} onClose={onClose} size="lg">
      <DataTable
        dense
        rows={r.data ?? []}
        rowKey={(m) => m.id}
        empty={r.loading ? 'Chargement…' : 'Aucune machine.'}
        columns={[
          {
            key: 'hostname',
            label: 'Machine',
            sortable: true,
            render: (m) => (
              <Link className="link" to={`/machines/${m.id}?tab=patches`}>
                {m.hostname}
              </Link>
            ),
          },
          { key: 'group', label: 'Groupe', sortable: true },
          { key: 'online', label: 'État', render: (m) => (m.online ? <Badge tone="ok">En ligne</Badge> : <Badge>Hors ligne</Badge>) },
          { key: 'first_seen', label: 'Manquante depuis', render: (m) => dateTime(m.first_seen) },
        ]}
      />
    </Modal>
  )
}

// ---------- Approbations ----------

function Approvals() {
  const { can, user } = useAuth()
  const groups = useGroups()
  const r = useApi<any[]>('/api/patches/approvals')
  const [add, setAdd] = useState(false)
  const [f, setF] = useState({ categories: ['security', 'critical'] as string[], group_id: '', decision: 'approved' })
  const { run, busy } = useAction()
  const approve = can('patch.approve')
  const unrestricted = user?.all_groups || user?.permissions.includes('*')
  return (
    <Panel
      flush
      title="Règles d’approbation"
      actions={
        approve && (
          <Button variant="primary" icon="plus" onClick={() => setAdd(true)}>
            Approuver une catégorie
          </Button>
        )
      }
    >
      <div className="panel-body">
        <p className="muted small">
          Priorité : décision sur une mise à jour pour un groupe, puis pour tout le parc, puis décision de catégorie pour le groupe, puis pour le parc. Les mises à jour approuvées sont installées pendant les fenêtres de maintenance.
        </p>
      </div>
      <ErrorBox error={r.error} />
      <DataTable
        dense
        rows={r.data ?? []}
        rowKey={(a) => a.id}
        empty="Aucune règle : rien n’est installé automatiquement."
        columns={[
          { key: 'scope', label: 'Portée', render: (a) => (a.scope === 'category' ? 'Catégorie' : 'Mise à jour') },
          { key: 'value', label: 'Valeur', render: (a) => (a.scope === 'category' ? categoryLabel[a.value] ?? a.value : <span className="mono small">{a.value}</span>) },
          { key: 'group_name', label: 'Groupe', render: (a) => a.group_name ?? 'Tout le parc' },
          { key: 'decision', label: 'Décision', render: (a) => <Decision d={a.decision} /> },
          { key: 'created_by', label: 'Par', render: (a) => `${a.created_by}, ${dateTime(a.created_at)}` },
          {
            key: 'actions',
            label: '',
            align: 'right',
            render: (a) => approve && <IconButton icon="trash" label="Retirer" onClick={() => run(() => api.del(`/api/patches/approvals/${a.id}`).then(r.reload), 'Règle retirée')} />,
          },
        ]}
      />
      {add && (
        <Modal
          title="Décision par catégorie"
          onClose={() => setAdd(false)}
          footer={
            <>
              <Button variant="ghost" onClick={() => setAdd(false)}>
                Annuler
              </Button>
              <Button
                variant="primary"
                busy={busy}
                disabled={!f.categories.length || (!unrestricted && !f.group_id)}
                onClick={() =>
                  run(async () => {
                    await api.post('/api/patches/approvals', { scope: 'category', values: f.categories, group_id: f.group_id || null, decision: f.decision })
                    setAdd(false)
                    r.reload()
                  }, 'Règle enregistrée')
                }
              >
                Enregistrer
              </Button>
            </>
          }
        >
          <div className="stack">
            <Field label="Catégories">
              <div className="row">
                {Object.entries(categoryLabel).map(([v, l]) => (
                  <Check key={v} label={l} checked={f.categories.includes(v)} onChange={(on) => setF({ ...f, categories: on ? [...f.categories, v] : f.categories.filter((x) => x !== v) })} />
                ))}
              </div>
            </Field>
            <Field label="Pour" hint={unrestricted ? undefined : 'Votre périmètre est limité : choisissez un groupe.'}>
              <Select value={f.group_id} onChange={(e) => setF({ ...f, group_id: e.target.value })} options={[...(unrestricted ? [{ value: '', label: 'Tout le parc' }] : [{ value: '', label: 'Choisir…' }]), ...(groups.data ?? []).map((g) => ({ value: g.id, label: g.name }))]} />
            </Field>
            <Field label="Décision">
              <Select
                value={f.decision}
                onChange={(e) => setF({ ...f, decision: e.target.value })}
                options={[
                  { value: 'approved', label: 'Approuver' },
                  { value: 'declined', label: 'Refuser' },
                ]}
              />
            </Field>
          </div>
        </Modal>
      )}
    </Panel>
  )
}

// ---------- Fenêtres de maintenance ----------

interface Win {
  id?: string
  name: string
  targets: Targets
  days: number[]
  start_time: string
  duration_minutes: number
  reboot: string
  enabled: boolean
  last_run?: string | null
}

function WindowModal({ win, onClose, onSaved }: { win: Win; onClose: () => void; onSaved: () => void }) {
  const [f, setF] = useState<Win>(win)
  const { run, busy } = useAction()
  return (
    <Modal
      title={f.id ? 'Modifier la fenêtre' : 'Nouvelle fenêtre de maintenance'}
      size="lg"
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Annuler
          </Button>
          <Button
            variant="primary"
            busy={busy}
            disabled={!f.name.trim() || !f.days.length || targetsEmpty(f.targets)}
            onClick={() =>
              run(async () => {
                if (f.id) await api.put(`/api/patches/windows/${f.id}`, f)
                else await api.post('/api/patches/windows', f)
                onSaved()
                onClose()
              }, 'Fenêtre enregistrée')
            }
          >
            Enregistrer
          </Button>
        </>
      }
    >
      <div className="stack">
        <div className="form-grid">
          <Field label="Nom">
            <Input value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} autoFocus />
          </Field>
          <Field label="Heure de début" hint="Heure du serveur">
            <Input type="time" value={f.start_time} onChange={(e) => setF({ ...f, start_time: e.target.value })} />
          </Field>
          <Field label="Durée (minutes)">
            <Input type="number" min={15} value={f.duration_minutes} onChange={(e) => setF({ ...f, duration_minutes: Number(e.target.value) })} />
          </Field>
          <Field label="Redémarrage">
            <Select value={f.reboot} onChange={(e) => setF({ ...f, reboot: e.target.value })} options={rebootOptions} />
          </Field>
          <div className="full row">
            <span className="field-label">Jours :</span>
            {days.map((d, i) => (
              <Check key={i} label={d} checked={f.days.includes(i)} onChange={(on) => setF({ ...f, days: on ? [...f.days, i].sort() : f.days.filter((x) => x !== i) })} />
            ))}
          </div>
          <div className="full">
            <Check label="Fenêtre active" checked={f.enabled} onChange={(v) => setF({ ...f, enabled: v })} />
          </div>
        </div>
        <Field label="Machines concernées">
          <TargetPicker value={f.targets} onChange={(targets) => setF({ ...f, targets })} />
        </Field>
      </div>
    </Modal>
  )
}

function Windows() {
  const { can } = useAuth()
  const r = useApi<Win[]>('/api/patches/windows')
  const [edit, setEdit] = useState<Win | null>(null)
  const [del, setDel] = useState<Win | null>(null)
  const { run } = useAction()
  const approve = can('patch.approve')
  return (
    <Panel
      flush
      title="Fenêtres de maintenance"
      actions={
        approve && (
          <Button variant="primary" icon="plus" onClick={() => setEdit({ name: '', targets: {}, days: [3], start_time: '22:00', duration_minutes: 180, reboot: 'if_required', enabled: true })}>
            Nouvelle fenêtre
          </Button>
        )
      }
    >
      <ErrorBox error={r.error} />
      <DataTable
        rows={r.data ?? []}
        rowKey={(w) => w.id!}
        empty="Aucune fenêtre : les mises à jour approuvées ne s’installent que sur demande."
        columns={[
          { key: 'name', label: 'Fenêtre', sortable: true, render: (w) => <span className="cell-main">{w.name}</span> },
          { key: 'when', label: 'Quand', render: (w) => `${w.days.map((d) => days[d]).join(', ')} à ${w.start_time} (${w.duration_minutes} min)` },
          { key: 'targets', label: 'Cibles', render: (w) => describeTargets(w.targets) },
          { key: 'reboot', label: 'Redémarrage', render: (w) => rebootOptions.find((o) => o.value === w.reboot)?.label.split(' (')[0] },
          { key: 'enabled', label: 'État', render: (w) => (w.enabled ? <Badge tone="ok">Active</Badge> : <Badge>Suspendue</Badge>) },
          { key: 'last_run', label: 'Dernière exécution', render: (w) => dateTime(w.last_run) },
          {
            key: 'actions',
            label: '',
            align: 'right',
            render: (w) =>
              approve && (
                <span className="row" style={{ justifyContent: 'flex-end', flexWrap: 'nowrap' }}>
                  <IconButton icon="play" label="Lancer maintenant" onClick={() => run(() => api.post(`/api/patches/windows/${w.id}/run`).then(r.reload), 'Installation lancée')} />
                  <IconButton icon="edit" label="Modifier" onClick={() => setEdit(w)} />
                  <IconButton icon="trash" label="Supprimer" onClick={() => setDel(w)} />
                </span>
              ),
          },
        ]}
      />
      {edit && <WindowModal win={edit} onClose={() => setEdit(null)} onSaved={r.reload} />}
      {del && (
        <Confirm
          title="Supprimer la fenêtre"
          confirmLabel="Supprimer"
          danger
          onClose={() => setDel(null)}
          onConfirm={async () => {
            await api.del(`/api/patches/windows/${del.id}`)
            r.reload()
          }}
        >
          La fenêtre « {del.name} » ne déclenchera plus d’installation.
        </Confirm>
      )}
    </Panel>
  )
}

type TabId = 'compliance' | 'updates' | 'cves' | 'fixes' | 'exceptions' | 'approvals' | 'windows'

export default function PatchesPage() {
  const [params, setParams] = useSearchParams()
  const tab = (params.get('tab') as TabId) || 'compliance'
  return (
    <div className="page">
      <PageHeader title="Mises à jour système" subtitle="Windows Update, apt, dnf et softwareupdate : recherche toutes les 12 h, approbation, puis installation en fenêtre de maintenance. CVE de Linux (OSV), Windows (MSRC) et logiciels tiers (NVD), priorisées par KEV et EPSS." />
      <Tabs
        tabs={[
          { id: 'compliance', label: 'Conformité' },
          { id: 'updates', label: 'Logiciels' },
          { id: 'cves', label: 'CVE' },
          { id: 'fixes', label: 'Correctifs' },
          { id: 'exceptions', label: 'Exceptions' },
          { id: 'approvals', label: 'Approbations' },
          { id: 'windows', label: 'Fenêtres de maintenance' },
        ]}
        value={tab}
        onChange={(v) => setParams({ tab: v }, { replace: true })}
      />
      {tab === 'compliance' && <Compliance />}
      {tab === 'updates' && <Updates />}
      {tab === 'cves' && <FleetCves />}
      {tab === 'fixes' && <FleetFixes />}
      {tab === 'exceptions' && <Exceptions />}
      {tab === 'approvals' && <Approvals />}
      {tab === 'windows' && <Windows />}
    </div>
  )
}
