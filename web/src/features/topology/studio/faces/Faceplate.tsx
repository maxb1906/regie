// Façade d'un appareil du studio (1.7) : châssis, décor, ports, nom et états. Rend un
// <g> SVG dans le repère de la scène (mm). Contrat : cadrage 1.7, §4.5.
import { memo, useId, useMemo } from 'react'
import { portRects, type Rect } from '../geometry'
import type { Layer, Side, StudioDevice } from '../types'
import { cornerOf, Decor, Shell, TONE } from './chassis'
import { deviceTitle, faceLayout, fitName, hatch, isDimmed, n2, statusRow, type FaceLayout } from './layout'
import { PortShape } from './PortShape'
import './faces.css'

export interface FaceplateProps {
  device: StudioDevice
  box: Rect
  side: Side
  layer: Layer
  selected: boolean
  activePort: string | null
  lost: boolean
  onPort?: (key: string) => void
}

export const Faceplate = memo(function Faceplate({ device, box, side, layer, selected, activePort, lost, onPort }: FaceplateProps) {
  const { x, y, w, h } = box
  const { rects, layout, ports } = useMemo(() => {
    const at = { x, y, w, h }
    const rects = portRects(device, at, side)
    const seen = new Set<string>()
    const ports = device.face.ports.filter((p) => p.side === side && rects.has(p.key) && !seen.has(p.key) && seen.add(p.key))
    return { rects, ports, layout: faceLayout(device, at, side, rects) }
  }, [device, x, y, w, h, side])
  const sheen = `studio-face-sheen-${useId().replace(/\W/g, '')}`
  const offline = device.online === false
  const title = deviceTitle(device, lost)
  const { body } = layout
  const corner = cornerOf(device.face.form, layout)
  // Les hachures s'arrêtent avant l'arrondi des coins.
  const inset = 1 + corner * 0.3
  const className = [
    'studio-face', `studio-face-${TONE[device.face.form]}`, `studio-face-side-${side}`,
    offline && 'studio-face-offline', lost && 'studio-face-lost',
  ].filter(Boolean).join(' ')

  return (
    <g className={className} data-ci={device.id} role="group" aria-label={title}>
      <title>{title}</title>
      <defs>
        <linearGradient id={sheen} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" stopColor="#fff" stopOpacity="0.16" />
          <stop offset="0.4" stopColor="#fff" stopOpacity="0" />
          <stop offset="1" stopColor="#000" stopOpacity="0.2" />
        </linearGradient>
      </defs>
      <Shell form={device.face.form} l={layout} sheen={sheen} />
      <g className="studio-face-decor"><Decor device={device} l={layout} side={side} /></g>
      {ports.map((p) => (
        <PortShape key={p.key} port={p} rect={rects.get(p.key)!} dimmed={isDimmed(p.media, layer)} active={activePort === p.key} onPort={onPort} />
      ))}
      {lost && (
        <>
          <path className="studio-face-hatch" strokeWidth={2.4} d={hatch({ x: body.x + inset, y: body.y + inset, w: body.w - 2 * inset, h: body.h - 2 * inset }, 13)} />
          <rect className="studio-face-lost-edge" x={x + 1.2} y={y + 1.2} width={w - 2.4} height={h - 2.4} rx={corner} />
        </>
      )}
      <Label device={device} l={layout} lost={lost} offline={offline} />
      {selected && <rect className="studio-face-selected" x={x + 0.5} y={y + 0.5} width={w - 1} height={h - 1} rx={corner} />}
    </g>
  )
})

/**
 * Nom, voyant et seconde ligne : marque « Perdu » ou « Hors ligne », pastilles
 * d'alertes (triangle) et d'incidents (rond), puis l'adresse IP si elle tient en entier.
 */
