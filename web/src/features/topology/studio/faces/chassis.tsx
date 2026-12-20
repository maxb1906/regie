// Châssis et décor des 13 formes d'appareils, face avant et face arrière. Le décor
// n'occupe que la zone `decor` de faceLayout : il ne passe jamais sous un port ni
// sous le nom. Dessins génériques : ni logo ni modèle réel.
import type { Rect } from '../geometry'
import type { FaceForm, Side, StudioDevice } from '../types'
import { type FaceLayout, n2 } from './layout'
import { Drives, Fan, Fans, Mesh, part, PciSlots, Power, Slots, Usb, Waves } from './parts'

/** Teinte de la carrosserie : elle sépare les familles au premier regard. */
export const TONE: Readonly<Record<FaceForm, 'dark' | 'mid' | 'light'>> = {
  switch: 'dark', firewall: 'dark', server: 'dark', tower: 'dark', ups: 'dark', pdu: 'dark',
  nas: 'mid', mini: 'mid', generic: 'mid',
  router: 'light', ap: 'light', patch: 'light', printer: 'light',
}

const RADIUS: Partial<Record<FaceForm, number>> = { router: 10, ap: 20, mini: 9, nas: 6, ups: 6, tower: 5, printer: 12, pdu: 5 }

/** Rayon des coins de la carrosserie. */
export const cornerOf = (form: FaceForm, l: FaceLayout) => (l.rack ? 2 : Math.min(RADIUS[form] ?? 3, l.box.h / 2))

/** Carrosserie, oreilles de rack et ombrage. sheen : identifiant du dégradé. */
export function Shell({ form, l, sheen }: { form: FaceForm; l: FaceLayout; sheen: string }) {
  const { body, box } = l
  const r = cornerOf(form, l)
  const at = { x: body.x + 0.5, y: body.y + 0.6, width: body.w - 1, height: body.h - 1.2 }
  return (
    <>
      {l.rack && (
        <>
          <rect className="studio-face-ear" x={box.x + 0.5} y={box.y + 0.6} width={box.w - 1} height={box.h - 1.2} rx={1.5} />
          {[box.x + 7.5, box.x + box.w - 7.5].flatMap((cx) =>
            [box.y + 8, box.y + box.h - 8].map((cy) => (
              <rect key={`${cx} ${cy}`} className="studio-face-screw" x={cx - 4} y={cy - 2.6} width={8} height={5.2} rx={2.6} />
            )),
          )}
        </>
      )}
      <rect className="studio-face-body" {...at} rx={r} />
      <rect fill={`url(#${sheen})`} {...at} rx={r} />
    </>
  )
}

/** Décor de l'appareil, et fond du bloc de ports. */
export function Decor({ device, l, side }: { device: StudioDevice; l: FaceLayout; side: Side }) {
  const form = device.face.form
  const { body, box, ports, decor } = l
  return (
    <>
      {form === 'firewall' && side === 'front' && (
        <rect className="studio-face-brick" x={body.x + 2} y={box.y + box.h - 4} width={body.w - 4} height={1.8} rx={0.9} />
      )}
      {ports && <PortBay form={form} l={l} ports={ports} />}
      {decor && (side === 'front' ? <Front device={device} a={decor} l={l} /> : <Rear form={form} a={decor} flat={l.flat} />)}
    </>
  )
}

/** Fond sombre autour des ports, ou bandes d'étiquettes du panneau de brassage. */
function PortBay({ form, l, ports }: { form: FaceForm; l: FaceLayout; ports: Rect }) {
  const { body, box } = l
  if (form === 'patch') {
    return (
      <>
        {[ports.y - 7, ports.y + ports.h + 2.5]
          .filter((y) => y > box.y + 1.5 && y + 4.5 < box.y + box.h - 1.5)
          .map((y) => <rect key={y} className="studio-face-paper" x={ports.x} y={y} width={ports.w} height={4.5} rx={0.8} />)}
      </>
    )
  }
  const m = Math.min(3, ports.y - box.y - 1.5, body.x + body.w - ports.x - ports.w - 1)
  return m > 0 ? <rect className="studio-face-portbay" x={ports.x - m} y={ports.y - m} width={ports.w + 2 * m} height={ports.h + 2 * m} rx={2.5} /> : null
}

// ---------- Face avant ----------

