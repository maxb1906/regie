// Câbles du studio (1.7) : un <g> SVG à poser PAR-DESSUS les façades, dans le
// même repère (millimètres).
//
// Deux étages : les traits, inertes, puis une zone cliquable transparente par
// câble. Les ports de la face affichée sont percés dans cette zone : ils restent
// cliquables même quand un câble passe dessus.
import { memo, useId, useMemo, useState } from 'react'
import type { CSSProperties, KeyboardEvent } from 'react'
import type { SceneGeometry } from '../geometry.ts'
import type { Layer, Side, StudioScene } from '../types.ts'
import { inLayer, isLost, portHoles, routeCables, splitBySide } from './route.ts'
import type { CableRoute } from './route.ts'
import './cables.css'

const MEDIA = { copper: 'Cuivre', fiber: 'Fibre', power: 'Alimentation' } as const

/** Libellé complet : extrémités, type, puis ce que la couleur seule ne doit pas dire. */
function describe({ cable, label }: CableRoute, lost: boolean): string {
  return [
    label,
    MEDIA[cable.media],
    cable.conflict && `Conflit : ${cable.conflict}`,
    lost && 'Perdu dans la simulation',
    cable.note,
  ].filter(Boolean).join('. ')
}

interface Shown { route: CableRoute; lost: boolean }

const classOf = ({ cable }: CableRoute, lost: boolean) => [
  'studio-cable',
  `studio-cable-${cable.media}`,
  cable.conflict !== '' && 'studio-cable-conflict',
  lost && 'studio-cable-lost',
].filter(Boolean).join(' ')

const whole = ({ d }: CableRoute) => d.a + d.body + d.b

/** Traits d'un morceau de câble. Le trait fin garde une largeur minimale à l'écran quand on dézoome. */
function Strokes({ d, fiber, dashed }: { d: string; fiber: boolean; dashed: boolean }) {
  if (dashed) {
    return (
      <>
        <path d={d} className="studio-cable-line studio-cable-soft" />
        <path d={d} className="studio-cable-dash" />
      </>
    )
  }
  return (
    <>
      <path d={d} className="studio-cable-edge" />
      <path d={d} className="studio-cable-min" />
      <path d={d} className="studio-cable-line" />
      {fiber && <path d={d} className="studio-cable-core" />}
    </>
  )
}

const Cable = memo(function Cable({ route, side, lost, halo }: {
  route: CableRoute; side: Side; lost: boolean; halo?: 'hover' | 'focus'
}) {
  const { points } = route
  const { front, behind } = splitBySide(route, side)
  const stroke = { fiber: route.cable.media === 'fiber', dashed: lost || route.cable.conflict !== '' }
  const ends = [{ p: points[0], on: route.sideA === side }, { p: points[points.length - 1], on: route.sideB === side }]
  return (
    <g className={classOf(route, lost)}>
      {halo && (
        <g className={`studio-cable-halo studio-cable-halo-${halo}`}>
          <path d={whole(route)} className="studio-cable-halo-min" />
          <path d={whole(route)} />
        </g>
      )}
      {behind && <g className="studio-cable-behind"><Strokes d={behind} {...stroke} /></g>}
      {front && <Strokes d={front} {...stroke} />}
      {ends.map(({ p, on }, i) => (
        <circle key={i} cx={p.x} cy={p.y} r={3.4 * Math.max(0.7, route.scale)} className={on ? 'studio-cable-plug' : 'studio-cable-plug studio-cable-behind'} />
      ))}
    </g>
  )
})

/** Repères de conflit (« ! ») et de perte (croix), par-dessus tous les câbles du groupe. */
const Marks = memo(function Marks({ cables }: { cables: Shown[] }) {
  return cables.filter(({ route, lost }) => lost || route.cable.conflict !== '').map(({ route, lost }) => (
    <g key={route.cable.id} className={classOf(route, lost)}>
      <g transform={`translate(${route.mark.x} ${route.mark.y})`} className="studio-cable-mark">
        <circle r={13} />
        <path d={route.cable.conflict !== '' ? 'M0 -7V1.5M0 6.5V7' : 'M-5 -5L5 5M5 -5L-5 5'} />
      </g>
    </g>
  ))
})

export function CableLayer({ scene, geometry, side, layer, selected, lost, onSelect }: {
  scene: StudioScene; geometry: SceneGeometry; side: Side; layer: Layer
  selected: string | null; lost: ReadonlySet<string>; onSelect: (id: string | null) => void
}) {
  const clip = `studio-cable-clip-${useId().replace(/[^\w-]/g, '')}`
  const [hovered, setHovered] = useState<string | null>(null)
  const [focused, setFocused] = useState<string | null>(null)

  const routes = useMemo(() => routeCables(scene, geometry), [scene, geometry])
  const holes = useMemo(() => portHoles(scene, geometry, side), [scene, geometry, side])
  const shown = useMemo<Shown[]>(
    () => routes.filter((r) => inLayer(r.cable, layer)).map((route) => ({ route, lost: isLost(route.cable, lost) })),
    [routes, layer, lost],
  )
  // Redessinés par-dessus, tous les autres étant estompés d'un bloc : survoler un
  // câble ne redessine pas les 199 autres.
  const active = shown.filter(({ route: { cable } }) => cable.id === selected || cable.id === hovered || cable.id === focused)

  const toggle = (id: string) => onSelect(id === selected ? null : id)
  const onKey = (e: KeyboardEvent, id: string) => {
    if (e.key !== 'Enter' && e.key !== ' ') return
    e.preventDefault()
    e.stopPropagation()
    toggle(id)
  }

  return (
    <g
      className="studio-cables"
      role="group"
      aria-label="Câbles"
      style={{ '--studio-cable-scale': routes[0]?.scale ?? 1 } as CSSProperties}
    >
      <g className={active.length > 0 ? 'studio-cable-all studio-cable-faded' : 'studio-cable-all'} aria-hidden="true">
        {shown.map(({ route, lost: gone }) => <Cable key={route.cable.id} route={route} side={side} lost={gone} />)}
        <Marks cables={shown} />
      </g>
      <g className="studio-cable-active" aria-hidden="true">
        {active.map(({ route, lost: gone }) => (
          <Cable key={route.cable.id} route={route} side={side} lost={gone} halo={route.cable.id === focused ? 'focus' : 'hover'} />
        ))}
        {active.length > 0 && <Marks cables={active} />}
      </g>
      <clipPath id={clip} clipPathUnits="userSpaceOnUse">
        <path d={holes} clipRule="evenodd" />
      </clipPath>
      <g clipPath={`url(#${clip})`}>
        {shown.map(({ route, lost: gone }) => {
          const { id } = route.cable
          const text = describe(route, gone)
          return (
            <g
              key={id}
              className="studio-cable-hit"
              role="button"
              tabIndex={0}
              aria-label={text}
              aria-pressed={id === selected}
              onPointerEnter={() => setHovered(id)}
              onPointerLeave={() => setHovered((h) => (h === id ? null : h))}
              // Au clavier seulement : un clic ne doit pas laisser le câble en avant.
              onFocus={(e) => e.currentTarget.matches(':focus-visible') && setFocused(id)}
              onBlur={() => setFocused(null)}
              onKeyDown={(e) => onKey(e, id)}
              // Le clic sur le fond de la scène peut tout désélectionner : il ne doit pas voir celui-ci.
              onClick={(e) => { e.stopPropagation(); toggle(id) }}
            >
              <title>{text}</title>
              <path d={whole(route)} className="studio-cable-hit-min" />
              <path d={whole(route)} />
            </g>
          )
        })}
      </g>
    </g>
  )
}