function Label({ device, l, lost, offline }: { device: StudioDevice; l: FaceLayout; lost: boolean; offline: boolean }) {
  const { label } = l
  const lamp = device.online !== null
  const max = l.flat ? Math.min(16, l.box.h * 0.3) : Math.min(17, label.w * 0.11)
  const min = Math.min(max, label.w < 90 ? 8.5 : 9.5)
  const name = fitName(device.label, label.w - (lamp ? 10 : 0), max, min)
  const size = Math.min(9, Math.max(7.5, name.size * 0.72))
  const tag = size + 4

  const mark = lost ? 'Perdu' : offline ? 'Hors ligne' : ''
  const row = statusRow(device, mark, label.w, size)

  const gap = 4
  const block = name.size + (row.mark.w > 0 || row.badges.length > 0 || row.ip.text ? gap + tag : 0)
  const top = label.y + (l.flat ? Math.max(0, (label.h - block) / 2) : 0)
  const base = top + name.size * 0.86
  const rowY = top + name.size + gap
  const my = rowY + tag / 2
  const textY = my + size * 0.36
  const ly = base - name.size * 0.36

  return (
    <g className="studio-face-label">
      {lamp && (
        <g className={device.online ? 'studio-face-online' : 'studio-face-dark-lamp'}>
          {device.online && <circle className="studio-face-glow" cx={label.x + 3.6} cy={ly} r={4.8} />}
          <circle className="studio-face-dot" cx={label.x + 3.6} cy={ly} r={2.8} strokeWidth={1.2} />
        </g>
      )}
      <text className="studio-face-name" x={label.x + (lamp ? 10 : 0)} y={base} fontSize={n2(name.size)}>{name.text}</text>
      {row.mark.w > 0 && (
        <g className={lost ? 'studio-face-mark-lost' : 'studio-face-mark-offline'}>
          <rect className="studio-face-tag" x={label.x} y={rowY} width={row.mark.w} height={tag} rx={2.5} />
          <MarkGlyph cx={label.x + 3 + size / 2} cy={my} r={size * 0.4} lost={lost} />
          {row.mark.text && <text className="studio-face-tag-text" x={label.x + size + 6} y={textY} fontSize={size}>{row.mark.text}</text>}
        </g>
      )}
      {row.badges.map((b) => (
        <g key={b.kind} className={`studio-face-badge-${b.kind}`}>
          <rect className="studio-face-tag" x={label.x + b.x} y={rowY} width={b.w} height={tag} rx={b.kind === 'alert' ? 2.5 : tag / 2} />
          {b.glyph && (b.kind === 'alert'
            ? <path className="studio-face-badge-glyph" d={`M${n2(label.x + b.x + 3)} ${n2(my + size * 0.36)}h${n2(size)}l${n2(-size / 2)} ${n2(-size * 0.82)}z`} />
            : <circle className="studio-face-badge-glyph" cx={label.x + b.x + 3 + size / 2} cy={my} r={size * 0.34} />)}
          <text className="studio-face-tag-text" x={label.x + b.x + (b.glyph ? size + 5 : 2.5)} y={textY} fontSize={size}>{b.text}</text>
        </g>
      ))}
      {row.ip.text && <text className="studio-face-ip" x={label.x + row.ip.x} y={textY} fontSize={size}>{row.ip.text}</text>}
    </g>
  )
}

/** Croix (perdu) ou rond barré (hors ligne). */
function MarkGlyph({ cx, cy, r, lost }: { cx: number; cy: number; r: number; lost: boolean }) {
  const k = lost ? r * 0.9 : r * 0.7
  return (
    <g className="studio-face-tag-glyph" strokeWidth={lost ? 1.6 : 1.2}>
      {lost ? <path d={`M${n2(cx - k)} ${n2(cy - k)}l${n2(2 * k)} ${n2(2 * k)}`} /> : <circle cx={cx} cy={cy} r={r} />}
      <path d={`M${n2(cx - k)} ${n2(cy + k)}l${n2(2 * k)} ${n2(-2 * k)}`} />
    </g>
  )
}
