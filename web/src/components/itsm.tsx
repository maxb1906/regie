// Composants partagés des fonctionnalités v1.1 (CMDB, tickets, changements,
// topologie, politique de mise à jour).
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { api, onChange, qs } from '@/lib/api'
import { useApi, useDebounced } from '@/lib/hooks'
import { Badge, type Tone } from './ui'
import { Icon } from './Icon'
import type { CustomField, FieldSection } from './fields'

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
  connected_to: ['branché sur', 'alimente en réseau'],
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
// 1.6 : types, statuts, priorités, niveaux et listes viennent de la configuration.

export interface RuntimeItem { key: string; label: string; archived?: boolean; color?: string }
export interface RuntimeStatus { key: string; label: string; public: string; category: string; purpose: string; color: string; kanban: string; initial: boolean; final: boolean }
export interface TicketConfig {
  types: (RuntimeItem & { plural?: string; description?: string; icon?: string; workflow?: string; variants?: { key: string; label: string; description?: string; color?: string; workflow: string; template_only?: boolean }[]; default_variant?: string; active: boolean; portal?: boolean; planned?: boolean })[]
  integrations: Record<string, string>
  workflows: Record<string, { label: string; version: number; statuses: RuntimeStatus[] }>
  impacts: { value: number; label: string; help?: string; archived?: boolean }[]
  urgencies: { value: number; label: string; help?: string; archived?: boolean }[]
  default_impact: number
  default_urgency: number
  priorities: (RuntimeItem & { short: string })[]
  matrix: Record<string, string>
  matrix_by_type: Record<string, Record<string, string>>
  queues: { id: string; key: string; label: string; description: string; types: string[]; archived: boolean }[]
  default_queue: string
  categories: (RuntimeItem & { parent?: string; types?: string[]; articles?: string[]; portal?: boolean; public?: string })[]
  fields: CustomField[]
  sections: FieldSection[]
  tags: RuntimeItem[]
  closure_codes: RuntimeItem[]
  sources: RuntimeItem[]
  hold_reasons: RuntimeItem[]
  reject_reasons: RuntimeItem[]
  kanban: { mode: string; workflow?: string }
  change: { window_start: string; window_minutes: number }
  canned: { key: string; label: string; body: string; internal?: boolean; types?: string[]; archived?: boolean }[]
  warn_pct: number
  counters: RuntimeItem[]
  facts: { key: string; label: string }[]
  status_categories: string[]
}

let cfgCache: TicketConfig | null = null
let cfgLoad: Promise<void> | null = null
const cfgListeners = new Set<() => void>()
function loadConfig() {
  cfgLoad ??= api
    .get<TicketConfig>('/api/ticket-config')
    .then((c) => {
      cfgCache = c
      cfgListeners.forEach((fn) => fn())
    })
    .catch(() => {}) // sans droit de lecture, les libellés joints aux tickets suffisent
    .finally(() => {
      cfgLoad = null
    })
  return cfgLoad
}
onChange((topic) => {
  // Une publication change les libellés affichés partout.
  if (topic === 'ticket-config' && cfgListeners.size) loadConfig()
})

/** Configuration en service du ticketing, partagée par tous les écrans. */
export function useTicketConfig(): TicketConfig | null {
  const [, tick] = useState(0)
  useEffect(() => {
    const fn = () => tick((n) => n + 1)
    cfgListeners.add(fn)
    if (!cfgCache) loadConfig()
    return () => {
      cfgListeners.delete(fn)
    }
  }, [])
  return cfgCache
}

const tones = new Set(['ok', 'warn', 'bad', 'info', 'muted'])

/** Pastille dans une couleur de la configuration : nom sémantique ou #rrggbb. */
export function ColorBadge({ color, children }: { color?: string; children: ReactNode }) {
  if (!color || tones.has(color)) return <Badge tone={(color as Tone) || 'muted'}>{children}</Badge>
  return (
    <span className="badge badge-custom" style={{ ['--badge' as any]: color }}>
      {children}
    </span>
  )
}

/** Valeur CSS d'une couleur de la configuration. */
export function cssColor(color?: string) {
  if (!color || color === 'muted') return 'var(--neutral)'
  return tones.has(color) ? `var(--${color})` : color
}

export function typeLabel(cfg: TicketConfig | null, t: { type: string; type_label?: string }) {
  return t.type_label || cfg?.types.find((x) => x.key === t.type)?.label || t.type
}

export function TicketType({ t }: { t: { type: string; type_label?: string } }) {
  return <>{typeLabel(useTicketConfig(), t)}</>
}

