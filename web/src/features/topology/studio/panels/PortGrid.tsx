// Grille des ports numérotés d'un appareil (1.7), par face et par type.
import { useMemo } from 'react'
import type { PortMedia, Side, StudioDevice, StudioPort } from '../types'
import { endText, portNumber, speedLabel, type Connection } from './model'

const groups: { label: string; media: PortMedia }[] = [
  { label: 'RJ45', media: 'rj45' },
  { label: 'SFP', media: 'sfp' },
  { label: 'Entrées d’alimentation', media: 'power_in' },
  { label: 'Prises', media: 'power_out' },
]
const sides: { id: Side; label: string }[] = [
  { id: 'front', label: 'avant' },
  { id: 'rear', label: 'arrière' },
]

function describe(p: StudioPort, link: Connection | undefined): string {
  const power = p.media === 'power_in' || p.media === 'power_out'
  return [
    p.label || p.key,
    !power && (p.up === null ? 'état inconnu' : p.up ? 'actif' : 'inactif'),
    speedLabel(p.speed_mbps),
    p.vlan !== null && `VLAN ${p.vlan}`,
    p.uplink && 'liaison montante',
    link ? `relié à ${endText(link.other)}` : 'libre',
  ].filter(Boolean).join(' · ')
}

/**
 * Un port câblé ouvre son câble ; un port libre commence (ou termine) un câblage,
 * en édition seulement.
 */
export function PortGrid({ device, links, editable, activePort, onPort, onSelectCable }: {
  device: StudioDevice
  links: Connection[]
  editable: boolean
  activePort: string | null
  onPort: (ci: string, key: string) => void
  onSelectCable: (id: string) => void
}) {
  const byPort = useMemo(() => new Map(links.filter((l) => !l.cable.hidden).map((l) => [l.portKey, l])), [links])
  return (
    <div className="studio-ports">
      {groups.flatMap((g) =>
        sides.map((side) => {
          const ports = device.face.ports.filter((p) => p.media === g.media && p.side === side.id)
          if (!ports.length) return null
          const title = `${g.label}, face ${side.label}`
          return (
            <div key={g.media + side.id}>
              <p className="studio-ports-title">{title}</p>
              <div className="studio-ports-grid" role="group" aria-label={title}>
                {ports.map((p, i) => {
                  const link = byPort.get(p.key)
                  const text = describe(p, link)
                  const state = p.up === null ? 'unknown' : p.up ? 'up' : 'down'
                  const cls = `studio-port studio-port-${state} ${link ? 'studio-port-used' : ''} ${p.key === activePort ? 'studio-port-active' : ''}`
                  const number = portNumber(p, i)
                  if (!link && !editable) {
                    return (
                      <span key={p.key} className={cls} role="img" aria-label={text} title={text}>
                        {number}
                      </span>
                    )
                  }
                  return (
                    <button
                      type="button"
                      key={p.key}
                      className={cls}
                      aria-label={text}
                      aria-pressed={p.key === activePort}
                      title={text}
                      onClick={() => (link ? onSelectCable(link.cable.id) : onPort(device.id, p.key))}
                    >
                      {number}
                    </button>
                  )
                })}
              </div>
            </div>
          )
        }),
      )}
      <p className="studio-legend" aria-hidden>
        <span><i className="studio-port studio-port-up" /> actif</span>
        <span><i className="studio-port studio-port-down" /> inactif</span>
        <span><i className="studio-port studio-port-unknown" /> inconnu</span>
        <span><i className="studio-port studio-port-unknown studio-port-used" /> câblé</span>
      </p>
    </div>
  )
}
