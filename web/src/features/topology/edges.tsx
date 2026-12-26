// Tracé des liens de la topologie : un seul composant, dessiné en SVG (points,
// flèches et ports compris) pour que l'export PNG contienne tout.
import { createContext, memo, useContext } from 'react'
import type { Edge, EdgeProps } from '@xyflow/react'
import { relationLabels } from '@/components/itsm'
import { bendPath, midpoint, portsOf, shortPort, type GraphEdge, type Layer, type Point, type Route, type Side } from './graph'

/** Lien tel que renvoyé par GET /api/topology/views/{kind}. */
export interface TopoLink extends GraphEdge {
  source_port?: string
  target_port?: string
  label?: string
  manual?: boolean
  hidden?: boolean
  conflict?: string
  note?: string
  verify?: boolean
}

export type TopoEdgeData = { e: TopoLink; layer: Layer }

export const RoutesCtx = createContext<Map<string, Route>>(new Map())

/** Mise en évidence : purement visuelle, elle ne passe jamais par les nœuds ni les positions. */
export interface Highlight {
  focus: { nodes: Set<string>; edges: Set<string> } | null
  edge: string | null
}
export const HighlightCtx = createContext<Highlight>({ focus: null, edge: null })

const out: Record<Side, Point> = { top: { x: 0, y: -1 }, bottom: { x: 0, y: 1 }, left: { x: -1, y: 0 }, right: { x: 1, y: 0 } }

/** Port écrit le long du trait ; à la verticale quand la place manque. */
function PortLabel({ text, at, side, slot }: { text: string; at: Point; side: Side; slot: number }) {
  if (!text) return null
  const s = shortPort(text)
  const o = out[side]
  const title = s !== text ? <title>{text}</title> : null
  if (o.x) {
    return (
      <text className="topo-port" x={at.x + o.x * 10} y={at.y - 5} textAnchor={o.x > 0 ? 'start' : 'end'}>
        {title}
        {s}
      </text>
    )
  }
  if (s.length * 5.7 + 12 <= slot) {
    return (
      <text className="topo-port" x={at.x + 6} y={o.y > 0 ? at.y + 18 : at.y - 8}>
        {title}
        {s}
      </text>
    )
  }
  const y = at.y + o.y * 13
  const up = shortPort(text, 9)
  return (
    <text className="topo-port" transform={`translate(${at.x + 9} ${y}) rotate(-90)`} textAnchor={o.y > 0 ? 'end' : 'start'}>
      {up !== text ? <title>{text}</title> : null}
      {up}
    </text>
  )
}

function Arrow({ at, side }: { at: Point; side: Side }) {
  const o = out[side]
  const n = { x: -o.y, y: o.x }
  const b = { x: at.x + o.x * 9, y: at.y + o.y * 9 }
  return <path className="topo-edge-arrow" d={`M ${at.x} ${at.y} L ${b.x + n.x * 4.5} ${b.y + n.y * 4.5} L ${b.x - n.x * 4.5} ${b.y - n.y * 4.5} Z`} />
}

export const TopoEdge = memo(function TopoEdge({ id, data, sourceX, sourceY, targetX, targetY }: EdgeProps<Edge<TopoEdgeData>>) {
  const routes = useContext(RoutesCtx)
  const { focus, edge } = useContext(HighlightCtx)
  if (!data) return null
  const { e, layer } = data
  const r: Route = routes.get(id) ?? { points: [{ x: sourceX, y: sourceY }, { x: targetX, y: targetY }], startSide: 'bottom', endSide: 'top', startSlot: Infinity, endSlot: Infinity }
  const a = r.points[0]
  const b = r.points[r.points.length - 1]
  const ports = portsOf(e)
  // Le point se pose contre l'appareil, pas dessous.
  const dot = { x: a.x + out[r.startSide].x * 4.5, y: a.y + out[r.startSide].y * 4.5 }
  // Trop court (un hôte et son invité) : les ports restent dans le panneau du lien.
  const sideways = r.startSide === 'left' || r.startSide === 'right'
  const room = Math.hypot(b.x - a.x, b.y - a.y) > (sideways ? 50 + 5.7 * (shortPort(ports.top).length + shortPort(ports.bottom).length) : 60)
  let d = bendPath(r.points)
  let mid = midpoint(r.points)
  if (layer === 'dependency') {
    const [oa, ob] = [out[r.startSide], out[r.endSide]]
    const c = Math.max(24, Math.hypot(b.x - a.x, b.y - a.y) * 0.35)
    const tip = { x: b.x + ob.x * 7, y: b.y + ob.y * 7 }
    const p1 = { x: a.x + oa.x * c, y: a.y + oa.y * c }
    const p2 = { x: tip.x + ob.x * c, y: tip.y + ob.y * c }
    d = `M ${a.x} ${a.y} C ${p1.x} ${p1.y} ${p2.x} ${p2.y} ${tip.x} ${tip.y}`
    mid = { x: (a.x + 3 * p1.x + 3 * p2.x + tip.x) / 8, y: (a.y + 3 * p1.y + 3 * p2.y + tip.y) / 8 }
  }
  const label = layer === 'dependency' && e.kind !== 'depends_on' ? (relationLabels[e.kind]?.[0] ?? e.label) : e.kind === 'gateway' ? e.label : undefined
  const cls = ['topo-edge', `topo-edge-${layer}`]
  if (e.conflict) cls.push('topo-edge-conflict')
  if (e.hidden) cls.push('topo-edge-masked')
  if (edge === id) cls.push('topo-edge-selected')
  if (focus) cls.push(focus.edges.has(id) ? 'topo-edge-lit' : 'topo-dim')
  return (
    <g className={cls.join(' ')}>
      <path className="topo-edge-line" d={d} />
      <path className="react-flow__edge-interaction topo-edge-hit" d={d} />
      {layer === 'network' && <circle className="topo-edge-dot" cx={dot.x} cy={dot.y} r={4.5} />}
      {layer === 'hosting' && <rect className="topo-edge-dot" x={dot.x - 3.5} y={dot.y - 3.5} width={7} height={7} rx={1.5} />}
      {layer === 'dependency' && <Arrow at={b} side={r.endSide} />}
      {room && <PortLabel text={ports.top} at={a} side={r.startSide} slot={r.startSlot} />}
      {room && <PortLabel text={ports.bottom} at={b} side={r.endSide} slot={r.endSlot} />}
      {label && !e.verify && (
        <text className="topo-edge-label" x={mid.x} y={mid.y + 3} textAnchor="middle">
          {label}
        </text>
      )}
      {e.verify && (
        <g className="topo-edge-ask" transform={`translate(${mid.x} ${mid.y})`}>
          <title>Sens à vérifier</title>
          <circle r={8} />
          <text textAnchor="middle" y={4}>
            ?
          </text>
        </g>
      )}
    </g>
  )
})
