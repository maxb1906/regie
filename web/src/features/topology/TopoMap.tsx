import { useCallback, useEffect, useMemo, useState } from 'react'
import { Link } from 'react-router-dom'
import {
  Background,
  ConnectionMode,
  Controls,
  Handle,
  MarkerType,
  MiniMap,
  NodeResizer,
  Position,
  ReactFlow,
  ReactFlowProvider,
  getNodesBounds,
  getViewportForBounds,
  useEdgesState,
  useNodesState,
  useReactFlow,
  type Connection,
  type Edge,
  type Node,
  type NodeProps,
} from '@xyflow/react'
import '@xyflow/react/dist/style.css'
import { toPng } from 'html-to-image'
import { api, qs } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { ago } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { Badge, Button, Check, ErrorBox, Field, IconButton, Input, KV, Loading, Modal, Notice, useAction } from '@/components/ui'
import { CIStatus, Crit } from '@/components/itsm'
import { autoLayout, NODE_H, NODE_W } from './layout'

export type ViewKind = 'physical' | 'logical' | 'services'

interface Overlays {
  status: boolean
  alerts: boolean
  incidents: boolean
  patches: boolean
}

const deviceGlyph: Record<string, string> = {
  switch: '⇄',
  routeur: '⤨',
  'pare-feu': '▦',
  'borne Wi-Fi': '◉',
  'box opérateur': '⌂',
  'lien WAN': '☁',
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

function CINode({ data, selected }: NodeProps<Node<{ n: any; ov: Overlays }>>) {
  const n = data.n
  const ov = data.ov
  const state = n.online === false ? 'off' : n.poll_error ? 'warn' : n.online === true || n.collected ? 'on' : 'unknown'
  return (
    <div className={`topo-node topo-${n.kind} ${ov.status ? `topo-state-${state}` : ''} ${selected ? 'topo-selected' : ''} crit-${n.criticality ?? ''}`}>
      <Handle type="target" position={Position.Top} />
      <Handle type="source" position={Position.Bottom} />
      <span className="topo-glyph" aria-hidden>
        {glyph(n)}
      </span>
      <span className="topo-text">
        <span className="topo-label" title={n.label}>
          {n.label}
        </span>
        <span className="topo-sub">{n.ip || n.class_label || (n.kind === 'gateway' ? 'passerelle' : '')}</span>
      </span>
      <span className="topo-badges">
        {ov.alerts && n.alerts > 0 && <span className="topo-badge topo-badge-bad" title={`${n.alerts} alerte(s) active(s)`}>{n.alerts}</span>}
        {ov.incidents && n.incidents > 0 && <span className="topo-badge topo-badge-warn" title={`${n.incidents} incident(s) ouvert(s)`}>{n.incidents}</span>}
        {ov.patches && n.patches > 0 && <span className="topo-badge topo-badge-info" title={`${n.patches} mise(s) à jour approuvée(s) manquante(s)`}>{n.patches}</span>}
      </span>
    </div>
  )
}

function GroupNode({ data }: NodeProps<Node<{ n: any }>>) {
  return (
    <div className="topo-group">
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
      <span className="topo-group-label" onDoubleClick={() => { if (!data.editable) return; const s = prompt('Nom de la zone', data.label); if (s !== null) data.onLabel(s) }}>
        {data.label}
      </span>
    </div>
  )
}

function NoteNode({ data }: NodeProps<Node<{ text: string; editable: boolean; onLabel: (s: string) => void }>>) {
  return (
    <div className="topo-note" onDoubleClick={() => { if (!data.editable) return; const s = prompt('Note', data.text); if (s !== null) data.onLabel(s) }}>
      {data.text}
    </div>
  )
}

const nodeTypes = { ci: CINode, group: GroupNode, zone: ZoneNode, note: NoteNode }

const edgeStyle: Record<string, React.CSSProperties> = {
  lldp: { stroke: 'var(--scene)', strokeWidth: 2 },
  cdp: { stroke: 'var(--scene)', strokeWidth: 2 },
  fdb: { stroke: 'var(--muted)', strokeWidth: 1.2 },
  manual: { stroke: 'var(--info)', strokeWidth: 2 },
  gateway: { stroke: 'var(--projecteur)', strokeWidth: 1.5, strokeDasharray: '4 3' },
  depends_on: { stroke: 'var(--info)', strokeWidth: 1.5 },
  hosts: { stroke: 'var(--scene)', strokeWidth: 1.5 },
}

function Editor({ kind, site }: { kind: ViewKind; site: string }) {
  const { can } = useAuth()
  const editable = can('topology.edit')
  const r = useApi<any>(`/api/topology/views/${kind}${qs({ site })}`)
  const [nodes, setNodes, onNodesChange] = useNodesState<Node>([])
  const [edges, setEdges, onEdgesChange] = useEdgesState<Edge>([])
  const [ov, setOv] = useState<Overlays>({ status: true, alerts: true, incidents: true, patches: false })
  const [showHidden, setShowHidden] = useState(false)
  const [hidden, setHidden] = useState<string[]>([])
  const [dirty, setDirty] = useState(false)
  const [sel, setSel] = useState<{ node?: any; edge?: any } | null>(null)
  const [connect, setConnect] = useState<Connection | null>(null)
  const [busyLayout, setBusyLayout] = useState(false)
  const { run, busy } = useAction()
  const flow = useReactFlow()

  const updateLabel = useCallback(
    (id: string, field: 'label' | 'text', value: string) => {
      setNodes((ns) => ns.map((n) => (n.id === id ? { ...n, data: { ...n.data, [field]: value } } : n)))
      setDirty(true)
    },
    [setNodes],
  )

  const build = useCallback(
    async (data: any, relayout: boolean) => {
      const hiddenSet = new Set<string>(data.layout.hidden ?? [])
      const visible = (data.nodes as any[]).filter((n) => showHidden || !hiddenSet.has(n.id))
      const groupIds = new Set(visible.filter((n) => n.kind === 'subnet').map((n) => n.id))
      const vis = new Set(visible.map((n) => n.id))
      const rawEdges = (data.edges as any[]).filter((e) => vis.has(e.source) && vis.has(e.target) && (showHidden || !e.hidden))
      const pos = relayout ? {} : (data.layout.positions ?? {})
      const need = visible.some((n) => !pos[n.id])
      const auto = need ? await autoLayout(visible.map((n) => ({ id: n.id, parent: n.parent && groupIds.has(n.parent) ? n.parent : undefined, group: groupIds.has(n.id) })), rawEdges) : {}
      const ns: Node[] = []
      for (const n of visible) {
        const p = pos[n.id] ?? auto[n.id] ?? { x: 0, y: 0 }
        const isGroup = groupIds.has(n.id)
        const node: Node = {
          id: n.id,
          type: isGroup ? 'group' : 'ci',
          position: { x: p.x, y: p.y },
          data: { n, ov },
          draggable: editable,
          connectable: editable && kind === 'physical' && n.kind === 'ci',
        }
        if (isGroup) {
          node.style = { width: p.w ?? auto[n.id]?.w ?? 400, height: p.h ?? auto[n.id]?.h ?? 200 }
          node.zIndex = -1
        } else {
          node.style = { width: NODE_W, height: NODE_H }
        }
        if (n.parent && groupIds.has(n.parent)) {
          node.parentId = n.parent
          node.extent = 'parent'
        }
        ns.push(node)
      }
      // Les parents doivent précéder leurs enfants.
      ns.sort((a, b) => (a.type === 'group' ? -1 : 0) - (b.type === 'group' ? -1 : 0))
      for (const z of (data.layout.groups as any[]) ?? []) {
        ns.unshift({ id: z.id, type: 'zone', position: { x: z.x, y: z.y }, style: { width: z.w, height: z.h }, zIndex: -2, draggable: editable, data: { label: z.label, editable, onLabel: (s: string) => updateLabel(z.id, 'label', s) } })
      }
      for (const a of (data.layout.annotations as any[]) ?? []) {
        ns.push({ id: a.id, type: 'note', position: { x: a.x, y: a.y }, draggable: editable, data: { text: a.text, editable, onLabel: (s: string) => updateLabel(a.id, 'text', s) } })
      }
      const es: Edge[] = rawEdges.map((e) => ({
        id: e.id,
        source: e.source,
        target: e.target,
        label: e.source_port || e.target_port ? `${e.source_port || '?'} ↔ ${e.target_port || '?'}` : e.label,
        style: { ...(edgeStyle[e.manual ? 'manual' : e.kind] ?? { stroke: 'var(--muted)' }), ...(e.conflict ? { stroke: 'var(--alarme)', strokeDasharray: '6 4' } : {}), ...(e.hidden ? { opacity: 0.35 } : {}) },
        labelStyle: { fontSize: 10, fill: 'var(--muted)' },
        labelBgStyle: { fill: 'var(--surface)' },
        markerEnd: kind === 'services' ? { type: MarkerType.ArrowClosed } : undefined,
        data: { e },
      }))
      setHidden(data.layout.hidden ?? [])
      setNodes(ns)
      setEdges(es)
      setDirty(relayout)
      window.setTimeout(() => flow.fitView({ padding: 0.15, maxZoom: 1.1 }), 50)
    },
    [showHidden, editable, kind, setNodes, setEdges, flow, updateLabel],
  )

  useEffect(() => {
    if (r.data) build(r.data, false)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [r.data, showHidden])

  useEffect(() => {
    setNodes((ns) => ns.map((n) => (n.type === 'ci' ? { ...n, data: { ...n.data, ov } } : n)))
  }, [ov, setNodes])

  const relayout = async () => {
    if (!r.data) return
    setBusyLayout(true)
    try {
      await build(r.data, true)
    } finally {
      setBusyLayout(false)
    }
  }

  const save = () =>
    run(async () => {
      const positions: Record<string, Record<string, number>> = {}
      const groups: any[] = []
      const annotations: any[] = []
      for (const n of flow.getNodes()) {
        if (n.type === 'zone') groups.push({ id: n.id, label: (n.data as any).label, x: n.position.x, y: n.position.y, w: n.measured?.width ?? Number(n.style?.width ?? 300), h: n.measured?.height ?? Number(n.style?.height ?? 200) })
        else if (n.type === 'note') annotations.push({ id: n.id, text: (n.data as any).text, x: n.position.x, y: n.position.y })
        else {
          const p: Record<string, number> = { x: n.position.x, y: n.position.y }
          if (n.type === 'group') {
            p.w = n.measured?.width ?? Number(n.style?.width ?? 400)
            p.h = n.measured?.height ?? Number(n.style?.height ?? 200)
          }
          positions[n.id] = p
        }
      }
      await api.put(`/api/topology/views/${kind}${qs({ site })}`, { positions, groups, annotations, hidden })
      setDirty(false)
    }, 'Mise en forme enregistrée')

  const exportPng = async () => {
    const all = flow.getNodes()
    if (!all.length) return
    const b = getNodesBounds(all)
    const w = Math.min(4000, Math.max(800, b.width + 120))
    const h = Math.min(4000, Math.max(600, b.height + 120))
    const vp = getViewportForBounds(b, w, h, 0.2, 2, 0.05)
    const el = document.querySelector('.topo-canvas .react-flow__viewport') as HTMLElement | null
    if (!el) return
    const bg = getComputedStyle(document.body).getPropertyValue('--surface') || '#ffffff'
    const url = await toPng(el, { backgroundColor: bg, width: w, height: h, style: { width: `${w}px`, height: `${h}px`, transform: `translate(${vp.x}px, ${vp.y}px) scale(${vp.zoom})` } })
    const a = document.createElement('a')
    a.href = url
    a.download = `topologie-${kind}-${new Date().toISOString().slice(0, 10)}.png`
    a.click()
  }

  const addZone = () => {
    const id = `zone-${Date.now()}`
    const vp = flow.getViewport()
    setNodes((ns) => [{ id, type: 'zone', position: { x: -vp.x / vp.zoom + 40, y: -vp.y / vp.zoom + 40 }, style: { width: 360, height: 220 }, zIndex: -2, data: { label: 'Nouvelle zone', editable, onLabel: (s: string) => updateLabel(id, 'label', s) } }, ...ns])
    setDirty(true)
  }
  const addNote = () => {
    const text = prompt('Texte de la note')
    if (!text) return
    const id = `note-${Date.now()}`
    const vp = flow.getViewport()
    setNodes((ns) => [...ns, { id, type: 'note', position: { x: -vp.x / vp.zoom + 60, y: -vp.y / vp.zoom + 60 }, data: { text, editable, onLabel: (s: string) => updateLabel(id, 'text', s) } }])
    setDirty(true)
  }

  const toggleHidden = (id: string) => {
    setHidden((h) => (h.includes(id) ? h.filter((x) => x !== id) : [...h, id]))
    setDirty(true)
    if (!showHidden) setNodes((ns) => ns.filter((n) => n.id !== id))
    setSel(null)
  }

  const deleteSelectedDecor = useCallback(
    (deleted: Node[]) => {
      if (deleted.some((n) => n.type === 'zone' || n.type === 'note')) setDirty(true)
    },
    [],
  )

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
            <Button onClick={addZone}>Zone</Button>
            <Button onClick={addNote}>Note</Button>
            <Button variant="primary" icon="check" busy={busy} disabled={!dirty} onClick={save}>
              Enregistrer
            </Button>
          </>
        )}
      </div>
      {empty ? (
        <Notice>
          {kind === 'physical'
            ? 'Aucun lien connu. Déclarez des équipements SNMP dans l’onglet « Équipements » puis lancez une collecte, ou tracez des liens manuels.'
            : kind === 'logical'
              ? 'Aucun sous-réseau connu : l’inventaire des machines alimente cette vue.'
              : 'Aucun service métier : créez des CI « Service métier » ou « Application » reliés par « dépend de ».'}
        </Notice>
      ) : (
        <div className="topo-canvas">
          <ReactFlow
            nodes={nodes}
            edges={edges}
            nodeTypes={nodeTypes}
            onNodesChange={onNodesChange}
            onEdgesChange={onEdgesChange}
            onNodeDragStop={() => setDirty(true)}
            onNodesDelete={deleteSelectedDecor}
            deleteKeyCode={editable ? ['Delete', 'Backspace'] : null}
            onNodeClick={(_, n) => n.type === 'ci' && setSel({ node: (n.data as any).n })}
            onEdgeClick={(_, e) => setSel({ edge: (e.data as any)?.e })}
            onPaneClick={() => setSel(null)}
            onConnect={(c) => editable && kind === 'physical' && setConnect(c)}
            connectionMode={ConnectionMode.Loose}
            nodesConnectable={editable && kind === 'physical'}
            minZoom={0.05}
            maxZoom={2.5}
            fitView
            fitViewOptions={{ maxZoom: 1.1, padding: 0.15 }}
            proOptions={{ hideAttribution: true }}
          >
            <Background gap={24} />
            <Controls showInteractive={false} />
            <MiniMap pannable zoomable nodeColor={(n) => (n.type === 'group' || n.type === 'zone' ? 'transparent' : (n.data as any)?.n?.online === false ? '#d2453b' : '#2e9e6b')} />
          </ReactFlow>
          {sel && (
            <aside className="topo-side">
              <IconButton icon="close" label="Fermer" onClick={() => setSel(null)} />
              {sel.node && <NodeInfo n={sel.node} hidden={hidden.includes(sel.node.id)} editable={editable} onToggleHidden={() => toggleHidden(sel.node.id)} />}
              {sel.edge && <EdgeInfo e={sel.edge} editable={editable} onChange={() => { setSel(null); r.reload() }} />}
            </aside>
          )}
        </div>
      )}
      {r.data?.layout?.updated_at && (
        <p className="muted small">
          Mise en forme enregistrée {ago(r.data.layout.updated_at)} par {r.data.layout.updated_by}. Glissez les éléments, double-cliquez une zone ou une note pour la renommer, reliez deux équipements par leurs poignées pour tracer un lien manuel.
        </p>
      )}
      {connect && <ManualLink c={connect} onClose={() => setConnect(null)} onDone={r.reload} />}
    </div>
  )
}

