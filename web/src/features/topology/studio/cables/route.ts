// Tracé des câbles du studio (1.7) : logique pure, sans React, testée avec
// node --test (route.test.ts). Unité : le millimètre, comme geometry.ts.
//
// Un câble suit le chemin qu'on lui donnerait dans la pièce :
// - en baie, il longe le bord de SON appareil (jamais la façade d'un voisin),
//   sort sur le côté et suit le montant ;
// - sur le plan de travail, il descend et passe sous la surface ;
// - d'une baie à une autre qui n'est pas voisine, il passe sous le sol.
//
// Chaque passage commun (montant, dessous du plan, sol, bord d'appareil) est un
// faisceau : deux câbles qui s'y côtoient ont chacun leur voie. Les voies se
// resserrent quand elles manquent de place, elles ne débordent jamais.
import { portPoint, portRects } from '../geometry.ts'
import type { Rect, SceneGeometry } from '../geometry.ts'
import type { CableEnd, Layer, Side, StudioCable, StudioDevice, StudioScene } from '../types.ts'

export interface Point { x: number; y: number }
export interface CableRoute {
  cable: StudioCable
  /** « A · port → B · port » */
  label: string
  /** Face portant chaque extrémité. */
  sideA: Side; sideB: Side
  /** Ligne brisée orthogonale, d'un centre de port à l'autre. */
  points: Point[]
  /** Tracé SVG à coins arrondis, en trois morceaux : sur l'appareil A, entre les deux, sur l'appareil B. */
  d: { a: string; body: string; b: string }
  /** Milieu du plus long segment hors des appareils : place d'un repère. */
  mark: Point
  /**
   * Finesse, de MIN_SCALE à 1, commune à toute la scène : quand un montant est
   * trop chargé, tous les câbles s'affinent. Leur épaisseur relative, qui aide à
   * reconnaître le type, est gardée.
   */
  scale: number
}

/** Écart normal entre deux câbles parallèles. */
export const PITCH = 9
/** Écart normal sous le plan de travail et sous le sol, où la place ne manque pas. */
const WIDE_PITCH = 14
/** En dessous de cet écart, les câbles doivent s'affiner pour rester séparés. */
const FULL_PITCH = 8
const MIN_SCALE = 0.45
/** Rayon normal des coins. */
const RADIUS = 14
/** Distance entre le bord de la baie (ou du plan) et la première voie verticale. */
const TRUNK_INSET = 9
/** Largeur d'un faisceau vertical : deux tiennent entre deux baies, sans se toucher. */
const TRUNK_SPAN = 110
/** Sous la surface du plan de travail : première voie, puis hauteur du faisceau. */
const BENCH_INSET = 60, BENCH_SPAN = 300
/** Sous le sol : idem. */
const FLOOR_INSET = 30, FLOOR_SPAN = 180
/** Bande laissée aux câbles le long du bord d'un appareil en baie. */
const EDGE_MIN = 7, EDGE_MAX = 30, EDGE_INSET = 4
/** Écart souhaité dans cette bande, quitte à mordre un peu sur les ports. */
const EDGE_PITCH = 5.5
/** Deux câbles mis bout à bout sur une même voie gardent cet écart. */
const CLEARANCE = 12
/** Sortir à gauche fait passer sous le nom de l'appareil : réservé aux longs détours évités. */
const LEFT_PENALTY = 200

type Exit = 'left' | 'right'
type Via = 'bench' | 'trunk' | 'trunk-bench' | 'floor'
interface End {
  device: StudioDevice; box: Rect; key: string; x: number; y: number; side: Side
  /** Rang de la baie de gauche à droite ; null : sur le plan de travail. */
  rack: number | null
}
/** Départ d'un port : pas de côté éventuel (x), puis hauteur de sortie de la boîte (y). */
interface Lead { x: number; y: number; exit: Exit | null }
interface Plan { cable: StudioCable; a: End; b: End; exitA: Exit | null; exitB: Exit | null; via: Via }
interface Interval { id: string; lo: number; hi: number }

/**
 * Attribue une voie à chaque intervalle et rend son décalage. Deux intervalles
 * qui se recouvrent ont des voies différentes. Les plus courts prennent les
 * premières voies : les câbles s'emboîtent au lieu de se croiser.
 */
