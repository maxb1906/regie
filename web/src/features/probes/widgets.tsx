import { Link } from 'react-router-dom'
import { useApi } from '@/lib/hooks'
import { ago } from '@/lib/format'
import { Badge, Loading, Panel } from '@/components/ui'

/** Widget « Sondes en échec ». */
export function ProbesDown() {
  const r = useApi<any[]>('/api/probes', { interval: 30000 })
  const down = (r.data ?? []).filter((p) => p.enabled && p.status !== 'ok' && p.status !== 'pending')
  return (
    <Panel title="Sondes en échec" actions={<Link className="link small" to="/probes">Sondes</Link>}>
      {!r.data ? (
        <Loading />
      ) : down.length ? (
        <ul className="list-plain">
          {down.slice(0, 8).map((p) => (
            <li key={p.id}>
              <Link className="link" to={`/probes/${p.id}`}>
                {p.name}
              </Link>
              <span className="row small" style={{ gap: 6 }}>
                {p.maintenance ? <Badge tone="muted">maintenance</Badge> : p.masked ? <Badge tone="muted">masquée</Badge> : <Badge tone={p.alerting ? 'bad' : 'warn'}>{p.alerting ? 'en alerte' : 'échec'}</Badge>}
                <span className="muted">{ago(p.last_check)}</span>
              </span>
            </li>
          ))}
        </ul>
      ) : (
        <p className="muted">{r.data.length ? `Les ${r.data.length} sondes répondent.` : 'Aucune sonde configurée.'}</p>
      )}
    </Panel>
  )
}
