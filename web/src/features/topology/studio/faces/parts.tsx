// Pièces de façade réutilisées par plusieurs formes : grilles, ventilateurs,
// disques, vis, prises USB. Aucun état, aucune cote de port.
import type { Rect } from '../geometry'
import { cells, n2 } from './layout'

const inset = (r: Rect, m: number): Rect => ({ x: r.x + m, y: r.y + m, w: Math.max(0, r.w - 2 * m), h: Math.max(0, r.h - 2 * m) })

/** Tronçon d'une zone, en fractions de sa largeur et de sa hauteur. */
export const part = (r: Rect, x0: number, y0: number, x1: number, y1: number): Rect => ({
  x: r.x + r.w * x0, y: r.y + r.h * y0, w: r.w * (x1 - x0), h: r.h * (y1 - y0),
})

/** Grille d'aération à fentes verticales, sur une ou plusieurs rangées. */
export function Slots({ area }: { area: Rect }) {
  const r = inset(area, 2)
  if (r.w < 6 || r.h < 6) return null
  const rows = Math.max(1, Math.round(r.h / 22))
  const cols = Math.max(1, Math.floor(r.w / 5))
  const stepX = r.w / cols
  const stepY = r.h / rows
  const len = Math.max(1, stepY - 6)
  let d = ''
  for (let j = 0; j < rows; j++) {
    for (let i = 0; i < cols; i++) d += `M${n2(r.x + (i + 0.5) * stepX)} ${n2(r.y + j * stepY + (stepY - len) / 2)}v${n2(len)}`
  }
  return <path className="studio-face-vent" d={d} strokeWidth={2.2} />
}

/** Tôle perforée : des lignes en pointillés ronds, bien plus légères qu'un cercle par trou. */
export function Mesh({ area, pitch = 5.5 }: { area: Rect; pitch?: number }) {
  const r = inset(area, 2)
  if (r.w < pitch || r.h < pitch) return null
  const rows = Math.max(1, Math.floor(r.h / (pitch * 0.87)))
  const stepY = r.h / rows
  let d = ''
  for (let j = 0; j < rows; j++) {
    const shift = j % 2 ? pitch / 2 : 0
    d += `M${n2(r.x + pitch / 2 + shift)} ${n2(r.y + (j + 0.5) * stepY)}H${n2(r.x + r.w - pitch / 2 + 0.1)}`
  }
  return <path className="studio-face-vent" d={d} strokeWidth={n2(pitch * 0.6)} strokeDasharray={`0 ${pitch}`} />
}

/** Ventilateur derrière sa grille. */
export function Fan({ cx, cy, r }: { cx: number; cy: number; r: number }) {
  let blades = ''
  for (let i = 0; i < 7; i++) {
    const a = (i * 2 * Math.PI) / 7
    const at = (angle: number, k: number) => `${n2(cx + Math.cos(angle) * r * k)} ${n2(cy + Math.sin(angle) * r * k)}`
    blades += `M${at(a, 0.28)}Q${at(a, 0.65)} ${at(a + 0.55, 0.86)}`
  }
  return (
    <g>
      <circle className="studio-face-recess" cx={cx} cy={cy} r={r} />
      <path className="studio-face-blade" d={blades} strokeWidth={r * 0.16} />
      {[0.9, 0.68, 0.46].map((k) => <circle key={k} className="studio-face-wire" cx={cx} cy={cy} r={r * k} />)}
      <circle className="studio-face-part" cx={cx} cy={cy} r={r * 0.26} />
    </g>
  )
}

/** Rangée de ventilateurs aussi grands que la zone le permet, au plus max. */
export function Fans({ area, max }: { area: Rect; max: number }) {
  const r = Math.min(area.h, area.w) / 2
  if (r < 6) return null
  const n = Math.max(1, Math.min(max, Math.floor(area.w / (2 * r + 3))))
  return (
    <>
      {Array.from({ length: n }, (_, i) => (
        <Fan key={i} cx={area.x + (area.w * (i + 0.5)) / n} cy={area.y + area.h / 2} r={r} />
      ))}
    </>
  )
}

/**
 * Baies de disques à chaud : un tiroir par baie, avec poignée, grille et voyant éteint
 * (l'état des disques n'est pas connu). ratio : largeur / hauteur voulue d'un tiroir.
 */
