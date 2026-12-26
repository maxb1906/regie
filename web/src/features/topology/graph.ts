// Logique pure des liens de la topologie (1.7), sans dépendance React :
// testée avec node --test (graph.test.ts).

export type Layer = 'network' | 'hosting' | 'dependency'

export interface GraphEdge {
  id: string
  source: string
  target: string
  kind: string
  link_id?: string
  upstream?: 'source' | 'target'
}

const NETWORK = new Set(['lldp', 'cdp', 'fdb', 'manual', 'gateway', 'connected_to'])

export function layerOf(e: GraphEdge): Layer {
  if (e.link_id || NETWORK.has(e.kind)) return 'network'
  return e.kind === 'hosts' ? 'hosting' : 'dependency'
}

/**
 * Extrémités pour le tracé : l'amont, l'hôte ou le CI dépendant en haut.
 * « Source branché sur cible » : sans sens connu, la cible est l'amont.
 */
export function oriented(e: GraphEdge): { top: string; bottom: string; flipped: boolean } {
  const flipped = layerOf(e) === 'network' && e.upstream !== 'source'
  return flipped ? { top: e.target, bottom: e.source, flipped } : { top: e.source, bottom: e.target, flipped }
}

/** Port de chaque extrémité du tracé ; un port reste attaché à son CI. */
export function portsOf(e: GraphEdge & { source_port?: string; target_port?: string }): { top: string; bottom: string } {
  const s = e.source_port ?? ''
  const t = e.target_port ?? ''
  return oriented(e).flipped ? { top: t, bottom: s } : { top: s, bottom: t }
}

/** Nom de port affichable : c'est la fin (« 1/0/24 ») qui distingue deux ports. */
export function shortPort(p: string, max = 12): string {
  return p.length <= max ? p : `…${p.slice(2 - max)}`
}

export function defaultLayers(view: 'physical' | 'logical' | 'services'): Record<Layer, boolean> {
  return { network: true, hosting: true, dependency: view === 'services' }
}

/** Le CI, ses voisins directs et leurs liens visibles. */
export function focusSet(id: string, edges: GraphEdge[]): { nodes: Set<string>; edges: Set<string> } {
  const out = { nodes: new Set([id]), edges: new Set<string>() }
  for (const e of edges) {
    if (e.source !== id && e.target !== id) continue
    out.nodes.add(e.source).add(e.target)
    out.edges.add(e.id)
  }
  return out
}

/**
 * Un hôte est-il encadré ? Un cadre choisi à la main l'est toujours. Un cadre
 * automatique ne s'impose pas à un schéma déjà rangé (position enregistrée sans
 * taille) avant une disposition automatique.
 */
export function isFramed(n: { container?: boolean; auto_container?: boolean }, ctx: { relayout: boolean; framedNow: boolean; stored?: { w?: number } }): boolean {
  if (n.container) return true
  if (!n.auto_container) return false
  return ctx.relayout || ctx.framedNow || !ctx.stored || !!ctx.stored.w
}

/**
 * Position enregistrée d'un hôte, pour isFramed. Un hôte arrivé après le
 * rangement de ses invités compte comme déjà placé : l'encadrer les déplacerait.
 */
export function storedHost(id: string, nodes: { id: string; parent?: string }[], positions: Record<string, { w?: number }> = {}): { w?: number } | undefined {
  return positions[id] ?? (nodes.some((n) => n.parent === id && positions[n.id]) ? {} : undefined)
}

// ---------- Tracés ----------

export interface Rect {
  x: number
  y: number
  w: number
  h: number
}
export interface Point {
  x: number
  y: number
}
export type Side = 'top' | 'bottom' | 'left' | 'right'

export interface Route {
  points: Point[]
  startSide: Side
  endSide: Side
  /** Place disponible pour le texte à chaque extrémité (Infinity : tracé seul de ce côté). */
  startSlot: number
  endSlot: number
}

/** Hauteur de l'en-tête d'un cadre d'hébergement. */
export const HEADER = 46
const SLOT = 64
const MARGIN = 12
const LANE = 9

const inside = (a: Rect, b: Rect) => a.x >= b.x && a.y >= b.y && a.x + a.w <= b.x + b.w && a.y + a.h <= b.y + b.h
const vertical = (s: Side) => s === 'top' || s === 'bottom'
const clamp = (v: number, lo: number, hi: number) => (lo > hi ? (lo + hi) / 2 : Math.min(hi, Math.max(lo, v)))