function Front({ device, a, l }: { device: StudioDevice; a: Rect; l: FaceLayout }) {
  const cy = a.y + a.h / 2
  const bays = device.face.bays
  switch (device.face.form) {
    case 'switch':
      return <Slots area={a} />
    case 'patch':
      // Plaque pleine et ses deux vis moletées : rien ne bouge, rien ne s'allume.
      return a.w > 24 && [a.x + 8, a.x + a.w - 8].map((cx) => (
        <g key={cx}>
          <circle className="studio-face-metal" cx={cx} cy={cy} r={4.5} />
          <path className="studio-face-groove" strokeWidth={1.2} d={`M${n2(cx - 2.8)} ${n2(cy)}h5.6`} />
        </g>
      ))
    case 'router':
      return <RouterGlass a={a} />
    case 'firewall':
      return <Wall a={a} />
    case 'ap': {
      const r = Math.min(a.h / 2, a.w / 2, 60)
      const cx = a.x + a.w - r - Math.min(8, a.w / 2 - r)
      return (
        <>
          <circle className="studio-face-halo" cx={cx} cy={cy} r={r} strokeWidth={1.6} />
          <Waves cx={cx} cy={cy + r * 0.45} r={r * 0.95} />
        </>
      )
    }
    case 'server':
    case 'tower': {
      if (!l.flat) return <TowerFront a={a} bays={bays} />
      const r = Math.min(7, a.h * 0.18)
      return (
        <>
          <Bays area={{ ...a, w: a.w - 2 * r - 8 }} count={bays} ratio={0.36} />
          <Power cx={a.x + a.w - r - 1} cy={a.y + r + 1} r={r} />
          {a.h > 30 && <Usb x={a.x + a.w - r - 7.5} y={a.y + a.h - 15} n={2} />}
        </>
      )
    }
    case 'mini': {
      const r = Math.min(6, a.h * 0.25)
      const right = a.x + a.w - r - 1
      return (
        <>
          <Power cx={right} cy={cy} r={r} />
          {a.w > 34 && <Usb x={right - r - 18} y={cy - 7.3} n={2} />}
          {a.w > 46 && <circle className="studio-face-recess" cx={right - r - 25} cy={cy} r={2.4} />}
          {a.w > 110 && <Slots area={{ ...a, w: a.w - 60 }} />}
        </>
      )
    }
    case 'nas':
      if (l.flat) return <Bays area={a} count={bays} ratio={3.6} />
      return (
        <>
          <Bays area={{ ...a, h: a.h - 16 }} count={bays} ratio={0.28} />
          <Power cx={a.x + 6} cy={a.y + a.h - 5} r={5} />
          <Usb x={a.x + a.w - 13} y={a.y + a.h - 8} n={1} />
        </>
      )
    case 'ups':
      return <UpsFront device={device} a={a} flat={l.flat} />
    case 'pdu':
      return (
        <>
          {a.w > 60 && <Slots area={{ ...a, w: a.w - 34 }} />}
          {a.w > 24 && <Rocker x={a.x + a.w - 26} cy={cy} h={Math.min(20, a.h)} />}
        </>
      )
    case 'printer':
      return <PrinterFront a={a} flat={l.flat} />
    case 'generic':
      return <GenericFront a={a} />
  }
}

/** Disques, puis tôle perforée sur ce qui reste. Sans baie connue : grille seule. */
function Bays({ area, count, ratio }: { area: Rect; count: number; ratio: number }) {
  if (count <= 0) return <Mesh area={area} />
  // Un disque ne s'étire pas : au-delà, la place libre devient une grille.
  const rows = Math.max(1, Math.round(area.h / (ratio > 1 ? 24 : 80)))
  const wanted = area.w > 2.5 * area.h ? Math.ceil(count / rows) * (area.h / rows) * ratio * 1.25 : area.w
  const w = area.w - wanted < 24 ? area.w : wanted
  return (
    <>
      <Drives area={{ ...area, w }} count={count} ratio={ratio} />
      {w < area.w && <Mesh area={{ ...area, x: area.x + w + 4, w: area.w - w - 4 }} />}
    </>
  )
}

