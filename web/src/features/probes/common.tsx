import { useState } from 'react'
import { api, qs } from '@/lib/api'
import { useApi, useDebounced } from '@/lib/hooks'
import { useAuth } from '@/app/auth'
import { Badge, Button, Field, Input, Modal, Select, Textarea, useAction, type Tone } from '@/components/ui'

export const kindLabel: Record<string, string> = {
  ping: 'Ping',
  tcp: 'Port TCP',
  http: 'HTTP(S)',
  tls: 'Certificat TLS',
  snmp_if: 'Débit SNMP',
}

export function ProbeStatus({ p }: { p: any }) {
  if (!p.enabled) return <Badge tone="muted">Désactivée</Badge>
  if (p.maintenance) return <Badge tone="info">Maintenance</Badge>
  if (p.status === 'ok') return <Badge tone="ok">OK</Badge>
  if (p.status === 'fail') {
    if (p.masked) return <Badge tone="muted">Masquée</Badge>
    return <Badge tone={p.alerting ? 'bad' : 'warn'}>{p.alerting ? 'En panne' : `Échec ${p.failures}/${p.failures_to_alert}`}</Badge>
  }
  return <Badge tone="muted">En attente</Badge>
}

/** Unité de la valeur mesurée selon le type. */
export function valueOf(kind: string, v: number | null | undefined) {
  if (v == null) return '—'
  if (kind === 'tls') return `${Math.floor(v)} j`
  if (kind === 'snmp_if') return `${v.toFixed(0)} %`
  return `${v.toFixed(v < 10 ? 1 : 0)} ms`
}

export const scopeLabel: Record<string, string> = { machine: 'Machine', group: 'Groupe', probe: 'Sonde' }

/** Choix d'une machine par recherche. */
export function MachinePicker({ value, label, onChange }: { value: string; label?: string; onChange: (id: string, name: string) => void }) {
  const [q, setQ] = useState('')
  const dq = useDebounced(q)
  const r = useApi<any>(dq.length >= 1 ? `/api/machines${qs({ q: dq, per_page: 15 })}` : null)
  return (
    <div className="stack">
      {value && <div className="muted">Choisie : {label || value.slice(0, 8)}</div>}
      <Input placeholder="Chercher une machine (nom, IP)…" value={q} onChange={(e) => setQ(e.target.value)} aria-label="Chercher une machine" />
      {!!r.data?.items?.length && (
        <div className="chips">
          {r.data.items.map((m: any) => (
            <button
              key={m.id}
              type="button"
              className="chip"
              onClick={() => {
                onChange(m.id, m.hostname)
                setQ('')
              }}
            >
              {m.hostname}
            </button>
          ))}
        </div>
      )}
    </div>
  )
}

export function GroupSelect({ value, onChange, allowNone }: { value: string; onChange: (v: string) => void; allowNone?: string }) {
  const groups = useApi<any[]>('/api/groups')
  return (
    <Select
      value={value}
      onChange={(e) => onChange(e.target.value)}
      options={[...(allowNone ? [{ value: '', label: allowNone }] : [{ value: '', label: 'Choisir un groupe' }]), ...(groups.data ?? []).map((g) => ({ value: g.id, label: g.name }))]}
    />
  )
}

export function ProbeSelect({ value, onChange, exclude }: { value: string; onChange: (id: string, name: string) => void; exclude?: string }) {
  const probes = useApi<any[]>('/api/probes')
  const list = (probes.data ?? []).filter((p) => p.id !== exclude)
  return (
    <Select
      value={value}
      onChange={(e) => onChange(e.target.value, list.find((p) => p.id === e.target.value)?.name ?? '')}
      options={[{ value: '', label: 'Choisir une sonde' }, ...list.map((p) => ({ value: p.id, label: `${p.name} (${kindLabel[p.kind]})` }))]}
    />
  )
}

