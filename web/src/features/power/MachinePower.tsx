import type { Machine } from '@/app/registry'
import { Panel } from '@/components/ui'
import { PowerButton } from './PowerModal'

/** Onglet « Alimentation » de la fiche machine. */
export default function MachinePower({ machine }: { machine: Machine }) {
  const m = machine as any
  return (
    <Panel title="Alimentation">
      <div className="stack">
        <p className="muted">
          {m.online ? 'Machine en ligne : redémarrage ou arrêt immédiat ou différé.' : 'Machine hors ligne : le réveil par le réseau (Wake-on-LAN) est possible si la carte réseau le permet.'}
        </p>
        <div className="row">
          <PowerButton targets={{ machine_ids: [m.id] }} title={m.hostname} label="Réveiller, redémarrer ou éteindre…" initial={m.online ? 'reboot' : 'wake'} />
        </div>
      </div>
    </Panel>
  )
}