export function allocateLanes(items: Interval[], span: number, pitch = PITCH): Map<string, number> {
  const lanes: Interval[][] = []
  const lane = new Map<string, number>()
  const sorted = [...items].sort((p, q) => (p.hi - p.lo) - (q.hi - q.lo) || (p.id < q.id ? -1 : 1))
  for (const it of sorted) {
    let i = lanes.findIndex((l) => l.every((o) => it.hi + CLEARANCE <= o.lo || o.hi + CLEARANCE <= it.lo))
    if (i < 0) i = lanes.push([]) - 1
    lanes[i].push(it)
    lane.set(it.id, i)
  }
  const step = lanes.length > 1 ? Math.min(pitch, span / (lanes.length - 1)) : 0
  return new Map([...lane].map(([id, i]) => [id, i * step]))
}

const push = <K, V>(m: Map<K, V[]>, k: K, v: V) => {
  const list = m.get(k)
  if (list) list.push(v)
  else m.set(k, [v])
}
const span = (id: string, ...values: number[]): Interval => ({ id, lo: Math.min(...values), hi: Math.max(...values) })

/**
 * Tracé de tous les câbles de la scène, masqués exceptés. Ni la face ni le
 * calque n'entrent en compte : en changer ne déplace aucun câble.
 *
 * Un câble est ignoré, sans erreur, si l'un de ses appareils est absent ou à
 * placer, ou si l'un de ses ports n'existe pas.
 */