function NodeInfo({ n, hidden, editable, onToggleHidden }: { n: any; hidden: boolean; editable: boolean; onToggleHidden: () => void }) {
  return (
    <div className="stack">
      <h3>{n.label}</h3>
      <div className="row">
        {n.status && <CIStatus s={n.status} />}
        {n.criticality && <Crit c={n.criticality} />}
        {n.online != null && <Badge tone={n.online ? 'ok' : 'muted'}>{n.online ? 'en ligne' : 'hors ligne'}</Badge>}
      </div>
      <KV
        items={[
          ['Classe', n.class_label ?? (n.kind === 'subnet' ? 'Sous-réseau' : n.kind === 'gateway' ? 'Passerelle' : '—')],
          ['Type', n.device_type],
          ['Adresse IP', n.ip && <span className="mono">{n.ip}</span>],
          ['Alertes actives', n.alerts || '0'],
          ['Incidents ouverts', n.incidents || '0'],
          ['Mises à jour manquantes', n.patches || '0'],
          ['Collecte SNMP', n.poll_error ? <span style={{ color: 'var(--alarme)' }}>{n.poll_error}</span> : n.collected ? 'OK' : null],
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
        <Button variant="ghost" onClick={onToggleHidden}>
          {hidden ? 'Afficher dans cette vue' : 'Masquer de cette vue'}
        </Button>
      )}
    </div>
  )
}