/** Choix d'un élément (machine, groupe ou sonde) selon son type. */
export function ScopePicker({ kind, id, name, kinds, onChange }: {
  kind: string
  id: string
  name: string
  kinds: string[]
  onChange: (kind: string, id: string, name: string) => void
}) {
  return (
    <div className="stack">
      <Select aria-label="Type" style={{ width: 'auto' }} value={kind} onChange={(e) => onChange(e.target.value, '', '')} options={kinds.map((k) => ({ value: k, label: scopeLabel[k] }))} />
      {kind === 'machine' && <MachinePicker value={id} label={name} onChange={(i, n) => onChange(kind, i, n)} />}
      {kind === 'group' && <GroupSelect value={id} onChange={(i) => onChange(kind, i, '')} />}
      {kind === 'probe' && <ProbeSelect value={id} onChange={(i, n) => onChange(kind, i, n)} />}
    </div>
  )
}

function toLocalInput(d: Date) {
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`
}

/** Planifier une maintenance (aucune alerte levée pendant la période). */
export function MaintenanceModal({ scope, onClose, onDone }: {
  scope?: { kind: string; id: string; name: string }
  onClose: () => void
  onDone: () => void
}) {
  const { run, busy } = useAction()
  const [kind, setKind] = useState(scope?.kind ?? 'machine')
  const [id, setId] = useState(scope?.id ?? '')
  const [name, setName] = useState(scope?.name ?? '')
  const [reason, setReason] = useState('')
  const [duration, setDuration] = useState('3600')
  const [start, setStart] = useState('')
  const [end, setEnd] = useState(toLocalInput(new Date(Date.now() + 86400000)))
  const submit = () => {
    const startsAt = start ? new Date(start) : new Date()
    const endsAt = duration === 'custom' ? new Date(end) : new Date(startsAt.getTime() + Number(duration) * 1000)
    return run(
      () =>
        api
          .post('/api/monitoring/maintenances', { scope_kind: kind, scope_id: id, reason, starts_at: start ? startsAt.toISOString() : null, ends_at: endsAt.toISOString() })
          .then(onDone),
      'Maintenance planifiée',
    )
  }
  return (
    <Modal
      title="Planifier une maintenance"
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Annuler</Button>
          <Button variant="primary" busy={busy} disabled={!id || !reason.trim()} onClick={submit}>
            Planifier
          </Button>
        </>
      }
    >
      <div className="form">
        <p className="muted">Pendant la maintenance, aucune alerte n’est levée pour l’élément choisi (ni notification, ni incident, ni remédiation).</p>
        {scope ? (
          <Field label={scopeLabel[kind]}>
            <div>{name}</div>
          </Field>
        ) : (
          <Field label="Élément">
            <ScopePicker kind={kind} id={id} name={name} kinds={['machine', 'group', 'probe']} onChange={(k, i, n) => (setKind(k), setId(i), setName(n))} />
          </Field>
        )}
        <Field label="Motif">
          <Textarea rows={2} value={reason} onChange={(e) => setReason(e.target.value)} placeholder="Ex. remplacement du commutateur, mise à jour du serveur…" />
        </Field>
        <Field label="Début" hint="Laisser vide pour commencer maintenant.">
          <Input type="datetime-local" value={start} onChange={(e) => setStart(e.target.value)} />
        </Field>
        <Field label="Durée">
          <Select
            value={duration}
            onChange={(e) => setDuration(e.target.value)}
            options={[
              { value: '1800', label: '30 minutes' },
              { value: '3600', label: '1 heure' },
              { value: '14400', label: '4 heures' },
              { value: '86400', label: '1 jour' },
              { value: '604800', label: '1 semaine' },
              { value: 'custom', label: 'Jusqu’à une date…' },
            ]}
          />
        </Field>
        {duration === 'custom' && (
          <Field label="Fin">
            <Input type="datetime-local" value={end} onChange={(e) => setEnd(e.target.value)} />
          </Field>
        )}
      </div>
    </Modal>
  )
}

export function useCanWrite() {
  const { can } = useAuth()
  return can('alerts.write')
}

export type { Tone }
