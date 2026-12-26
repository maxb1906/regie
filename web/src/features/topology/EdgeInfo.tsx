import { api } from '@/lib/api'
import { useAuth } from '@/app/auth'
import { Button, KV, Notice, useAction } from '@/components/ui'
import { relationLabels } from '@/components/itsm'
import type { TopoLink } from './edges'
import { layerOf, oriented, portsOf } from './graph'

const kindLabel: Record<string, string> = { lldp: 'LLDP', cdp: 'CDP', fdb: 'Table MAC', manual: 'Manuel', gateway: 'Passerelle' }

/** Panneau d'un lien : la phrase, les ports, et le sens à corriger ou confirmer. */
export function EdgeInfo({ e, nameOf, editable, onChange }: { e: TopoLink; nameOf: (id: string) => string; editable: boolean; onChange: () => void }) {
  const { run, busy } = useAction()
  const { can } = useAuth()
  const relation = !e.link_id && relationLabels[e.kind]
  const plugged = !!e.link_id || e.kind === 'connected_to'
  const { top, bottom } = oriented(e)
  const ports = portsOf(e)
  const canTurn = plugged && (e.link_id ? editable : can('cmdb.write'))
  const act = async (fn: () => Promise<unknown>, done: string) => {
    // Une erreur garde le panneau ouvert, le message est déjà affiché.
    if (await run(async () => (await fn(), true), done)) onChange()
  }
  const turn = (invert: boolean) =>
    act(
      () =>
        e.link_id
          ? api.put(`/api/topology/links/${e.link_id}`, { up_side: (top === e.source) !== invert ? 'source' : 'target' })
          : api.put(`/api/cmdb/relations/${e.id}`, { invert }),
      invert ? 'Sens inversé' : 'Sens confirmé',
    )
  return (
    <div className="stack">
      <h3>{relation ? 'Relation' : 'Lien réseau'}</h3>
      <p className="topo-phrase">
        {plugged ? (
          <>
            <strong>{nameOf(bottom)}</strong> branché sur <strong>{nameOf(top)}</strong>
          </>
        ) : e.kind === 'gateway' ? (
          <>
            <strong>{nameOf(e.source)}</strong> a pour passerelle <strong>{nameOf(e.target)}</strong>
          </>
        ) : (
          <>
            <strong>{nameOf(e.source)}</strong> {relation ? relation[0] : (e.label ?? e.kind)} <strong>{nameOf(e.target)}</strong>
          </>
        )}
      </p>
      {plugged && e.verify && <Notice tone="warn">Le sens n’est pas sûr : {nameOf(top)} fournit-il bien le réseau à {nameOf(bottom)} ?</Notice>}
      {canTurn && (
        <div className="row">
          <Button icon="refresh" busy={busy} onClick={() => turn(true)}>
            Inverser
          </Button>
          {e.verify && (
            <Button variant="primary" icon="check" busy={busy} onClick={() => turn(false)}>
              Le sens est bon
            </Button>
          )}
        </div>
      )}
      <KV
        items={[
          ['Origine', relation ? 'CMDB' : e.manual ? 'Tracé à la main' : (kindLabel[e.kind] ?? e.label ?? e.kind)],
          ...(layerOf(e) === 'network' && e.kind !== 'gateway'
            ? ([
                [`Port de ${nameOf(top)}`, ports.top && <span className="mono">{ports.top}</span>],
                [`Port de ${nameOf(bottom)}`, ports.bottom && <span className="mono">{ports.bottom}</span>],
              ] as [string, React.ReactNode][])
            : []),
          ['Note', e.note],
          ...(e.hidden ? ([['Masqué', 'Oui']] as [string, React.ReactNode][]) : []),
        ]}
      />
      {e.conflict && <Notice tone="warn">{e.conflict}</Notice>}
      {editable && e.link_id && (
        <div className="row">
          {e.manual ? (
            <Button variant="danger" busy={busy} onClick={() => act(() => api.del(`/api/topology/links/${e.link_id}`), 'Lien supprimé')}>
              Supprimer
            </Button>
          ) : (
            <Button busy={busy} onClick={() => act(() => api.put(`/api/topology/links/${e.link_id}`, { hidden: !e.hidden }), e.hidden ? 'Lien réaffiché' : 'Lien masqué')}>
              {e.hidden ? 'Réafficher' : 'Masquer'}
            </Button>
          )}
        </div>
      )}
      {relation && can('cmdb.write') && (
        <div>
          <Button variant="danger" busy={busy} onClick={() => act(() => api.del(`/api/cmdb/relations/${e.id}`), 'Relation supprimée')}>
            Supprimer la relation
          </Button>
        </div>
      )}
    </div>
  )
}