export function routeCables(scene: StudioScene, g: SceneGeometry): CableRoute[] {
  const devices = new Map(scene.devices.map((d) => [d.id, d]))
  const racks = Object.entries(g.racks).sort((p, q) => p[1].x - q[1].x)
  const rackIndex = new Map(racks.map(([id], i) => [id, i]))
  const benchTop = g.bench.y + BENCH_INSET
  const floorTop = g.bench.y + g.bench.h + FLOOR_INSET
  const benchFoot = g.bench.x - TRUNK_INSET
  const trunkStart = (rack: number, exit: Exit) => {
    const r = racks[rack][1]
    return exit === 'right' ? r.x + r.w + TRUNK_INSET : r.x - TRUNK_INSET
  }

  // ---------- 1. Extrémités, côtés de sortie et chemin général ----------

  const resolve = (e: CableEnd): End | null => {
    const device = devices.get(e.ci)
    const box = device && g.devices[device.id]
    const at = box && portPoint(device, box, e.port)
    if (!at || !device.placement) return null
    const rack = device.placement.zone === 'rack' ? rackIndex.get(device.placement.rack_id) : null
    return rack === undefined ? null : { device, box, key: e.port, rack, ...at }
  }
  const viaOf = (a: End, exitA: Exit | null, b: End, exitB: Exit | null): Via => {
    if (a.rack === null && b.rack === null) return 'bench'
    if (a.rack === null || b.rack === null) {
      const [rack, exit] = a.rack === null ? [b.rack, exitB] : [a.rack, exitA]
      return rack === racks.length - 1 && exit === 'right' ? 'trunk-bench' : 'floor'
    }
    if (a.rack === b.rack) return exitA === exitB ? 'trunk' : 'floor'
    const [left, right] = a.rack < b.rack ? [exitA, exitB] : [exitB, exitA]
    return Math.abs(a.rack - b.rack) === 1 && left === 'right' && right === 'left' ? 'trunk' : 'floor'
  }
  /** Chemin le plus court, parmi les sorties à gauche et à droite de chaque baie. */
  const shortest = (a: End, b: End): Pick<Plan, 'exitA' | 'exitB' | 'via'> => {
    const exits = (e: End): (Exit | null)[] => (e.rack === null ? [null] : ['right', 'left'])
    let best: Pick<Plan, 'exitA' | 'exitB' | 'via'> = { exitA: null, exitB: null, via: 'bench' }
    let bestCost = Infinity
    for (const exitA of exits(a)) {
      for (const exitB of exits(b)) {
        const via = viaOf(a, exitA, b, exitB)
        const xa = exitA ? trunkStart(a.rack!, exitA) : benchFoot
        const xb = exitB ? trunkStart(b.rack!, exitB) : benchFoot
        const ya = exitA ? a.y : benchTop
        const yb = exitB ? b.y : benchTop
        const cost = Math.abs(a.x - xa) + Math.abs(b.x - xb) + Math.abs(xa - xb)
          + (via === 'floor' ? 2 * floorTop - ya - yb : Math.abs(ya - yb))
          + (exitA === 'left' ? LEFT_PENALTY : 0) + (exitB === 'left' ? LEFT_PENALTY : 0)
        if (cost < bestCost) {
          best = { exitA, exitB, via }
          bestCost = cost
        }
      }
    }
    return best
  }

  const plans: Plan[] = []
  const seen = new Set<string>()
  // Par position et non par clé : un port avant et un port arrière peuvent être au
  // même endroit, puisque la vue arrière n'est pas en miroir.
  const portId = (e: End) => `${Math.round(e.x)} ${Math.round(e.y)} ${e.device.id}`
  const cablesOnPort = new Map<string, number>()
  for (const cable of scene.cables) {
    if (cable.hidden || seen.has(cable.id)) continue
    const a = resolve(cable.a)
    const b = resolve(cable.b)
    if (!a || !b) continue
    seen.add(cable.id)
    plans.push({ cable, a, b, ...shortest(a, b) })
    for (const e of [a, b]) cablesOnPort.set(portId(e), (cablesOnPort.get(portId(e)) ?? 0) + 1)
  }

  // ---------- 2. Départ de chaque port, le long du bord de l'appareil ----------

  const rectCache = new Map<string, Record<Side, Map<string, Rect>>>()
  const rectsOf = (e: End) => {
    let r = rectCache.get(e.device.id)
    if (!r) {
      r = { front: portRects(e.device, e.box, 'front'), rear: portRects(e.device, e.box, 'rear') }
      rectCache.set(e.device.id, r)
    }
    return r
  }
  const usedOnPort = new Map<string, number>()
  const straightRuns = new Set<string>()
  const strips = new Map<string, { id: string; lead: Lead; end: End; edge: 'top' | 'bottom' }[]>()

  const leadOf = (id: string, e: End, exit: Exit | null, targetY: number): Lead => {
    const rects = rectsOf(e)[e.side]
    const own = rects.get(e.key)!
    const others = [...rects].filter(([key]) => key !== e.key).map(([, r]) => r)
    const rank = usedOnPort.get(portId(e)) ?? 0
    usedOnPort.set(portId(e), rank + 1)

    // Aucun port entre celui-ci et le côté : le câble sort tout droit.
    const run = `${exit} ${Math.round(e.y)} ${e.device.id}`
    if (exit && cablesOnPort.get(portId(e)) === 1 && !straightRuns.has(run)
      && others.every((r) => Math.abs(r.y - own.y) >= own.h || (exit === 'right' ? r.x < own.x : r.x > own.x))) {
      straightRuns.add(run)
      return { x: e.x, y: e.y, exit }
    }

    // Ports de la même colonne à franchir pour atteindre le haut ou le bas.
    const column = others.filter((r) => Math.abs(r.x - own.x) < own.w / 2)
    const above = column.filter((r) => r.y < own.y).length
    const below = column.filter((r) => r.y > own.y).length
    const roomAbove = e.y - e.box.y
    const roomBelow = e.box.y + e.box.h - e.y
    let up = false
    if (exit) {
      if (above !== below) up = above < below
      else if (Math.abs(roomAbove - roomBelow) > 1) up = roomAbove < roomBelow
      else up = targetY < e.y
    }
    // Pas de côté : entre deux colonnes s'il y a un port à franchir, et un cheveu
    // par câble supplémentaire sur le même port.
    const crossed = up ? above : below
    const aside = (crossed ? own.w * 0.625 + (crossed - 1) * 1.5 : 0) + Math.min(rank * 2, own.w * 0.4)
    const lead: Lead = { x: e.x + (exit === 'left' ? -aside : aside), y: e.box.y + e.box.h, exit }
    const edge = up ? 'top' : 'bottom'
    if (exit) push(strips, `${edge} ${e.device.id}`, { id, lead, end: e, edge })
    return lead
  }

  const leads = plans.map((p) => {
    const aim = (other: End) => (p.via === 'floor' ? floorTop : other.rack === null ? benchTop : other.y)
    return {
      a: leadOf(`${p.cable.id} a`, p.a, p.exitA, aim(p.b)),
      b: leadOf(`${p.cable.id} b`, p.b, p.exitB, aim(p.a)),
    }
  })
  for (const strip of strips.values()) {
    const { end, edge } = strip[0]
    const { box } = end
    const limit = edge === 'top' ? box.y : box.y + box.h
    const rects = rectsOf(end)
    // free : sans toucher aux ports ; most : sans atteindre leur centre.
    let free = EDGE_MAX
    let most = EDGE_MAX
    for (const r of [...rects.front.values(), ...rects.rear.values()]) {
      const gap = edge === 'top' ? r.y - limit : limit - r.y - r.h
      free = Math.min(free, gap - 2)
      most = Math.min(most, gap + r.h / 2 - 4)
    }
    const room = Math.max(EDGE_MIN, free, Math.min(most, EDGE_INSET + (strip.length - 1) * EDGE_PITCH))
    const run = (l: Lead) => (l.exit === 'right' ? box.x + box.w - l.x : l.x - box.x)
    // Le parcours le plus court reste au plus près des ports : les descentes ne
    // coupent pas les autres câbles.
    strip.sort((p, q) => run(q.lead) - run(p.lead) || (p.id < q.id ? -1 : 1))
    const step = strip.length > 1 ? Math.min(PITCH, (room - EDGE_INSET) / (strip.length - 1)) : 0
    strip.forEach(({ lead }, i) => {
      const inset = EDGE_INSET + i * step
      lead.y = edge === 'top' ? limit + inset : limit - inset
    })
  }

  // ---------- 3. Faisceaux verticaux : montants et pied du plan de travail ----------

  const trunks = new Map<string, Interval[]>()
  const trunkKeys = plans.map((p, i) => {
    const { id } = p.cable
    const { a: la, b: lb } = leads[i]
    const keyA = p.exitA ? `${p.exitA} ${p.a.rack}` : 'bench'
    const keyB = p.exitB ? `${p.exitB} ${p.b.rack}` : 'bench'
    if (p.via === 'floor') {
      push(trunks, keyA, span(id, p.exitA ? la.y : benchTop, floorTop, floorTop + FLOOR_SPAN))
      push(trunks, keyB, span(id, p.exitB ? lb.y : benchTop, floorTop, floorTop + FLOOR_SPAN))
    }
    if (p.via === 'floor' || p.via === 'bench') return { a: keyA, b: keyB }
    // Un seul faisceau pour les deux bouts : celui qui longe une baie par la droite.
    const shared = p.exitA === 'right' || !p.exitB ? keyA : keyB
    push(trunks, shared, p.via === 'trunk'
      ? span(id, la.y, lb.y)
      : span(id, p.exitA ? la.y : lb.y, benchTop, benchTop + BENCH_SPAN))
    return { a: shared, b: shared }
  })
  const trunkX = new Map<string, Map<string, number>>()
  let tightest = PITCH
  for (const [key, items] of trunks) {
    const [exit, rack] = key.split(' ')
    const start = exit === 'bench' ? benchFoot : trunkStart(Number(rack), exit as Exit)
    const sign = exit === 'right' ? 1 : -1
    const lanes = allocateLanes(items, TRUNK_SPAN)
    for (const off of lanes.values()) if (off > 0) tightest = Math.min(tightest, off)
    trunkX.set(key, new Map([...lanes].map(([id, off]) => [id, start + sign * off])))
  }

  // ---------- 4. Faisceaux horizontaux : sous le plan et sous le sol ----------

  const xs = plans.map((p, i) => ({
    a: trunkX.get(trunkKeys[i].a)?.get(p.cable.id) ?? leads[i].a.x,
    b: trunkX.get(trunkKeys[i].b)?.get(p.cable.id) ?? leads[i].b.x,
  }))
  const underBench: Interval[] = []
  const underFloor: Interval[] = []
  plans.forEach((p, i) => {
    const { id } = p.cable
    if (p.via === 'bench') underBench.push(span(id, leads[i].a.x, leads[i].b.x))
    else if (!p.exitA) underBench.push(span(id, leads[i].a.x, xs[i].a))
    else if (!p.exitB) underBench.push(span(id, leads[i].b.x, xs[i].b))
    if (p.via === 'floor') underFloor.push(span(id, xs[i].a, xs[i].b))
  })
  const benchLane = allocateLanes(underBench, BENCH_SPAN, WIDE_PITCH)
  const floorLane = allocateLanes(underFloor, FLOOR_SPAN, WIDE_PITCH)

  // ---------- 5. Assemblage ----------

  const scale = Math.max(MIN_SCALE, Math.min(1, tightest / FULL_PITCH))
  return plans.map((p, i) => {
    const { id } = p.cable
    const benchY = benchTop + (benchLane.get(id) ?? 0)
    const floorY = floorTop + (floorLane.get(id) ?? 0)
    /** Du port à la sortie de la boîte : dernier point de la liste. */
    const start = (e: End, l: Lead): Point[] => [
      { x: e.x, y: e.y },
      { x: l.x, y: e.y },
      { x: l.x, y: l.y },
      ...(l.exit ? [{ x: l.exit === 'right' ? e.box.x + e.box.w : e.box.x, y: l.y }] : []),
    ]
    /** De la sortie de la boîte au faisceau vertical, passage sous le plan compris. */
    const reach = (l: Lead, x: number): Point[] =>
      l.exit ? [{ x, y: l.y }] : [{ x: l.x, y: benchY }, { x, y: benchY }]
    const { a: la, b: lb } = leads[i]
    const headA = start(p.a, la)
    const headB = start(p.b, lb)
    const middle = p.via === 'bench'
      ? [{ x: la.x, y: benchY }, { x: lb.x, y: benchY }]
      : [
          ...reach(la, xs[i].a),
          ...(p.via === 'floor' ? [{ x: xs[i].a, y: floorY }, { x: xs[i].b, y: floorY }] : []),
          ...reach(lb, xs[i].b).reverse(),
        ]
    const cutA = headA[headA.length - 1]
    const cutB = headB[headB.length - 1]
    const points = simplify([...headA, ...middle, ...headB.reverse()], [cutA, cutB])
    return {
      cable: p.cable,
      label: `${p.a.device.label} · ${portLabel(p.a)} → ${p.b.device.label} · ${portLabel(p.b)}`,
      sideA: p.a.side, sideB: p.b.side,
      points, scale,
      ...draw(points, points.indexOf(cutA), points.indexOf(cutB)),
    }
  })
}

