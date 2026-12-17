// Composants partagés des fonctionnalités v1.1 (CMDB, tickets, changements,
// topologie, politique de mise à jour).
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { api, qs } from '@/lib/api'
import { useApi, useDebounced } from '@/lib/hooks'
import { Badge, type Tone } from './ui'
import { Icon } from './Icon'

// ---------- Chiffres clés ----------

export function Figures({ children }: { children: ReactNode }) {
  return <div className="figures">{children}</div>
}

export function Figure({ label, value, tone, to }: { label: string; value: ReactNode; tone?: 'bad' | 'warn'; to?: string }) {
  const cls = `figure ${tone && Number(value) > 0 ? `figure-${tone}` : ''}`
  const body = (
    <>
      <div className="figure-value">{typeof value === 'number' ? value.toLocaleString('fr-FR') : value}</div>
      <div className="figure-label">{label}</div>
    </>
  )
  return to ? (
    <Link to={to} className={cls}>
      {body}
    </Link>
  ) : (
    <div className={cls}>{body}</div>
  )
}

// ---------- CMDB ----------

export const ciStatus: Record<string, [Tone, string]> = {
  ordered: ['info', 'Commandé'],
  stock: ['muted', 'En stock'],
  in_service: ['ok', 'En service'],
  maintenance: ['warn', 'En maintenance'],
  retired: ['muted', 'Retiré'],
}

export const criticality: Record<string, [Tone, string]> = {
  low: ['muted', 'Faible'],
  medium: ['info', 'Moyenne'],
  high: ['warn', 'Haute'],
  critical: ['bad', 'Critique'],
}

export const relationLabels: Record<string, [string, string]> = {
  hosts: ['héberge', 'est hébergé par'],
  depends_on: ['dépend de', 'est requis par'],
  connected_to: ['connecté à', 'connecté à'],
  installed_on: ['installé sur', 'a installé'],
  covered_by: ['couvert par', 'couvre'],
  located_in: ['situé dans', 'contient'],
  provided_by: ['fourni par', 'fournit'],
}

export function CIStatus({ s }: { s: string }) {
  const [tone, label] = ciStatus[s] ?? ['muted', s]
  return <Badge tone={tone}>{label}</Badge>
}

export function Crit({ c }: { c: string }) {
  const [tone, label] = criticality[c] ?? ['muted', c]
  return <Badge tone={tone}>{label}</Badge>
}

export function CILink({ id, name, ref: r }: { id: string; name: string; ref?: string }) {
  return (
    <Link className="link" to={`/cmdb/ci/${id}`}>
      {name}
      {r && <span className="muted small"> {r}</span>}
    </Link>
  )
}

/** Recherche et choix d'un CI. */
export function CIPicker({ value, onChange, placeholder = 'Chercher un CI (nom, numéro de série, IP)…', classFilter, exclude }: {
  value: { id: string; name: string } | null
  onChange: (v: { id: string; name: string; ref: string; class_label: string } | null) => void
  placeholder?: string
  classFilter?: string
  exclude?: string[]
}) {
  const [q, setQ] = useState('')
  const dq = useDebounced(q)
  const [open, setOpen] = useState(false)
  const r = useApi<{ items: any[] }>(open && dq.length >= 1 ? `/api/cmdb/cis${qs({ q: dq, class: classFilter, per_page: 12 })}` : null)
  const box = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const h = (e: MouseEvent) => {
      if (box.current && !box.current.contains(e.target as Node)) setOpen(false)
    }
    document.addEventListener('mousedown', h)
    return () => document.removeEventListener('mousedown', h)
  }, [])
  if (value) {
    return (
      <div className="row">
        <span className="chip">
          {value.name}
          <button type="button" className="icon-btn" aria-label="Retirer" onClick={() => onChange(null)}>
            <Icon name="close" size={14} />
          </button>
        </span>
      </div>
    )
  }
  const items = (r.data?.items ?? []).filter((c) => !exclude?.includes(c.id))
  return (
    <div className="picker" ref={box}>
      <input
        className="input"
        value={q}
        placeholder={placeholder}
        onChange={(e) => {
          setQ(e.target.value)
          setOpen(true)
        }}
        onFocus={() => setOpen(true)}
      />
      {open && dq && (
        <div className="picker-menu" role="listbox">
          {r.loading && <div className="picker-item muted">Recherche…</div>}
          {!r.loading && items.length === 0 && <div className="picker-item muted">Aucun CI trouvé</div>}
          {items.map((c) => (
            <button
              type="button"
              key={c.id}
              className="picker-item"
              onClick={() => {
                onChange({ id: c.id, name: c.name, ref: c.ref, class_label: c.class_label })
                setQ('')
                setOpen(false)
              }}
            >
              <span className="cell-main">{c.name}</span> <span className="muted small">{c.class_label} · {c.ref}</span>
            </button>
          ))}
        </div>
      )}
    </div>
  )
}

