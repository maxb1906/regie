// Zone de dessin du studio (1.7) : vue (zoom à la molette, déplacement du fond,
// pincement), clics, départ des glissers, fantôme et câble en cours.
//
// - La molette zoome sous le pointeur ; en butée, elle fait défiler la page.
// - Un appui sur le fond (ou sur un câble) déplace la vue ; un appui sur un
//   appareil le glisse, si l'opérateur peut placer. Un geste qui a bougé ne se
//   termine jamais par un clic.
// - Les ports cliquables arrêtent pointerdown (façades) : ni glisser ni
//   déplacement de vue ne partent d'un port.
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode, type RefObject } from 'react'
import { ZoomIn, ZoomOut, Maximize } from 'lucide-react'
import { portPoint, portRects } from '../geometry'
import type { SceneGeometry } from '../geometry'
import type { CableEnd, Layer, Side, StudioScene } from '../types'
import { DRAG_THRESHOLD } from './drop'
import { Layers } from './Layers'
import type { DragView } from './useDrag'
import { ZOOM_STEP, fit, keepVisible, toScene, wheelFactor, wheelZooms, zoomLimits, zoomPercent, zoomTo, type View } from './viewport'

export type Selection = { kind: 'device' | 'cable'; id: string } | null

export interface StageHandle {
  /** Point de la scène sous ce point de la fenêtre, ou null hors de la zone. */
  toScene: (clientX: number, clientY: number) => { x: number; y: number } | null
  fit: () => void
}

interface StageProps {
  scene: StudioScene
  geometry: SceneGeometry
  side: Side
  layer: Layer
  selection: Selection
  lost: ReadonlySet<string>
  wire: CableEnd | null
  /** Ports qui termineraient le câble en cours, par appareil. */
  targets: ReadonlyMap<string, string[]> | null
  drag: DragView | null
  canPlace: boolean
  canCable: boolean
  onSelect: (s: Selection) => void
  onPort: (ci: string, key: string) => void
  onDeviceDown: (ci: string, e: { pointerId: number; clientX: number; clientY: number }, grab: { x: number; y: number }) => void
  consumeDragged: () => boolean
  onNudge: (dir: 'up' | 'down' | 'left' | 'right') => void
  handle: RefObject<StageHandle | null>
  /** Bandeau en haut de la zone (câble en cours…). */
  banner?: ReactNode
  /** Message par-dessus une scène vide. */
  empty?: ReactNode
}

interface Gesture {
  pointer: number
  x0: number; y0: number
  view: View
  moved: boolean
}