const portLabel = (e: End) => e.device.face.ports.find((p) => p.key === e.key)?.label || e.key

const EPS = 1e-6
const same = (p: Point, q: Point) => Math.abs(p.x - q.x) < EPS && Math.abs(p.y - q.y) < EPS
/** Vrai si on passe par q en ligne droite, sans demi-tour, de p à r. */
const straight = (p: Point, q: Point, r: Point) =>
  (Math.abs(p.x - q.x) < EPS && Math.abs(q.x - r.x) < EPS && (q.y - p.y) * (r.y - q.y) >= 0)
  || (Math.abs(p.y - q.y) < EPS && Math.abs(q.y - r.y) < EPS && (q.x - p.x) * (r.x - q.x) >= 0)

/** Retire les points confondus ou alignés, sauf ceux de `keep` et les extrémités. */
function simplify(points: Point[], keep: Point[]): Point[] {
  const out: Point[] = []
  points.forEach((p, i) => {
    const kept = keep.includes(p) || i === points.length - 1
    const free = () => out.length > 1 && !keep.includes(out[out.length - 1])
    if (out.length > 0 && same(out[out.length - 1], p)) {
      if (!kept) return
      if (free()) out.pop()
    }
    while (free() && straight(out[out.length - 2], out[out.length - 1], p)) out.pop()
    out.push(p)
  })
  return out
}

