import { useState } from 'react'
import { api } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { DataTable } from '@/components/DataTable'
import { Button, Check, Confirm, ErrorBox, Field, IconButton, Input, Modal, PageHeader, Panel, Select, Tabs, useAction } from '@/components/ui'
import { priorityLabel, useTicketUsers } from '@/components/itsm'

const levels = ['Élevé', 'Moyen', 'Faible']

function General() {
  const r = useApi<any>('/api/tickets/settings')
  const queues = useApi<any[]>('/api/tickets/queues')
  const [v, setV] = useState<any>(null)
  const { run, busy } = useAction()
  const s = v ?? r.data
  if (!s) return <ErrorBox error={r.error} />
  const setCell = (i: number, j: number, p: number) => setV({ ...s, matrix: s.matrix.map((row: number[], a: number) => row.map((x, b) => (a === i && b === j ? p : x))) })
  return (
    <div className="grid-2">
      <Panel title="Matrice de priorité">
        <p className="muted small">Priorité calculée à partir de l’impact (lignes) et de l’urgence (colonnes).</p>
        <table className="table table-dense">
          <thead>
            <tr>
              <th>Impact \ urgence</th>
              {levels.map((l) => (
                <th key={l}>{l}</th>
              ))}
            </tr>
          </thead>
          <tbody>
            {s.matrix.map((row: number[], i: number) => (
              <tr key={i}>
                <th>{levels[i]}</th>
                {row.map((p, j) => (
                  <td key={j}>
                    <Select aria-label={`Impact ${levels[i]}, urgence ${levels[j]}`} value={String(p)} onChange={(e) => setCell(i, j, Number(e.target.value))} options={[1, 2, 3, 4].map((x) => ({ value: String(x), label: `P${x}` }))} />
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </Panel>
      <Panel title="Fonctionnement">
        <div className="stack">
          <Field label="Clôture automatique des tickets résolus après (jours)" hint="0 : jamais">
            <Input type="number" min={0} max={90} value={s.auto_close_days} onChange={(e) => setV({ ...s, auto_close_days: Number(e.target.value) })} />
          </Field>
          <Field label="Alerte SLA à (% du délai consommé)">
            <Input type="number" min={1} max={99} value={s.warn_pct} onChange={(e) => setV({ ...s, warn_pct: Number(e.target.value) })} />
          </Field>
          <Field label="File par défaut">
            <Select value={s.default_queue_id ?? ''} onChange={(e) => setV({ ...s, default_queue_id: e.target.value })} options={[{ value: '', label: '—' }, ...(queues.data ?? []).map((q) => ({ value: q.id, label: q.name }))]} />
          </Field>
          <Field label="Catégories (une par ligne)">
            <textarea className="input textarea" rows={8} value={(s.categories ?? []).join('\n')} onChange={(e) => setV({ ...s, categories: e.target.value.split('\n').map((x) => x.trim()).filter(Boolean) })} />
          </Field>
          <div>
            <Button variant="primary" busy={busy} disabled={!v} onClick={() => run(() => api.put('/api/tickets/settings', s), 'Réglages enregistrés').then(() => { setV(null); r.reload() })}>
              Enregistrer
            </Button>
          </div>
        </div>
      </Panel>
    </div>
  )
}

function Queues() {
  const r = useApi<any[]>('/api/tickets/queues')
  const users = useTicketUsers()
  const [edit, setEdit] = useState<any>(null)
  const [del, setDel] = useState<any>(null)
  const { run, busy } = useAction()
  return (
    <Panel
      flush
      title="Files de traitement"
      actions={
        <Button icon="plus" onClick={() => setEdit({ name: '', description: '', email: '', member_ids: [] })}>
          Nouvelle file
        </Button>
      }
    >
      <DataTable
        dense
        rows={r.data ?? []}
        rowKey={(q) => q.id}
        onRowClick={(q) => setEdit(q)}
        empty="Aucune file."
        columns={[
          { key: 'name', label: 'File', render: (q) => <span className="cell-main">{q.name}</span> },
          { key: 'description', label: 'Description' },
          { key: 'email', label: 'E-mail de notification' },
          { key: 'member_ids', label: 'Membres', align: 'right', render: (q) => q.member_ids.length },
          { key: 'open', label: 'Tickets ouverts', align: 'right' },
          { key: 'del', label: '', align: 'right', render: (q) => <IconButton icon="trash" label="Supprimer" onClick={(e) => { e.stopPropagation(); setDel(q) }} /> },
        ]}
      />
      {edit && (
        <Modal
          title={edit.id ? `File ${edit.name}` : 'Nouvelle file'}
          onClose={() => setEdit(null)}
          footer={
            <Button
              variant="primary"
              busy={busy}
              disabled={!edit.name.trim()}
              onClick={() =>
                run(async () => {
                  const body = { name: edit.name, description: edit.description, email: edit.email, member_ids: edit.member_ids }
                  if (edit.id) await api.put(`/api/tickets/queues/${edit.id}`, body)
                  else await api.post('/api/tickets/queues', body)
                  setEdit(null)
                  r.reload()
                }, 'File enregistrée')
              }
            >
              Enregistrer
            </Button>
          }
        >
          <div className="stack">
            <Field label="Nom">
              <Input value={edit.name} onChange={(e) => setEdit({ ...edit, name: e.target.value })} />
            </Field>
            <Field label="Description">
              <Input value={edit.description} onChange={(e) => setEdit({ ...edit, description: e.target.value })} />
            </Field>
            <Field label="E-mail de notification" hint="Prévenu de chaque nouveau ticket de la file">
              <Input type="email" value={edit.email} onChange={(e) => setEdit({ ...edit, email: e.target.value })} />
            </Field>
            <Field label="Membres">
              <div className="stack">
                {(users.data ?? []).filter((u: any) => u.can_assign).map((u: any) => (
                  <Check
                    key={u.id}
                    label={u.display_name || u.username}
                    checked={edit.member_ids.includes(u.id)}
                    onChange={(x) => setEdit({ ...edit, member_ids: x ? [...edit.member_ids, u.id] : edit.member_ids.filter((y: string) => y !== u.id) })}
                  />
                ))}
              </div>
            </Field>
          </div>
        </Modal>
      )}
      {del && (
        <Confirm title="Supprimer la file" danger confirmLabel="Supprimer" onClose={() => setDel(null)} onConfirm={() => api.del(`/api/tickets/queues/${del.id}`).then(r.reload)}>
          La file « {del.name} » sera supprimée. Ses tickets restent, sans file.
        </Confirm>
      )}
    </Panel>
  )
}

function fmtMin(m: number) {
  if (m % 1440 === 0) return `${m / 1440} j`
  if (m % 60 === 0) return `${m / 60} h`
  return `${m} min`
}

const days = ['Dimanche', 'Lundi', 'Mardi', 'Mercredi', 'Jeudi', 'Vendredi', 'Samedi']

function SLA() {
  const r = useApi<any>('/api/tickets/sla')
  const [targets, setTargets] = useState<any[] | null>(null)
  const [cal, setCal] = useState<any>(null)
  const { run, busy } = useAction()
  if (!r.data) return <ErrorBox error={r.error} />
  const ts: any[] = targets ?? r.data.targets
  const rows: any[] = []
  for (const type of ['incident', 'request'])
    for (const p of [1, 2, 3, 4]) rows.push(ts.find((t) => t.type === type && t.priority === p) ?? { type, priority: p, respond_minutes: 60, resolve_minutes: 480, calendar_id: null })
  const upd = (t: any, k: string, x: any) => setTargets(rows.map((y) => (y.type === t.type && y.priority === t.priority ? { ...y, [k]: x } : y)))
  const calOptions = [{ value: '', label: '24 h / 24, 7 j / 7' }, ...r.data.calendars.map((c: any) => ({ value: c.id, label: c.name }))]
  return (
    <div className="stack">
      <Panel
        flush
        title="Objectifs de service"
        actions={
          <Button variant="primary" busy={busy} disabled={!targets} onClick={() => run(() => api.put('/api/tickets/sla', rows.map((t) => ({ ...t, calendar_id: t.calendar_id || null }))), 'Objectifs enregistrés').then(() => { setTargets(null); r.reload() })}>
            Enregistrer
          </Button>
        }
      >
        <DataTable
          dense
          rows={rows}
          rowKey={(t) => t.type + t.priority}
          columns={[
            { key: 'type', label: 'Type', render: (t) => (t.type === 'incident' ? 'Incident' : 'Demande') },
            { key: 'priority', label: 'Priorité', render: (t) => priorityLabel[t.priority] },
            { key: 'respond_minutes', label: 'Prise en charge (min)', render: (t) => <Input type="number" min={1} value={t.respond_minutes} onChange={(e) => upd(t, 'respond_minutes', Number(e.target.value))} style={{ maxWidth: 110 }} /> },
            { key: 'resolve_minutes', label: 'Résolution (min)', render: (t) => <span className="row"><Input type="number" min={1} value={t.resolve_minutes} onChange={(e) => upd(t, 'resolve_minutes', Number(e.target.value))} style={{ maxWidth: 110 }} /><span className="muted small">{fmtMin(t.resolve_minutes)}</span></span> },
            { key: 'calendar_id', label: 'Horaires', render: (t) => <Select value={t.calendar_id ?? ''} onChange={(e) => upd(t, 'calendar_id', e.target.value)} options={calOptions} /> },
          ]}
        />
      </Panel>
      <Panel
        flush
        title="Horaires de service"
        actions={
          <Button icon="plus" onClick={() => setCal({ name: '', timezone: 'Europe/Brussels', hours: { '1': [['08:30', '17:00']], '2': [['08:30', '17:00']], '3': [['08:30', '17:00']], '4': [['08:30', '17:00']], '5': [['08:30', '17:00']] }, belgian_holidays: true, extra_holidays: [] })}>
            Nouveaux horaires
          </Button>
        }
      >
        <DataTable
          dense
          rows={r.data.calendars}
          rowKey={(c: any) => c.id}
          onRowClick={(c: any) => setCal(c)}
          empty="Aucun horaire : les délais courent en continu."
          columns={[
            { key: 'name', label: 'Nom', render: (c: any) => <span className="cell-main">{c.name}</span> },
            { key: 'timezone', label: 'Fuseau' },
            { key: 'hours', label: 'Jours ouvrés', render: (c: any) => Object.keys(c.hours ?? {}).sort().map((d) => days[Number(d)].slice(0, 3)).join(', ') },
            { key: 'belgian_holidays', label: 'Fériés belges', render: (c: any) => (c.belgian_holidays ? 'exclus' : '—') },
            { key: 'extra', label: 'Jours en plus', align: 'right', render: (c: any) => c.extra_holidays.length },
          ]}
        />
      </Panel>
      <Panel title="Jours fériés belges pris en compte">
        <div className="chips">
          {r.data.holidays.map((h: any) => (
            <span key={h.date} className="chip small">
              {new Date(h.date).toLocaleDateString('fr-FR')} · {h.name}
            </span>
          ))}
        </div>
      </Panel>
      {cal && <CalendarForm cal={cal} onClose={() => setCal(null)} onSaved={r.reload} />}
    </div>
  )
}

function CalendarForm({ cal, onClose, onSaved }: { cal: any; onClose: () => void; onSaved: () => void }) {
  const [v, setV] = useState<any>({ ...cal, hours: typeof cal.hours === 'string' ? JSON.parse(cal.hours) : cal.hours, extraText: (cal.extra_holidays ?? []).join(', ') })
  const { run, busy } = useAction()
  const setDay = (d: number, spans: string[][] | null) => {
    const h = { ...v.hours }
    if (spans && spans.length) h[String(d)] = spans
    else delete h[String(d)]
    setV({ ...v, hours: h })
  }
  return (
    <Modal
      title={cal.id ? `Horaires ${cal.name}` : 'Nouveaux horaires'}
      size="lg"
      onClose={onClose}
      footer={
        <>
          {cal.id && (
            <Button variant="danger" busy={busy} onClick={() => run(() => api.del(`/api/tickets/calendars/${cal.id}`), 'Horaires supprimés').then(() => { onSaved(); onClose() })}>
              Supprimer
            </Button>
          )}
          <span className="spacer" />
          <Button
            variant="primary"
            busy={busy}
            onClick={() =>
              run(async () => {
                const body = {
                  name: v.name,
                  timezone: v.timezone,
                  hours: v.hours,
                  belgian_holidays: v.belgian_holidays,
                  extra_holidays: String(v.extraText).split(',').map((x: string) => x.trim()).filter(Boolean),
                }
                if (cal.id) await api.put(`/api/tickets/calendars/${cal.id}`, body)
                else await api.post('/api/tickets/calendars', body)
                onSaved()
                onClose()
              }, 'Horaires enregistrés')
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
            <Input value={v.name} onChange={(e) => setV({ ...v, name: e.target.value })} />
          </Field>
          <Field label="Fuseau horaire">
            <Input value={v.timezone} onChange={(e) => setV({ ...v, timezone: e.target.value })} />
          </Field>
        </div>
        {[1, 2, 3, 4, 5, 6, 0].map((d) => {
          const spans: string[][] = v.hours[String(d)] ?? []
          return (
            <div key={d} className="row">
              <Check label={days[d]} checked={spans.length > 0} onChange={(x) => setDay(d, x ? [['08:30', '17:00']] : null)} />
              {spans.map((s, i) => (
                <span key={i} className="row">
                  <Input type="time" value={s[0]} onChange={(e) => setDay(d, spans.map((y, j) => (j === i ? [e.target.value, y[1]] : y)))} style={{ width: 110 }} />
                  à
                  <Input type="time" value={s[1]} onChange={(e) => setDay(d, spans.map((y, j) => (j === i ? [y[0], e.target.value] : y)))} style={{ width: 110 }} />
                  {spans.length > 1 && <IconButton icon="close" label="Retirer la plage" onClick={() => setDay(d, spans.filter((_, j) => j !== i))} />}
                </span>
              ))}
              {spans.length > 0 && <Button variant="ghost" onClick={() => setDay(d, [...spans, ['13:00', '17:00']])}>+ plage</Button>}
            </div>
          )
        })}
        <Check label="Exclure les jours fériés belges" checked={v.belgian_holidays} onChange={(x) => setV({ ...v, belgian_holidays: x })} />
        <Field label="Autres jours fermés (AAAA-MM-JJ, séparés par des virgules)">
          <Input value={v.extraText} onChange={(e) => setV({ ...v, extraText: e.target.value })} placeholder="2027-12-24, 2027-12-31" />
        </Field>
      </div>
    </Modal>
  )
}

type Tab = 'general' | 'queues' | 'sla'

export default function SupportSettings() {
  const [tab, setTab] = useState<Tab>('general')
  return (
    <div className="page">
      <PageHeader title="Réglages du support" subtitle="Priorités, files de traitement et engagements de service." />
      <Tabs
        value={tab}
        onChange={setTab}
        tabs={[
          { id: 'general', label: 'Général' },
          { id: 'queues', label: 'Files' },
          { id: 'sla', label: 'SLA et horaires' },
        ]}
      />
      {tab === 'general' && <General />}
      {tab === 'queues' && <Queues />}
      {tab === 'sla' && <SLA />}
    </div>
  )
}
