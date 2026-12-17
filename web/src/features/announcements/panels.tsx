import { Link, useLocation } from 'react-router-dom'
import { useApi } from '@/lib/hooks'
import { AnnouncementList } from './common'

/** Bandeau de la console : pannes en cours. */
export function OutageBanner() {
  const loc = useLocation()
  const r = useApi<any[]>('/api/announcements?filter=outage', { interval: 120000 })
  const items = r.data ?? []
  if (!items.length || loc.pathname.startsWith('/announcements')) return null
  return (
    <div className="alert alert-bad upgrade-banner">
      <span>
        {items.length === 1 ? 'Panne en cours : ' : `${items.length} pannes en cours : `}
        <strong>{items.map((a) => a.title).join(' · ')}</strong>
      </span>
      <Link className="link" to="/announcements">
        Voir les annonces
      </Link>
    </div>
  )
}

export function TicketAnnouncements({ ticket }: { ticket: any }) {
  const r = useApi<any[]>(`/api/announcements/ticket/${ticket.id}`)
  return <AnnouncementList items={r.data ?? []} title="Annonce en cours sur un CI de ce ticket" />
}

export function CIAnnouncements({ ci }: { ci: any }) {
  const r = useApi<any[]>(`/api/announcements/ci/${ci.id}`)
  return <AnnouncementList items={r.data ?? []} title="Annonces liées à ce CI" />
}

export default OutageBanner