const kindLabel: Record<string, string> = { lldp: 'LLDP', cdp: 'CDP', fdb: 'Table MAC', manual: 'Manuel', gateway: 'Passerelle' }

function EdgeInfo({ e, editable, onChange }: { e: any; editable: boolean; onChange: () => void }) {
  const { run, busy } = useAction()
  if (!e) return null
  return (
    <div className="stack">
      <h3>Lien</h3>
      <KV
        items={[
          ['Origine', e.manual ? 'Tracé à la main' : kindLabel[e.kind] ?? e.label ?? e.kind],
          ['Port source', e.source_port],
          ['Port cible', e.target_port],
          ['Note', e.note],
          ['Masqué', e.hidden ? 'Oui' : null],
        ]}
      />
      {e.conflict && <Notice tone="warn">{e.conflict}</Notice>}
      {editable && e.link_id && (
        <div className="row">
          {!e.manual && (
            <Button busy={busy} onClick={() => run(() => api.put(`/api/topology/links/${e.link_id}`, { hidden: !e.hidden }), e.hidden ? 'Lien réaffiché' : 'Lien masqué').then(onChange)}>
              {e.hidden ? 'Réafficher' : 'Masquer'}
            </Button>
          )}
          {e.manual && (
            <Button variant="danger" busy={busy} onClick={() => run(() => api.del(`/api/topology/links/${e.link_id}`), 'Lien supprimé').then(onChange)}>
              Supprimer
            </Button>
          )}
        </div>
      )}
    </div>
  )
}

function ManualLink({ c, onClose, onDone }: { c: Connection; onClose: () => void; onDone: () => void }) {
  const [v, setV] = useState({ a_port: '', b_port: '', note: '' })
  const { run, busy } = useAction()
  return (
    <Modal
      title="Nouveau lien manuel"
      size="sm"
      onClose={onClose}
      footer={
        <Button variant="primary" busy={busy} onClick={() => run(() => api.post('/api/topology/links', { a_ci: c.source, b_ci: c.target, ...v }), 'Lien créé').then(() => { onDone(); onClose() })}>
          Créer
        </Button>
      }
    >
      <div className="stack">
        <Field label="Port côté source">
          <Input value={v.a_port} onChange={(e) => setV({ ...v, a_port: e.target.value })} placeholder="Gi1/0/24" />
        </Field>
        <Field label="Port côté cible">
          <Input value={v.b_port} onChange={(e) => setV({ ...v, b_port: e.target.value })} />
        </Field>
        <Field label="Note">
          <Input value={v.note} onChange={(e) => setV({ ...v, note: e.target.value })} />
        </Field>
      </div>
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
