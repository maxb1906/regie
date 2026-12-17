import { useState } from 'react'
import { Link } from 'react-router-dom'
import { api } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { dateTime } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { DataTable } from '@/components/DataTable'
import { TargetPicker, describeTargets, targetsEmpty, type Targets } from '@/components/TargetPicker'
import { Badge, Button, Check, Confirm, ErrorBox, Field, IconButton, Input, Modal, PageHeader, Panel, Select, useAction } from '@/components/ui'
import { ParamInputs } from './RunScriptModal'

interface Schedule {
  id?: string
  name: string
  script_id: string
  script_name?: string
  params: Record<string, string>
  targets: Targets
  kind: 'cron' | 'once'
  cron: string
  run_at: string | null
  enabled: boolean
  last_run?: string | null
  last_job_id?: string | null
  next_run?: string | null
}

const presets = [
  { value: '0 8 * * 1-5', label: 'Jours ouvrés à 8 h' },
  { value: '0 2 * * *', label: 'Chaque nuit à 2 h' },
  { value: '0 3 * * 0', label: 'Le dimanche à 3 h' },
  { value: '0 * * * *', label: 'Toutes les heures' },
  { value: '0 6 1 * *', label: 'Le 1er du mois à 6 h' },
]

function toLocalInput(iso: string | null) {
  if (!iso) return ''
  const d = new Date(iso)
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`
}

function ScheduleModal({ schedule, onClose, onSaved }: { schedule: Schedule; onClose: () => void; onSaved: () => void }) {
  const [s, setS] = useState<Schedule>(schedule)
  const scripts = useApi<any[]>('/api/scripts')
  const script = scripts.data?.find((x) => x.id === s.script_id)
  const { run, busy } = useAction()
  const ok = s.name.trim() && s.script_id && !targetsEmpty(s.targets) && (s.kind === 'cron' ? s.cron.trim() : s.run_at)
  return (
    <Modal
      title={s.id ? 'Modifier la planification' : 'Nouvelle planification'}
      onClose={onClose}
      size="lg"
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Annuler
          </Button>
          <Button
            variant="primary"
            busy={busy}
            disabled={!ok}
            onClick={() =>
              run(async () => {
                const body = { ...s }
                if (s.id) await api.put(`/api/schedules/${s.id}`, body)
                else await api.post('/api/schedules', body)
                onSaved()
                onClose()
              }, 'Planification enregistrée')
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
            <Input value={s.name} onChange={(e) => setS({ ...s, name: e.target.value })} autoFocus />
          </Field>
          <Field label="Script">
            <Select
              value={s.script_id}
              onChange={(e) => setS({ ...s, script_id: e.target.value, params: {} })}
              options={[{ value: '', label: 'Choisir…' }, ...(scripts.data ?? []).map((x) => ({ value: x.id, label: x.name }))]}
            />
          </Field>
          <Field label="Fréquence">
            <Select
              value={s.kind}
              onChange={(e) => setS({ ...s, kind: e.target.value as Schedule['kind'] })}
              options={[
                { value: 'cron', label: 'Récurrente' },
                { value: 'once', label: 'Une seule fois' },
              ]}
            />
          </Field>
          {s.kind === 'cron' ? (
            <Field label="Expression cron" hint="minute heure jour mois jour-de-semaine, heure du serveur">
              <Input value={s.cron} onChange={(e) => setS({ ...s, cron: e.target.value })} className="input mono" list="cron-presets" placeholder="0 2 * * *" />
              <datalist id="cron-presets">
                {presets.map((p) => (
                  <option key={p.value} value={p.value}>
                    {p.label}
                  </option>
                ))}
              </datalist>
            </Field>
          ) : (
            <Field label="Date et heure">
              <Input type="datetime-local" value={toLocalInput(s.run_at)} onChange={(e) => setS({ ...s, run_at: e.target.value ? new Date(e.target.value).toISOString() : null })} />
            </Field>
          )}
          <div className="full">
            <Check label="Planification active" checked={s.enabled} onChange={(v) => setS({ ...s, enabled: v })} />
          </div>
        </div>
        {s.kind === 'cron' && (
          <div className="chips">
            {presets.map((p) => (
              <button key={p.value} type="button" className="chip" onClick={() => setS({ ...s, cron: p.value })}>
                {p.label}
              </button>
            ))}
          </div>
        )}
        {script && <ParamInputs params={script.params ?? []} values={s.params} onChange={(params) => setS({ ...s, params })} />}
        <Field label="Cibles" hint="Les groupes et sites sont résolus à chaque exécution : les nouvelles machines sont incluses.">
          <TargetPicker value={s.targets} onChange={(targets) => setS({ ...s, targets })} />
        </Field>
      </div>
    </Modal>
  )
}

export default function SchedulesPage() {
  const { can } = useAuth()
  const list = useApi<Schedule[]>('/api/schedules', { interval: 30000 })
  const [edit, setEdit] = useState<Schedule | null>(null)
  const [del, setDel] = useState<Schedule | null>(null)
  const write = can('scripts.write')
  return (
    <div className="page">
      <PageHeader
        title="Planifications"
        subtitle="Exécutions automatiques de scripts de la bibliothèque. Les machines hors ligne exécutent le script à leur reconnexion (pendant 7 jours)."
        actions={
          write && (
            <Button
              variant="primary"
              icon="plus"
              onClick={() => setEdit({ name: '', script_id: '', params: {}, targets: {}, kind: 'cron', cron: '0 2 * * *', run_at: null, enabled: true })}
            >
              Nouvelle planification
            </Button>
          )
        }
      />
      <ErrorBox error={list.error} />
      <Panel flush>
        <DataTable
          rows={list.data ?? []}
          rowKey={(s) => s.id!}
          empty="Aucune planification."
          columns={[
            { key: 'name', label: 'Nom', sortable: true, render: (s) => <span className="cell-main">{s.name}</span> },
            { key: 'script_name', label: 'Script', sortable: true },
            { key: 'when', label: 'Quand', render: (s) => (s.kind === 'cron' ? <span className="mono">{s.cron}</span> : dateTime(s.run_at)) },
            { key: 'targets', label: 'Cibles', render: (s) => describeTargets(s.targets) },
            { key: 'enabled', label: 'État', render: (s) => (s.enabled ? <Badge tone="ok">Active</Badge> : <Badge>Suspendue</Badge>) },
            { key: 'next_run', label: 'Prochaine', render: (s) => (s.enabled ? dateTime(s.next_run) : '—') },
            {
              key: 'last_run',
              label: 'Dernière',
              render: (s) =>
                s.last_job_id ? (
                  <Link className="link" to={`/jobs/${s.last_job_id}`}>
                    {dateTime(s.last_run)}
                  </Link>
                ) : (
                  <span className="muted">jamais</span>
                ),
            },
            {
              key: 'actions',
              label: '',
              align: 'right',
              render: (s) =>
                write && (
                  <span className="row" style={{ justifyContent: 'flex-end' }}>
                    <IconButton icon="edit" label="Modifier" onClick={() => setEdit(s)} />
                    <IconButton icon="trash" label="Supprimer" onClick={() => setDel(s)} />
                  </span>
                ),
            },
          ]}
        />
      </Panel>
      {edit && <ScheduleModal schedule={edit} onClose={() => setEdit(null)} onSaved={list.reload} />}
      {del && (
        <Confirm
          title="Supprimer la planification"
          confirmLabel="Supprimer"
          danger
          onClose={() => setDel(null)}
          onConfirm={async () => {
            await api.del(`/api/schedules/${del.id}`)
            list.reload()
          }}
        >
          La planification « {del.name} » ne s’exécutera plus.
        </Confirm>
      )}
    </div>
  )
}
