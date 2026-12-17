import { Link } from 'react-router-dom'
import { useApi } from '@/lib/hooks'
import { Badge, Loading, Panel } from '@/components/ui'

const kinds: Record<string, ['bad' | 'warn' | 'info', string]> = { outage: ['bad', 'panne'], maintenance: ['warn', 'maintenance'], info: ['info', 'info'] }
const fmt = (d: string) => new Date(d).toLocaleString('fr-BE', { dateStyle: 'short', timeStyle: 'short' })

/** Widget « Annonces » : pannes en cours et maintenances à venir. */
export function CurrentAnnouncements() {
  const r = useApi<any[]>('/api/announcements?filter=current', { interval: 60000 })
  return (
    <Panel title="Annonces" actions={<Link className="link small" to="/announcements">Gérer</Link>}>
      {!r.data ? (
        <Loading />
      ) : r.data.length ? (
        <ul className="list-plain">
          {r.data.slice(0, 6).map((a) => (
            <li key={a.id}>
              <span>
                <Badge tone={kinds[a.kind]?.[0] ?? 'info'}>{kinds[a.kind]?.[1] ?? a.kind}</Badge> {a.title}
              </span>
              <span className="muted small">{a.state === 'upcoming' ? `dès ${fmt(a.starts_at)}` : a.ends_at ? `jusqu’au ${fmt(a.ends_at)}` : 'en cours'}</span>
            </li>
          ))}
        </ul>
      ) : (
        <p className="muted">Aucune panne ni maintenance annoncée.</p>
      )}
    </Panel>
  )
}