export function Drives({ area, count, ratio }: { area: Rect; count: number; ratio: number }) {
  return (
    <>
      {cells(area, count, ratio).map((c, i) => {
        const tall = c.h > c.w
        const long = tall ? c.h : c.w
        const short = tall ? c.w : c.h
        const grip = Math.min(long * 0.3, 14)
        const m = Math.min(2.5, short * 0.14)
        const tray = <rect className="studio-face-tray" x={c.x} y={c.y} width={c.w} height={c.h} rx={Math.min(1.8, short / 5)} />
        if (long <= 20 || short <= 5) return <g key={i}>{tray}</g>
        const handle = tall
          ? { x: c.x + m, y: c.y + c.h - grip - m, width: c.w - 2 * m, height: grip }
          : { x: c.x + m, y: c.y + m, width: grip, height: c.h - 2 * m }
        const line = (t: number) => tall
          ? `M${n2(c.x + c.w * t)} ${n2(c.y + m + 5)}V${n2(handle.y - 3)}`
          : `M${n2(handle.x + grip + 4)} ${n2(c.y + c.h * t)}H${n2(c.x + c.w - m - 5)}`
        return (
          <g key={i}>
            {tray}
            <rect className="studio-face-handle" {...handle} rx={1.2} />
            <path className="studio-face-vent" d={line(0.34) + line(0.66)} strokeWidth={Math.min(2, short * 0.12)} />
            <circle className="studio-face-led-off" cx={tall ? c.x + c.w / 2 : c.x + c.w - m - 1.4} cy={tall ? c.y + m + 1.4 : c.y + c.h / 2} r={Math.min(1.4, short * 0.12)} />
          </g>
        )
      })}
    </>
  )
}

/** Bouton de mise en marche. */
export function Power({ cx, cy, r }: { cx: number; cy: number; r: number }) {
  const k = r * 0.35
  return (
    <g>
      <circle className="studio-face-part" cx={cx} cy={cy} r={r} />
      <path
        className="studio-face-glyph"
        strokeWidth={r * 0.2}
        d={`M${n2(cx - k)} ${n2(cy - k)}A${n2(r * 0.5)} ${n2(r * 0.5)} 0 1 0 ${n2(cx + k)} ${n2(cy - k)}M${n2(cx)} ${n2(cy - r * 0.6)}V${n2(cy - r * 0.05)}`}
      />
    </g>
  )
}

/** Prises USB-A superposées. */
export function Usb({ x, y, n }: { x: number; y: number; n: number }) {
  return (
    <>
      {Array.from({ length: n }, (_, i) => (
        <g key={i}>
          <rect className="studio-face-recess" x={x} y={y + i * 9} width={13} height={5.6} rx={0.8} />
          <rect className="studio-face-metal" x={x + 1.8} y={y + i * 9 + 2.8} width={9.4} height={1.6} />
        </g>
      ))}
    </>
  )
}

/** Caches des cartes d'extension. */
export function PciSlots({ area }: { area: Rect }) {
  const n = Math.max(1, Math.floor(area.h / 10))
  const step = area.h / n
  return (
    <>
      {Array.from({ length: n }, (_, i) => (
        <g key={i}>
          <rect className="studio-face-plate" x={area.x} y={area.y + i * step + 1} width={area.w} height={step - 2} rx={1} />
          <path className="studio-face-vent" strokeWidth={1.8} strokeDasharray="5 4.5" d={`M${n2(area.x + 6)} ${n2(area.y + (i + 0.5) * step)}H${n2(area.x + area.w - 8)}`} />
        </g>
      ))}
    </>
  )
}

/** Ondes radio, ouvertes vers le haut, le point d'émission en (cx, cy). */
export function Waves({ cx, cy, r }: { cx: number; cy: number; r: number }) {
  const d = [1, 2, 3].map((i) => {
    const a = (r * i) / 3
    const k = a * Math.SQRT1_2
    return `M${n2(cx - k)} ${n2(cy - k)}A${n2(a)} ${n2(a)} 0 0 1 ${n2(cx + k)} ${n2(cy - k)}`
  })
  return (
    <g>
      <path className="studio-face-glyph" d={d.join('')} strokeWidth={r * 0.13} />
      <circle className="studio-face-glyph-fill" cx={cx} cy={cy} r={r * 0.12} />
    </g>
  )
}
