// Opérations pures sur un workflow : le graphe et les tableaux passent toutes par
// elles, ce qui garantit que les deux vues éditent la même chose.
import { slug, type Status, type Transition, type Workflow } from './model.ts'

export const ANY = '*'

/** La transition part-elle de ce statut ? « * » vaut pour tous, sauf ceux en approbation. */
export function startsFrom(t: Transition, s: Status): boolean {
  if (t.from.includes(s.key)) return true
  return t.from.includes(ANY) && !s.approval && t.to !== s.key
}

export function addStatus(w: Workflow, label: string, category: string, at?: { x: number; y: number }): { w: Workflow; key: string } {
  const key = slug(label, w.statuses.map((s) => s.key))
  const status: Status = { key, label, category, ...(w.statuses.length ? {} : { initial: true }), ...(category === 'closed' ? { final: true } : {}) }
  return { key, w: { ...w, statuses: [...w.statuses, status], ...(at ? { layout: { ...w.layout, [key]: at } } : {}) } }
}

export function setStatus(w: Workflow, key: string, patch: Partial<Status>): Workflow {
  return {
    ...w,
    statuses: w.statuses.map((s) => {
      if (s.key === key) return { ...s, ...patch }
      return patch.initial ? { ...s, initial: undefined } : s // un seul statut initial
    }),
  }
}

/** Retire un statut et tout ce qui y mène ; les issues d'approbation qui le visaient sont vidées. */
export function removeStatus(w: Workflow, key: string): Workflow {
  const { [key]: _gone, ...layout } = w.layout ?? {}
  const outcome = <T extends { approved_to?: string; rejected_to?: string } | undefined>(a: T): T =>
    a && (a.approved_to === key || a.rejected_to === key)
      ? { ...a, approved_to: a.approved_to === key ? undefined : a.approved_to, rejected_to: a.rejected_to === key ? undefined : a.rejected_to }
      : a
  return {
    ...w,
    layout,
    statuses: w.statuses.filter((s) => s.key !== key).map((s) => (s.approval ? { ...s, approval: outcome(s.approval) } : s)),
    transitions: w.transitions
      .filter((t) => t.to !== key)
      .map((t) => ({ ...t, from: t.from.filter((f) => f !== key), ...(t.approval ? { approval: outcome(t.approval) } : {}) }))
      .filter((t) => t.from.length),
  }
}

export function setTransition(w: Workflow, key: string, patch: Partial<Transition>): Workflow {
  return { ...w, transitions: w.transitions.map((t) => (t.key === key ? { ...t, ...patch } : t)) }
}

export function removeTransition(w: Workflow, key: string): Workflow {
  return { ...w, transitions: w.transitions.filter((t) => t.key !== key) }
}

/** Nouvelle transition entre deux statuts, nommée d'après l'arrivée. */
export function addTransition(w: Workflow, from: string, to: string): { w: Workflow; key: string } {
  const label = w.statuses.find((s) => s.key === to)?.label ?? to
  const key = slug(`vers ${label}`, w.transitions.map((t) => t.key))
  return { key, w: { ...w, transitions: [...w.transitions, { key, label, from: [from], to }] } }
}

/** Transitions d'une case « de → vers ». */
export function between(w: Workflow, from: string, to: string): Transition[] {
  const s = w.statuses.find((x) => x.key === from)
  return s ? w.transitions.filter((t) => t.to === to && startsFrom(t, s)) : []
}

/**
 * Coche ou décoche une case de la matrice. Cocher prolonge la transition qui mène
 * déjà au statut quand elle est seule, sinon en crée une. Décocher retire le statut
 * de départ ; une transition « depuis tout statut » se règle dans ses propriétés.
 */
export function toggleCell(w: Workflow, from: string, to: string): { w: Workflow; key?: string; blocked?: boolean } {
  const here = between(w, from, to)
  if (here.length) {
    if (here.some((t) => !t.from.includes(from))) return { w, blocked: true }
    const keys = new Set(here.map((t) => t.key))
    return { w: { ...w, transitions: w.transitions.map((t) => (keys.has(t.key) ? { ...t, from: t.from.filter((f) => f !== from) } : t)).filter((t) => t.from.length) } }
  }
  const same = w.transitions.filter((t) => t.to === to && !t.from.includes(ANY) && !t.auto_only)
  if (same.length === 1) return { w: setTransition(w, same[0].key, { from: [...same[0].from, from] }), key: same[0].key }
  return addTransition(w, from, to)
}

export interface GraphEdge {
  id: string
  source: string
  target: string
  label: string
  /** Transitions portées par la flèche ; vide pour une issue d'approbation. */
  keys: string[]
  kind: 'button' | 'menu' | 'auto' | 'outcome'
}

/**
 * Flèches du graphe : une par couple de statuts. Les transitions « depuis tout
 * statut » et celles du menu « Autre statut » encombreraient le dessin : les
 * premières sont rendues par entries(), les secondes sur demande.
 */
export function edges(w: Workflow, withMenu = false): GraphEdge[] {
  const out = new Map<string, GraphEdge>()
  const known = new Set(w.statuses.map((s) => s.key))
  const add = (source: string, target: string, label: string, kind: GraphEdge['kind'], key?: string) => {
    if (!known.has(source) || !known.has(target)) return
    const id = `${source}>${target}${kind === 'outcome' ? '!' : ''}`
    const e = out.get(id)
    if (!e) out.set(id, { id, source, target, label, kind, keys: key ? [key] : [] })
    else {
      e.label += ` / ${label}`
      if (key) e.keys.push(key)
      if (kind === 'button') e.kind = 'button'
    }
  }
  for (const t of w.transitions) {
    if (t.menu && !withMenu) continue
    for (const f of t.from) if (f !== ANY) add(f, t.to, t.label, t.auto_only ? 'auto' : t.menu ? 'menu' : 'button', t.key)
  }
  for (const s of w.statuses) {
    if (!s.approval) continue
    if (s.approval.approved_to) add(s.key, s.approval.approved_to, 'Approuvé', 'outcome')
    if (s.approval.rejected_to) add(s.key, s.approval.rejected_to, 'Refusé', 'outcome')
  }
  return [...out.values()]
}

/** Transitions ouvertes depuis tout statut, par statut d'arrivée. */
export function entries(w: Workflow): Record<string, Transition[]> {
  const out: Record<string, Transition[]> = {}
  for (const t of w.transitions) if (t.from.includes(ANY)) (out[t.to] ??= []).push(t)
  return out
}

/** Change la clé d'un statut neuf et de tout ce qui le cite. */
export function renameStatus(w: Workflow, from: string, to: string): Workflow {
  if (from === to) return w
  const k = (x: string) => (x === from ? to : x)
  const approval = <T extends { approved_to?: string; rejected_to?: string }>(a: T): T => ({
    ...a,
    ...(a.approved_to ? { approved_to: k(a.approved_to) } : {}),
    ...(a.rejected_to ? { rejected_to: k(a.rejected_to) } : {}),
  })
  return {
    ...w,
    ...(w.layout ? { layout: Object.fromEntries(Object.entries(w.layout).map(([x, p]) => [k(x), p])) } : {}),
    statuses: w.statuses.map((s) => ({ ...s, key: k(s.key), ...(s.approval ? { approval: approval(s.approval) } : {}) })),
    transitions: w.transitions.map((t) => ({ ...t, from: t.from.map(k), to: k(t.to), ...(t.approval ? { approval: approval(t.approval) } : {}) })),
  }
}