const round = (v: number) => String(Math.round(v * 100) / 100)
const length = (p: Point, q: Point) => Math.abs(p.x - q.x) + Math.abs(p.y - q.y)

/** Tracé SVG arrondi, coupé aux sorties d'appareil, et place du repère. */
function draw(points: Point[], cutA: number, cutB: number): Pick<CableRoute, 'd' | 'mark'> {
  const end = points.length - 1
  const corner = points.map((p, i) => i > 0 && i < end && !straight(points[i - 1], p, points[i + 1]))
  /** Rayon permis d'un côté du coin : la moitié du trajet jusqu'au coin suivant, sans franchir une coupe. */
  const room = (i: number, step: 1 | -1) => {
    let j = i + step
    const near = length(points[i], points[j])
    let far = near
    while (j > 0 && j < end && !corner[j]) {
      far += length(points[j], points[j + step])
      j += step
    }
    return Math.min(near, corner[j] ? far / 2 : far)
  }
  const toward = (p: Point, q: Point, r: number) => {
    const l = length(p, q)
    return `${round(p.x + ((q.x - p.x) * r) / l)} ${round(p.y + ((q.y - p.y) * r) / l)}`
  }
  const piece = (from: number, to: number) => {
    let d = `M${round(points[from].x)} ${round(points[from].y)}`
    for (let i = from + 1; i <= to; i++) {
      const p = points[i]
      const r = i < to && corner[i] ? Math.min(RADIUS, room(i, -1), room(i, 1)) : 0
      d += r > 0.01
        ? `L${toward(p, points[i - 1], r)}Q${round(p.x)} ${round(p.y)} ${toward(p, points[i + 1], r)}`
        : `L${round(p.x)} ${round(p.y)}`
    }
    return d
  }
  let mark = points[cutA]
  let longest = -1
  for (let i = cutA; i < cutB; i++) {
    const [p, q] = [points[i], points[i + 1]]
    if (length(p, q) > longest) {
      longest = length(p, q)
      mark = { x: (p.x + q.x) / 2, y: (p.y + q.y) / 2 }
    }
  }
  return { d: { a: piece(0, cutA), body: piece(cutA, cutB), b: piece(cutB, end) }, mark }
}

