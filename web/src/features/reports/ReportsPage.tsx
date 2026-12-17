import { useState } from 'react'
import { api } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { bytes, dateTime } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { DataTable } from '@/components/DataTable'
import { Badge, Button, Check, ErrorBox, Field, IconButton, Input, Modal, PageHeader, Panel, Select, useAction, useToast } from '@/components/ui'
import { downloadFile } from '@/components/itsm'

const freqLabel: Record<string, string> = { daily: 'Chaque jour', weekly: 'Chaque semaine', monthly: 'Chaque mois' }
const days = ['dimanche', 'lundi', 'mardi', 'mercredi', 'jeudi', 'vendredi', 'samedi']

function when(s: any) {
  const h = `${String(s.hour).padStart(2, '0')} h`
  if (s.frequency === 'weekly') return `le ${days[s.weekday]} à ${h}`
  if (s.frequency === 'monthly') return s.monthday >= 29 ? `le ${s.monthday} (ou le dernier jour) à ${h}` : `le ${s.monthday} à ${h}`
  return `à ${h}`
}

function useKinds() {
  return useApi<{ id: string; label: string; description: string; grouped: boolean }[]>('/api/reports/kinds')
}

function GroupSelect({ value, onChange, disabled }: { value: string; onChange: (v: string) => void; disabled?: boolean }) {
  const { user } = useAuth()
  const groups = useApi<any[]>('/api/groups')
  const unrestricted = user?.all_groups || user?.permissions.includes('*')
  return (
    <Select
      value={value}
      disabled={disabled}
      onChange={(e) => onChange(e.target.value)}
      options={[...(unrestricted ? [{ value: '', label: 'Tout le parc' }] : [{ value: '', label: 'Choisir un groupe' }]), ...(groups.data ?? []).map((g) => ({ value: g.id, label: g.name }))]}
    />
  )
}

function ScheduleEditor({ s, onClose, onDone }: { s: any | null; onClose: () => void; onDone: () => void }) {
  const kinds = useKinds()
  const [v, setV] = useState({
    name: s?.name ?? '',
    kind: s?.kind ?? 'fleet',
    group_id: s?.group_id ?? '',
    frequency: s?.frequency ?? 'weekly',
    weekday: String(s?.weekday ?? 1),
    monthday: String(s?.monthday ?? 1),
    hour: String(s?.hour ?? 7),
    recipients: (s?.recipients ?? []).join(', '),
    enabled: s?.enabled ?? true,
  })
  const { run, busy } = useAction()
  const grouped = kinds.data?.find((k) => k.id === v.kind)?.grouped
  const save = () =>
    run(() => {
      const body = {
        name: v.name,
        kind: v.kind,
        group_id: grouped ? v.group_id : '',
        frequency: v.frequency,
        weekday: Number(v.weekday),
        monthday: Number(v.monthday),
        hour: Number(v.hour),
        recipients: v.recipients.split(/[,;\s]+/).filter(Boolean),
        enabled: v.enabled,
      }
      return s ? api.put(`/api/reports/schedules/${s.id}`, body) : api.post('/api/reports/schedules', body)
    }, 'Planification enregistrée').then((x) => {
      if (x) {
        onDone()
        onClose()
      }
    })
  return (
    <Modal
      title={s ? 'Modifier la planification' : 'Planifier un rapport'}
      onClose={onClose}
      footer={
        <Button variant="primary" busy={busy} disabled={!v.name.trim() || !v.recipients.trim()} onClick={save}>
          Enregistrer
        </Button>
      }
    >
      <div className="stack">
        <Field label="Nom">
          <Input value={v.name} onChange={(e) => setV({ ...v, name: e.target.value })} autoFocus placeholder="Ex. : patchs du lundi" />
        </Field>
        <div className="form-grid">
          <Field label="Rapport">
            <Select value={v.kind} onChange={(e) => setV({ ...v, kind: e.target.value })} options={(kinds.data ?? []).map((k) => ({ value: k.id, label: k.label }))} />
          </Field>
          <Field label="Machines">
            <GroupSelect value={v.group_id} onChange={(g) => setV({ ...v, group_id: g })} disabled={!grouped} />
          </Field>
        </div>
        <div className="form-grid">
          <Field label="Fréquence">
            <Select value={v.frequency} onChange={(e) => setV({ ...v, frequency: e.target.value })} options={Object.entries(freqLabel).map(([value, label]) => ({ value, label }))} />
          </Field>
          {v.frequency === 'weekly' && (
            <Field label="Jour">
              <Select value={v.weekday} onChange={(e) => setV({ ...v, weekday: e.target.value })} options={[1, 2, 3, 4, 5, 6, 0].map((d) => ({ value: String(d), label: days[d] }))} />
            </Field>
          )}
          {v.frequency === 'monthly' && (
            <Field label="Jour du mois" hint="29 à 31 : dernier jour des mois plus courts">
              <Select value={v.monthday} onChange={(e) => setV({ ...v, monthday: e.target.value })} options={Array.from({ length: 31 }, (_, i) => ({ value: String(i + 1), label: String(i + 1) }))} />
            </Field>
          )}
          <Field label="Heure">
            <Select value={v.hour} onChange={(e) => setV({ ...v, hour: e.target.value })} options={Array.from({ length: 24 }, (_, i) => ({ value: String(i), label: `${String(i).padStart(2, '0')} h` }))} />
          </Field>
        </div>
        <Field label="Destinataires" hint="Adresses séparées par des virgules ; envoi par le serveur SMTP de Régie">
          <Input value={v.recipients} onChange={(e) => setV({ ...v, recipients: e.target.value })} placeholder="moi@exemple.be" />
        </Field>
        <Check label="Active" checked={v.enabled} onChange={(x) => setV({ ...v, enabled: x })} />
      </div>
    </Modal>
  )
}