/** Tour : deux caches 5,25 pouces, le bouton en haut, façade grillagée. */
function TowerFront({ a, bays }: { a: Rect; bays: number }) {
  const bay = Math.min(32, a.h * 0.12)
  const top = a.y + 2 * bay + 8
  const rest = { x: a.x, y: top, w: a.w, h: a.y + a.h - top }
  const drives = bays > 0 ? rest.h * 0.45 : 0
  return (
    <>
      {[0, 1].map((i) => (
        <g key={i}>
          <rect className="studio-face-plate" x={a.x} y={a.y + i * (bay + 2)} width={a.w - 32} height={bay} rx={2} />
          <rect className="studio-face-groove" x={a.x + 8} y={a.y + i * (bay + 2) + bay / 2} width={a.w - 48} height={0.6} />
        </g>
      ))}
      <Power cx={a.x + a.w - 13} cy={a.y + 11} r={9} />
      <Usb x={a.x + a.w - 19.5} y={a.y + 26} n={Math.max(1, Math.min(3, Math.floor((2 * bay - 22) / 9)))} />
      {drives > 0 && <Drives area={{ ...rest, h: drives }} count={bays} ratio={4.4} />}
      <Mesh area={{ ...rest, y: rest.y + drives + 2, h: rest.h - drives - 2 }} pitch={7} />
    </>
  )
}

/** Box : bandeau de verre noir et ses pictogrammes (Wi-Fi, Internet, écran, voyant). */
function RouterGlass({ a }: { a: Rect }) {
  const cy = a.y + a.h / 2
  const h = Math.min(a.h, 30)
  const w = Math.min(a.w, 150)
  const g = { x: a.x + a.w - w, y: cy - h / 2 }
  const n = Math.max(1, Math.min(4, Math.floor(w / 18)))
  const x = (i: number) => g.x + (w * (i + 0.5)) / n
  const r = Math.min(5.5, h * 0.22)
  const icons = [
    <Waves key="wifi" cx={x(0)} cy={cy + r * 0.8} r={r * 1.7} />,
    <g key="internet">
      <circle className="studio-face-glyph" strokeWidth={1.1} cx={x(1)} cy={cy} r={r} />
      <ellipse className="studio-face-glyph" strokeWidth={0.9} cx={x(1)} cy={cy} rx={r * 0.45} ry={r} />
      <path className="studio-face-glyph" strokeWidth={0.9} d={`M${n2(x(1) - r)} ${n2(cy)}h${n2(2 * r)}`} />
    </g>,
    <path
      key="screen" className="studio-face-glyph" strokeWidth={1.1}
      d={`M${n2(x(2) - r * 1.1)} ${n2(cy - r * 0.8)}h${n2(2.2 * r)}v${n2(r * 1.3)}h${n2(-2.2 * r)}zM${n2(x(2) - r * 0.6)} ${n2(cy + r * 0.95)}h${n2(r * 1.2)}`}
    />,
    <circle key="lamp" className="studio-face-glyph-fill" cx={x(3)} cy={cy} r={1.8} />,
  ]
  return (
    <g className="studio-face-glass">
      <rect className="studio-face-recess" x={g.x} y={g.y} width={w} height={h} rx={Math.min(h / 2, w / 2)} />
      {icons.slice(0, n)}
    </g>
  )
}

/** Mur de briques : la marque visuelle du pare-feu. */
function Wall({ a }: { a: Rect }) {
  const rows = Math.max(2, Math.round(a.h / 9))
  const h = a.h / rows
  const w = h * 2.4
  let d = ''
  for (let j = 0; j < rows; j++) {
    const y = n2(a.y + j * h)
    if (j > 0) d += `M${n2(a.x)} ${y}h${n2(a.w)}`
    for (let x = a.x + (j % 2 ? w / 2 : w); x < a.x + a.w - 1; x += w) d += `M${n2(x)} ${y}v${n2(h)}`
  }
  return (
    <>
      <rect className="studio-face-brick" x={a.x} y={a.y} width={a.w} height={a.h} rx={1.5} />
      <path className="studio-face-mortar" strokeWidth={1.4} d={d} />
    </>
  )
}

/** Interrupteur à bascule de multiprise. */
function Rocker({ x, cy, h }: { x: number; cy: number; h: number }) {
  const y = cy - h / 2
  return (
    <g>
      <rect className="studio-face-recess" x={x} y={y} width={24} height={h} rx={2} />
      <rect className="studio-face-metal" x={x + 2} y={y + 2} width={10} height={h - 4} rx={1} />
      <rect className="studio-face-part" x={x + 12} y={y + 2} width={10} height={h - 4} rx={1} />
      <path className="studio-face-groove" strokeWidth={1.4} d={`M${n2(x + 7)} ${n2(cy - h * 0.18)}v${n2(h * 0.36)}`} />
    </g>
  )
}

