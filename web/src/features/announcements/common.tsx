import { dateTime } from '@/lib/format'
import { Badge, type Tone } from '@/components/ui'

export const kindLabel: Record<string, string> = { outage: 'Panne en cours', maintenance: 'Maintenance prévue', info: 'Information' }
const kindTone: Record<string, Tone> = { outage: 'bad', maintenance: 'warn', info: 'info' }
const stateLabel: Record<string, string> = { active: 'en cours', upcoming: 'à venir', ended: 'terminée', draft: 'brouillon' }

export function KindBadge({ kind }: { kind: string }) {
  return <Badge tone={kindTone[kind] ?? 'muted'}>{kindLabel[kind] ?? kind}</Badge>
}

export function StateBadge({ state }: { state: string }) {
  return <Badge tone={state === 'active' ? 'ok' : state === 'upcoming' ? 'info' : 'muted'}>{stateLabel[state] ?? state}</Badge>
}

export function When({ a }: { a: { starts_at: string; ends_at: string | null } }) {
  return (
    <span className="small muted">
      {a.ends_at ? `du ${dateTime(a.starts_at)} au ${dateTime(a.ends_at)}` : `depuis le ${dateTime(a.starts_at)}, sans fin prévue`}
    </span>
  )
}

/** Encart d'annonces (fiche ticket, fiche CI). */
export function AnnouncementList({ items, title }: { items: any[]; title: string }) {
  if (!items.length) return null
  return (
    <div className="alert alert-warn announcement-box">
      <strong>{title}</strong>
      {items.map((a) => (
        <div key={a.id}>
          <KindBadge kind={a.kind} /> <strong>{a.title}</strong> <When a={a} />
          {a.body && <div className="small">{a.body}</div>}
        </div>
      ))}
    </div>
  )
}