/** Libellé et couleur d'un statut : ceux du ticket, sinon ceux d'un workflow en service. */
export function TicketStatus({ s, t }: { s: string; t?: { status_label?: string; status_color?: string; workflow_key?: string } }) {
  const cfg = useTicketConfig()
  if (t?.status_label) return <ColorBadge color={t.status_color}>{t.status_label}</ColorBadge>
  const flows = cfg ? [...(t?.workflow_key && cfg.workflows[t.workflow_key] ? [cfg.workflows[t.workflow_key]] : []), ...Object.values(cfg.workflows)] : []
  for (const w of flows) {
    const st = w.statuses.find((x) => x.key === s)
    if (st) return <ColorBadge color={st.color}>{st.label}</ColorBadge>
  }
  return <Badge>{s}</Badge>
}

/** Priorité d'un ticket (abréviation) ; p est son rang, 1 = la plus haute. */
export function Priority({ p, t }: { p: number; t?: { priority_short?: string; priority_label?: string; priority_color?: string; priority_forced?: boolean } }) {
  const cfg = useTicketConfig()
  const l = cfg?.priorities.filter((x) => !x.archived)[p - 1]
  return (
    <span title={t?.priority_label || l?.label}>
      <ColorBadge color={t?.priority_color ?? l?.color}>
        {t?.priority_short || l?.short || `P${p}`}
        {t?.priority_forced && ' ⚑'}
      </ColorBadge>
    </span>
  )
}

/** Priorité calculée par la matrice, celle du type d'abord. */
export function matrixPriority(cfg: TicketConfig | null, type: string, impact: number, urgency: number) {
  if (!cfg) return undefined
  const cell = `${impact}:${urgency}`
  const live = (k?: string) => cfg.priorities.find((x) => x.key === k && !x.archived)
  return live(cfg.matrix_by_type[type]?.[cell]) ?? live(cfg.matrix[cell])
}

export const levelOptions = (l: { value: number; label: string; help?: string; archived?: boolean }[] | undefined, cur?: number) =>
  (l ?? []).filter((x) => !x.archived || x.value === cur).map((x) => ({ value: String(x.value), label: x.help ? `${x.label} — ${x.help}` : x.label }))

export const itemOptions = (l: RuntimeItem[] | undefined, cur?: string, none = '—') => [
  { value: '', label: none },
  ...(l ?? []).filter((x) => !x.archived || x.key === cur).map((x) => ({ value: x.key, label: x.label })),
]

/** Catégories proposées pour un type, dans l'ordre de l'arbre et avec leur chemin. */
export function categoryOptions(cfg: TicketConfig | null, type?: string, cur?: string) {
  const all = cfg?.categories ?? []
  const out: { value: string; label: string }[] = [{ value: '', label: '—' }]
  const walk = (parent: string, path: string[], seen: string[]) => {
    for (const c of all.filter((x) => (x.parent ?? '') === parent && !seen.includes(x.key))) {
      const p = [...path, c.label]
      const ok = (!c.archived && (!type || !c.types?.length || c.types.includes(type))) || c.key === cur
      if (ok) out.push({ value: c.key, label: p.join(' › ') })
      walk(c.key, p, [...seen, c.key])
    }
  }
  walk('', [], [])
  return out
}

/** Catégorie et ses parents : une condition sur un parent vaut pour ses enfants. */
export function categoryPath(cats: { key: string; parent?: string }[], key: string): string[] {
  const out: string[] = []
  for (let k: string | undefined = key; k && !out.includes(k); k = cats.find((x) => x.key === k)?.parent) out.push(k)
  return out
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

/** Variante d'un type (changement standard, normal, urgent…). */
export function Variant({ t }: { t: { type: string; change_type?: string; variant_label?: string } }) {
  const cfg = useTicketConfig()
  if (!t.change_type) return null
  const v = cfg?.types.find((x) => x.key === t.type)?.variants?.find((x) => x.key === t.change_type)
  return <ColorBadge color={v?.color}>{t.variant_label || v?.label || t.change_type}</ColorBadge>
}

export const riskLabel: Record<string, string> = { low: 'Faible', medium: 'Moyen', high: 'Élevé' }

/** Champs du ticket exigés par une transition ou lisibles dans une condition. */
export function factLabel(cfg: TicketConfig | null, key: string) {
  if (key.startsWith('cf.')) return cfg?.fields.find((x) => `cf.${x.key}` === key)?.label ?? key.slice(3)
  return cfg?.facts.find((x) => x.key === key)?.label ?? key
}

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