/** Écran d'onduleur : une batterie (sans niveau de charge, il n'est pas connu), et la puissance maximale quand elle est déclarée. */
function UpsFront({ device, a, flat }: { device: StudioDevice; a: Rect; flat: boolean }) {
  const w = flat ? Math.min(a.w * 0.5, a.h * 2.2, 110) : a.w * 0.82
  const h = flat ? a.h : Math.min(a.h * 0.42, 66)
  const x = flat ? a.x : a.x + (a.w - w) / 2
  const power = device.capacity_w === null ? '' : `${device.capacity_w} W`
  const bh = h * (power ? 0.36 : 0.5)
  const bw = Math.min(w * 0.6, bh * 2.6)
  const bx = x + (w - bw) / 2
  const by = a.y + h * (power ? 0.14 : 0.25)
  const r = Math.min(11, a.h * 0.2)
  const after = flat ? x + w + 2 * r + 20 : a.y + h + 2 * r + 16
  return (
    <>
      <rect className="studio-face-screen" x={x} y={a.y} width={w} height={h} rx={3} />
      <rect className="studio-face-lcd" x={bx} y={by} width={bw} height={bh} rx={1.5} strokeWidth={1.3} />
      <rect className="studio-face-lcd-fill" x={bx + bw + 0.6} y={by + bh * 0.28} width={2.2} height={bh * 0.44} />
      <path className="studio-face-lcd-fill" d={`M${n2(x + w / 2 + bh * 0.12)} ${n2(by + bh * 0.12)}l${n2(-bh * 0.42)} ${n2(bh * 0.44)}h${n2(bh * 0.26)}l${n2(-bh * 0.08)} ${n2(bh * 0.32)}l${n2(bh * 0.42)} ${n2(-bh * 0.44)}h${n2(-bh * 0.26)}z`} />
      {power && <text className="studio-face-lcd-text" x={x + w / 2} y={a.y + h * 0.84} textAnchor="middle" fontSize={Math.min(h * 0.3, w / power.length, 14)}>{power}</text>}
      {flat
        ? <Power cx={x + w + r + 10} cy={a.y + a.h / 2} r={r} />
        : <Power cx={a.x + a.w / 2} cy={a.y + h + r + 8} r={r} />}
      <Slots area={flat ? { ...a, x: after, w: Math.max(0, a.x + a.w - after) } : { ...a, y: after, h: Math.max(0, a.y + a.h - after) }} />
    </>
  )
}

/** Écran tactile, feuille dans le bac de sortie, deux cassettes de papier. */
function PrinterFront({ a, flat }: { a: Rect; flat: boolean }) {
  // Trop bas pour les cassettes : la fente de sortie seule.
  const small = flat || a.h < 90
  const out = small ? a : part(a, 0.08, 0.21, 0.92, 0.5)
  const screen = { w: Math.min(86, a.w * 0.26), h: Math.min(34, a.h * 0.17) }
  const sx = a.x + a.w - screen.w
  const top = out.y + out.h + a.h * 0.06
  const tray = Math.max(1, (a.y + a.h - top - 4) / 2)
  return (
    <>
      <rect className="studio-face-recess" x={out.x} y={out.y} width={out.w} height={out.h} rx={4} />
      <path className="studio-face-paper" d={`M${n2(out.x + out.w * 0.2)} ${n2(out.y + out.h * 0.28)}h${n2(out.w * 0.6)}l${n2(out.w * 0.06)} ${n2(out.h * 0.72)}h${n2(-out.w * 0.72)}z`} />
      <path className="studio-face-print" strokeWidth={1.6} d={[0.46, 0.62, 0.78].map((t) => `M${n2(out.x + out.w * 0.27)} ${n2(out.y + out.h * t)}h${n2(out.w * (t > 0.7 ? 0.28 : 0.46))}`).join('')} />
      {!small && (
        <>
          <rect className="studio-face-screen" x={sx} y={a.y} width={screen.w} height={screen.h} rx={3} />
          <path className="studio-face-lcd" strokeWidth={1.6} d={`M${n2(sx + 8)} ${n2(a.y + screen.h * 0.36)}h${n2(screen.w * 0.5)}M${n2(sx + 8)} ${n2(a.y + screen.h * 0.66)}h${n2(screen.w * 0.34)}`} />
          {[0, 1].map((i) => (
            <g key={i}>
              <rect className="studio-face-plate" x={a.x} y={top + i * (tray + 4)} width={a.w} height={tray} rx={3} />
              <rect className="studio-face-recess" x={a.x + a.w * 0.4} y={top + i * (tray + 4) + tray * 0.36} width={a.w * 0.2} height={Math.min(8, tray * 0.3)} rx={2} />
            </g>
          ))}
        </>
      )}
    </>
  )
}

