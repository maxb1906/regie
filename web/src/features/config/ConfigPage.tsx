import { useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { api } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { dateTime, osLabel } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { DataTable } from '@/components/DataTable'
import { JobOutput } from '@/components/JobOutput'
import { describeTargets, TargetPicker, targetsEmpty, type Targets } from '@/components/TargetPicker'
import { Badge, Button, Check, Confirm, ErrorBox, Field, IconButton, Input, Modal, PageHeader, Panel, Select, Tabs, useAction } from '@/components/ui'
import { ItemsEditor, summarize, type ConfigItem } from './providers'

interface Policy {
  id?: string
  name: string
  description: string
  os: string
  enforce: boolean
  items: ConfigItem[]
  targets: Targets
  enabled: boolean
  revision?: number
  updated_at?: string
  compliant?: number
  non_compliant?: number
}

const osOptions = [
  { value: '', label: 'Tous les systèmes' },
  { value: 'windows', label: 'Windows' },
  { value: 'linux', label: 'Linux' },
  { value: 'darwin', label: 'macOS' },
]

function PolicyEditor({ policy, onClose, onSaved }: { policy: Policy; onClose: () => void; onSaved: () => void }) {
  const [p, setP] = useState<Policy>(policy)
  const { run, busy } = useAction()
  return (
    <Modal
      title={p.id ? `Modifier « ${policy.name} »` : 'Nouvelle politique'}
      size="xl"
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Annuler
          </Button>
          <Button
            variant="primary"
            busy={busy}
            disabled={!p.name.trim() || !p.items.length || targetsEmpty(p.targets)}
            onClick={() =>
              run(async () => {
                if (p.id) await api.put(`/api/config/policies/${p.id}`, p)
                else await api.post('/api/config/policies', p)
                onSaved()
                onClose()
              }, 'Politique enregistrée ; les agents l’appliqueront dans les 30 minutes')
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
            <Input value={p.name} onChange={(e) => setP({ ...p, name: e.target.value })} autoFocus />
          </Field>
          <Field label="Systèmes">
            <Select value={p.os} onChange={(e) => setP({ ...p, os: e.target.value })} options={osOptions} />
          </Field>
          <Field label="Description" wide>
            <Input value={p.description} onChange={(e) => setP({ ...p, description: e.target.value })} />
          </Field>
          <div className="full row" style={{ gap: 24 }}>
            <Check label="Corriger automatiquement" hint="Sinon, audit seul : la conformité est mesurée sans rien modifier." checked={p.enforce} onChange={(v) => setP({ ...p, enforce: v })} />
            <Check label="Politique active" checked={p.enabled} onChange={(v) => setP({ ...p, enabled: v })} />
          </div>
        </div>
        <h3>Réglages</h3>
        <ItemsEditor items={p.items} onChange={(items) => setP({ ...p, items })} os={p.os || undefined} />
        <h3>Machines concernées</h3>
        <TargetPicker value={p.targets} onChange={(targets) => setP({ ...p, targets })} />
      </div>
    </Modal>
  )
}

function ComplianceModal({ policy, onClose }: { policy: Policy; onClose: () => void }) {
  const r = useApi<any[]>(`/api/config/policies/${policy.id}/compliance`)
  return (
    <Modal title={`Conformité : ${policy.name}`} size="xl" onClose={onClose}>
      <DataTable
        dense
        rows={r.data ?? []}
        rowKey={(c) => c.machine_id}
        empty={r.loading ? 'Chargement…' : 'Aucun rapport reçu pour l’instant.'}
        columns={[
          {
            key: 'hostname',
            label: 'Machine',
            sortable: true,
            render: (c) => (
              <Link className="link" to={`/machines/${c.machine_id}?tab=policies`}>
                {c.hostname}
              </Link>
            ),
          },
          { key: 'compliant', label: 'État', sortable: true, render: (c) => (c.compliant ? <Badge tone="ok">Conforme</Badge> : <Badge tone="bad">Non conforme</Badge>) },
          {
            key: 'results',
            label: 'Écarts',
            render: (c) =>
              (c.results ?? [])
                .filter((x: any) => !x.compliant)
                .map((x: any) => (
                  <div key={x.id} className="small">
                    {x.provider} {x.id}
                    {x.error ? ` : ${x.error}` : ''}
                  </div>
                )),
          },
          { key: 'updated_at', label: 'Rapport', render: (c) => <span className="muted">{dateTime(c.updated_at)}</span> },
        ]}
      />
    </Modal>
  )
}

function Policies() {
  const { can } = useAuth()
  const r = useApi<Policy[]>('/api/config/policies', { interval: 60000 })
  const [edit, setEdit] = useState<Policy | null>(null)
  const [comp, setComp] = useState<Policy | null>(null)
  const [del, setDel] = useState<Policy | null>(null)
  const { run } = useAction()
  const write = can('config.write')
  return (
    <Panel
      flush
      title="Politiques"
      actions={
        write && (
          <Button variant="primary" icon="plus" onClick={() => setEdit({ name: '', description: '', os: '', enforce: true, items: [], targets: {}, enabled: true })}>
            Nouvelle politique
          </Button>
        )
      }
    >
      <div className="panel-body">
        <p className="muted small">Les agents vérifient leurs politiques toutes les 30 minutes et à chaque connexion, et corrigent les écarts si la politique l’impose.</p>
      </div>
      <ErrorBox error={r.error} />
      <DataTable
        rows={r.data ?? []}
        rowKey={(p) => p.id!}
        empty="Aucune politique."
        columns={[
          {
            key: 'name',
            label: 'Politique',
            sortable: true,
            render: (p) => (
              <div>
                <div className="cell-main">{p.name}</div>
                <div className="cell-sub">{p.items.map(summarize).slice(0, 3).join(' ; ')}{p.items.length > 3 ? ` (+${p.items.length - 3})` : ''}</div>
              </div>
            ),
          },
          { key: 'os', label: 'Systèmes', render: (p) => (p.os ? osLabel[p.os] : 'Tous') },
          { key: 'targets', label: 'Cibles', render: (p) => describeTargets(p.targets) },
          { key: 'mode', label: 'Mode', render: (p) => (!p.enabled ? <Badge>Désactivée</Badge> : p.enforce ? <Badge tone="info">Correction</Badge> : <Badge>Audit</Badge>) },
          {
            key: 'compliance',
            label: 'Conformité',
            render: (p) => (
              <button className="link" style={{ border: 0, background: 'none', cursor: 'pointer', font: 'inherit' }} onClick={() => setComp(p)}>
                {p.compliant ?? 0} conforme(s), <span style={{ color: p.non_compliant ? 'var(--alarme)' : undefined }}>{p.non_compliant ?? 0} en écart</span>
              </button>
            ),
          },
          {
            key: 'actions',
            label: '',
            align: 'right',
            render: (p) => (
              <span className="row" style={{ justifyContent: 'flex-end', flexWrap: 'nowrap' }}>
                {can('config.apply') && <IconButton icon="play" label="Appliquer maintenant" onClick={() => run(() => api.post(`/api/config/policies/${p.id}/apply`), 'Application demandée aux machines en ligne')} />}
                {write && <IconButton icon="edit" label="Modifier" onClick={() => setEdit(p)} />}
                {write && <IconButton icon="trash" label="Supprimer" onClick={() => setDel(p)} />}
              </span>
            ),
          },
        ]}
      />
      {edit && <PolicyEditor policy={edit} onClose={() => setEdit(null)} onSaved={r.reload} />}
      {comp && <ComplianceModal policy={comp} onClose={() => setComp(null)} />}
      {del && (
        <Confirm
          title="Supprimer la politique"
          confirmLabel="Supprimer"
          danger
          onClose={() => setDel(null)}
          onConfirm={async () => {
            await api.del(`/api/config/policies/${del.id}`)
            r.reload()
          }}
        >
          La politique « {del.name} » ne sera plus appliquée. Les réglages déjà posés sur les machines restent en place.
        </Confirm>
      )}
    </Panel>
  )
}

function Actions() {
  const [mode, setMode] = useState<'set' | 'test' | 'get'>('test')
  const [items, setItems] = useState<ConfigItem[]>([])
  const [targets, setTargets] = useState<Targets>({})
  const [job, setJob] = useState<string | null>(null)
  const { run, busy } = useAction()
  if (job)
    return (
      <Panel title="Résultat" actions={<Button onClick={() => setJob(null)}>Nouvelle action</Button>}>
        <JobOutput jobId={job} />
      </Panel>
    )
  return (
    <Panel title="Action ponctuelle">
      <div className="stack">
        <p className="muted">Appliquer, vérifier ou relever un réglage sur des machines, une seule fois, sans créer de politique.</p>
        <Field label="Mode">
          <Select
            value={mode}
            onChange={(e) => setMode(e.target.value as typeof mode)}
            options={[
              { value: 'test', label: 'Vérifier la conformité (sans rien modifier)' },
              { value: 'get', label: 'Relever la valeur actuelle' },
              { value: 'set', label: 'Appliquer' },
            ]}
          />
        </Field>
        <ItemsEditor items={items} onChange={setItems} />
        <Field label="Cibles">
          <TargetPicker value={targets} onChange={setTargets} />
        </Field>
        <div className="row">
          <Button variant="primary" icon="play" busy={busy} disabled={!items.length || targetsEmpty(targets)} onClick={() => run(async () => setJob((await api.post('/api/config/actions', { mode, items, targets })).job_id))}>
            Lancer
          </Button>
        </div>
      </div>
    </Panel>
  )
}

function Laps() {
  const { can } = useAuth()
  const s = useApi<any>('/api/config/laps')
  const status = useApi<any[]>('/api/config/laps/status')
  const [f, setF] = useState<any>(null)
  const { run, busy } = useAction()
  const v = f ?? s.data
  const admin = can('settings.admin')
  return (
    <div className="stack">
      <Panel title="Mot de passe administrateur local (LAPS)">
        {!v ? (
          <ErrorBox error={s.error} />
        ) : (
          <form
            className="form-grid"
            onSubmit={(e) => {
              e.preventDefault()
              run(async () => {
                await api.put('/api/config/laps', { ...v, length: Number(v.length), rotate_days: Number(v.rotate_days) })
                setF(null)
                s.reload()
              }, 'Réglages LAPS enregistrés')
            }}
          >
            <div className="full">
              <Check
                label="Gérer le mot de passe administrateur local"
                hint="Régie génère un mot de passe unique par machine, le fait tourner régulièrement et le conserve chiffré. Chaque consultation est journalisée."
                checked={v.enabled}
                onChange={(b) => admin && setF({ ...v, enabled: b })}
              />
            </div>
            <Field label="Compte Windows">
              <Input value={v.account_windows} disabled={!admin} onChange={(e) => setF({ ...v, account_windows: e.target.value })} />
            </Field>
            <Field label="Compte Linux / macOS">
              <Input value={v.account_unix} disabled={!admin} onChange={(e) => setF({ ...v, account_unix: e.target.value })} />
            </Field>
            <Field label="Longueur">
              <Input type="number" min={14} max={64} value={v.length} disabled={!admin} onChange={(e) => setF({ ...v, length: e.target.value })} />
            </Field>
            <Field label="Rotation tous les (jours)">
              <Input type="number" min={1} value={v.rotate_days} disabled={!admin} onChange={(e) => setF({ ...v, rotate_days: e.target.value })} />
            </Field>
            {admin && (
              <div className="row">
                <Button variant="primary" type="submit" busy={busy}>
                  Enregistrer
                </Button>
              </div>
            )}
          </form>
        )}
      </Panel>
      <Panel flush title="État par machine">
        <DataTable
          dense
          rows={status.data ?? []}
          rowKey={(m) => m.machine_id}
          empty="Aucune machine gérée pour l’instant."
          columns={[
            {
              key: 'hostname',
              label: 'Machine',
              sortable: true,
              render: (m) => (
                <Link className="link" to={`/machines/${m.machine_id}?tab=policies`}>
                  {m.hostname}
                </Link>
              ),
            },
            { key: 'account', label: 'Compte' },
            { key: 'rotated_at', label: 'Dernière rotation', sortable: true, render: (m) => (m.rotated_at ? dateTime(m.rotated_at) : <span className="muted">jamais</span>) },
            { key: 'pending', label: '', render: (m) => (m.pending ? <Badge tone="info">Rotation en attente</Badge> : '') },
          ]}
        />
      </Panel>
    </div>
  )
}

type TabId = 'policies' | 'actions' | 'laps'

export default function ConfigPage() {
  const { can } = useAuth()
  const [params, setParams] = useSearchParams()
  const tabs: { id: TabId; label: string }[] = [{ id: 'policies', label: 'Politiques' }]
  if (can('config.apply')) tabs.push({ id: 'actions', label: 'Action ponctuelle' })
  tabs.push({ id: 'laps', label: 'Mots de passe administrateur' })
  const tab = (tabs.find((t) => t.id === params.get('tab'))?.id ?? 'policies') as TabId
  return (
    <div className="page">
      <PageHeader title="Configuration" subtitle="Réglages imposés aux machines : registre, services, imprimantes, comptes et groupes locaux, fichiers, tâches planifiées, pare-feu." />
      <Tabs tabs={tabs} value={tab} onChange={(v) => setParams({ tab: v }, { replace: true })} />
      {tab === 'policies' && <Policies />}
      {tab === 'actions' && <Actions />}
      {tab === 'laps' && <Laps />}
    </div>
  )
}
