// Vue en graphe d'un workflow : statuts en boîtes, transitions en flèches.
import { useEffect, useMemo, useState } from 'react'
import { Background, BaseEdge, ConnectionMode, Controls, EdgeLabelRenderer, Handle, MarkerType, Position, ReactFlow, ReactFlowProvider, useNodesState, useReactFlow, type Edge, type EdgeProps, type Node, type NodeProps } from '@xyflow/react'
import '@xyflow/react/dist/style.css'
import { cssColor } from '@/components/itsm'
import { Button, Check } from '@/components/ui'
import { autoLayout } from '@/features/topology/layout'
import { categoryLabel, categoryTone, type Count, type Status, type Workflow } from './model'
import { edges as edgesOf, entries } from './graph'

export type Selection = { status?: string; transition?: string } | null

type Data = { s: Status; entry: string; open: number; on: boolean }

function StatusNode({ data }: NodeProps<Node<Data>>) {
  const { s, entry, open, on } = data
  return (
    <div className={`wf-node wf-${s.category} ${on ? 'topo-selected' : ''}`} style={{ ['--cat' as any]: cssColor(s.color || categoryTone[s.category]) }}>
      <Handle id="l" type="source" position={Position.Left} />
      <Handle id="r" type="source" position={Position.Right} />
      <Handle id="t" type="source" position={Position.Top} />
      <Handle id="b" type="source" position={Position.Bottom} />
      <span className="wf-name" title={s.label}>
        {s.label || s.key}
      </span>
      <span className="wf-sub">
        {categoryLabel[s.category] ?? 'Sans catégorie'}
        {s.initial && ' · départ'}
        {s.final && ' · fin'}
        {s.approval && ' · approbation'}
        {!!s.pause?.length && ' · SLA en pause'}
      </span>
      {entry && (
        <span className="wf-entry" title={`Depuis tout statut : ${entry}`}>
          ⇥ {entry}
        </span>
      )}
      {open > 0 && (
        <span className="wf-count" title={`${open} ticket(s) ouvert(s) dans ce statut`}>
          {open}
        </span>
      )}
    </div>
  )
}

const nodeTypes = { status: StatusNode }

/** Arcs distincts pour les allers, les retours et les statuts d'une même colonne : deux flèches ne se confondent jamais. */
function WfEdge({ sourceX: ax, sourceY: ay, targetX: bx, targetY: by, label, style, markerEnd, data }: EdgeProps) {
  const { shape, pick, on } = data as { shape: string; pick: () => void; on: boolean }
  const dx = Math.abs(bx - ax)
  const dy = Math.abs(by - ay)
  const reach = 46 + dx * 0.16
  const [c1x, c1y, c2x, c2y] =
    shape === 'over' ? [ax, Math.min(ay, by) - reach, bx, Math.min(ay, by) - reach]
    : shape === 'under' ? [ax, Math.max(ay, by) + reach, bx, Math.max(ay, by) + reach]
    : shape === 'right' ? [ax + 40 + dy * 0.25, ay, bx + 40 + dy * 0.25, by]
    : shape === 'left' ? [ax - 40 - dy * 0.25, ay, bx - 40 - dy * 0.25, by]
    : [ax + dx / 2, ay, bx - dx / 2, by]
  return (
    <>
      <BaseEdge path={`M${ax},${ay} C${c1x},${c1y} ${c2x},${c2y} ${bx},${by}`} style={style} markerEnd={markerEnd} interactionWidth={18} />
      {label && (
        <EdgeLabelRenderer>
          <button type="button" tabIndex={-1} className={`wf-label nodrag nopan ${on ? 'on' : ''}`} style={{ transform: `translate(-50%,-50%) translate(${(ax + 3 * c1x + 3 * c2x + bx) / 8}px,${(ay + 3 * c1y + 3 * c2y + by) / 8}px)` }} onClick={pick}>
            {label}
          </button>
        </EdgeLabelRenderer>
      )}
    </>
  )
}
const edgeTypes = { wf: WfEdge }
const styles: Record<string, React.CSSProperties> = {
  button: { stroke: 'var(--muted)', strokeWidth: 1.6 },
  menu: { stroke: 'var(--line-strong)', strokeWidth: 1.2 },
  auto: { stroke: 'var(--info)', strokeWidth: 1.6, strokeDasharray: '6 4' },
  outcome: { stroke: 'var(--warn)', strokeWidth: 1.6, strokeDasharray: '2 4' },
}

interface Props {
  w: Workflow
  usage: (status: string) => Count | undefined
  sel: Selection
  onSelect: (s: Selection) => void
  onConnect: (from: string, to: string) => void
  onLayout: (l: Record<string, { x: number; y: number }>) => void
  editable: boolean
}

