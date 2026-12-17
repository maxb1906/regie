import { useState } from 'react'
import { Link } from 'react-router-dom'
import { api } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { dateTime } from '@/lib/format'
import type { Machine } from '@/app/registry'
import { Badge, Button, ErrorBox, Notice, Panel, useAction } from '@/components/ui'
import { MaintenanceModal, scopeLabel, useCanWrite } from './common'

/** Onglet de la fiche machine : maintenance et dépendances (1.5). */
export default function MachineSupervision({ machine }: { machine: Machine }) {
  const write = useCanWrite()
  const r = useApi<any>(`/api/machines/${machine.id}/supervision`, { interval: 30000 })
  const [add, setAdd] = useState(false)
  const { run } = useAction()
  const maint: any[] = r.data?.maintenances ?? []
  const parents: any[] = r.data?.parents ?? []
  const active = maint.find((m) => m.active)
  return (
    <div className="stack">
      <ErrorBox error={r.error} />
      {active && (
        <Notice tone="info">
          En maintenance jusqu’au {dateTime(active.ends_at)} ({active.scope_kind === 'group' ? `groupe ${active.scope_name}` : 'cette machine'}) : {active.reason}. Aucune alerte n’est levée.
        </Notice>
      )}
      <Panel
        title="Maintenances"
        actions={
          write && (
            <Button icon="plus" onClick={() => setAdd(true)}>
              Planifier
            </Button>
          )
        }
      >
        {maint.length ? (
          <ul className="list-plain">
            {maint.map((m) => (
              <li key={m.id}>
                {m.active ? <Badge tone="info">En cours</Badge> : <Badge tone="muted">Planifiée</Badge>} {dateTime(m.starts_at)} → {dateTime(m.ends_at)} — {m.reason}
                <span className="muted"> ({m.scope_kind === 'group' ? `groupe ${m.scope_name}` : 'machine'}, par {m.created_by})</span>{' '}
                {write && m.scope_kind === 'machine' && (
                  <Button variant="ghost" onClick={() => run(() => api.post(`/api/monitoring/maintenances/${m.id}/end`).then(r.reload), 'Maintenance terminée')}>
                    {m.active ? 'Terminer' : 'Annuler'}
                  </Button>
                )}
              </li>
            ))}
          </ul>
        ) : (
          <p className="muted">Aucune maintenance en cours ou à venir.</p>
        )}
      </Panel>
      <Panel title="Dépend de">
        {parents.length ? (
          <ul className="list-plain">
            {parents.map((p) => (
              <li key={p.kind + p.id}>
                <span className="muted">{scopeLabel[p.kind]} </span>
                <Link className="link" to={p.kind === 'machine' ? `/machines/${p.id}` : `/probes/${p.id}`}>
                  {p.name}
                </Link>{' '}
                {p.down ? <Badge tone="bad">En panne</Badge> : <Badge tone="ok">En service</Badge>}
              </li>
            ))}
          </ul>
        ) : (
          <p className="muted">
            Aucune dépendance. Si cette machine dépend d’un commutateur ou d’un lien, déclarez-le dans{' '}
            <Link className="link" to="/probes?tab=deps">
              Sondes › Dépendances
            </Link>{' '}
            : ses alertes seront masquées pendant la panne du parent.
          </p>
        )}
      </Panel>
      {add && <MaintenanceModal scope={{ kind: 'machine', id: machine.id, name: machine.hostname }} onClose={() => setAdd(false)} onDone={() => (setAdd(false), r.reload())} />}
    </div>
  )
}
