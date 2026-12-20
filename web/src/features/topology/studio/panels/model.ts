// Logique des panneaux du studio (1.7) : familles, totaux, branchements et
// façade saisie à la main. Sans React, testée avec node --test (model.test.ts).
import type {
  CableEnd, FaceForm, FaceSpec, PortMedia, Side, StudioCable, StudioDevice, StudioPort, StudioScene,
} from '../types.ts'

// ---------- Textes ----------

export const formLabels: Readonly<Record<FaceForm, string>> = {
  switch: 'Commutateur', router: 'Routeur ou box', firewall: 'Pare-feu', ap: 'Borne Wi-Fi', patch: 'Panneau de brassage',
  server: 'Serveur', tower: 'PC tour', mini: 'Mini PC', nas: 'NAS',
  ups: 'Onduleur', pdu: 'Multiprise', printer: 'Imprimante', generic: 'Autre',
}
export const sourceLabels: Readonly<Record<FaceSpec['source'], string>> = {
  snmp: 'Relevée en SNMP', manual: 'Choisie à la main', deduced: 'Déduite de la fiche',
}
export const cableMediaLabels: Readonly<Record<StudioCable['media'], string>> = {
  copper: 'Cuivre', fiber: 'Fibre', power: 'Alimentation',
}
const cableOrigins: Record<string, string> = {
  lldp: 'Relevé LLDP', cdp: 'Relevé CDP', fdb: 'Table MAC du commutateur', manual: 'Tracé à la main', power: 'Déclaré à la main',
}
export const cableOrigin = (c: StudioCable) =>
  c.manual && c.layer === 'network' ? cableOrigins.manual : cableOrigins[c.kind] ?? c.kind

export function speedLabel(mbps: number): string {
  if (!mbps) return ''
  return mbps >= 1000 ? `${(mbps / 1000).toLocaleString('fr-FR')} Gbit/s` : `${mbps} Mbit/s`
}

const collator = new Intl.Collator('fr', { numeric: true, sensitivity: 'base' })
export const byLabel = (a: { label: string }, b: { label: string }) => collator.compare(a.label, b.label)

// ---------- Recherche et familles ----------

export type Family = 'network' | 'systems' | 'power' | 'other'
export const families: readonly { id: Family; label: string }[] = [
  { id: 'network', label: 'Réseau' },
  { id: 'systems', label: 'Systèmes' },
  { id: 'power', label: 'Alimentation' },
  { id: 'other', label: 'Autres' },
]
const formFamily: Partial<Record<FaceForm, Family>> = {
  switch: 'network', router: 'network', firewall: 'network', ap: 'network', patch: 'network',
  server: 'systems', tower: 'systems', mini: 'systems', nas: 'systems',
  ups: 'power', pdu: 'power',
}

/** Famille d'après la forme ; sans forme parlante, d'après la classe du CI. */
export function familyOf(d: StudioDevice): Family {
  const f = formFamily[d.face.form]
  if (f) return f
  if (d.class_id === 'network') return 'network'
  return d.class_id === 'server' || d.class_id === 'workstation' ? 'systems' : 'other'
}

/** Minuscules et sans accents : « Énergie » se trouve en tapant « energie ». */
const fold = (s: string) => s.normalize('NFD').replace(/\p{Diacritic}/gu, '').toLowerCase()

/** Vrai si chaque mot cherché se trouve dans l'un des textes. */
export function matches(query: string, ...texts: string[]): boolean {
  const hay = fold(texts.join(' '))
  return fold(query).split(/\s+/).every((w) => hay.includes(w))
}
export const deviceMatches = (d: StudioDevice, q: string) =>
  matches(q, d.label, d.ip, d.class_label, d.device_type, d.manufacturer, d.model, formLabels[d.face.form] ?? '')

/** CI à placer : ceux de la recherche, leur nombre par famille, puis la famille choisie. */
export function catalogue(devices: StudioDevice[], query: string, family: Family | 'all') {
  const waiting = devices.filter((d) => d.placement === null)
  const found = waiting.filter((d) => deviceMatches(d, query)).sort(byLabel)
  const counts: Record<Family | 'all', number> = { all: found.length, network: 0, systems: 0, power: 0, other: 0 }
  for (const d of found) counts[familyOf(d)]++
  return { waiting: waiting.length, counts, items: family === 'all' ? found : found.filter((d) => familyOf(d) === family) }
}

// ---------- Ports et branchements ----------

const isNetwork = (p: StudioPort) => p.media === 'rj45' || p.media === 'sfp'
const endKey = (e: CableEnd) => `${e.ci}\n${e.port}`

/** Numéro affiché dans la case d'un port : libellé court, sinon ses derniers chiffres, sinon son rang. */
export function portNumber(p: StudioPort, index: number): string {
  if (p.label && p.label.length <= 3) return p.label
  return /\d+$/.exec(p.label)?.[0] ?? /\d+$/.exec(p.key)?.[0] ?? String(index + 1)
}

