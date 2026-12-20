// Un port de façade. Le cadre vient de portRects (geometry.ts) ; le dessin se fait
// dans un carré de 20 unités, mis à l'échelle du cadre.
//
// L'état se lit sans la couleur : actif = prise remplie et deux voyants pleins,
// inactif = trou vide barré, inconnu = contour en tirets. Les prises d'alimentation
// n'ont presque jamais d'état relevé : sans état, leur contour reste plein.
import type { KeyboardEvent, SyntheticEvent } from 'react'
import type { Rect } from '../geometry'
import type { StudioPort } from '../types'
import { isPower, n2, portNumber, portState, portTitle } from './layout'

interface Props {
  port: StudioPort
  rect: Rect
  dimmed: boolean
  active: boolean
  onPort?: (key: string) => void
}

const stop = (e: SyntheticEvent) => e.stopPropagation()

export function PortShape({ port, rect, dimmed, active, onPort }: Props) {
  // Un port estompé par le calque n'est ni cliquable ni dans l'ordre de tabulation.
  const live = onPort !== undefined && !dimmed
  const press = (e: SyntheticEvent) => {
    e.stopPropagation()
    onPort?.(port.key)
  }
  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key !== 'Enter' && e.key !== ' ') return
    e.preventDefault()
    if (!e.repeat) press(e)
  }
  const title = portTitle(port)
  const className = [
    'studio-face-port', `studio-face-${portState(port)}`,
    !isPower(port.media) && 'studio-face-data', dimmed && 'studio-face-dimmed', live && 'studio-face-live', active && 'studio-face-active',
  ].filter(Boolean).join(' ')
  // Le glisser de l'appareil ne doit ni démarrer ni capturer le pointeur sur un port.
  const button = live
    ? { role: 'button', tabIndex: 0, 'aria-label': title, 'aria-pressed': active, onClick: press, onPointerDown: stop, onKeyDown }
    : {}
  return (
    <g className={className} data-port={port.key} transform={`translate(${n2(rect.x)} ${n2(rect.y)}) scale(${n2(rect.w) / 20} ${n2(rect.h) / 20})`} {...button}>
      <title>{title}</title>
      {/* Zone de clic : toute la case, espace entre ports compris. */}
      <rect className="studio-face-hit" x={-2.5} y={-2.5} width={25} height={25} />
      <Shape port={port} />
      {port.uplink && <path className="studio-face-uplink" d="M12.5 0H20V7.5Z" />}
      {/* Anneau en deux traits, un clair sous un coloré : il tranche sur une prise verte comme sur un châssis clair. */}
      {(live || active) && ['studio-face-ring-under', 'studio-face-ring'].map((c) => <rect key={c} className={c} x={-1.8} y={-1.8} width={23.6} height={23.6} rx={3} />)}
    </g>
  )
}

function Shape({ port }: { port: StudioPort }) {
  const state = portState(port)
  const number = portNumber(port)
  const text = (y: number, size: number) =>
    number && <text className="studio-face-port-text" x={10} y={y} textAnchor="middle" fontSize={number.length > 2 ? size * 0.78 : size}>{number}</text>

  switch (port.media) {
    case 'rj45':
      return (
        <>
          <rect className="studio-face-jack" x={0.6} y={0.6} width={18.8} height={18.8} rx={2} />
          <path className="studio-face-cavity" d="M2.8 3H17.2V13.6H14V17H6V13.6H2.8Z" />
          <path className="studio-face-contacts" d="M5 3V5.4M7 3V5.4M9 3V5.4M11 3V5.4M13 3V5.4M15 3V5.4" />
          {state === 'up' && <path className="studio-face-lamp" d="M2.4 15H4.8V17.6H2.4ZM15.2 15H17.6V17.6H15.2Z" />}
          {state === 'down' && <path className="studio-face-bar" d="M2.8 17.4L17.2 3" />}
          {text(13, 8)}
        </>
      )
    case 'sfp':
      return (
        <>
          <rect className="studio-face-jack" x={0.6} y={3.2} width={18.8} height={12.8} rx={1.2} />
          <rect className="studio-face-cavity" x={2.4} y={5} width={15.2} height={9.2} rx={0.6} />
          <path className="studio-face-contacts" d="M7 5.2H13" />
          {state === 'up' && <path className="studio-face-lamp" d="M5 17.4H8.4L6.7 20ZM11.6 17.4H15L13.3 20Z" />}
          {state === 'down' && <path className="studio-face-bar" d="M2.4 14.2L17.6 5" />}
          {text(12.6, 7.4)}
        </>
      )
    case 'power_in':
      // Embase à trois broches (cordon d'alimentation).
      return (
        <>
          <rect className="studio-face-jack" x={0.6} y={2.4} width={18.8} height={15.2} rx={2} />
          <path className="studio-face-cavity" d="M3 4.6H17V12L13.8 15.4H6.2L3 12Z" />
          <path className="studio-face-prongs" d="M6.4 8.6V12M13.6 8.6V12M10 6.8V10" />
          {state === 'down' && <path className="studio-face-bar" d="M3 15.4L17 4.6" />}
        </>
      )
    case 'power_out':
      // Prise ronde à broche de terre.
      return (
        <>
          <circle className="studio-face-jack" cx={10} cy={10} r={9.4} />
          <circle className="studio-face-cavity" cx={10} cy={10} r={7.6} />
          <circle className="studio-face-earth" cx={10} cy={5.4} r={1.4} />
          <path className="studio-face-prongs" d="M6 9.6V9.61M14 9.6V9.61" />
          {state === 'down' && <path className="studio-face-bar" d="M4.6 15.4L15.4 4.6" />}
          {text(15.8, 6)}
        </>
      )
  }
}
