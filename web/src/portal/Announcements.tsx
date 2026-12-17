import { useApi } from '@/lib/hooks'
import { dateTime } from '@/lib/format'

const label: Record<string, string> = { outage: 'Incident en cours', maintenance: 'Maintenance prévue', info: 'Information' }
const tone: Record<string, string> = { outage: 'alert-bad', maintenance: 'alert-warn', info: 'alert-info' }

/** Bandeau du portail : pannes en cours, maintenances annoncées, informations. */
export function PortalAnnouncements() {
  const r = useApi<any[]>('/api/portal/announcements', { interval: 120000 })
  const items = r.data ?? []
  if (!items.length) return null
  return (
    <div className="stack portal-announcements" role="status">
      {items.map((a) => (
        <div key={a.id} className={`alert ${tone[a.kind] ?? 'alert-info'} announcement-box`}>
          <strong>
            {label[a.kind] ?? 'Information'} : {a.title}
          </strong>
          {a.body && <div>{a.body}</div>}
          <div className="small">
            {a.state === 'upcoming' ? `Du ${dateTime(a.starts_at)}` : `Depuis le ${dateTime(a.starts_at)}`}
            {a.ends_at ? ` jusqu’au ${dateTime(a.ends_at)}` : ''}
            {a.cis?.length > 0 && ` · ${a.cis.map((c: any) => c.name).join(', ')}`}
          </div>
        </div>
      ))}
    </div>
  )
}