export default function ReportsPage() {
  const { can } = useAuth()
  const toast = useToast()
  const kinds = useKinds()
  const runs = useApi<any[]>('/api/reports/runs', { interval: 60000 })
  const manage = can('reports.manage')
  const schedules = useApi<any[]>(manage ? '/api/reports/schedules' : null)
  const [kind, setKind] = useState('fleet')
  const [group, setGroup] = useState('')
  const [edit, setEdit] = useState<any | null | undefined>(undefined)
  const { run, busy } = useAction()
  const grouped = kinds.data?.find((k) => k.id === kind)?.grouped
  const dl = (r: any) => downloadFile(`/api/reports/runs/${r.id}/pdf`, `regie-${r.kind}-${r.created_at.slice(0, 10)}.pdf`).catch((e) => toast(e.message, 'bad'))
  const generate = () =>
    run(() => api.post('/api/reports/generate', { kind, group_id: grouped ? group : '' }), 'Rapport généré').then((x: any) => {
      if (!x) return
      runs.reload()
      dl({ id: x.id, kind, created_at: new Date().toISOString() })
    })
  return (
    <div className="page">
      <PageHeader title="Rapports" subtitle="Rapports PDF du parc, des patchs, des CVE, des SLA et des licences, à la demande ou envoyés par e-mail." />
      <Panel title="Générer un rapport">
        <div className="form-grid">
          <Field label="Rapport" hint={kinds.data?.find((k) => k.id === kind)?.description}>
            <Select value={kind} onChange={(e) => setKind(e.target.value)} options={(kinds.data ?? []).map((k) => ({ value: k.id, label: k.label }))} />
          </Field>
          <Field label="Machines">
            <GroupSelect value={group} onChange={setGroup} disabled={!grouped} />
          </Field>
        </div>
        <div className="row" style={{ marginTop: 12 }}>
          <Button variant="primary" icon="download" busy={busy} onClick={generate}>
            Générer et télécharger
          </Button>
        </div>
      </Panel>
      {manage && (
        <Panel
          title="Envois planifiés"
          flush
          actions={
            <Button icon="plus" onClick={() => setEdit(null)}>
              Planifier
            </Button>
          }
        >
          <ErrorBox error={schedules.error} onRetry={schedules.reload} />
          <DataTable
            rows={schedules.data ?? []}
            rowKey={(s: any) => s.id}
            empty="Aucun envoi planifié."
            columns={[
              { key: 'name', label: 'Nom', render: (s: any) => <span className="cell-main">{s.name}</span> },
              { key: 'kind', label: 'Rapport', render: (s: any) => `${kinds.data?.find((k) => k.id === s.kind)?.label ?? s.kind}${s.group_name ? ` · ${s.group_name}` : ''}` },
              { key: 'when', label: 'Quand', render: (s: any) => `${freqLabel[s.frequency]} ${when(s)}` },
              { key: 'to', label: 'Destinataires', render: (s: any) => <span className="small">{s.recipients.join(', ')}</span> },
              {
                key: 'state',
                label: 'État',
                render: (s: any) =>
                  !s.enabled ? (
                    <Badge tone="muted">suspendu</Badge>
                  ) : s.last_error ? (
                    <span title={s.last_error}>
                      <Badge tone="bad">échec</Badge> <span className="small muted">{s.last_error}</span>
                    </span>
                  ) : (
                    <span className="small muted">prochain envoi {dateTime(s.next_run_at)}</span>
                  ),
              },
              {
                key: 'actions',
                label: '',
                render: (s: any) => (
                  <span className="row">
                    <Button onClick={() => run(() => api.post(`/api/reports/schedules/${s.id}/run`), 'Rapport envoyé').then(() => { schedules.reload(); runs.reload() })}>Envoyer maintenant</Button>
                    <IconButton icon="edit" label="Modifier" onClick={() => setEdit(s)} />
                    <IconButton icon="trash" label="Supprimer" onClick={() => confirm(`Supprimer « ${s.name} » ?`) && run(() => api.del(`/api/reports/schedules/${s.id}`), 'Planification supprimée').then(schedules.reload)} />
                  </span>
                ),
              },
            ]}
          />
        </Panel>
      )}
      <Panel title="Rapports récents" flush>
        <ErrorBox error={runs.error} onRetry={runs.reload} />
        <DataTable
          rows={runs.data ?? []}
          rowKey={(r: any) => r.id}
          empty="Aucun rapport généré."
          columns={[
            { key: 'title', label: 'Rapport', render: (r: any) => <span className="cell-main">{r.title}</span> },
            { key: 'source', label: 'Origine', render: (r: any) => r.schedule_name || <span className="muted">à la demande · {r.created_by}</span> },
            { key: 'created_at', label: 'Généré', render: (r: any) => dateTime(r.created_at) },
            {
              key: 'mail',
              label: 'Envoi',
              render: (r: any) => (r.error ? <Badge tone="bad">{r.error}</Badge> : r.emailed_to.length ? <span className="small">{r.emailed_to.join(', ')}</span> : <span className="muted">—</span>),
            },
            { key: 'size', label: 'Taille', render: (r: any) => <span className="small muted">{bytes(r.size_bytes)}</span> },
            { key: 'dl', label: '', render: (r: any) => <IconButton icon="download" label="Télécharger" onClick={() => dl(r)} /> },
          ]}
        />
      </Panel>
      {edit !== undefined && <ScheduleEditor s={edit} onClose={() => setEdit(undefined)} onDone={schedules.reload} />}
    </div>
  )
}
