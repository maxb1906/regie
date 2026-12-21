// Studio de topologie (1.7) : baies, plan de travail, façades et câbles, avec
// l'état réel du parc. Catalogue à gauche, scène au centre, inspecteur ou
// simulation à droite, outils au-dessus, zoom en bas à droite de la scène.
//
// Droits : placer exige topology.edit ET cmdb.write (la position est écrite dans
// la fiche CI) ; câbler, topology.edit seul. Sous 768 px : consultation seule,
// panneaux en tiroir.
import { useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react'
import { Link } from 'react-router-dom'
import { useAuth } from '@/app/auth'
import { Button, Empty, ErrorBox, IconButton, Loading, useToast } from '@/components/ui'
import { CIForm } from '@/features/cmdb/common'
import { fits, sceneGeometry, type SceneGeometry } from './geometry'
import type { CableEnd, Layer, Placement, Side, SimulationResult, StudioScene } from './types'
import { Catalogue } from './panels/Catalogue'
import { Inspector } from './panels/Inspector'
import { LiveBar } from './panels/LiveBar'
import { cableAction, endInfo, endText } from './panels/model'
import { SimulationPanel } from './simulate/SimulationPanel'
import { firstFreeBench, nudge } from './scene/drop'
import { ExportFrame } from './scene/ExportFrame'
import { overlay, stillPending } from './scene/optimistic'
import { Stage, type Selection, type StageHandle } from './scene/Stage'
import { stableGeometry } from './scene/stable'
import { Toolbar } from './scene/Toolbar'
import { useDrag } from './scene/useDrag'
import { useGestures } from './scene/useGestures'
import { useScene } from './scene/useScene'
import { canStart, cableAt, candidates, checkPair, wiringIndex } from './scene/wiring'
import './studio.css'

const NARROW = '(max-width: 767px)'
const emptyScene: StudioScene = { racks: [], devices: [], cables: [] }

function useMedia(query: string): boolean {
  return useSyncExternalStore(
    (cb) => {
      const m = window.matchMedia(query)
      m.addEventListener('change', cb)
      return () => m.removeEventListener('change', cb)
    },
    () => window.matchMedia(query).matches,
    () => false,
  )
}

/** Vrai si la touche vise un champ de saisie ou une fenêtre : le studio ne la prend pas. */
function typing(e: KeyboardEvent): boolean {
  const t = e.target as HTMLElement | null
  if (!t || !(t instanceof HTMLElement)) return false
  return t.isContentEditable || !!t.closest('input, textarea, select, [role="dialog"], .modal')
}

export default function StudioView({ site }: { site: string }) {
  const { can } = useAuth()
  const toast = useToast()
  const narrow = useMedia(NARROW)
  const canCable = can('topology.edit') && !narrow
  const canPlace = canCable && can('cmdb.write')
  const canCreateRack = can('cmdb.write') && !narrow

  const { loaded, error, reload, retry, startedCount } = useScene(site)
  const [side, setSide] = useState<Side>('front')
  const [layer, setLayer] = useState<Layer>('both')
  const [selection, setSelection] = useState<Selection>(null)
  const [wire, setWire] = useState<CableEnd | null>(null)
  const [simOpen, setSimOpen] = useState(false)
  const [tab, setTab] = useState<'inspect' | 'sim'>('inspect')
  const [sim, setSim] = useState<SimulationResult | null>(null)
  const [catOpen, setCatOpen] = useState(false)
  const [exporting, setExporting] = useState(false)
  const [creatingRack, setCreatingRack] = useState(false)
  const stage = useRef<StageHandle | null>(null)

  const notify = useCallback((text: string, tone?: 'ok' | 'bad') => toast(text, tone), [toast])
  const onRenamed = useCallback((from: string, to: string) => {
    setSelection((s) => (s?.kind === 'cable' && s.id === from ? { kind: 'cable', id: to } : s))
  }, [])
  const gestures = useGestures({ reload, startedCount, notify, onRenamed })
  const { pending, prune, perform } = gestures

  // Scène affichée : la scène lue, plus les gestes pas encore relus.
  const scene = useMemo(() => (loaded ? overlay(loaded.scene, pending, loaded.index) : emptyScene), [loaded, pending])
  useEffect(() => {
    if (loaded) prune((p) => stillPending([p], loaded.index).length > 0)
  }, [loaded, prune])

  const prevGeometry = useRef<SceneGeometry | null>(null)
  const geometry = useMemo(() => {
    const g = stableGeometry(prevGeometry.current, sceneGeometry(scene))
    prevGeometry.current = g
    return g
  }, [scene])
  const ix = useMemo(() => wiringIndex(scene), [scene])
  const lost = useMemo<ReadonlySet<string>>(() => new Set(sim?.lost.map((l) => l.id) ?? []), [sim])

  const device = selection?.kind === 'device' ? scene.devices.find((d) => d.id === selection.id) ?? null : null
  const cable = selection?.kind === 'cable' ? scene.cables.find((c) => c.id === selection.id) ?? null : null

  // Une sélection qui disparaît de la scène relue est oubliée ; un câble en cours dont l'appareil disparaît est abandonné.
  useEffect(() => {
    if (!loaded) return
    if (selection && !device && !cable) setSelection(null)
    if (wire && !scene.devices.some((d) => d.id === wire.ci && d.placement)) setWire(null)
  }, [loaded, scene, selection, device, cable, wire])
  // Hors édition (droits, petit écran), aucun câble en cours.
  useEffect(() => {
    if (!canCable) setWire(null)
  }, [canCable])

  const endLabel = useCallback((e: CableEnd) => endText(endInfo(scene, e)), [scene])

  // ---------- Placement ----------

  const place = useCallback((ci: string, to: Placement | null) => {
    const d = scene.devices.find((x) => x.id === ci)
    if (!d) return
    if (to && !fits(scene, ci, to)) {
      notify('Cette place est occupée.', 'bad')
      return
    }
    perform({ type: 'place', ci, label: d.label, from: d.placement, to })
  }, [scene, notify, perform])

  const drag = useDrag({
    scene,
    geometry,
    toScene: (x, y) => stage.current?.toScene(x, y) ?? null,
    onDrop: (ci, to) => {
      place(ci, to)
      setSelection({ kind: 'device', id: ci })
    },
  })

  const onUnplace = useCallback((ci: string) => {
    if (!canPlace) {
      notify('Retirer un appareil modifie sa fiche CI : il faut aussi le droit de modifier la CMDB.', 'bad')
      return
    }
    place(ci, null)
  }, [canPlace, place, notify])

  const onNudge = useCallback((dir: 'up' | 'down' | 'left' | 'right') => {
    if (!device || !canPlace) return
    const to = nudge(scene, device, dir)
    if (to) place(device.id, to)
  }, [device, canPlace, scene, place])

  // ---------- Câblage ----------

  const onPort = useCallback((ci: string, key: string) => {
    if (!canCable) return
    const end = { ci, port: key }
    if (!wire) {
      const used = cableAt(ix, end)
      if (used) {
        setSelection({ kind: 'cable', id: used.id })
        return
      }
      const ok = canStart(ix, end)
      if (!ok.ok) {
        notify(ok.reason, 'bad')
        return
      }
      setWire(end)
      setSelection({ kind: 'device', id: ci })
      return
    }
    if (wire.ci === ci && wire.port === key) {
      setWire(null)
      return
    }
    const r = checkPair(ix, wire, end)
    if (!r.ok) {
      notify(r.reason, 'bad')
      return
    }
    setWire(null)
    const label = `${endLabel(r.a)} → ${endLabel(r.b)}`
    if (r.reshow) perform({ type: 'hide', id: r.reshow.id, hidden: false, label })
    else perform({ type: 'connect', layer: r.layer, id: '', a: r.a, b: r.b, note: '', label })
  }, [canCable, wire, ix, notify, perform, endLabel])

  const targets = useMemo(() => {
    if (!wire) return null
    const out = new Map<string, string[]>()
    for (const d of scene.devices) {
      const keys = candidates(ix, wire, d)
      if (keys.length) out.set(d.id, keys)
    }
    return out
  }, [wire, ix, scene])

  const onRemoveCable = useCallback((id: string) => {
    const c = scene.cables.find((x) => x.id === id)
    if (!c || !canCable) return
    const label = `${endLabel(c.a)} → ${endLabel(c.b)}`
    const action = cableAction(c)
    if (action === 'delete') {
      perform({ type: 'disconnect', layer: c.layer, id, a: c.a, b: c.b, note: c.note, label })
      setSelection(null)
    } else {
      perform({ type: 'hide', id, hidden: action === 'hide', label })
    }
  }, [scene, canCable, endLabel, perform])

  // ---------- Clavier : Annuler, Rétablir, Échap ----------

  const keys = useRef({ drag, wire, selection, canCable, gestures })
  keys.current = { drag, wire, selection, canCable, gestures }
  useEffect(() => {
    const down = (e: KeyboardEvent) => {
      if (e.defaultPrevented || typing(e)) return
      const k = keys.current
      const z = e.key.toLowerCase() === 'z'
      if ((e.ctrlKey || e.metaKey) && !e.altKey && (z || (e.key.toLowerCase() === 'y' && !e.shiftKey))) {
        if (!k.canCable) return
        e.preventDefault()
        if (z && !e.shiftKey) k.gestures.undo()
        else k.gestures.redo()
        return
      }
      if (e.key !== 'Escape') return
      if (k.drag.active()) {
        k.drag.cancel()
        e.preventDefault()
      } else if (k.wire) {
        setWire(null)
        e.preventDefault()
      }
    }
    window.addEventListener('keydown', down)
    return () => window.removeEventListener('keydown', down)
  }, [])

  // ---------- Panneaux ----------

  const onSelect = useCallback((s: Selection) => {
    setSelection(s)
    if (s) setTab('inspect')
  }, [])
  const onPick = useCallback((ci: string) => {
    setSelection({ kind: 'device', id: ci })
    setTab('inspect')
    setCatOpen(false)
  }, [])
  const onDragStart = useCallback((ci: string, e: React.PointerEvent) => drag.start(ci, e), [drag.start])
  const onSelectCable = useCallback((id: string) => onSelect({ kind: 'cable', id }), [onSelect])
  const onClose = useCallback(() => setSelection(null), [])
  const toggleSim = () => {
    if (simOpen) setSimOpen(false)
    else {
      setSimOpen(true)
      setTab('sim')
    }
  }

  const exportDone = useCallback((e?: Error) => {
    setExporting(false)
    if (e) notify(`Export impossible : ${e.message}`, 'bad')
  }, [notify])

  if (!loaded) {
    return error ? <ErrorBox error={error} onRetry={() => void retry()} /> : <Loading label="Chargement du studio…" />
  }

  const placed = scene.devices.filter((d) => d.placement).length
  const waiting = scene.devices.length - placed
  const sceneEmpty = scene.racks.length === 0 && placed === 0
  const inspecting = !!(device || cable)
  const showRight = inspecting || simOpen
  const showTabs = simOpen && inspecting

  const banner = wire ? (
    <WireBanner from={endLabel(wire)} power={ix.devices.get(wire.ci)?.face.ports.find((p) => p.key === wire.port)?.media === 'power_in' || ix.devices.get(wire.ci)?.face.ports.find((p) => p.key === wire.port)?.media === 'power_out'} targets={targets} scene={scene} side={side} onSide={setSide} onCancel={() => setWire(null)} />
  ) : device && !device.placement && canPlace ? (
    <span>
      <strong>{device.label}</strong> n’est pas placé. Glissez-le depuis la liste « À placer », ou
      <Button type="button" variant="ghost" onClick={() => place(device.id, firstFreeBench(scene, device))}>
        Poser sur le plan de travail
      </Button>
    </span>
  ) : null

  const empty = sceneEmpty ? (
    <Empty
      title="Aucune baie dans le studio"
      action={
        canCreateRack ? (
          <Button type="button" variant="primary" icon="plus" onClick={() => setCreatingRack(true)}>
            Créer une baie dans la CMDB
          </Button>
        ) : (
          <Link className="link" to="/cmdb?class=rack">
            Voir les baies de la CMDB
          </Link>
        )
      }
    >
      Une baie de la CMDB, avec son nombre de U, apparaît ici. {waiting > 0 && canPlace ? 'Vous pouvez aussi glisser un appareil de la liste « À placer » sur le plan de travail.' : ''}
    </Empty>
  ) : null

  const right = showRight ? (
    <>
      {showTabs && (
        <div className="studio-tabs" role="tablist" aria-label="Panneau">
          <button type="button" role="tab" aria-selected={tab === 'inspect'} onClick={() => setTab('inspect')}>
            {cable ? 'Câble' : 'Appareil'}
          </button>
          <button type="button" role="tab" aria-selected={tab === 'sim'} onClick={() => setTab('sim')}>
            Et si ça tombe ?
          </button>
        </div>
      )}
      {inspecting && (!simOpen || tab === 'inspect') && (
        <div className="studio-slot">
          <Inspector
            scene={scene}
            device={cable ? null : device}
            cable={cable}
            editable={canCable}
            activePort={wire && device && wire.ci === device.id ? wire.port : null}
            onPort={onPort}
            onSelectCable={onSelectCable}
            onRemoveCable={onRemoveCable}
            onUnplace={onUnplace}
            onSaved={reload}
            onClose={onClose}
          />
        </div>
      )}
      {simOpen && (
        // Gardé monté quand on consulte l'inspecteur : le résultat reste.
        <div className="studio-slot" hidden={inspecting && tab !== 'sim'}>
          <SimulationPanel scene={scene} selected={selection?.id ?? null} onResult={setSim} onClose={() => setSimOpen(false)} />
        </div>
      )}
    </>
  ) : null

  return (
    <div className={['studio', narrow && 'studio-narrow', showRight && 'studio-with-right', drag.drag && 'studio-dragging'].filter(Boolean).join(' ')}>
      <Toolbar
        side={side}
        onSide={setSide}
        layer={layer}
        onLayer={setLayer}
        history={canCable ? gestures : undefined}
        onUndo={gestures.undo}
        onRedo={gestures.redo}
        onExport={() => setExporting(true)}
        exporting={exporting}
        simOpen={simOpen}
        onSim={toggleSim}
        extra={
          <>
            {narrow && (
              <Button type="button" icon="rack" onClick={() => setCatOpen(true)}>
                À placer ({waiting.toLocaleString('fr-FR')})
              </Button>
            )}
            {canCreateRack && !sceneEmpty && (
              <Button type="button" variant="ghost" icon="plus" onClick={() => setCreatingRack(true)} title="Créer une baie dans la CMDB">
                Baie
              </Button>
            )}
          </>
        }
      />
      <div className="studio-live-row">
        <LiveBar scene={scene} />
        {narrow && <p className="studio-hint studio-readonly">Consultation seule sur petit écran.</p>}
      </div>
      {!narrow && (
        <div className="studio-left">
          <Catalogue devices={scene.devices} editable={canPlace} onDragStart={onDragStart} onPick={onPick} />
        </div>
      )}
      <Stage
        scene={scene}
        geometry={geometry}
        side={side}
        layer={layer}
        selection={selection}
        lost={lost}
        wire={wire}
        targets={targets}
        drag={drag.drag}
        canPlace={canPlace}
        canCable={canCable}
        onSelect={onSelect}
        onPort={onPort}
        onDeviceDown={drag.start}
        consumeDragged={drag.consumeDragged}
        onNudge={onNudge}
        handle={stage}
        banner={banner}
        empty={empty}
      />
      {!narrow && right && <div className="studio-right">{right}</div>}
      {narrow && catOpen && (
        <div className="studio-drawer" role="dialog" aria-label="Appareils à placer">
          <div className="studio-drawer-bar">
            <IconButton type="button" icon="close" label="Fermer" onClick={() => setCatOpen(false)} />
          </div>
          <div className="studio-slot">
            <Catalogue devices={scene.devices} editable={false} onDragStart={onDragStart} onPick={onPick} />
          </div>
        </div>
      )}
      {narrow && right && !catOpen && <div className="studio-drawer">{right}</div>}
      {exporting && (
        <ExportFrame
          scene={scene}
          geometry={geometry}
          side={side}
          layer={layer}
          lost={lost}
          fileName={`studio-${side === 'front' ? 'avant' : 'arriere'}-${new Date().toISOString().slice(0, 10)}.png`}
          onDone={exportDone}
        />
      )}
      {creatingRack && (
        <CIForm
          defaultClass="rack"
          onClose={() => setCreatingRack(false)}
          onSaved={() => {
            setCreatingRack(false)
            reload()
          }}
        />
      )}
    </div>
  )
}

function WireBanner({ from, power, targets, scene, side, onSide, onCancel }: {
  from: string
  power: boolean
  targets: ReadonlyMap<string, string[]> | null
  scene: StudioScene
  side: Side
  onSide: (s: Side) => void
  onCancel: () => void
}) {
  // Ports compatibles de chaque face : s'il n'y en a que de l'autre côté, le dire.
  let here = 0, there = 0
  for (const [ci, keys] of targets ?? []) {
    const d = scene.devices.find((x) => x.id === ci)
    for (const k of keys) {
      if (d?.face.ports.find((p) => p.key === k)?.side === side) here++
      else there++
    }
  }
  const other = side === 'front' ? 'rear' : 'front'
  return (
    <span className="studio-wire-banner" role="status">
      <span>
        Câble depuis <strong>{from}</strong>.{' '}
        {here + there === 0
          ? 'Aucun port libre compatible dans la scène.'
          : `Cliquez sur un ${power ? 'port d’alimentation' : 'port réseau'} libre${here === 0 ? ', à l’' + (other === 'rear' ? 'arrière' : 'avant') : ''}.`}
      </span>
      {here === 0 && there > 0 && (
        <Button type="button" variant="ghost" onClick={() => onSide(other)}>
          Voir {other === 'rear' ? 'l’arrière' : 'l’avant'}
        </Button>
      )}
      <Button type="button" variant="ghost" onClick={onCancel}>
        Annuler (Échap)
      </Button>
    </span>
  )
}
