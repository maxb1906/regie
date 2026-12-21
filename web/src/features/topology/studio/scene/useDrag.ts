// Glisser un appareil (1.7), depuis le catalogue ou dans la scène.
//
// L'appui ne devient un glisser qu'après DRAG_THRESHOLD pixels : un simple clic
// reste un clic (sélection, onPick du catalogue). Pendant le geste, la place
// visée est aimantée et montrée acceptée ou refusée. Au lâcher, une place valide
// et différente est enregistrée ; ailleurs, ou avec Échap, rien ne change.
import { useCallback, useEffect, useRef, useState } from 'react'
import type { SceneGeometry } from '../geometry'
import type { Placement, StudioScene } from '../types'
import { DRAG_THRESHOLD, dropState, type DropState } from './drop'

export interface DragView {
  ci: string
  /** null : pointeur hors de la scène. */
  state: DropState | null
}

interface Options {
  scene: StudioScene
  geometry: SceneGeometry
  /** Point de la scène (mm) sous ce point de la fenêtre, ou null hors de la zone de dessin. */
  toScene: (clientX: number, clientY: number) => { x: number; y: number } | null
  onDrop: (ci: string, place: Placement) => void
}

interface Press {
  ci: string
  pointer: number
  x0: number; y0: number
  /** Écart entre le pointeur et le centre de l'appareil (mm), gardé pendant le geste. */
  grab: { x: number; y: number }
  active: boolean
}

export function useDrag({ scene, geometry, toScene, onDrop }: Options) {
  const [drag, setDrag] = useState<DragView | null>(null)
  const press = useRef<Press | null>(null)
  const latest = useRef({ scene, geometry, toScene, onDrop })
  latest.current = { scene, geometry, toScene, onDrop }
  /** Vrai juste après un vrai glisser : le clic qui suit ne doit rien sélectionner. */
  const dragged = useRef(false)

  const compute = (p: Press, clientX: number, clientY: number): DragView => {
    const { scene: s, geometry: g, toScene: to } = latest.current
    const device = s.devices.find((d) => d.id === p.ci)
    const at = to(clientX, clientY)
    if (!device || !at) return { ci: p.ci, state: null }
    return { ci: p.ci, state: dropState({ x: at.x - p.grab.x, y: at.y - p.grab.y }, device, g, s) }
  }

  const stop = useCallback(() => {
    press.current = null
    setDrag(null)
  }, [])

  useEffect(() => {
    const move = (e: PointerEvent) => {
      const p = press.current
      if (!p || e.pointerId !== p.pointer) return
      if (!p.active) {
        if (Math.hypot(e.clientX - p.x0, e.clientY - p.y0) < DRAG_THRESHOLD) return
        p.active = true
        dragged.current = true
      }
      e.preventDefault()
      setDrag(compute(p, e.clientX, e.clientY))
    }
    const up = (e: PointerEvent) => {
      const p = press.current
      if (!p || e.pointerId !== p.pointer) return
      if (p.active) {
        const v = compute(p, e.clientX, e.clientY)
        if (v.state?.ok && !v.state.same && v.state.place) latest.current.onDrop(p.ci, v.state.place)
        // Le clic qui suit le lâcher arrive avant ce délai : passé ce délai, plus rien à ignorer.
        window.setTimeout(() => {
          dragged.current = false
        }, 0)
      }
      stop()
    }
    const cancel = (e: PointerEvent) => {
      if (press.current && e.pointerId === press.current.pointer) stop()
    }
    window.addEventListener('pointermove', move)
    window.addEventListener('pointerup', up)
    window.addEventListener('pointercancel', cancel)
    return () => {
      window.removeEventListener('pointermove', move)
      window.removeEventListener('pointerup', up)
      window.removeEventListener('pointercancel', cancel)
    }
  }, [stop])

  /**
   * Appui sur un appareil. grab : écart pointeur - centre de l'appareil (mm) ;
   * absent (catalogue), le pointeur tient l'appareil par son centre.
   */
  const start = useCallback((ci: string, e: { pointerId: number; clientX: number; clientY: number }, grab = { x: 0, y: 0 }) => {
    dragged.current = false
    press.current = { ci, pointer: e.pointerId, x0: e.clientX, y0: e.clientY, grab, active: false }
  }, [])

  /** Lit puis efface la marque « un glisser vient de finir ». */
  const consumeDragged = useCallback(() => {
    const was = dragged.current
    dragged.current = false
    return was
  }, [])

  return { drag, start, cancel: stop, consumeDragged, active: () => press.current?.active === true }
}
