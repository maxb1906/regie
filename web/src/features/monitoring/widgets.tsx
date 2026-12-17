import { Link } from 'react-router-dom'
import { useApi } from '@/lib/hooks'
import { ago } from '@/lib/format'
import { Badge, Loading, Panel } from '@/components/ui'

/** Widget « Alertes ouvertes » : les plus graves d'abord. */
export function OpenAlerts() {
  const r = useApi<any[]>('/api/alerts?state=open', { interval: 30000 })
  const list = [...(r.data ?? [])].sort((a, b) => (a.severity === b.severity ? 0 : a.severity === 'critical' ? -1 : 1))
  return (
    <Panel title="Alertes ouvertes" actions={<Link className="link small" to="/alerts">Toutes</Link>}>
      {!r.data ? (
        <Loading />
      ) : list.length ? (
        <ul className="list-plain">
          {list.slice(0, 8).map((a) => (
            <li key={a.id}>
              <span style={{ minWidth: 0 }}>
                <Badge tone={a.severity === 'critical' ? 'bad' : 'warn'}>{a.severity === 'critical' ? 'critique' : 'à surveiller'}</Badge>{' '}
                {a.machine_id ? (
                  <Link className="link" to={`/machines/${a.machine_id}`}>
                    {a.hostname}
                  </Link>
                ) : null}{' '}
                <span className="small">{a.message.length > 110 ? a.message.slice(0, 110) + '…' : a.message}</span>
              </span>
              <span className="muted small">{ago(a.opened_at)}</span>
            </li>
          ))}
          {list.length > 8 && <li className="muted small">… et {list.length - 8} autre(s)</li>}
        </ul>
      ) : (
        <p className="muted">Aucune alerte ouverte.</p>
      )}
    </Panel>
  )
}