// ---------- Aides d'affichage ----------

export const inLayer = (c: StudioCable, layer: Layer) => layer === 'both' || c.layer === layer

/** Perdu en simulation : le câble lui-même, ou l'un de ses appareils. */
export const isLost = (c: StudioCable, lost: ReadonlySet<string>) =>
  lost.has(c.id) || lost.has(c.a.ci) || lost.has(c.b.ci)

/**
 * Tracé réparti selon la face affichée. Un câble branché de l'autre côté est
 * entièrement derrière. S'il relie les deux faces, seul le morceau qui court sur
 * l'appareil branché de l'autre côté est derrière.
 */
export function splitBySide(r: CableRoute, side: Side): { front: string; behind: string } {
  const a = r.sideA === side
  const b = r.sideB === side
  const parts: [boolean, string][] = [[a, r.d.a], [a || b, r.d.body], [b, r.d.b]]
  const pick = (front: boolean) => parts.filter(([f]) => f === front).map(([, d]) => d).join('')
  return { front: pick(true), behind: pick(false) }
}

/**
 * Toute la scène percée d'un trou par port visible (règle pair-impair) : découpe
 * la zone cliquable des câbles, pour qu'un port reste cliquable à tout zoom.
 */
export function portHoles(scene: StudioScene, g: SceneGeometry, side: Side): string {
  let d = `M${round(-g.width)} ${round(-g.height)}h${round(3 * g.width)}v${round(3 * g.height)}h${round(-3 * g.width)}Z`
  for (const device of scene.devices) {
    const box = g.devices[device.id]
    if (!box) continue
    for (const r of portRects(device, box, side).values()) {
      // Un dixième de plus que le port, sans atteindre le voisin.
      const m = r.w * 0.1
      const size = r.w + 2 * m
      d += `M${round(r.x - m)} ${round(r.y - m)}h${round(size)}v${round(size)}h${round(-size)}Z`
    }
  }
  return d
}