export interface EndInfo { ci: string; device: StudioDevice | null; name: string; port: StudioPort | null; portLabel: string }

export function endInfo(s: StudioScene, e: CableEnd): EndInfo {
  const device = s.devices.find((d) => d.id === e.ci) ?? null
  const port = device?.face.ports.find((p) => p.key === e.port) ?? null
  return { ci: e.ci, device, name: device?.label ?? 'Appareil hors de la vue', port, portLabel: port?.label || e.port }
}
export const endText = (e: EndInfo) => (e.portLabel ? `${e.name} · ${e.portLabel}` : e.name)
/** « SW-BAIE-01 · 2 → NAS-01 · lan1 » */
export const cableLabel = (s: StudioScene, c: StudioCable) => `${endText(endInfo(s, c.a))} → ${endText(endInfo(s, c.b))}`

export interface Connection { cable: StudioCable; portKey: string; portLabel: string; other: EndInfo }

/** Branchements d'un appareil, dans l'ordre des ports de sa façade ; câbles masqués en dernier. */
export function connections(s: StudioScene, d: StudioDevice): Connection[] {
  const rank = new Map(d.face.ports.map((p, i) => [p.key, i]))
  const out: Connection[] = []
  for (const cable of s.cables) {
    const mine = cable.a.ci === d.id ? cable.a : cable.b.ci === d.id ? cable.b : null
    if (!mine) continue
    out.push({ cable, portKey: mine.port, portLabel: endInfo(s, mine).portLabel, other: endInfo(s, mine === cable.a ? cable.b : cable.a) })
  }
  const order = (c: Connection) => (rank.get(c.portKey) ?? rank.size) + (c.cable.hidden ? 1e6 : 0)
  return out.sort((a, b) => order(a) - order(b))
}

export interface PortCount { used: number; total: number }

/** Ports réseau utilisés : un câble visible y est branché, ou le lien est relevé actif. */
export function networkPorts(devices: StudioDevice[], cables: StudioCable[]): PortCount {
  const plugged = new Set(cables.filter((c) => !c.hidden).flatMap((c) => [endKey(c.a), endKey(c.b)]))
  const n: PortCount = { used: 0, total: 0 }
  for (const d of devices) {
    for (const p of d.face.ports) {
      if (!isNetwork(p)) continue
      n.total++
      if (p.up || plugged.has(endKey({ ci: d.id, port: p.key }))) n.used++
    }
  }
  return n
}

/**
 * Ce que l'opérateur peut faire d'un câble : supprimer ce qui a été saisi, masquer
 * ou réafficher ce que la collecte a trouvé (elle le recréerait).
 */
export function cableAction(c: StudioCable): 'delete' | 'hide' | 'show' {
  if (c.manual || c.layer === 'power') return 'delete'
  return c.hidden ? 'show' : 'hide'
}

// ---------- Bandeau ----------

export interface LiveTotals {
  placed: number; waiting: number
  online: number; tracked: number // tracked : état connu, en ligne ou non
  alerts: number; incidents: number
  ports: PortCount
  watts: number; noWatts: number // noWatts : appareils sans consommation déclarée
}

/** Formes qui ne font que transmettre le courant ou le réseau : l'absence de valeur n'y est pas un manque. */
const PASSIVE: ReadonlySet<FaceForm> = new Set<FaceForm>(['patch', 'pdu', 'ups'])

/** Totaux des appareils placés : le bandeau décrit ce que l'on voit. */
export function liveTotals(s: StudioScene): LiveTotals {
  const placed = s.devices.filter((d) => d.placement !== null)
  const t: LiveTotals = {
    placed: placed.length, waiting: s.devices.length - placed.length,
    online: 0, tracked: 0, alerts: 0, incidents: 0, ports: networkPorts(placed, s.cables), watts: 0, noWatts: 0,
  }
  for (const d of placed) {
    if (d.online !== null) t.tracked++
    if (d.online) t.online++
    t.alerts += d.alerts
    t.incidents += d.incidents
    if (d.power_w !== null) t.watts += d.power_w
    else if (!PASSIVE.has(d.face.form)) t.noWatts++
  }
  return t
}

// ---------- Façade saisie à la main ----------

export type PortCounts = Record<PortMedia, number>
/** Au-delà, la façade devient illisible. */
export const PORT_MAX: Readonly<PortCounts> = { rj45: 96, sfp: 32, power_in: 4, power_out: 48 }
export const BAYS_MAX = 60

export function portCounts(f: FaceSpec): PortCounts {
  const n: PortCounts = { rj45: 0, sfp: 0, power_in: 0, power_out: 0 }
  for (const p of f.ports) n[p.media]++
  return n
}

