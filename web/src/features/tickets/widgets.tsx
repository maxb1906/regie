import { Link } from 'react-router-dom'
import { useApi } from '@/lib/hooks'
import type { Paged } from '@/lib/api'
import { ago } from '@/lib/format'
import { Loading, Panel } from '@/components/ui'
import { Figure, Figures, Priority, TicketStatus } from '@/components/itsm'

/** Widget « Mes tickets » : tickets ouverts assignés à l'utilisateur. */
export function MyTickets() {
  const r = useApi<Paged<any>>('/api/tickets?assignee=me&status=open&per_page=8&sort=priority&dir=asc', { interval: 60000 })
  return (
    <Panel title="Mes tickets" actions={<Link className="link small" to="/tickets?assignee=me">Tout voir</Link>}>
      {!r.data ? (
        <Loading />
      ) : r.data.items.length ? (
        <ul className="list-plain">
          {r.data.items.map((t) => (
            <li key={t.id}>
              <span>
                <Priority p={t.priority} />{' '}
                <Link className="link" to={`/tickets/${t.id}`}>
                  {t.ref} · {t.title}
                </Link>
              </span>
              <span className="row small" style={{ gap: 6 }}>
                <TicketStatus s={t.status} />
                <span className="muted">{ago(t.updated_at)}</span>
              </span>
            </li>
          ))}
        </ul>
      ) : (
        <p className="muted">Aucun ticket ouvert ne vous est assigné.</p>
      )}
    </Panel>
  )
}

/** Widget « Support » : chiffres du centre de services. */
export function TicketFigures() {
  const r = useApi<any>('/api/tickets/stats', { interval: 60000 })
  const s = r.data
  if (!s) return <Loading />
  return (
    <Figures>
      <Figure label="Incidents ouverts" value={s.incidents} to="/tickets?type=incident" />
      <Figure label="Demandes ouvertes" value={s.requests} to="/tickets?type=request" />
      <Figure label="Non assignés" value={s.unassigned} tone="warn" to="/tickets?assignee=none" />
      <Figure label="SLA dépassés" value={s.breached} tone="bad" to="/tickets?sla=breached" />
    </Figures>
  )
}