interface End {
  edge: string
  box: Rect
  side: Side
  /** Coordonnée le long du côté. */
  at: number
  slot: number
  alone: boolean
}

/**
 * Trace chaque lien en coudes. Les liens d'un même côté d'un appareil sont
 * répartis le long de ce côté : ports lisibles, câbles parallèles distincts.
 */
export function routeEdges(edges: { id: string; top: string; bottom: string }[], boxes: Record<string, Rect>): Map<string, Route> {
  const all = Object.values(boxes)
  /** Un autre appareil se trouve-t-il entre les deux ? (Leurs cadres ne comptent pas.) */
  const blocked = (t: Rect, b: Rect) => {
    const [l, r] = t.x < b.x ? [t, b] : [b, t]
    const [y0, y1] = [t.y + t.h / 2, b.y + b.h / 2].sort((p, q) => p - q)
    return all.some((o) => o !== t && o !== b && o.x < r.x && o.x + o.w > l.x + l.w && o.y < y1 + 1 && o.y + o.h > y0 - 1 && !inside(t, o) && !inside(b, o))
  }
  const ends = new Map<string, { start: End; end: End; top: string }>()
  const sides = new Map<string, { end: End; toward: number }[]>()
  for (const e of edges) {
    let t = boxes[e.top]
    let b = boxes[e.bottom]
    if (!t || !b || e.top === e.bottom) continue
    let ss: Side = 'bottom'
    let es: Side = 'top'
    // Entre un cadre et son contenu, le lien part de l'en-tête du cadre.
    if (inside(b, t)) t = { ...t, h: HEADER }
    else if (inside(t, b)) {
      b = { ...b, h: HEADER }
      ;[ss, es] = ['top', 'bottom']
    } else if (b.y < t.y + t.h + 20) {
      if (b.y + b.h + 20 <= t.y) [ss, es] = ['top', 'bottom']
      else if ((b.x >= t.x + t.w || b.x + b.w <= t.x) && blocked(t, b)) es = 'bottom'
      else if (b.x >= t.x + t.w) [ss, es] = ['right', 'left']
      else if (b.x + b.w <= t.x) [ss, es] = ['left', 'right']
    }
    const mk = (box: Rect, side: Side): End => ({ edge: e.id, box, side, at: vertical(side) ? box.x + box.w / 2 : box.y + box.h / 2, slot: Infinity, alone: true })
    const start = mk(t, ss)
    const end = mk(b, es)
    ends.set(e.id, { start, end, top: e.top })
    for (const [id, a, o] of [[e.top, start, end], [e.bottom, end, start]] as [string, End, End][]) {
      const k = `${id}|${a.side}`
      sides.set(k, [...(sides.get(k) ?? []), { end: a, toward: o.at }])
    }
  }
  for (const list of sides.values()) {
    if (list.length < 2) continue
    list.sort((a, b) => a.toward - b.toward || (a.end.edge < b.end.edge ? -1 : 1))
    const { box, side } = list[0].end
    const len = vertical(side) ? box.w : box.h
    const slot = Math.min(SLOT, (len - 2 * MARGIN) / list.length)
    list.forEach(({ end }, i) => {
      end.at += (i - (list.length - 1) / 2) * slot
      end.slot = slot
      end.alone = false
    })
  }
  // Une extrémité seule se cale en face de l'autre : le trait est droit si possible.
  for (const { start, end } of ends.values()) {
    const len = (e: End) => (vertical(e.side) ? e.box.w : e.box.h)
    const align = (e: End, to: End) => {
      const from = vertical(e.side) ? e.box.x : e.box.y
      e.at = clamp(to.at, from + MARGIN, from + len(e) - MARGIN)
    }
    if (start.side === end.side) continue
    if (start.alone && end.alone) {
      if (len(start) > len(end)) align(start, end)
      else align(end, start)
    } else if (start.alone) align(start, end)
    else if (end.alone) align(end, start)
  }
  const pt = (e: End): Point => {
    if (vertical(e.side)) return { x: e.at, y: e.side === 'top' ? e.box.y : e.box.y + e.box.h }
    return { x: e.side === 'left' ? e.box.x : e.box.x + e.box.w, y: e.at }
  }

  // Coudes : un couloir par lien, sans croisement entre liens du même appareil.
  const fans = new Map<string, { id: string; a: Point; b: Point }[]>()
  const around = new Map<string, { id: string; a: Point; b: Point }[]>()
  const out = new Map<string, Route>()
  for (const [id, { start, end, top }] of ends) {
    const a = pt(start)
    const b = pt(end)
    out.set(id, { points: [a, b], startSide: start.side, endSide: end.side, startSlot: start.slot, endSlot: end.slot })
    if (start.side === end.side) {
      // Tous les contournements d'une même rangée se partagent les couloirs.
      const row = String(Math.round(Math.max(a.y, b.y) / 40))
      around.set(row, [...(around.get(row) ?? []), { id, a, b }])
      continue
    }
    const v = vertical(start.side)
    const d = v ? b.x - a.x : b.y - a.y
    if (Math.abs(d) < 1) continue
    const k = `${top}|${start.side}|${d < 0 ? '-' : '+'}`
    fans.set(k, [...(fans.get(k) ?? []), { id, a, b }])
  }
  for (const [k, list] of fans) {
    const side = k.split('|').at(-2) as Side
    const v = vertical(side)
    const dir = k.endsWith('-') ? 1 : -1
    list.sort((p, q) => dir * (v ? p.a.x - q.a.x : p.a.y - q.a.y))
    const sign = side === 'bottom' || side === 'right' ? 1 : -1
    const gap = Math.min(...list.map(({ a, b }) => Math.abs(v ? b.y - a.y : b.x - a.x)))
    const lane = Math.min(LANE, (gap * 0.4) / list.length)
    list.forEach(({ id, a, b }, i) => {
      const m = (v ? a.y : a.x) + sign * (gap / 2 + (i - (list.length - 1) / 2) * lane)
      out.get(id)!.points = v ? [a, { x: a.x, y: m }, { x: b.x, y: m }, b] : [a, { x: m, y: a.y }, { x: m, y: b.y }, b]
    })
  }
  // Contournement par le bas : le plus court au plus près.
  for (const list of around.values()) {
    list.sort((p, q) => Math.abs(p.b.x - p.a.x) - Math.abs(q.b.x - q.a.x))
    list.forEach(({ id, a, b }, i) => {
      const m = Math.max(a.y, b.y) + 26 + i * LANE
      out.get(id)!.points = [a, { x: a.x, y: m }, { x: b.x, y: m }, b]
    })
  }
  return out
}