function Canvas({ w, usage, sel, onSelect, onConnect, onLayout, editable }: Props) {
  const flow = useReactFlow()
  const [menu, setMenu] = useState(false)
  // Positions calculées pour les statuts jamais placés à la main.
  const [auto, setAuto] = useState<Record<string, { x: number; y: number }>>({})
  const [nodes, setNodes, onNodesChange] = useNodesState<Node<Data>>([])
  const entry = useMemo(() => entries(menu ? w : { ...w, transitions: w.transitions.filter((t) => !t.menu) }), [w, menu])
  const list = useMemo(() => edgesOf(w, menu), [w, menu])
  const shape = `${w.statuses.map((s) => s.key).join()}`
  const missing = w.statuses.some((s) => !w.layout?.[s.key] && !auto[s.key])

  const compute = async () => {
    const r = await autoLayout(w.statuses.map((s) => ({ id: s.key })), edgesOf(w).map((e) => ({ source: e.source, target: e.target })), 'RIGHT', { layers: 140, nodes: 80 })
    return Object.fromEntries(w.statuses.map((s) => [s.key, { x: Math.round(r[s.key]?.x ?? 0), y: Math.round(r[s.key]?.y ?? 0) }]))
  }
  useEffect(() => {
    if (!missing) return
    let live = true
    compute().then((p) => {
      if (!live) return
      setAuto(p)
      window.setTimeout(() => flow.fitView({ padding: 0.12, maxZoom: 1.1 }), 60)
    })
    return () => {
      live = false
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [shape, missing])

  useEffect(() => {
    setNodes(
      w.statuses.map((s) => ({
        id: s.key,
        type: 'status',
        position: w.layout?.[s.key] ?? auto[s.key] ?? { x: 0, y: 0 },
        draggable: editable,
        connectable: editable,
        data: { s, entry: (entry[s.key] ?? []).map((t) => t.label).join(' / '), open: usage(s.key)?.open ?? 0, on: sel?.status === s.key },
      })),
    )
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [w, auto, sel, editable, entry])

  const pick = (source: string, keys: string[]) => {
    // Plusieurs transitions sur la même flèche : un nouveau clic passe à la suivante.
    if (keys.length) onSelect({ transition: keys[(keys.indexOf(sel?.transition ?? '') + 1) % keys.length] })
    else onSelect({ status: source })
  }
  const at = (k: string) => nodes.find((n) => n.id === k)?.position ?? { x: 0, y: 0 }
  const es: Edge[] = list.map((e) => {
    const a = at(e.source)
    const b = at(e.target)
    const column = Math.abs(b.x - a.x) <= 60
    const shape = column ? (b.y > a.y ? 'right' : 'left') : b.x < a.x ? 'under' : b.x - a.x > 420 ? 'over' : 'next'
    const on = !!sel?.transition && e.keys.includes(sel.transition)
    const [sh, th] = { right: ['r', 'r'], left: ['l', 'l'], under: ['b', 'b'], over: ['t', 't'], next: ['r', 'l'] }[shape]
    return {
      id: e.id,
      source: e.source,
      target: e.target,
      sourceHandle: sh,
      targetHandle: th,
      type: 'wf',
      label: e.label,
      style: { ...styles[e.kind], ...(on ? { stroke: 'var(--accent)', strokeWidth: 2.6 } : {}) },
      markerEnd: { type: MarkerType.ArrowClosed, color: on ? 'var(--accent)' : (styles[e.kind].stroke as string) },
      data: { shape, on, pick: () => pick(e.source, e.keys) },
      zIndex: on ? 5 : 0,
    }
  })

  return (
    <>
      <div className="row wf-toolbar">
        {editable && (
          <Button
            onClick={() =>
              compute().then((p) => {
                onLayout(p)
                window.setTimeout(() => flow.fitView({ padding: 0.12, maxZoom: 1.1 }), 60)
              })
            }
          >
            Réorganiser
          </Button>
        )}
        <Check label="Montrer aussi le menu « Autre statut »" checked={menu} onChange={setMenu} />
        <span className="muted small wf-legend">
          <i style={{ borderColor: 'var(--muted)' }} /> bouton <i className="dash" style={{ borderColor: 'var(--info)' }} /> automatique <i className="dot" style={{ borderColor: 'var(--warn)' }} /> issue d’approbation · ⇥ depuis tout statut
        </span>
      </div>
      <div className="topo-canvas wf-canvas">
        <ReactFlow
          nodes={nodes}
          edges={es}
          nodeTypes={nodeTypes}
          edgeTypes={edgeTypes}
          connectionMode={ConnectionMode.Loose}
          onNodesChange={onNodesChange}
          onNodeDragStop={() => onLayout(Object.fromEntries(flow.getNodes().map((n) => [n.id, { x: Math.round(n.position.x), y: Math.round(n.position.y) }])))}
          onNodeClick={(_, n) => onSelect({ status: n.id })}
          onEdgeClick={(_, e) => (e.data as any).pick()}
          onPaneClick={() => onSelect(null)}
          onConnect={(c) => c.source && c.target && c.source !== c.target && onConnect(c.source, c.target)}
          deleteKeyCode={null}
          zoomOnScroll={false}
          preventScrolling={false}
          zoomActivationKeyCode="Control"
          fitView
          fitViewOptions={{ padding: 0.12, maxZoom: 1.1 }}
          minZoom={0.2}
          proOptions={{ hideAttribution: true }}
        >
          <Background gap={20} />
          <Controls showInteractive={false} />
        </ReactFlow>
      </div>
      {editable && <p className="muted small">Cliquez un statut ou une flèche pour le régler. Tirez une flèche d’un bord de statut à un autre pour créer une transition. Ctrl + molette pour zoomer.</p>}
    </>
  )
}

export function WorkflowGraph(p: Props) {
  return (
    <ReactFlowProvider>
      <Canvas {...p} />
    </ReactFlowProvider>
  )
}
