// Logique du panneau « Et si ça tombe ? » (1.7), sans React, testée avec
// node --test (group.test.ts).
import type { SimulationInput, SimulationLoss, SimulationResult, StudioScene } from '../types.ts'
import { byLabel, cableLabel, deviceMatches, matches } from '../panels/model.ts'

export const emptyInput: SimulationInput = { devices: [], cables: [], mains: false }
export const isEmpty = (i: SimulationInput) => !i.mains && i.devices.length === 0 && i.cables.length === 0

export interface Target { kind: 'device' | 'cable'; id: string; label: string; detail: string }

/** Appareil ou câble désigné par son identifiant ; null s'il n'est pas (ou plus) dans la scène. */
export function targetOf(s: StudioScene, id: string | null): Target | null {
  const d = s.devices.find((x) => x.id === id)
  if (d) return { kind: 'device', id: d.id, label: d.label, detail: d.class_label }
  const c = s.cables.find((x) => x.id === id)
  if (!c || c.hidden) return null
  return { kind: 'cable', id: c.id, label: cableLabel(s, c), detail: c.layer === 'power' ? 'Câble d’alimentation' : 'Câble réseau' }
}

export const isCut = (i: SimulationInput, t: Target) => (t.kind === 'device' ? i.devices : i.cables).includes(t.id)

/** Ajoute ou retire une cible. Rend une nouvelle entrée. */
export function toggle(i: SimulationInput, t: Target): SimulationInput {
  const key = t.kind === 'device' ? 'devices' : 'cables'
  return { ...i, [key]: i[key].includes(t.id) ? i[key].filter((x) => x !== t.id) : [...i[key], t.id] }
}

/** Retire ce qui a quitté la scène : un CI supprimé ne peut plus être coupé. */
export function prune(s: StudioScene, i: SimulationInput): SimulationInput {
  const keep = (ids: string[]) => ids.filter((id) => targetOf(s, id))
  return { ...i, devices: keep(i.devices), cables: keep(i.cables) }
}

/** Cibles proposées par la recherche : appareils d'abord, puis câbles, sans celles déjà choisies. */
export function searchTargets(s: StudioScene, i: SimulationInput, query: string, limit = 8): Target[] {
  if (!query.trim()) return []
  const devices = s.devices.filter((d) => deviceMatches(d, query)).sort(byLabel).map((d) => targetOf(s, d.id))
  const cables = s.cables.map((c) => targetOf(s, c.id)).filter((t) => t && matches(query, t.label, t.detail))
  return [...devices, ...cables].filter((t): t is Target => t !== null && !isCut(i, t)).slice(0, limit)
}

// ---------- Résultat ----------

type Reason = SimulationLoss['reason']
const reasons: readonly { id: Reason; label: string; hint: string }[] = [
  { id: 'cut', label: 'Coupés', hint: 'Ce que vous avez choisi de couper.' },
  { id: 'power', label: 'Sans alimentation', hint: 'Toutes leurs sources déclarées sont tombées.' },
  { id: 'dependency', label: 'Arrêtés par dépendance', hint: 'Ce dont ils dépendent est tombé.' },
  { id: 'network', label: 'Isolés du réseau', hint: 'Ils tournent encore, mais n’atteignent plus la sortie.' },
]

const weight: Record<string, number> = { critical: 0, high: 1, medium: 2, low: 3 }

/** Les plus critiques d'abord, puis par nom. */
export const sortLosses = (l: SimulationLoss[]) =>
  [...l].sort((a, b) => (weight[a.criticality] ?? 4) - (weight[b.criticality] ?? 4) || byLabel(a, b))

export interface LossGroup { id: Reason; label: string; hint: string; items: SimulationLoss[] }

/** Appareils par cause, causes vides omises. Un service déjà listé à part n'est pas répété. */
export function groupLosses(r: SimulationResult): LossGroup[] {
  const services = new Set(r.services.map((x) => x.id))
  return reasons
    .map((g) => ({ ...g, items: sortLosses(r.lost.filter((x) => x.reason === g.id && !services.has(x.id))) }))
    .filter((g) => g.items.length > 0)
}

/** Nombre d'appareils touchés en plus de ceux que l'on coupe. */
export const collateral = (groups: LossGroup[]) => groups.reduce((n, g) => n + (g.id === 'cut' ? 0 : g.items.length), 0)

/** Autonomie en clair : « environ 2 h 20 ». */
export function runtimeText(min: number): string {
  const total = Math.round(min)
  if (total < 1) return 'moins d’une minute'
  const h = Math.floor(total / 60)
  const m = total % 60
  if (h === 0) return `environ ${m} min`
  return m === 0 ? `environ ${h} h` : `environ ${h} h ${String(m).padStart(2, '0')}`
}