export function Stage(p: StageProps) {
  const { scene, geometry, side, layer, selection, lost, wire, targets, drag, canPlace, canCable } = p
  const box = useRef<HTMLDivElement>(null)
  const [size, setSize] = useState({ w: 0, h: 0 })
  const [view, setView] = useState<View | null>(null)
  const viewRef = useRef<View | null>(null)
  viewRef.current = view
  const sceneSize = useMemo(() => ({ w: geometry.width, h: geometry.height }), [geometry.width, geometry.height])
  const limits = useMemo(() => zoomLimits(sceneSize, size), [sceneSize, size])
  const latest = useRef({ sceneSize, size, limits })
  latest.current = { sceneSize, size, limits }

  // Taille de la zone ; la première fois, la vue s'ajuste à la scène.
  useLayoutEffect(() => {
    const el = box.current
    if (!el) return
    const measure = () => setSize({ w: el.clientWidth, h: el.clientHeight })
    measure()
    const ro = new ResizeObserver(measure)
    ro.observe(el)
    return () => ro.disconnect()
  }, [])
  // Tant que l’opérateur n’a ni zoomé ni déplacé la vue, elle reste ajustée à la scène.
  // Ensuite, quand la zone change de taille (panneau ouvert ou fermé), rien ne bouge sous le pointeur :
  // la scène garde sa place, seul le bord de la zone avance ou recule.
  const touched = useRef(false)
  useEffect(() => {
    if (size.w <= 0 || size.h <= 0) return
    setView((v) => (!v || !touched.current ? fit(sceneSize, size) : v))
  }, [size, sceneSize])
  const userView = (v: View) => {
    touched.current = true
    setView(v)
  }

  const doFit = useCallback(() => {
    const { sceneSize: s, size: z } = latest.current
    touched.current = false
    if (z.w > 0) setView(fit(s, z))
  }, [])

  const local = (clientX: number, clientY: number) => {
    const r = box.current!.getBoundingClientRect()
    return { x: clientX - r.left, y: clientY - r.top, inside: clientX >= r.left && clientX <= r.right && clientY >= r.top && clientY <= r.bottom }
  }

  useEffect(() => {
    p.handle.current = {
      toScene: (clientX, clientY) => {
        const v = viewRef.current
        if (!v || !box.current) return null
        const l = local(clientX, clientY)
        return l.inside ? toScene(v, l.x, l.y) : null
      },
      fit: doFit,
    }
  })

  // Molette : écouteur non passif, pour pouvoir empêcher le défilement de la page.
  useEffect(() => {
    const el = box.current
    if (!el) return
    const wheel = (e: WheelEvent) => {
      const v = viewRef.current
      if (!v || e.deltaY === 0) return
      if (!wheelZooms(v, e.deltaY, latest.current.limits)) return
      e.preventDefault()
      const l = local(e.clientX, e.clientY)
      userView(zoomTo(v, v.k * wheelFactor(e.deltaY, e.deltaMode), l.x, l.y, latest.current.limits))
    }
    el.addEventListener('wheel', wheel, { passive: false })
    return () => el.removeEventListener('wheel', wheel)
  }, [])

  // ---------- Déplacement de la vue et pincement ----------

  const gesture = useRef<Gesture | null>(null)
  const pointers = useRef(new Map<number, { x: number; y: number }>())
  const pinch = useRef<{ dist: number; view: View } | null>(null)
  /** Vrai si le dernier geste a bougé : son clic est ignoré. */
  const movedRef = useRef(false)
  const [hover, setHover] = useState<{ x: number; y: number } | null>(null)

  const onPointerDown = (e: React.PointerEvent<HTMLDivElement>) => {
    const v = viewRef.current
    if (!v || (e.button !== 0 && e.button !== 1)) return
    movedRef.current = false
    // Pincement : au doigt seulement. Les doigts levés hors de la zone sont oubliés (écouteur de la fenêtre).
    if (e.pointerType === 'touch') pointers.current.set(e.pointerId, { x: e.clientX, y: e.clientY })
    if (pointers.current.size === 2) {
      const [a, b] = [...pointers.current.values()]
      pinch.current = { dist: Math.hypot(a.x - b.x, a.y - b.y), view: v }
      gesture.current = null
      return
    }
    const target = e.target as Element
    const face = e.button === 0 && e.pointerType !== 'touch' && canPlace ? target.closest('[data-ci]') : null
    const ci = face?.getAttribute('data-ci')
    const at = toScene(v, local(e.clientX, e.clientY).x, local(e.clientX, e.clientY).y)
    const devBox = ci ? geometry.devices[ci] : undefined
    if (ci && devBox) {
      p.onDeviceDown(ci, e, { x: at.x - (devBox.x + devBox.w / 2), y: at.y - (devBox.y + devBox.h / 2) })
      return
    }
    if (target.closest('a')) return
    gesture.current = { pointer: e.pointerId, x0: e.clientX, y0: e.clientY, view: v, moved: false }
  }

  const onPointerMove = (e: React.PointerEvent<HTMLDivElement>) => {
    if (pointers.current.has(e.pointerId)) pointers.current.set(e.pointerId, { x: e.clientX, y: e.clientY })
    const pz = pinch.current
    if (pz && pointers.current.size === 2) {
      const [a, b] = [...pointers.current.values()]
      const mid = local((a.x + b.x) / 2, (a.y + b.y) / 2)
      const k = pz.view.k * Math.hypot(a.x - b.x, a.y - b.y) / Math.max(1, pz.dist)
      movedRef.current = true
      userView(zoomTo(pz.view, k, mid.x, mid.y, latest.current.limits))
      return
    }
    const g = gesture.current
    if (g && g.pointer === e.pointerId) {
      const dx = e.clientX - g.x0, dy = e.clientY - g.y0
      if (!g.moved && Math.hypot(dx, dy) < DRAG_THRESHOLD) return
      if (!g.moved) {
        g.moved = true
        movedRef.current = true
        e.currentTarget.setPointerCapture(e.pointerId)
      }
      const { sceneSize: s, size: z } = latest.current
      userView(keepVisible({ k: g.view.k, x: g.view.x + dx, y: g.view.y + dy }, s, z))
      return
    }
    if (wire && viewRef.current) {
      const l = local(e.clientX, e.clientY)
      setHover(toScene(viewRef.current, l.x, l.y))
    }
  }

  const endPointer = (e: React.PointerEvent<HTMLDivElement>) => {
    pointers.current.delete(e.pointerId)
    if (pointers.current.size < 2) pinch.current = null
    if (gesture.current?.pointer === e.pointerId) gesture.current = null
  }
  useEffect(() => {
    const up = (e: PointerEvent) => {
      pointers.current.delete(e.pointerId)
      if (pointers.current.size < 2) pinch.current = null
      if (gesture.current?.pointer === e.pointerId) gesture.current = null
    }
    window.addEventListener('pointerup', up)
    window.addEventListener('pointercancel', up)
    return () => {
      window.removeEventListener('pointerup', up)
      window.removeEventListener('pointercancel', up)
    }
  }, [])

  // Un geste qui a bougé (vue, glisser, pincement) ne sélectionne rien.
  const onClickCapture = (e: React.MouseEvent) => {
    const dragged = p.consumeDragged()
    if (movedRef.current || dragged) {
      movedRef.current = false
      e.stopPropagation()
      e.preventDefault()
    }
  }

  const onClick = (e: React.MouseEvent) => {
    const target = e.target as Element
    if (target.closest('a, button')) return
    const ci = target.closest('[data-ci]')?.getAttribute('data-ci')
    p.onSelect(ci ? { kind: 'device', id: ci } : null)
  }

  const onKeyDown = (e: React.KeyboardEvent) => {
    if (e.target !== e.currentTarget) return
    const dirs: Record<string, 'up' | 'down' | 'left' | 'right'> = { ArrowUp: 'up', ArrowDown: 'down', ArrowLeft: 'left', ArrowRight: 'right' }
    const dir = dirs[e.key]
    if (dir && canPlace && selection?.kind === 'device') {
      e.preventDefault()
      p.onNudge(dir)
      return
    }
    const v = viewRef.current
    if (!v) return
    const c = { x: size.w / 2, y: size.h / 2 }
    if (e.key === '+' || e.key === '=') userView(zoomTo(v, v.k * ZOOM_STEP, c.x, c.y, limits))
    else if (e.key === '-') userView(zoomTo(v, v.k / ZOOM_STEP, c.x, c.y, limits))
    else if (e.key === '0') doFit()
    else if (dir) {
      e.preventDefault()
      const step = 60
      const d = { up: [0, step], down: [0, -step], left: [step, 0], right: [-step, 0] }[dir]
      userView(keepVisible({ k: v.k, x: v.x + d[0], y: v.y + d[1] }, sceneSize, size))
    }
  }

  const zoomCenter = (factor: number) => {
    const v = viewRef.current
    if (v) userView(zoomTo(v, v.k * factor, size.w / 2, size.h / 2, limits))
  }

  const onSelectCable = useCallback((id: string | null) => p.onSelect(id ? { kind: 'cable', id } : null), [p.onSelect])
  const onPort = canCable ? p.onPort : undefined
  const wireFrom = wire

  // Câble en cours : du premier port au pointeur.
  const from = useMemo(() => {
    if (!wire) return null
    const d = scene.devices.find((x) => x.id === wire.ci)
    const b = geometry.devices[wire.ci]
    return d && b ? portPoint(d, b, wire.port) : null
  }, [wire, scene, geometry])
  useEffect(() => {
    if (!wire) setHover(null)
  }, [wire])

  // Cadres des ports qui termineraient le câble, sur la face affichée.
  const rings = useMemo(() => {
    if (!targets) return []
    const out: { key: string; x: number; y: number; w: number; h: number }[] = []
    for (const [ci, keys] of targets) {
      const d = scene.devices.find((x) => x.id === ci)
      const b = geometry.devices[ci]
      if (!d || !b) continue
      const rects = portRects(d, b, side)
      for (const k of keys) {
        const r = rects.get(k)
        if (r) out.push({ key: `${ci} ${k}`, ...r })
      }
    }
    return out
  }, [targets, scene, geometry, side])

  const ghost = drag?.state
  const label = ghost && view ? {
    left: ghost.rect.x * view.k + view.x + (ghost.rect.w * view.k) / 2,
    top: ghost.rect.y * view.k + view.y,
  } : null

  return (
    <div
      ref={box}
      className={`studio-stage ${drag ? 'studio-stage-dragging' : ''} ${wire ? 'studio-stage-wiring' : ''}`}
      tabIndex={0}
      aria-label="Scène du studio. Molette ou + et − pour zoomer, flèches pour déplacer la vue ou l’appareil sélectionné."
      onPointerDown={onPointerDown}
      onPointerMove={onPointerMove}
      onPointerUp={endPointer}
      onPointerCancel={endPointer}
      onPointerLeave={() => wire && setHover(null)}
      onClickCapture={onClickCapture}
      onClick={onClick}
      onKeyDown={onKeyDown}
    >
      {view && (
        <svg className="studio-svg" width={size.w} height={size.h}>
          <g transform={`translate(${view.x} ${view.y}) scale(${view.k})`}>
            <Layers
              scene={scene}
              geometry={geometry}
              side={side}
              layer={layer}
              device={selection?.kind === 'device' ? selection.id : null}
              cable={selection?.kind === 'cable' ? selection.id : null}
              lost={lost}
              wireFrom={wireFrom}
              dragging={drag?.state ? drag.ci : null}
              onPort={onPort}
              onSelectCable={onSelectCable}
            />
            <g className="studio-overlay" aria-hidden="true">
              {rings.map((r) => (
                <rect key={r.key} className="studio-target" x={r.x - 2.5} y={r.y - 2.5} width={r.w + 5} height={r.h + 5} rx={3} />
              ))}
              {from && hover && (
                <path className={`studio-wire studio-wire-${from.side === side ? 'here' : 'behind'}`} d={`M${from.x} ${from.y}L${hover.x} ${hover.y}`} />
              )}
              {ghost && (
                <rect
                  className={`studio-ghost ${ghost.ok ? 'studio-ghost-ok' : 'studio-ghost-bad'}`}
                  x={ghost.rect.x}
                  y={ghost.rect.y}
                  width={ghost.rect.w}
                  height={ghost.rect.h}
                  rx={3}
                />
              )}
            </g>
          </g>
        </svg>
      )}
      {label && ghost && (
        <div className={`studio-ghost-label ${ghost.ok ? 'studio-ghost-label-ok' : 'studio-ghost-label-bad'}`} style={{ left: label.left, top: label.top }} role="status">
          {ghost.text}
        </div>
      )}
      {p.banner && <div className="studio-banner" onPointerDown={(e) => e.stopPropagation()} onClick={(e) => e.stopPropagation()}>{p.banner}</div>}
      {p.empty && <div className="studio-empty" onPointerDown={(e) => e.stopPropagation()} onClick={(e) => e.stopPropagation()}>{p.empty}</div>}
      <div className="studio-zoom" role="toolbar" aria-label="Zoom" onPointerDown={(e) => e.stopPropagation()} onClick={(e) => e.stopPropagation()}>
        <button type="button" className="icon-btn" title="Dézoomer (−)" aria-label="Dézoomer" onClick={() => zoomCenter(1 / ZOOM_STEP)} disabled={!view || view.k <= limits.min + 1e-9}>
          <ZoomOut size={17} strokeWidth={1.75} aria-hidden="true" />
        </button>
        <button type="button" className="studio-zoom-value" title="Ajuster à la scène (0)" onClick={doFit}>
          {view ? `${zoomPercent(view, sceneSize, size)} %` : '—'}
        </button>
        <button type="button" className="icon-btn" title="Zoomer (+)" aria-label="Zoomer" onClick={() => zoomCenter(ZOOM_STEP)} disabled={!view || view.k >= limits.max - 1e-9}>
          <ZoomIn size={17} strokeWidth={1.75} aria-hidden="true" />
        </button>
        <button type="button" className="icon-btn" title="Ajuster à la scène (0)" aria-label="Ajuster à la scène" onClick={doFit}>
          <Maximize size={16} strokeWidth={1.75} aria-hidden="true" />
        </button>
      </div>
    </div>
  )
}