/** Ports proposés quand on choisit une forme et que l'appareil n'en a aucun de ce type. */
const FORM_PORTS: Partial<Record<FaceForm, Partial<PortCounts>>> = {
  switch: { rj45: 8, power_in: 1 }, router: { rj45: 4, power_in: 1 }, firewall: { rj45: 4, power_in: 1 },
  patch: { rj45: 24 }, ups: { power_in: 1, power_out: 6 }, pdu: { power_in: 1, power_out: 6 },
}
export function countsForForm(base: FaceSpec, form: FaceForm): PortCounts {
  const n = portCounts(base)
  if (form === base.form) return n
  for (const [media, count] of Object.entries(FORM_PORTS[form] ?? {}) as [PortMedia, number][]) n[media] ||= count
  return n
}

const DEFAULT_PREFIX: Record<PortMedia, string> = { rj45: 'port', sfp: 'sfp', power_in: 'alim', power_out: 'prise' }
function defaultSide(form: FaceForm, media: PortMedia): Side {
  if (media === 'power_out') return form === 'pdu' ? 'front' : 'rear'
  if (media === 'power_in') return 'rear'
  return form === 'switch' || form === 'patch' || form === 'firewall' ? 'front' : 'rear'
}

/** Port qui suit les autres du même type : gi8 (« 8 ») → gi9 (« 9 »). */
function nextPort(peers: StudioPort[], used: ReadonlySet<string>, form: FaceForm, media: PortMedia): StudioPort {
  const last = peers.at(-1)
  const tail = last && /^(.*?)(\d+)$/.exec(last.key)
  const prefix = tail ? tail[1] : DEFAULT_PREFIX[media]
  let n = tail ? Number(tail[2]) + 1 : 1
  while (used.has(`${prefix}${n}`)) n++
  const key = `${prefix}${n}`
  const label = last && tail && last.label.endsWith(tail[2]) ? last.label.slice(0, -tail[2].length) + n : key
  return { key, label, side: last?.side ?? defaultSide(form, media), media, up: null, speed_mbps: 0, vlan: null, uplink: false }
}

/**
 * Façade saisie à la main, à partir de la façade actuelle.
 *
 * Les clés des ports gardés ne changent jamais : les câbles s'y rattachent. Un
 * port en trop est retiré par la fin de son type. Les ports partent sans état
 * (actif, débit, VLAN) : ces valeurs sont relevées, les figer dans une saisie
 * les rendrait fausses au premier changement.
 */
export function manualFace(base: FaceSpec, form: FaceForm, counts: PortCounts, bays: number): FaceSpec {
  const left = { ...counts }
  const ports: StudioPort[] = base.ports
    .filter((p) => left[p.media]-- > 0)
    .map((p) => ({ ...p, up: null, speed_mbps: 0, vlan: null }))
  const used = new Set(base.ports.map((p) => p.key))
  for (const media of ['rj45', 'sfp', 'power_in', 'power_out'] as const) {
    const peers = ports.filter((p) => p.media === media)
    while (peers.length < counts[media]) {
      const p = nextPort(peers, used, form, media)
      used.add(p.key)
      peers.push(p)
      ports.push(p)
    }
  }
  return { form, ports, bays, source: 'manual' }
}

export interface FaceDraft {
  form?: FaceForm
  counts?: Partial<PortCounts>
  bays?: number
  /** Revenir à la façade déduite ou relevée. */
  auto?: boolean
}

/**
 * Façade à envoyer au serveur. `null` garde (ou rend) la façade automatique :
 * on n'envoie une façade que si l'opérateur l'a choisie, maintenant ou avant.
 */
export function faceToSave(base: FaceSpec, draft: FaceDraft): FaceSpec | null {
  if (draft.auto) return null
  const form = draft.form ?? base.form
  const counts = { ...countsForForm(base, form), ...draft.counts }
  const bays = draft.bays ?? base.bays
  const now = portCounts(base)
  const same = form === base.form && bays === base.bays && (Object.keys(now) as PortMedia[]).every((m) => now[m] === counts[m])
  return same && base.source !== 'manual' ? null : manualFace(base, form, counts, bays)
}

/** Vrai si enregistrer cette façade changerait celle de l'appareil. */
export function faceChanged(base: FaceSpec, next: FaceSpec | null): boolean {
  if (next === null) return base.source === 'manual'
  if (base.source !== 'manual' || next.form !== base.form || next.bays !== base.bays) return true
  return next.ports.length !== base.ports.length || next.ports.some((p, i) => p.key !== base.ports[i].key)
}

/** Câbles dont le port disparaîtrait de la façade, masqués compris. */
export function orphanedCables(s: StudioScene, d: StudioDevice, next: FaceSpec | null): Connection[] {
  if (!next) return []
  const keys = new Set(next.ports.map((p) => p.key))
  const had = new Set(d.face.ports.map((p) => p.key))
  return connections(s, d).filter((c) => had.has(c.portKey) && !keys.has(c.portKey))
}

/** Nombre entier saisi : vide vaut « non renseigné » (null), une saisie invalide rend undefined. */
export function parseCount(text: string, max: number): number | null | undefined {
  const t = text.replace(/\s/g, '')
  if (t === '') return null
  const n = /^\d+$/.test(t) ? Number(t) : NaN
  return n <= max ? n : undefined
}