/** Appareil sans forme connue : un cube filaire et une grille. */
function GenericFront({ a }: { a: Rect }) {
  const r = Math.min(a.h, a.w, 60) * 0.42
  const cx = a.x + a.w - r - 4
  const cy = a.y + a.h / 2
  const k = r * 0.87
  return (
    <>
      <path
        className="studio-face-glyph" strokeWidth={r * 0.1}
        d={`M${n2(cx)} ${n2(cy - r)}l${n2(k)} ${n2(r / 2)}v${n2(r)}l${n2(-k)} ${n2(r / 2)}l${n2(-k)} ${n2(-r / 2)}v${n2(-r)}zM${n2(cx - k)} ${n2(cy - r / 2)}l${n2(k)} ${n2(r / 2)}l${n2(k)} ${n2(-r / 2)}M${n2(cx)} ${n2(cy)}v${n2(r)}`}
      />
      <Slots area={{ ...a, w: Math.max(0, a.w - 2 * r - 12) }} />
    </>
  )
}

// ---------- Face arrière ----------

function Rear({ form, a, flat }: { form: FaceForm; a: Rect; flat: boolean }) {
  switch (form) {
    case 'server': {
      if (a.w < 50) return <Mesh area={a} />
      if (!flat) return <Fans area={a} max={2} />
      const w = Math.min(a.w * 0.5, 130)
      const rest = { ...a, x: a.x + w + 6, w: a.w - w - 6 }
      return <><PciSlots area={{ ...a, w }} />{rest.w > 2 * a.h ? <Fans area={rest} max={4} /> : <Mesh area={rest} />}</>
    }
    case 'tower': {
      if (flat) return <><Fans area={part(a, 0, 0, 0.5, 1)} max={2} /><PciSlots area={part(a, 0.54, 0, 1, 1)} /></>
      const r = Math.min(a.w * 0.42, a.h * 0.3)
      return (
        <>
          <Fan cx={a.x + a.w / 2} cy={a.y + r} r={r} />
          <PciSlots area={{ x: a.x, y: a.y + 2 * r + 8, w: a.w, h: a.h - 2 * r - 8 }} />
        </>
      )
    }
    case 'nas':
      return <Fans area={a} max={flat ? 3 : 2} />
    case 'ups':
      return flat && a.w > 60
        ? <><Fans area={part(a, 0, 0, 0.4, 1)} max={1} /><Slots area={part(a, 0.44, 0, 1, 1)} /></>
        : <Fans area={a} max={2} />
    case 'firewall': {
      if (a.w <= 3 * a.h) return <Mesh area={a} />
      const w = a.h * 2.2
      return <><Fans area={{ ...a, w }} max={2} /><Mesh area={{ ...a, x: a.x + w + 5, w: a.w - w - 5 }} /></>
    }
    case 'patch': {
      // Borniers à contacts autodénudants, quand la place n'est pas prise par des ports.
      const n = Math.max(1, Math.floor(a.w / 38))
      const w = a.w / n
      return Array.from({ length: n }, (_, i) => (
        <g key={i}>
          <rect className="studio-face-recess" x={a.x + i * w + 2} y={a.y} width={w - 4} height={a.h} rx={1.5} />
          {[0.3, 0.7].map((t) => (
            <path key={t} className="studio-face-pins" strokeWidth={Math.min(5, a.h * 0.2)} strokeDasharray="1.6 2.2" d={`M${n2(a.x + i * w + 5)} ${n2(a.y + a.h * t)}h${n2(w - 10)}`} />
          ))}
        </g>
      ))
    }
    case 'printer': {
      const p = part(a, 0.14, 0.04, 0.86, 0.96)
      return (
        <>
          <rect className="studio-face-plate" x={p.x} y={p.y} width={p.w} height={p.h} rx={4} />
          {!flat && <Slots area={part(p, 0.1, 0.5, 0.9, 0.92)} />}
          <rect className="studio-face-recess" x={p.x + p.w * 0.4} y={p.y + p.h * 0.12} width={p.w * 0.2} height={Math.min(8, p.h * 0.2)} rx={2} />
        </>
      )
    }
    case 'pdu':
      return null
    default:
      return <Slots area={a} />
  }
}
