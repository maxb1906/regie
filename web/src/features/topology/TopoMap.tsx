import { useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import {
  Background,
  ConnectionMode,
  Controls,
  Handle,
  MiniMap,
  NodeResizer,
  Position,
  ReactFlow,
  ReactFlowProvider,
  getViewportForBounds,
  useEdgesState,
  useNodesState,
  useReactFlow,
  type Edge,
  type Node,
  type NodeProps,
} from '@xyflow/react'
import '@xyflow/react/dist/style.css'
import './topo.css'
import { toPng } from 'html-to-image'
import { api, qs } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { ago } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { Badge, Button, Check, ErrorBox, Field, IconButton, KV, Loading, Modal, Notice, useAction, useToast } from '@/components/ui'
import { CIPicker, CIStatus, Crit } from '@/components/itsm'
import { autoLayout, NODE_H, NODE_W, type LayoutInput } from './layout'
import { EdgeInfo } from './EdgeInfo'
import { HighlightCtx, RoutesCtx, TopoEdge, type Highlight, type TopoEdgeData, type TopoLink } from './edges'
import { focusSet, HEADER, isFramed, layerOf, oriented, routeEdges, storedHost, type GraphEdge, type Rect } from './graph'
import { Legend, useLayers } from './Legend'
import { ManualLink, RelationLink } from './LinkForms'
import { clearOf, descendants, depths, fitSize, parentsFirst, pickContainer, resolveParents, type Box } from './groups'

export type ViewKind = 'physical' | 'logical' | 'services'

interface Overlays {
  status: boolean
  alerts: boolean
  incidents: boolean
  patches: boolean
}

/** Marqueur des positions absolues (1.5.1) ; sans lui, positions relatives au parent (1.5.0). */
const ABS = '_abs'
const GROUP_TYPES = new Set(['group', 'cigroup', 'zone'])

const deviceGlyph: Record<string, string> = {
  switch: '⇄',
  routeur: '⤨',
  'pare-feu': '▦',
  'borne Wi-Fi': '◉',
  'box opérateur': '⌂',
  'lien WAN': '☁',
  'répéteur Wi-Fi': '◉',
  'modem/ONT': '⌂',
  'point d\'accès 4G/5G': '⌂',
  'passerelle VPN': '▦',
  imprimante: '⎙',
  NAS: '▤',
}

function glyph(n: any) {
  if (n.kind === 'gateway') return '⤨'
  if (n.device_type && deviceGlyph[n.device_type]) return deviceGlyph[n.device_type]
  switch (n.class_id) {
    case 'workstation':
      return '▭'
    case 'server':
      return '▥'
    case 'service':
      return '◆'
    case 'application':
      return '◇'
    case 'network':
      return '⇄'
    default:
      return '●'
  }
}

function nodeState(n: any) {
  return n.online === false ? 'off' : n.poll_error ? 'warn' : n.online === true || n.collected ? 'on' : 'unknown'
}

function Badges({ n, ov }: { n: any; ov: Overlays }) {
  return (
    <span className="topo-badges">
      {ov.alerts && n.alerts > 0 && <span className="topo-badge topo-badge-bad" title={`${n.alerts} alerte(s) active(s)`}>{n.alerts}</span>}
      {ov.incidents && n.incidents > 0 && <span className="topo-badge topo-badge-warn" title={`${n.incidents} incident(s) ouvert(s)`}>{n.incidents}</span>}
      {ov.patches && n.patches > 0 && <span className="topo-badge topo-badge-info" title={`${n.patches} mise(s) à jour approuvée(s) manquante(s)`}>{n.patches}</span>}
    </span>
  )
}

/** Sous le nom : « IP · Baie A · U12 ». */
function SubLine({ n }: { n: any }) {
  const main = n.ip || n.class_label || (n.kind === 'gateway' ? 'passerelle' : '')
  if (!n.location) return <span className="topo-sub">{main}</span>
  return (
    <span className="topo-sub topo-sub-parts" title={[main, n.location].filter(Boolean).join(' · ')}>
      {main && <span>{main} ·</span>}
      <span className="topo-loc">{n.location}</span>
    </span>
  )
}

/** Estompé quand un autre CI est mis en évidence. */
function useDim(id: string) {
  const { focus } = useContext(HighlightCtx)
  return focus && !focus.nodes.has(id) ? 'topo-dim' : ''
}

type CIData = { n: any; ov: Overlays; linkFrom: string | null; editable: boolean }

function CINode({ data, selected }: NodeProps<Node<CIData>>) {
  const { n, ov, linkFrom } = data
  const dim = useDim(n.id)
  return (
    <div className={`topo-node topo-${n.kind} ${ov.status ? `topo-state-${nodeState(n)}` : ''} ${selected ? 'topo-selected' : ''} ${linkFrom === n.id ? 'topo-link-from' : ''} crit-${n.criticality ?? ''} ${dim}`}>
      <Handle type="target" position={Position.Top} />
      <Handle type="source" position={Position.Bottom} />
      <span className="topo-glyph" aria-hidden>
        {glyph(n)}
      </span>
      <span className="topo-text">
        <span className="topo-label" title={n.label}>
          {n.label}
        </span>
        <SubLine n={n} />
      </span>
      <Badges n={n} ov={ov} />
    </div>
  )
}

/** CI affiché comme un groupe : en-tête du CI, puis les CI qu'il héberge. */
function CIGroupNode({ data, selected }: NodeProps<Node<CIData>>) {
  const { n, ov, linkFrom, editable } = data
  const dim = useDim(n.id)
  return (
    <div className={`topo-cigroup ${ov.status ? `topo-state-${nodeState(n)}` : ''} ${selected ? 'topo-selected' : ''} ${linkFrom === n.id ? 'topo-link-from' : ''} ${dim}`}>
      {editable && <NodeResizer isVisible={selected} minWidth={NODE_W + 32} minHeight={HEADER + 40} />}
      <Handle type="target" position={Position.Top} />
      <Handle type="source" position={Position.Bottom} />
      <div className="topo-cigroup-head">
        <span className="topo-glyph" aria-hidden>
          {glyph(n)}
        </span>
        <span className="topo-text">
          <span className="topo-label" title={n.label}>
            {n.label}
          </span>
          <SubLine n={n} />
        </span>
        <Badges n={n} ov={ov} />
      </div>
    </div>
  )
}

function GroupNode({ data, selected }: NodeProps<Node<{ n: any; editable: boolean }>>) {
  return (
    <div className="topo-group">
      {/* Sans points d'accroche, React Flow ne trace pas le lien vers la passerelle. */}
      <Handle type="target" position={Position.Top} isConnectable={false} />
      <Handle type="source" position={Position.Bottom} isConnectable={false} />
      {data.editable && <NodeResizer isVisible={selected} minWidth={160} minHeight={90} />}
      <span className="topo-group-label">
        {data.n.label}
        {data.n.count ? <span className="muted"> · {data.n.count}</span> : null}
      </span>
    </div>
  )
}

function ZoneNode({ data, selected }: NodeProps<Node<{ label: string; editable: boolean; onLabel: (s: string) => void }>>) {
  return (
    <div className="topo-zone">
      {data.editable && <NodeResizer isVisible={selected} minWidth={120} minHeight={80} />}
      <span
        className="topo-group-label"
        onDoubleClick={() => {
          if (!data.editable) return
          const s = prompt('Nom de la zone', data.label)
          if (s !== null) data.onLabel(s)
        }}
      >
        {data.label}
      </span>
    </div>
  )
}

function NoteNode({ data }: NodeProps<Node<{ text: string; editable: boolean; onLabel: (s: string) => void }>>) {
  return (
    <div
      className="topo-note"
      onDoubleClick={() => {
        if (!data.editable) return
        const s = prompt('Note', data.text)
        if (s !== null) data.onLabel(s)
      }}
    >
      {data.text}
    </div>
  )
}

const nodeTypes = { ci: CINode, cigroup: CIGroupNode, group: GroupNode, zone: ZoneNode, note: NoteNode }
const edgeTypes = { topo: TopoEdge }
/** Objet stable : recréé à chaque rendu, il écraserait les options d'un fitView en attente. Un nombre serait lu en pixels. */
const FIT = { maxZoom: 1.1, padding: '7%' } as const

const SVG_PROPS = ['fill', 'stroke', 'stroke-width', 'stroke-dasharray', 'stroke-linejoin', 'paint-order', 'opacity', 'font-family', 'font-size', 'font-weight']

/** html-to-image ne reprend pas les styles des éléments SVG : ils sont recopiés le temps de l'export. */
function inlineEdgeStyles(root: HTMLElement) {
  const els = [...root.querySelectorAll<SVGElement>('.topo-edge, .topo-edge *')]
  for (const el of els) {
    const s = getComputedStyle(el)
    el.setAttribute('style', SVG_PROPS.map((p) => `${p}:${s.getPropertyValue(p)}`).join(';'))
  }
  return () => els.forEach((el) => el.removeAttribute('style'))
}

type XY = { x: number; y: number }

function Editor({ kind, site }: { kind: ViewKind; site: string }) {
  const { can } = useAuth()
  const editable = can('topology.edit')
  const canRelate = can('cmdb.write')
  const linkable = editable && (kind === 'physical' || (kind === 'services' && canRelate))
  const r = useApi<any>(`/api/topology/views/${kind}${qs({ site })}`)
  const [nodes, setNodes, onNodesChange] = useNodesState<Node>([])
  const [edges, setEdges, onEdgesChange] = useEdgesState<Edge<TopoEdgeData>>([])
  const { layers, setLayer } = useLayers(kind)
  const [ov, setOv] = useState<Overlays>({ status: true, alerts: true, incidents: true, patches: false })
  const [showHidden, setShowHidden] = useState(false)
  const [hidden, setHidden] = useState<string[]>([])
  const [overrides, setOverrides] = useState<Record<string, string>>({})
  const [added, setAdded] = useState<string[]>([])
  const [dirty, setDirtyState] = useState(false)
  const dirtyRef = useRef(false)
  const fitted = useRef(false)
  const loaded = useRef(false)
  /** Hôtes encadrés depuis le dernier chargement, y compris ceux masqués entre-temps. */
  const framed = useRef(new Set<string>())
  /** Dernière boîte de chaque nœud du canevas : un nœud réaffiché retrouve sa place. */
  const lastBox = useRef(new Map<string, { box: Box; type?: string }>())
  /** Vrai après une disposition automatique non enregistrée : les positions enregistrées ne valent plus. */
  const relaid = useRef(false)
  const verifyAt = useRef(-1)
  const [sel, setSel] = useState<{ node?: any; edge?: TopoLink } | null>(null)
  const [connect, setConnect] = useState<{ source: string; target: string } | null>(null)
  const [linkMode, setLinkMode] = useState(false)
  const [linkFrom, setLinkFrom] = useState<string | null>(null)
  const [hostAsk, setHostAsk] = useState<{ host: any; guest: any } | null>(null)
  const [adding, setAdding] = useState(false)
  const [busyLayout, setBusyLayout] = useState(false)
  const { run, busy } = useAction()
  const toast = useToast()
  const flow = useReactFlow()

  const setDirty = useCallback((v: boolean) => {
    dirtyRef.current = v
    setDirtyState(v)
  }, [])

  const updateLabel = useCallback(
    (id: string, field: 'label' | 'text', value: string) => {
      setNodes((ns) => ns.map((n) => (n.id === id ? { ...n, data: { ...n.data, [field]: value } } : n)))
      setDirty(true)
    },
    [setNodes, setDirty],
  )

  /** Position absolue et taille actuelles d'un nœud du canevas. */
  const absBox = useCallback(
    (id: string): Box | null => {
      const n = flow.getInternalNode(id)
      if (!n) return null
      const w = n.measured?.width ?? Number(n.style?.width ?? NODE_W)
      const h = n.measured?.height ?? Number(n.style?.height ?? NODE_H)
      return { id, x: n.internals.positionAbsolute.x, y: n.internals.positionAbsolute.y, w, h }
    },
    [flow],
  )

  const build = useCallback(
    async (data: any, opts: { relayout?: boolean; keep?: boolean; hidden?: string[]; overrides?: Record<string, string> } = {}) => {
      const keep = !!opts.keep && !opts.relayout
      const hiddenList: string[] = opts.hidden ?? (keep ? hidden : (data.layout.hidden ?? []))
      const ovr: Record<string, string> = opts.overrides ?? (keep ? overrides : (data.layout.parents ?? {}))
      const hiddenSet = new Set(hiddenList)
      const visible = (data.nodes as any[]).filter((n) => showHidden || !hiddenSet.has(n.id))
      const byId = new Map(visible.map((n) => [n.id, n]))

      // Zones et notes : celles du canevas si l'on garde l'état en cours, sinon celles enregistrées.
      const current = keep ? flow.getNodes() : []
      const zones: any[] = keep
        ? current.filter((n) => n.type === 'zone').map((n) => ({ id: n.id, label: (n.data as any).label, ...(absBox(n.id) ?? { x: n.position.x, y: n.position.y, w: 360, h: 220 }) }))
        : ((data.layout.groups as any[]) ?? [])
      const notes: any[] = keep
        ? current.filter((n) => n.type === 'note').map((n) => ({ id: n.id, text: (n.data as any).text, x: n.position.x, y: n.position.y }))
        : ((data.layout.annotations as any[]) ?? [])

      const present = new Set<string>([...byId.keys(), ...zones.map((z) => z.id)])
      const base: Record<string, string | undefined> = {}
      for (const n of visible) base[n.id] = n.parent

      // Boîtes de la vue. Un hôte automatique déjà rangé sans cadre reste un simple
      // nœud : ses invités ne bougent pas, un trait « héberge » les relie.
      if (!keep) {
        framed.current = new Set()
        lastBox.current = new Map()
        relaid.current = !!opts.relayout
      }
      for (const n of current) {
        const b = absBox(n.id)
        if (b) lastBox.current.set(n.id, { box: b, type: n.type })
      }
      const typeNow = new Map([...lastBox.current].map(([id, x]) => [id, x.type]))
      for (const n of data.nodes as any[]) {
        const framedNow = keep && (typeNow.get(n.id) === 'cigroup' || framed.current.has(n.id))
        if (isFramed(n, { relayout: !!opts.relayout, framedNow, stored: storedHost(n.id, data.nodes, data.layout.positions) })) framed.current.add(n.id)
        else framed.current.delete(n.id)
      }
      const boxes = new Set<string>(zones.map((z) => z.id))
      for (const n of visible) if (n.kind === 'subnet' || framed.current.has(n.id)) boxes.add(n.id)

      const parents = resolveParents(base, ovr, present, boxes)
      for (const z of zones) parents[z.id] = undefined
      const typeOf = (id: string) => {
        const n = byId.get(id)
        if (!n) return 'zone'
        if (n.kind === 'subnet') return 'group'
        return boxes.has(id) ? 'cigroup' : 'ci'
      }
      const hasKids = new Set(Object.values(parents).filter(Boolean) as string[])

      // Positions absolues connues : canevas en cours, sinon mise en forme enregistrée.
      const stored: Record<string, any> = relaid.current ? {} : (data.layout.positions ?? {})
      const absStored = !!stored[ABS]
      const kept = new Map<string, Box>()
      for (const [id, x] of lastBox.current) if (byId.has(id)) kept.set(id, x.box)

      const order = Object.entries(depths(parents)).sort((a, b) => a[1] - b[1]).map(([id]) => id)
      const sizeOf = (id: string): { w: number; h: number } => {
        const t = typeOf(id)
        if (t === 'zone') {
          const z = zones.find((x) => x.id === id)
          return { w: z?.w ?? 360, h: z?.h ?? 220 }
        }
        if (t === 'ci') return { w: NODE_W, h: NODE_H }
        // Un nœud qui vient d'être encadré ne garde pas sa taille de simple nœud.
        const k = typeNow.get(id) === t ? kept.get(id) : undefined
        if (k) return { w: k.w, h: k.h }
        const s = stored[id]
        return { w: s?.w ?? (t === 'cigroup' ? NODE_W + 32 : 400), h: s?.h ?? (t === 'cigroup' ? HEADER + NODE_H + 24 : 200) }
      }

      // Liens tracés : un hébergement montré par un cadre n'a pas de trait.
      const drawn = (data.edges as TopoLink[])
        .filter((e) => present.has(e.source) && present.has(e.target) && (showHidden || !e.hidden))
        .filter((e) => !(e.kind === 'hosts' && parents[e.target] === e.source))

      // Premier passage : positions connues ; un enfant hors de la boîte de son parent sera replacé.
      const abs: Record<string, XY> = {}
      const size: Record<string, { w: number; h: number }> = {}
      const misplaced = new Set<string>()
      for (const id of order) {
        size[id] = sizeOf(id)
        if (typeOf(id) === 'zone') {
          const z = zones.find((x) => x.id === id)
          abs[id] = { x: z?.x ?? 0, y: z?.y ?? 0 }
          continue
        }
        const p = parents[id]
        const k = kept.get(id)
        const s = stored[id]
        if (k) abs[id] = { x: k.x, y: k.y }
        else if (s && absStored) abs[id] = { x: s.x, y: s.y }
        else if (s) {
          const pb = base[id] && abs[base[id]!] ? abs[base[id]!] : { x: 0, y: 0 }
          abs[id] = { x: s.x + pb.x, y: s.y + pb.y }
        } else {
          misplaced.add(id)
          continue
        }
        if (p && abs[p]) {
          const rx = abs[id].x - abs[p].x
          const ry = abs[id].y - abs[p].y
          if (rx < 0 || ry < 0 || rx > size[p].w || ry > size[p].h) misplaced.add(id)
        }
      }
      if (misplaced.size) {
        const input: LayoutInput[] = order
          .filter((id) => typeOf(id) !== 'zone' || hasKids.has(id))
          .map((id) => ({ id, parent: parents[id], group: GROUP_TYPES.has(typeOf(id)) }))
        const flowing = drawn.filter((e) => !e.hidden && (kind !== 'physical' || layerOf(e) !== 'dependency'))
        const auto = await autoLayout(
          input,
          flowing.map((e) => {
            const { top, bottom } = oriented(e)
            return { source: top, target: bottom }
          }),
          'DOWN',
          { layers: 110, nodes: 40 },
        )
        for (const id of order) {
          if (!misplaced.has(id)) continue
          const a = auto[id] ?? { x: 0, y: 0 }
          const p = parents[id]
          const pa = p ? abs[p] ?? { x: 0, y: 0 } : { x: 0, y: 0 }
          abs[id] = { x: a.x + pa.x, y: a.y + pa.y }
          if (a.w && a.h && typeOf(id) !== 'ci' && !stored[id]?.w) size[id] = { w: a.w, h: a.h }
        }
        // Nouveaux venus sur un schéma déjà mis en forme : à côté, jamais par-dessus.
        const boxOf = (id: string) => ({ ...abs[id], ...size[id] })
        const roots = order.filter((id) => !parents[id])
        const placed = roots.filter((id) => !misplaced.has(id)).map(boxOf)
        const fresh = roots.filter((id) => misplaced.has(id))
        if (placed.length && fresh.length) {
          const d = clearOf(placed, fresh.map(boxOf))
          const under = (id: string): boolean => misplaced.has(id) && (parents[id] ? under(parents[id]!) : true)
          for (const id of order) if (under(id)) abs[id] = { x: abs[id].x + d.x, y: abs[id].y + d.y }
        }
      }
      for (const id of order) abs[id] ??= { x: 0, y: 0 }

      // Les groupes grandissent pour contenir leurs enfants (les plus profonds d'abord).
      for (const id of [...order].reverse()) {
        if (!hasKids.has(id)) continue
        const kids = order.filter((k) => parents[k] === id).map((k) => ({ x: abs[k].x - abs[id].x, y: abs[k].y - abs[id].y, w: size[k].w, h: size[k].h }))
        size[id] = fitSize(size[id], kids)
      }

      const ns: Node[] = []
      for (const id of order) {
        const t = typeOf(id)
        const p = parents[id]
        const rel = p ? { x: abs[id].x - abs[p].x, y: abs[id].y - abs[p].y } : abs[id]
        const node: Node = { id, type: t, position: rel, style: { width: size[id].w, height: size[id].h }, draggable: editable, data: {} }
        if (p) node.parentId = p
        if (t === 'zone') {
          const z = zones.find((x) => x.id === id)
          node.data = { label: z?.label ?? 'Zone', editable, onLabel: (s: string) => updateLabel(id, 'label', s) }
        } else if (t === 'group') {
          node.data = { n: byId.get(id), editable }
        } else {
          const n = byId.get(id)
          node.data = { n, ov, linkFrom: null, editable }
          node.connectable = linkable && n.kind === 'ci'
          if (t === 'ci') delete node.style!.height
        }
        ns.push(node)
      }
      for (const a of notes) {
        ns.push({ id: a.id, type: 'note', position: { x: a.x, y: a.y }, draggable: editable, data: { text: a.text, editable, onLabel: (s: string) => updateLabel(a.id, 'text', s) } })
      }

      const nameIn = (id: string) => byId.get(id)?.label ?? id
      const es = drawn.map((e): Edge<TopoEdgeData> => {
        const { top, bottom } = oriented(e)
        const layer = layerOf(e)
        const ariaLabel = layer === 'network' ? `${nameIn(bottom)} branché sur ${nameIn(top)}` : `${nameIn(top)} ${e.label ?? e.kind} ${nameIn(bottom)}`
        return { id: e.id, type: 'topo', source: top, target: bottom, ariaLabel, data: { e, layer } }
      })

      setHidden(hiddenList)
      setOverrides(ovr)
      if (!keep) setAdded(data.layout.added ?? [])
      setNodes(parentsFirst(ns))
      setEdges(es)
      setDirty(!!opts.relayout || (keep && dirtyRef.current))
      if (!fitted.current || opts.relayout) {
        fitted.current = true
        window.setTimeout(() => flow.fitView(FIT), 50)
      }
    },
    [showHidden, editable, linkable, kind, setNodes, setEdges, flow, updateLabel, ov, hidden, overrides, absBox, setDirty],
  )

  useEffect(() => {
    if (!r.data) return
    build(r.data, { keep: loaded.current && dirtyRef.current })
    loaded.current = true
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [r.data, showHidden])

  useEffect(() => {
    setNodes((ns) => ns.map((n) => (n.type === 'ci' || n.type === 'cigroup' ? { ...n, data: { ...n.data, ov, linkFrom } } : n)))
  }, [ov, linkFrom, setNodes])

  const relayout = async () => {
    if (!r.data) return
    setBusyLayout(true)
    try {
      await build(r.data, { relayout: true, hidden, overrides })
    } finally {
      setBusyLayout(false)
    }
  }

  const layoutBody = (extra: { added?: string[]; place?: { id: string; x: number; y: number } } = {}) => {
    const positions: Record<string, Record<string, number>> = { [ABS]: { v: 1 } }
    const groups: any[] = []
    const annotations: any[] = []
    for (const n of flow.getNodes()) {
      const b = absBox(n.id)
      if (n.type === 'zone') groups.push({ id: n.id, label: (n.data as any).label, x: b?.x ?? n.position.x, y: b?.y ?? n.position.y, w: b?.w ?? 360, h: b?.h ?? 220 })
      else if (n.type === 'note') annotations.push({ id: n.id, text: (n.data as any).text, x: n.position.x, y: n.position.y })
      else if (b) {
        const p: Record<string, number> = { x: b.x, y: b.y }
        if (n.type === 'group' || n.type === 'cigroup') {
          p.w = b.w
          p.h = b.h
        }
        positions[n.id] = p
      }
    }
    if (extra.place) positions[extra.place.id] = { x: extra.place.x, y: extra.place.y }
    return { positions, groups, annotations, hidden, parents: overrides, added: extra.added ?? added }
  }

  const save = () =>
    run(async () => {
      await api.put(`/api/topology/views/${kind}${qs({ site })}`, layoutBody())
      setDirty(false)
    }, 'Mise en forme enregistrée')

  const exportPng = async () => {
    // L'image montre tout le schéma, sans la mise en évidence en cours.
    setSel(null)
    await new Promise((ok) => requestAnimationFrame(() => requestAnimationFrame(ok)))
    const all = flow.getNodes()
    if (!all.length) return
    const b = flow.getNodesBounds(all)
    const w = Math.min(4000, Math.max(800, b.width + 120))
    const h = Math.min(4000, Math.max(600, b.height + 120))
    const vp = getViewportForBounds(b, w, h, 0.2, 2, '50px')
    const el = document.querySelector('.topo-canvas .react-flow__viewport') as HTMLElement | null
    if (!el) return
    const bg = getComputedStyle(document.body).getPropertyValue('--surface') || '#ffffff'
    const restore = inlineEdgeStyles(el)
    const url = await toPng(el, { backgroundColor: bg, width: w, height: h, style: { width: `${w}px`, height: `${h}px`, transform: `translate(${vp.x}px, ${vp.y}px) scale(${vp.zoom})` } }).finally(restore)
    const a = document.createElement('a')
    a.href = url
    a.download = `topologie-${kind}-${new Date().toISOString().slice(0, 10)}.png`
    a.click()
  }

  const viewCenter = () => {
    const vp = flow.getViewport()
    const el = document.querySelector('.topo-canvas') as HTMLElement | null
    const w = el?.clientWidth ?? 800
    const h = el?.clientHeight ?? 600
    return { x: (w / 2 - vp.x) / vp.zoom, y: (h / 2 - vp.y) / vp.zoom }
  }

  const addZone = () => {
    const id = `zone-${Date.now()}`
    const c = viewCenter()
    setNodes((ns) => [{ id, type: 'zone', position: { x: c.x - 180, y: c.y - 110 }, style: { width: 360, height: 220 }, data: { label: 'Nouvelle zone', editable, onLabel: (s: string) => updateLabel(id, 'label', s) } }, ...ns])
    setDirty(true)
  }
  const addNote = () => {
    const text = prompt('Texte de la note')
    if (!text) return
    const id = `note-${Date.now()}`
    const c = viewCenter()
    setNodes((ns) => [...ns, { id, type: 'note', position: c, data: { text, editable, onLabel: (s: string) => updateLabel(id, 'text', s) } }])
    setDirty(true)
  }

  /** Place un CI de la CMDB sur le schéma (enregistre la mise en forme en cours). */
  const addCI = (ci: { id: string; name: string }) =>
    run(async () => {
      if ((r.data?.nodes ?? []).some((n: any) => n.id === ci.id)) {
        toast(`${ci.name} est déjà sur le schéma`)
        return
      }
      const c = viewCenter()
      const next = [...added, ci.id]
      await api.put(`/api/topology/views/${kind}${qs({ site })}`, layoutBody({ added: next, place: { id: ci.id, x: c.x - NODE_W / 2, y: c.y - NODE_H / 2 } }))
      setAdded(next)
      setDirty(false)
      setAdding(false)
      r.reload()
    }, `${ci.name} ajouté au schéma`)

  const removeAdded = (id: string) =>
    run(async () => {
      const next = added.filter((x) => x !== id)
      await api.put(`/api/topology/views/${kind}${qs({ site })}`, layoutBody({ added: next }))
      setAdded(next)
      setDirty(false)
      setSel(null)
      r.reload()
    }, 'Retiré du schéma')

  const isGroup = (id: string) => nodes.some((n) => n.id === id && n.type === 'cigroup')

  const toggleContainer = (n: any, group: boolean) =>
    run(async () => {
      await api.put(`/api/topology/containers/${n.id}`, { enabled: !group })
      setSel(null)
      r.reload()
    }, group ? `${n.label} n’est plus affiché comme un groupe` : `${n.label} est affiché comme un groupe`)

  const toggleHidden = (id: string) => {
    const next = hidden.includes(id) ? hidden.filter((x) => x !== id) : [...hidden, id]
    setSel(null)
    if (r.data) build(r.data, { keep: true, hidden: next })
    setDirty(true)
  }

  /** Après un glisser : le nœud rejoint le groupe (zone, sous-réseau, CI-groupe) sous son centre. */
  const onDragStop = (_: unknown, _node: Node, dragged: Node[]) => {
    setDirty(true)
    if (!editable || !r.data) return
    const all = flow.getNodes()
    const parentMap: Record<string, string | undefined> = {}
    for (const n of all) parentMap[n.id] = n.parentId
    const boxes = all.filter((n) => GROUP_TYPES.has(n.type ?? '')).map((n) => absBox(n.id)).filter(Boolean) as Box[]
    const next = { ...overrides }
    let changed = false
    let ask: { host: any; guest: any } | null = null
    for (const d of dragged) {
      if (d.type === 'zone' || d.type === 'note') continue
      const b = absBox(d.id)
      if (!b) continue
      const exclude = descendants(d.id, parentMap)
      exclude.add(d.id)
      const target = pickContainer({ x: b.x + b.w / 2, y: b.y + b.h / 2 }, boxes, exclude)
      if ((target ?? '') === (d.parentId ?? '')) continue
      const host = (r.data.nodes as any[]).find((n) => n.id === target)
      const guest = (r.data.nodes as any[]).find((n) => n.id === d.id)
      // Sortir d'une zone n'est pas sortir de son hôte quand celui-ci n'est pas encadré :
      // l'invité le rejoindra à la prochaine disposition automatique.
      if (!target && !boxes.some((x) => x.id === guest?.parent)) delete next[d.id]
      else next[d.id] = target ?? ''
      changed = true
      if (host && isGroup(host.id) && guest?.kind === 'ci' && guest.parent !== host.id && canRelate) ask = { host, guest }
    }
    if (!changed) return
    build(r.data, { keep: true, overrides: next })
    if (ask) setHostAsk(ask)
  }

  /** Suppression au clavier : seules les zones et les notes s'effacent ; le contenu d'une zone reste. */
  const onBeforeDelete = async ({ nodes: del }: { nodes: Node[]; edges: Edge[] }) => {
    const ids = new Set(del.filter((n) => n.type === 'zone' || n.type === 'note').map((n) => n.id))
    if (ids.size && r.data) {
      const next = { ...overrides }
      for (const n of flow.getNodes()) if (n.parentId && ids.has(n.parentId)) next[n.id] = ''
      setNodes((ns) => ns.filter((n) => !ids.has(n.id)))
      window.setTimeout(() => build(r.data, { keep: true, overrides: next }), 0)
      setDirty(true)
    }
    return false
  }

  const onNodeClick = (_: unknown, n: Node) => {
    if (n.type !== 'ci' && n.type !== 'cigroup') return
    const data = (n.data as any).n
    if (linkMode) {
      if (data.kind !== 'ci') return
      if (!linkFrom) setLinkFrom(n.id)
      else if (linkFrom !== n.id) {
        setConnect({ source: linkFrom, target: n.id })
        setLinkFrom(null)
      }
      return
    }
    setSel({ node: data })
  }

  // Tracés, calques et mise en évidence : dérivés de l'affichage, jamais enregistrés.
  const shown = useMemo(() => edges.filter((e) => e.data && layers[e.data.layer]), [edges, layers])
  const routes = useMemo(() => {
    const boxes: Record<string, Rect> = {}
    const byId = new Map(nodes.map((n) => [n.id, n]))
    const boxOf = (n: Node): Rect => {
      if (boxes[n.id]) return boxes[n.id]
      const p = n.parentId ? byId.get(n.parentId) : undefined
      const o = p ? boxOf(p) : { x: 0, y: 0 }
      const w = n.measured?.width ?? n.width ?? Number(n.style?.width ?? NODE_W)
      const h = n.measured?.height ?? n.height ?? Number(n.style?.height ?? NODE_H)
      return (boxes[n.id] = { x: o.x + n.position.x, y: o.y + n.position.y, w, h })
    }
    nodes.forEach(boxOf)
    return routeEdges(shown.map((e) => ({ id: e.id, top: e.source, bottom: e.target })), boxes)
  }, [nodes, shown])
  const focusId: string | null = sel?.node?.id ?? null
  const edgeId = sel?.edge?.id ?? null
  const highlight = useMemo((): Highlight => {
    if (!focusId) return { focus: null, edge: edgeId }
    const groups = new Set(nodes.filter((n) => n.type === 'cigroup').map((n) => n.id))
    const framedIn = nodes.filter((n) => n.parentId && groups.has(n.parentId)).map((n): GraphEdge => ({ id: `in:${n.id}`, source: n.parentId!, target: n.id, kind: 'hosts' }))
    return { focus: focusSet(focusId, [...shown.map((e) => e.data!.e), ...framedIn]), edge: edgeId }
  }, [focusId, edgeId, nodes, shown])

  const toVerify = edges.filter((e) => e.data?.e.verify && !e.data.e.hidden)
  /** Passe d'un lien à vérifier au suivant. */
  const nextVerify = () => {
    if (!toVerify.length) return
    verifyAt.current = (verifyAt.current + 1) % toVerify.length
    const e = toVerify[verifyAt.current]
    setLayer('network', true)
    setLinkMode(false)
    setLinkFrom(null)
    setSel({ edge: e.data!.e })
    flow.fitView({ nodes: [{ id: e.source }, { id: e.target }], padding: '25%', maxZoom: 1.1 })
  }

  /** Un lien qui vient d'être créé doit se voir. */
  const linked = () => {
    setLayer('network', true)
    r.reload()
  }

  const nameOf = (id: string) => (r.data?.nodes ?? []).find((n: any) => n.id === id)?.label ?? id

  if (r.loading && !r.data) return <Loading label="Calcul de la topologie…" />
  if (r.error) return <ErrorBox error={r.error} onRetry={r.reload} />
  const empty = (r.data?.nodes ?? []).length === 0

  return (
    <div className="topo-wrap">
      <div className="toolbar topo-toolbar">
        <Check label="État" checked={ov.status} onChange={(x) => setOv({ ...ov, status: x })} />
        <Check label="Alertes" checked={ov.alerts} onChange={(x) => setOv({ ...ov, alerts: x })} />
        <Check label="Incidents" checked={ov.incidents} onChange={(x) => setOv({ ...ov, incidents: x })} />
        <Check label="Mises à jour" checked={ov.patches} onChange={(x) => setOv({ ...ov, patches: x })} />
        <Check label="Éléments masqués" checked={showHidden} onChange={setShowHidden} />
        <span className="spacer" />
        {kind === 'logical' && r.data?.vlans?.length > 0 && <span className="muted small">{r.data.vlans.length} VLAN</span>}
        <Button icon="refresh" busy={busyLayout} onClick={relayout}>
          Disposition automatique
        </Button>
        <Button icon="download" onClick={() => exportPng()}>
          PNG
        </Button>
        {editable && (
          <>
            {kind !== 'logical' && (
              <Button icon="plus" onClick={() => setAdding(true)}>
                CI
              </Button>
            )}
            {linkable && (
              <Button
                icon="link"
                variant={linkMode ? 'primary' : 'default'}
                aria-pressed={linkMode}
                onClick={() => {
                  setLinkMode(!linkMode)
                  setLinkFrom(null)
                  setSel(null)
                }}
              >
                Relier
              </Button>
            )}
            <Button onClick={addZone}>Zone</Button>
            <Button onClick={addNote}>Note</Button>
            <Button variant="primary" icon="check" busy={busy} disabled={!dirty} onClick={save}>
              Enregistrer
            </Button>
          </>
        )}
      </div>
      {linkMode && (
        <Notice tone="info">
          {linkFrom ? (
            <span>
              Origine : <strong>{nameOf(linkFrom)}</strong>. Cliquez sur l’équipement à relier, ou{' '}
              <button type="button" className="link-btn" onClick={() => setLinkFrom(null)}>
                changez d’origine
              </button>
              .
            </span>
          ) : kind === 'physical' ? (
            'Cliquez sur le premier équipement, puis sur le second : le lien réseau est créé, vous en vérifiez le sens (ports facultatifs).'
          ) : (
            'Cliquez sur le premier CI, puis sur le second : une relation de la CMDB est créée (dépend de, héberge…).'
          )}
        </Notice>
      )}
      {!empty && <Legend layers={layers} onToggle={setLayer} verify={toVerify.length} onVerify={nextVerify} />}
      {empty ? (
        <Notice>
          {kind === 'physical'
            ? 'Aucun lien connu. Reliez vos CI dans la CMDB (« branché sur », « héberge », « situé dans »), déclarez des équipements SNMP dans l’onglet « Équipements » puis lancez une collecte, ou ajoutez des CI au schéma (bouton « CI ») et reliez-les.'
            : kind === 'logical'
              ? 'Aucun sous-réseau connu : l’inventaire des machines alimente cette vue.'
              : 'Aucun service métier : créez des CI « Service métier » ou « Application », reliez vos CI par « dépend de » ou « installé sur », ou ajoutez des CI au schéma.'}
        </Notice>
      ) : (
        <div className={`topo-canvas ${linkMode ? 'topo-linking' : ''}`}>
          <RoutesCtx.Provider value={routes}>
          <HighlightCtx.Provider value={highlight}>
          <ReactFlow
            nodes={nodes}
            edges={shown}
            nodeTypes={nodeTypes}
            edgeTypes={edgeTypes}
            onNodesChange={onNodesChange}
            onEdgesChange={onEdgesChange}
            onNodeDragStop={onDragStop}
            onBeforeDelete={onBeforeDelete}
            deleteKeyCode={editable ? ['Delete', 'Backspace'] : null}
            onNodeClick={onNodeClick}
            onEdgeClick={(_, e) => !linkMode && setSel({ edge: e.data?.e })}
            onPaneClick={() => {
              setSel(null)
              setLinkFrom(null)
            }}
            onConnect={(c) => linkable && c.source && c.target && c.source !== c.target && setConnect({ source: c.source, target: c.target })}
            connectionMode={ConnectionMode.Loose}
            nodesConnectable={linkable}
            nodesDraggable={editable}
            elevateEdgesOnSelect={false}
            minZoom={0.05}
            maxZoom={2.5}
            fitView
            fitViewOptions={FIT}
            proOptions={{ hideAttribution: true }}
          >
            <Background gap={24} />
            <Controls showInteractive={false} />
            <MiniMap pannable zoomable nodeColor={(n) => (GROUP_TYPES.has(n.type ?? '') ? 'transparent' : (n.data as any)?.n?.online === false ? '#EF4444' : '#10B981')} />
          </ReactFlow>
          </HighlightCtx.Provider>
          </RoutesCtx.Provider>
          {sel && (
            <aside className="topo-side">
              <IconButton icon="close" label="Fermer" onClick={() => setSel(null)} />
              {sel.node && (
                <NodeInfo
                  n={sel.node}
                  kind={kind}
                  group={isGroup(sel.node.id)}
                  hidden={hidden.includes(sel.node.id)}
                  editable={editable}
                  linkable={linkable}
                  onToggleHidden={() => toggleHidden(sel.node.id)}
                  onToggleContainer={() => toggleContainer(sel.node, isGroup(sel.node.id))}
                  onRemove={() => removeAdded(sel.node.id)}
                  onLinkFrom={() => {
                    setLinkMode(true)
                    setLinkFrom(sel.node.id)
                    setSel(null)
                  }}
                />
              )}
              {sel.edge && (
                <EdgeInfo
                  e={sel.edge}
                  nameOf={nameOf}
                  editable={editable}
                  onChange={() => {
                    setSel(null)
                    r.reload()
                  }}
                />
              )}
            </aside>
          )}
        </div>
      )}
      <p className="muted small">
        {r.data?.layout?.updated_at && <>Mise en forme enregistrée {ago(r.data.layout.updated_at)} par {r.data.layout.updated_by}. </>}
        {editable && 'Glissez un élément dans une zone, un sous-réseau ou un CI-groupe pour l’y ranger, hors de toute boîte pour l’en sortir. « Relier » trace un lien en deux clics. Double-cliquez une zone ou une note pour la renommer.'}
      </p>
      {connect &&
        (kind === 'physical' ? (
          <ManualLink c={connect} names={[nameOf(connect.source), nameOf(connect.target)]} onClose={() => setConnect(null)} onDone={linked} />
        ) : (
          <RelationLink c={connect} names={[nameOf(connect.source), nameOf(connect.target)]} onClose={() => setConnect(null)} onDone={r.reload} />
        ))}
      {adding && <AddCI onClose={() => setAdding(false)} onPick={addCI} busy={busy} />}
      {hostAsk && <HostAsk host={hostAsk.host} guest={hostAsk.guest} onClose={() => setHostAsk(null)} onDone={r.reload} />}
    </div>
  )
}

function NodeInfo({ n, kind, group, hidden, editable, linkable, onToggleHidden, onToggleContainer, onRemove, onLinkFrom }: {
  n: any
  kind: ViewKind
  /** Affiché comme un cadre sur le schéma. */
  group: boolean
  hidden: boolean
  editable: boolean
  linkable: boolean
  onToggleHidden: () => void
  onToggleContainer: () => void
  onRemove: () => void
  onLinkFrom: () => void
}) {
  return (
    <div className="stack">
      <h3>{n.label}</h3>
      <div className="row">
        {n.status && <CIStatus s={n.status} />}
        {n.criticality && <Crit c={n.criticality} />}
        {n.online != null && <Badge tone={n.online ? 'ok' : 'muted'}>{n.online ? 'en ligne' : 'hors ligne'}</Badge>}
        {group && <Badge tone="info">groupe</Badge>}
      </div>
      <KV
        items={[
          ['Classe', n.class_label ?? (n.kind === 'subnet' ? 'Sous-réseau' : n.kind === 'gateway' ? 'Passerelle' : '—')],
          ['Adresse IP', n.ip && <span className="mono">{n.ip}</span>],
          ['Emplacement', n.location || null],
          ['Alertes actives', n.alerts || '0'],
          ['Incidents ouverts', n.incidents || '0'],
          ['Mises à jour manquantes', n.patches || '0'],
          ['Collecte SNMP', n.poll_error ? <span style={{ color: 'var(--bad)' }}>{n.poll_error}</span> : n.collected ? 'OK' : null],
        ]}
      />
      <div className="row">
        {n.kind === 'ci' && (
          <Link className="link" to={`/cmdb/ci/${n.id}`}>
            Fiche CI
          </Link>
        )}
        {n.machine_id && (
          <Link className="link" to={`/machines/${n.machine_id}`}>
            Machine
          </Link>
        )}
      </div>
      {editable && (
        <div className="stack" style={{ gap: 6 }}>
          {linkable && n.kind === 'ci' && (
            <Button icon="link" onClick={onLinkFrom}>
              {kind === 'physical' ? 'Relier à un équipement' : 'Relier à un CI'}
            </Button>
          )}
          {n.kind === 'ci' && (
            <Button onClick={onToggleContainer}>{group ? 'Ne plus afficher comme un groupe' : 'Afficher comme un groupe'}</Button>
          )}
          {n.kind === 'ci' && !group && <p className="muted small">Un CI-groupe contient les CI qu’il héberge (relation « héberge »), par exemple un hôte Proxmox et ses VM / LXC.</p>}
          {n.added && (
            <Button variant="ghost" onClick={onRemove}>
              Retirer du schéma
            </Button>
          )}
          <Button variant="ghost" onClick={onToggleHidden}>
            {hidden ? 'Afficher dans cette vue' : 'Masquer de cette vue'}
          </Button>
        </div>
      )}
    </div>
  )
}

function AddCI({ onClose, onPick, busy }: { onClose: () => void; onPick: (c: { id: string; name: string }) => void; busy: boolean }) {
  const [ci, setCi] = useState<{ id: string; name: string } | null>(null)
  return (
    <Modal
      title="Ajouter un CI au schéma"
      size="sm"
      onClose={onClose}
      footer={
        <Button variant="primary" busy={busy} disabled={!ci} onClick={() => ci && onPick(ci)}>
          Ajouter
        </Button>
      }
    >
      <div className="stack">
        <Field label="CI de la CMDB" hint="Machine du parc, équipement réseau, service… Placez-le puis reliez-le.">
          <CIPicker value={ci} onChange={(c) => setCi(c)} />
        </Field>
      </div>
    </Modal>
  )
}

function HostAsk({ host, guest, onClose, onDone }: { host: any; guest: any; onClose: () => void; onDone: () => void }) {
  const { run, busy } = useAction()
  return (
    <Modal
      title="Enregistrer l’hébergement ?"
      size="sm"
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Seulement sur ce schéma</Button>
          <Button
            variant="primary"
            busy={busy}
            onClick={() =>
              run(() => api.post('/api/cmdb/relations', { type: 'hosts', source_id: host.id, target_id: guest.id }), 'Relation « héberge » enregistrée').then(() => {
                onDone()
                onClose()
              })
            }
          >
            Enregistrer dans la CMDB
          </Button>
        </>
      }
    >
      <p>
        Enregistrer dans la CMDB que <strong>{host.label}</strong> héberge <strong>{guest.label}</strong> ? La relation place {guest.label} dans {host.label} sur toutes les vues.
        Pensez à enregistrer la mise en forme.
      </p>
    </Modal>
  )
}

export function TopoMap({ kind, site }: { kind: ViewKind; site: string }) {
  const key = useMemo(() => `${kind}-${site}`, [kind, site])
  return (
    <ReactFlowProvider key={key}>
      <Editor kind={kind} site={site} />
    </ReactFlowProvider>
  )
}
