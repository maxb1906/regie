// Décor du studio (1.7) : cadre des baies (montants numérotés en U, nom, lien
// vers le CI), plan de travail et sol. Dessiné sous les façades et les câbles.
// Rien sous le sol : les câbles entre baies éloignées y passent (210 mm).
import { memo, type MouseEvent } from 'react'
import { useNavigate } from 'react-router-dom'
import { RACK_FRAME, U_MM } from '../geometry'
import type { Rect, SceneGeometry } from '../geometry'
import type { StudioRack } from '../types'

/** Largeur du rail percé, sur le bord intérieur de chaque montant. */
const RAIL = 11
/** Épaisseur du plateau du plan de travail : les câbles passent dessous, à partir de 60 mm. */
const TOP = 34
const LEG = 34
const n2 = (v: number) => Math.round(v * 100) / 100

export const Decor = memo(function Decor({ racks, geometry, exporting }: {
  racks: StudioRack[]; geometry: SceneGeometry; exporting?: boolean
}) {
  const floor = geometry.bench.y + geometry.bench.h
  return (
    <g className="studio-decor">
      <line className="studio-floor" x1={0} x2={geometry.width} y1={floor} y2={floor} />
      <Bench box={geometry.bench} />
      {racks.map((r) => {
        const box = geometry.racks[r.id]
        return box ? <Rack key={r.id} rack={r} box={box} exporting={exporting} /> : null
      })}
    </g>
  )
})

function Bench({ box }: { box: Rect }) {
  const { x, y, w, h } = box
  return (
    <g className="studio-bench" aria-hidden="true">
      <rect className="studio-bench-leg" x={x + 40} y={y + TOP} width={LEG} height={h - TOP} />
      <rect className="studio-bench-leg" x={x + w - 40 - LEG} y={y + TOP} width={LEG} height={h - TOP} />
      <rect className="studio-bench-top" x={x} y={y} width={w} height={TOP} rx={3} />
      <text className="studio-bench-label" x={x + w - 16} y={y + TOP / 2 + 6} textAnchor="end">Plan de travail</text>
    </g>
  )
}

function Rack({ rack, box, exporting }: { rack: StudioRack; box: Rect; exporting?: boolean }) {
  const navigate = useNavigate()
  const units = Math.max(1, rack.units)
  const { x, y, w, h } = box
  const F = RACK_FRAME
  // Séparations des U, et trois trous carrés par U sur chaque rail.
  let lines = ''
  let holes = ''
  const hole = 4
  for (let u = 1; u <= units; u++) {
    const top = y + h - u * U_MM
    if (u < units) lines += `M${n2(x)} ${n2(top)}h${n2(w)}`
    for (const k of [0.2, 0.5, 0.8]) {
      const hy = n2(top + U_MM * k - hole / 2)
      holes += `M${n2(x - RAIL / 2 - hole / 2)} ${hy}h${hole}v${hole}h${-hole}z`
      holes += `M${n2(x + w + RAIL / 2 - hole / 2)} ${hy}h${hole}v${hole}h${-hole}z`
    }
  }
  // Un numéro par U, ou un sur deux quand la baie est très haute.
  const every = units > 48 ? 2 : 1
  const numbers: number[] = []
  for (let u = 1; u <= units; u += every) numbers.push(u)
  const href = `/cmdb/ci/${encodeURIComponent(rack.id)}`
  const open = (e: MouseEvent) => {
    if (e.button !== 0 || e.ctrlKey || e.metaKey || e.shiftKey) return
    e.preventDefault()
    navigate(href)
  }
  return (
    <g className="studio-rack">
      <rect className="studio-rack-frame" x={x - F} y={y - F} width={w + 2 * F} height={h + 2 * F} rx={5} />
      <rect className="studio-rack-well" x={x} y={y} width={w} height={h} />
      <path className="studio-rack-uline" d={lines} />
      <rect className="studio-rack-rail" x={x - RAIL} y={y} width={RAIL} height={h} />
      <rect className="studio-rack-rail" x={x + w} y={y} width={RAIL} height={h} />
      <path className="studio-rack-hole" d={holes} />
      <g className="studio-rack-units" aria-hidden="true">
        {numbers.map((u) => (
          <text key={u} x={x - RAIL - (F - RAIL) / 2} y={y + h - (u - 0.5) * U_MM + 4}>{u}</text>
        ))}
      </g>
      {exporting ? (
        <RackTitle rack={rack} x={x - F} y={y - F - 14} units={units} />
      ) : (
        <a className="studio-rack-link" href={href} onClick={open} aria-label={`Baie ${rack.label} : ouvrir la fiche CI`}>
          <title>{`Ouvrir la fiche de la baie ${rack.label}`}</title>
          <RackTitle rack={rack} x={x - F} y={y - F - 14} units={units} />
        </a>
      )}
    </g>
  )
}

function RackTitle({ rack, x, y, units }: { rack: StudioRack; x: number; y: number; units: number }) {
  // Au-delà, le nom déborderait sur la baie voisine : le nom complet reste dans l’infobulle.
  const name = rack.label.length > 26 ? `${rack.label.slice(0, 25).trimEnd()}…` : rack.label
  return (
    <text className="studio-rack-title" x={x} y={y}>
      <tspan className="studio-rack-name">{name}</tspan>
      <tspan className="studio-rack-size" dx={14}>{units} U</tspan>
    </text>
  )
}
