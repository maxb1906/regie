// Inspecteur du studio (1.7) : l'appareil ou le câble sélectionné.
import { useMemo, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { Badge, Button, Copyable, IconButton, KV, Notice, OnlineDot } from '@/components/ui'
import { CIStatus, Crit } from '@/components/itsm'
import type { StudioCable, StudioDevice, StudioScene } from '../types'
import {
  cableAction, cableMediaLabels, cableOrigin, connections, endInfo, networkPorts, speedLabel,
  type Connection, type EndInfo,
} from './model'
import { PortGrid } from './PortGrid'
import { DeviceFacts, DeviceForm } from './DeviceForm'
import './panels.css'

interface InspectorProps {
  scene: StudioScene
  device: StudioDevice | null
  cable: StudioCable | null
  editable: boolean
  activePort: string | null
  onPort: (ci: string, key: string) => void
  onSelectCable: (id: string) => void
  onRemoveCable: (id: string) => void
  onUnplace: (ci: string) => void
  onSaved: () => void
  onClose: () => void
}

/** Le câble l'emporte s'il est sélectionné avec son appareil. Sans sélection, ne rend rien. */
export function Inspector(p: InspectorProps) {
  if (p.cable) return <CableInspector {...p} cable={p.cable} />
  if (p.device) return <DeviceInspector {...p} device={p.device} />
  return null
}

function Frame({ title, subtitle, onClose, children }: { title: string; subtitle?: ReactNode; onClose: () => void; children: ReactNode }) {
  return (
    <aside className="studio-panel studio-insp" aria-label={title}>
      <header className="studio-panel-head">
        <div className="studio-panel-title">
          <h2 title={title}>{title}</h2>
          {subtitle && <p className="studio-hint">{subtitle}</p>}
        </div>
        <IconButton type="button" icon="close" label="Fermer" onClick={onClose} />
      </header>
      <div className="studio-panel-body">{children}</div>
    </aside>
  )
}

// ---------- Appareil ----------

function place(s: StudioScene, d: StudioDevice): string {
  const p = d.placement
  if (!p) return 'À placer'
  if (p.zone === 'bench') return 'Plan de travail'
  const rack = s.racks.find((r) => r.id === p.rack_id)?.label ?? 'Baie hors de la vue'
  return `${rack}, ${p.height > 1 ? `U ${p.u} à ${p.u + p.height - 1}` : `U ${p.u}`}`
}

function DeviceInspector({ scene, device: d, editable, activePort, onPort, onSelectCable, onUnplace, onSaved, onClose }: InspectorProps & { device: StudioDevice }) {
  const links = useMemo(() => connections(scene, d), [scene, d])
  const ports = useMemo(() => networkPorts([d], scene.cables), [d, scene.cables])
  return (
    <Frame title={d.label} subtitle={[d.class_label, d.device_type].filter(Boolean).join(' · ')} onClose={onClose}>
      <div className="row">
        {d.online !== null && <OnlineDot online={d.online} />}
        {d.status && <CIStatus s={d.status} />}
        {d.criticality && <Crit c={d.criticality} />}
        {d.alerts > 0 && <Badge tone="bad">{d.alerts > 1 ? `${d.alerts} alertes` : '1 alerte'}</Badge>}
        {d.incidents > 0 && <Badge tone="warn">{d.incidents > 1 ? `${d.incidents} incidents` : '1 incident'}</Badge>}
        {d.patches > 0 && <Badge tone="info">{d.patches > 1 ? `${d.patches} mises à jour` : '1 mise à jour'}</Badge>}
      </div>
      <KV
        items={[
          ['Adresse IP', d.ip ? <Copyable text={d.ip} /> : null],
          ['Modèle', [d.manufacturer, d.model].filter(Boolean).join(' ') || null],
          ['Emplacement', place(scene, d)],
        ]}
      />
      <div className="studio-links">
        <Link className="link" to={`/cmdb/ci/${d.id}`}>
          Fiche CI
        </Link>
        {d.machine_id && (
          <Link className="link" to={`/machines/${d.machine_id}`}>
            Machine
          </Link>
        )}
      </div>

      <section>
        <h3 className="studio-title">
          Ports
          {ports.total > 0 && <span className="studio-title-note">{ports.used} / {ports.total} utilisés</span>}
        </h3>
        {d.face.ports.length ? (
          <PortGrid device={d} links={links} editable={editable} activePort={activePort} onPort={onPort} onSelectCable={onSelectCable} />
        ) : (
          <p className="studio-hint">Aucun port connu.{editable && ' Indiquez leur nombre plus bas.'}</p>
        )}
        {editable && d.face.ports.length > 0 && <p className="studio-hint">Cliquez sur un port libre, puis sur un second port, pour tirer un câble.</p>}
      </section>

      <section>
        <h3 className="studio-title">
          Câbles
          {links.length > 0 && <span className="studio-title-note">{links.length}</span>}
        </h3>
        {links.length ? (
          <ul className="studio-list">
            {links.map((l) => (
              <li key={l.cable.id + l.portKey}>
                <LinkRow link={l} onSelect={() => onSelectCable(l.cable.id)} />
              </li>
            ))}
          </ul>
        ) : (
          <p className="studio-hint">Aucun câble.</p>
        )}
      </section>

      <section>
        <h3 className="studio-title">{editable ? 'Énergie' : 'Façade et énergie'}</h3>
        {editable ? <DeviceForm key={d.id} scene={scene} device={d} onSaved={onSaved} /> : <DeviceFacts device={d} />}
      </section>

      {editable && d.placement && (
        <div className="studio-panel-foot">
          <Button type="button" onClick={() => onUnplace(d.id)}>
            Retirer du studio
          </Button>
          <p className="studio-hint">L’appareil revient dans « À placer ». Sa fiche CI et ses câbles restent.</p>
        </div>
      )}
    </Frame>
  )
}

function LinkRow({ link: { cable, portLabel, other }, onSelect }: { link: Connection; onSelect: () => void }) {
  return (
    <button type="button" className={`studio-link ${cable.hidden ? 'studio-link-hidden' : ''}`} onClick={onSelect}>
      <span className={`studio-media studio-media-${cable.media}`} title={cableMediaLabels[cable.media]} aria-hidden />
      <span className="studio-link-port">{portLabel || '?'}</span>
      <span aria-hidden>→</span>
      <span className="studio-link-to">
        {other.name}
        {other.portLabel && <span className="studio-link-port"> · {other.portLabel}</span>}
      </span>
      {cable.conflict && <Badge tone="bad">Conflit</Badge>}
      {cable.hidden && <Badge>Masqué</Badge>}
    </button>
  )
}

// ---------- Câble ----------

function portFacts(e: EndInfo): string {
  const p = e.port
  if (!p) return ''
  return [p.up === null ? '' : p.up ? 'actif' : 'inactif', speedLabel(p.speed_mbps), p.vlan !== null && `VLAN ${p.vlan}`].filter(Boolean).join(' · ')
}

const actions = {
  delete: { label: 'Supprimer le câble', variant: 'danger', hint: '' },
  hide: { label: 'Masquer le câble', variant: 'default', hint: 'Ce câble vient de la collecte : supprimé, il reviendrait au prochain relevé.' },
  show: { label: 'Réafficher le câble', variant: 'default', hint: 'Ce câble est masqué : il n’est ni dessiné, ni compté.' },
} as const

function CableInspector({ scene, cable: c, editable, onRemoveCable, onClose }: InspectorProps & { cable: StudioCable }) {
  const a = endInfo(scene, c.a)
  const b = endInfo(scene, c.b)
  const power = c.layer === 'power'
  const action = actions[cableAction(c)]
  return (
    <Frame title={power ? 'Câble d’alimentation' : 'Câble réseau'} subtitle={`${a.name} → ${b.name}`} onClose={onClose}>
      {c.conflict && <Notice tone="bad">{c.conflict}</Notice>}
      <div className="studio-ends">
        <End role={power ? 'Source' : 'Extrémité A'} end={a} />
        <End role={power ? 'Appareil alimenté' : 'Extrémité B'} end={b} />
      </div>
      <KV
        items={[
          ['Type', cableMediaLabels[c.media]],
          ['Origine', cableOrigin(c)],
          ...(c.note ? [['Note', c.note] as [string, string]] : []),
          ...(c.hidden ? [['Affichage', 'Masqué'] as [string, string]] : []),
        ]}
      />
      {editable && (
        <div className="studio-panel-foot">
          <Button type="button" variant={action.variant} onClick={() => onRemoveCable(c.id)}>
            {action.label}
          </Button>
          {action.hint && <p className="studio-hint">{action.hint}</p>}
        </div>
      )}
    </Frame>
  )
}

function End({ role, end }: { role: string; end: EndInfo }) {
  const facts = portFacts(end)
  return (
    <div className="studio-end">
      <span className="studio-hint">{role}</span>
      {end.device ? (
        <Link className="link studio-end-name" to={`/cmdb/ci/${end.ci}`}>
          {end.name}
        </Link>
      ) : (
        <span className="studio-end-name">{end.name}</span>
      )}
      <span className="studio-link-port">Port {end.portLabel || 'non précisé'}</span>
      {facts && <span className="studio-hint">{facts}</span>}
    </div>
  )
}