/** Chemin SVG d'une ligne brisée aux angles arrondis. */
export function bendPath(pts: Point[], radius = 8): string {
  const n = (v: number) => String(Math.round(v * 10) / 10)
  let d = `M ${n(pts[0].x)} ${n(pts[0].y)}`
  for (let i = 1; i < pts.length - 1; i++) {
    const [p, c, q] = [pts[i - 1], pts[i], pts[i + 1]]
    const l1 = Math.hypot(c.x - p.x, c.y - p.y)
    const l2 = Math.hypot(q.x - c.x, q.y - c.y)
    const r = Math.min(radius, l1 / 2, l2 / 2)
    if (r < 0.5) {
      d += ` L ${n(c.x)} ${n(c.y)}`
      continue
    }
    d += ` L ${n(c.x + ((p.x - c.x) / l1) * r)} ${n(c.y + ((p.y - c.y) / l1) * r)} Q ${n(c.x)} ${n(c.y)} ${n(c.x + ((q.x - c.x) / l2) * r)} ${n(c.y + ((q.y - c.y) / l2) * r)}`
  }
  const last = pts[pts.length - 1]
  return `${d} L ${n(last.x)} ${n(last.y)}`
}

/** Point à mi-longueur d'une ligne brisée. */
export function midpoint(pts: Point[]): Point {
  const lens = pts.slice(1).map((p, i) => Math.hypot(p.x - pts[i].x, p.y - pts[i].y))
  let rest = lens.reduce((a, b) => a + b, 0) / 2
  for (let i = 0; i < lens.length; i++) {
    if (rest <= lens[i] && lens[i] > 0) {
      const t = rest / lens[i]
      return { x: pts[i].x + (pts[i + 1].x - pts[i].x) * t, y: pts[i].y + (pts[i + 1].y - pts[i].y) * t }
    }
    rest -= lens[i]
  }
  return pts[pts.length - 1]
}
