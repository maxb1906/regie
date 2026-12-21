// Contenu dessiné du studio (1.7), dans le repère de la scène (mm), sans la vue :
// décor, façades, câbles. Ordre des calques : décor, façades, puis câbles
// (CableLayer perce ses zones cliquables au droit des ports). Mémorisé : déplacer
// ou zoomer la vue ne le redessine pas.
import { memo, useCallback, useRef } from 'react'
import { Faceplate } from '../faces/Faceplate'
import { CableLayer } from '../cables/CableLayer'
import type { SceneGeometry } from '../geometry'
import type { CableEnd, Layer, Side, StudioScene } from '../types'
import { Decor } from './Decor'

export interface LayersProps {
  scene: StudioScene
  geometry: SceneGeometry
  side: Side
  layer: Layer
  /** Appareil sélectionné. */
  device: string | null
  /** Câble sélectionné. */
  cable: string | null
  lost: ReadonlySet<string>
  /** Premier port d'un câble en cours. */
  wireFrom: CableEnd | null
  /** Appareil en cours de glisser : atténué à sa place d'origine. */
  dragging: string | null
  /** Absent : les ports ne sont pas cliquables (lecture seule, export). */
  onPort?: (ci: string, key: string) => void
  onSelectCable: (id: string | null) => void
  exporting?: boolean
}

export const Layers = memo(function Layers({
  scene, geometry, side, layer, device, cable, lost, wireFrom, dragging, onPort, onSelectCable, exporting,
}: LayersProps) {
  // Un rappel stable par appareil : Faceplate est mémorisé.
  const latest = useRef(onPort)
  latest.current = onPort
  const handlers = useRef(new Map<string, (key: string) => void>())
  const portFor = useCallback((ci: string) => {
    let h = handlers.current.get(ci)
    if (!h) {
      h = (key: string) => latest.current?.(ci, key)
      handlers.current.set(ci, h)
    }
    return h
  }, [])

  return (
    <>
      <Decor racks={scene.racks} geometry={geometry} exporting={exporting} />
      <g className="studio-devices">
        {scene.devices.map((d) => {
          const box = geometry.devices[d.id]
          if (!box) return null
          return (
            <g key={d.id} className={d.id === dragging ? 'studio-drag-source' : undefined}>
              <Faceplate
                device={d}
                box={box}
                side={side}
                layer={layer}
                selected={d.id === device}
                activePort={wireFrom?.ci === d.id ? wireFrom.port : null}
                lost={lost.has(d.id)}
                onPort={onPort ? portFor(d.id) : undefined}
              />
            </g>
          )
        })}
      </g>
      <CableLayer
        scene={scene}
        geometry={geometry}
        side={side}
        layer={layer}
        selected={cable}
        lost={lost}
        onSelect={onSelectCable}
      />
    </>
  )
})
