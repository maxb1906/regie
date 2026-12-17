import { Link } from 'react-router-dom'
import { useApi } from '@/lib/hooks'
import type { Paged } from '@/lib/api'
import { ago } from '@/lib/format'
import { Badge, Loading, Panel } from '@/components/ui'

const tone: Record<string, ['ok' | 'bad' | 'warn' | 'info' | 'muted', string]> = {
  success: ['ok', 'réussi'],
  failed: ['bad', 'échec'],
  partial: ['warn', 'partiel'],
  running: ['info', 'en cours'],
  cancelled: ['muted', 'annulé'],
}

/** Widget « Actions récentes » : derniers jobs. */
export function RecentJobs() {
  const r = useApi<Paged<any>>('/api/jobs?per_page=8', { interval: 30000 })
  return (
    <Panel title="Actions récentes" actions={<Link className="link small" to="/jobs">Historique</Link>}>
      {!r.data ? (
        <Loading />
      ) : r.data.items.length ? (
        <ul className="list-plain">
          {r.data.items.map((j) => (
            <li key={j.id}>
              <Link className="link" to={`/jobs/${j.id}`}>
                {j.description || `${j.module} / ${j.action}`}
              </Link>
              <span className="row small" style={{ gap: 6 }}>
                <Badge tone={tone[j.status]?.[0] ?? 'muted'}>{tone[j.status]?.[1] ?? j.status}</Badge>
                <span className="muted">{ago(j.created_at)}</span>
              </span>
            </li>
          ))}
        </ul>
      ) : (
        <p className="muted">Aucune action récente.</p>
      )}
    </Panel>
  )
}