/** Recherche et choix d'un contact. */
export function ContactPicker({ value, onChange, placeholder = 'Chercher un contact…' }: {
  value: { id: string; name: string } | null
  onChange: (v: { id: string; name: string; email: string } | null) => void
  placeholder?: string
}) {
  const [q, setQ] = useState('')
  const dq = useDebounced(q)
  const [open, setOpen] = useState(false)
  const r = useApi<{ items: any[] }>(open && dq ? `/api/cmdb/contacts${qs({ q: dq, per_page: 12 })}` : null)
  if (value) {
    return (
      <span className="chip">
        {value.name}
        <button type="button" className="icon-btn" aria-label="Retirer" onClick={() => onChange(null)}>
          <Icon name="close" size={14} />
        </button>
      </span>
    )
  }
  return (
    <div className="picker">
      <input
        className="input"
        value={q}
        placeholder={placeholder}
        onChange={(e) => {
          setQ(e.target.value)
          setOpen(true)
        }}
        onBlur={() => window.setTimeout(() => setOpen(false), 200)}
      />
      {open && dq && (
        <div className="picker-menu" role="listbox">
          {(r.data?.items ?? []).length === 0 && <div className="picker-item muted">{r.loading ? 'Recherche…' : 'Aucun contact'}</div>}
          {(r.data?.items ?? []).map((c) => (
            <button
              type="button"
              key={c.id}
              className="picker-item"
              onMouseDown={(e) => e.preventDefault()}
              onClick={() => {
                onChange({ id: c.id, name: c.name, email: c.email })
                setQ('')
                setOpen(false)
              }}
            >
              <span className="cell-main">{c.name}</span> <span className="muted small">{c.email || c.department}</span>
            </button>
          ))}
        </div>
      )}
    </div>
  )
}

// ---------- Tickets ----------

export const ticketType: Record<string, string> = { incident: 'Incident', request: 'Demande', change: 'Changement' }

export const ticketStatus: Record<string, [Tone, string]> = {
  new: ['info', 'Nouveau'],
  pending_approval: ['warn', 'En attente d’approbation'],
  in_progress: ['info', 'En cours'],
  waiting_requester: ['muted', 'Attente demandeur'],
  waiting_third: ['muted', 'Attente tiers'],
  resolved: ['ok', 'Résolu'],
  closed: ['muted', 'Clos'],
  rejected: ['bad', 'Refusé'],
  draft: ['muted', 'Brouillon'],
  assessment: ['warn', 'Évaluation CAB'],
  approved: ['ok', 'Approuvé'],
  review: ['info', 'Revue'],
  cancelled: ['muted', 'Annulé'],
}

export function TicketStatus({ s }: { s: string }) {
  const [tone, label] = ticketStatus[s] ?? ['muted', s]
  return <Badge tone={tone}>{label}</Badge>
}

export const priorityLabel: Record<number, string> = { 1: 'P1 critique', 2: 'P2 haute', 3: 'P3 normale', 4: 'P4 basse' }

export function Priority({ p }: { p: number }) {
  const tone: Tone = p === 1 ? 'bad' : p === 2 ? 'warn' : p === 3 ? 'info' : 'muted'
  return <Badge tone={tone}>P{p}</Badge>
}

const slaTone: Record<string, [Tone, string]> = {
  breached: ['bad', 'SLA dépassé'],
  warning: ['warn', 'SLA proche'],
  ok: ['ok', 'Dans les temps'],
  paused: ['muted', 'SLA en pause'],
  met: ['ok', 'SLA tenu'],
}

export function Sla({ s, due }: { s: string; due?: string | null }) {
  if (!s || s === 'none') return <span className="muted">—</span>
  const [tone, label] = slaTone[s] ?? ['muted', s]
  return (
    <span title={due ? `Échéance : ${new Date(due).toLocaleString('fr-FR')}` : undefined}>
      <Badge tone={tone}>{label}</Badge>
    </span>
  )
}

export const changeType: Record<string, [Tone, string]> = {
  standard: ['ok', 'Standard'],
  normal: ['info', 'Normal'],
  emergency: ['bad', 'Urgent'],
}

export const riskLabel: Record<string, string> = { low: 'Faible', medium: 'Moyen', high: 'Élevé' }

export const impactOptions = [
  { value: '1', label: 'Élevé — plusieurs services ou tout le monde' },
  { value: '2', label: 'Moyen — une équipe' },
  { value: '3', label: 'Faible — une personne' },
]

export const urgencyOptions = [
  { value: '1', label: 'Élevée — travail bloqué' },
  { value: '2', label: 'Moyenne — travail gêné' },
  { value: '3', label: 'Faible — contournement possible' },
]

export function TicketLink({ id, ref: r, title }: { id: string; ref: string; title?: string }) {
  return (
    <Link className="link" to={`/tickets/${id}`}>
      <span className="mono">{r}</span>
      {title && <> {title}</>}
    </Link>
  )
}

/** Utilisateurs assignables (console). */
export function useTicketUsers() {
  return useApi<any[]>('/api/ticket-users')
}

export async function downloadFile(url: string, name: string) {
  const res = await fetch(url, { credentials: 'same-origin' })
  if (!res.ok) throw new Error(`Téléchargement impossible (${res.status})`)
  const blob = await res.blob()
  const a = document.createElement('a')
  a.href = URL.createObjectURL(blob)
  a.download = name
  a.click()
  window.setTimeout(() => URL.revokeObjectURL(a.href), 2000)
}

export { api }
