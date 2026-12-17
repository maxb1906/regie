import { useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { api } from '@/lib/api'
import { useApi, useDebounced } from '@/lib/hooks'
import { useAuth } from '@/app/auth'
import { Button, IconButton, Input, Panel, useAction } from '@/components/ui'
import { KindBadge } from './KbPage'

/** Fiche ticket : articles rattachés, suggestions, recherche, création d'un article. */
export default function TicketKbPanel({ ticket: t, reload }: { ticket: any; reload: () => void }) {
  const { can } = useAuth()
  const nav = useNavigate()
  const r = useApi<{ linked: any[]; suggested: any[] }>(`/api/kb/ticket/${t.id}`)
  const [q, setQ] = useState('')
  const dq = useDebounced(q)
  const found = useApi<any[]>(dq.trim().length >= 3 ? `/api/kb/suggest?q=${encodeURIComponent(dq)}` : null)
  const { run, busy } = useAction()
  const write = can('tickets.write')
  const link = (id: string, on: boolean) =>
    run(() => (on ? api.post(`/api/kb/${id}/tickets/${t.id}`) : api.del(`/api/kb/${id}/tickets/${t.id}`)), on ? 'Article rattaché' : 'Article détaché').then(() => {
      r.reload()
      reload()
      setQ('')
    })
  const linkedIds = new Set((r.data?.linked ?? []).map((a) => a.id))
  const suggestions = (dq.trim().length >= 3 ? found.data ?? [] : r.data?.suggested ?? []).filter((s) => !linkedIds.has(s.id))
  const resolved = t.status === 'resolved' || t.status === 'closed'
  return (
    <Panel title="Base de connaissances">
      <div className="stack">
        {(r.data?.linked ?? []).map((a) => (
          <div key={a.id} className="kb-item">
            <Link className="link" to={`/kb/${a.id}`}>
              <span className="mono small muted">{a.ref}</span> {a.title}
            </Link>{' '}
            <KindBadge a={a} />
            {write && <IconButton icon="close" label="Détacher" onClick={() => link(a.id, false)} />}
          </div>
        ))}
        {suggestions.length > 0 && <div className="small muted">{dq.trim().length >= 3 ? 'Résultats' : 'Suggestions'}</div>}
        {suggestions.map((s) => (
          <div key={s.id} className="kb-item kb-suggestion">
            <span>
              <Link className="link" to={`/kb/${s.id}`}>
                <span className="mono small muted">{s.ref}</span> {s.title}
              </Link>{' '}
              <KindBadge a={s} />
              <div className="cell-sub">{s.excerpt}</div>
            </span>
            {write && (
              <Button busy={busy} onClick={() => link(s.id, true)}>
                Rattacher
              </Button>
            )}
          </div>
        ))}
        {r.data && !suggestions.length && !r.data.linked.length && <p className="muted small">Aucun article ne semble correspondre.</p>}
        <Input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Chercher un article…" aria-label="Chercher un article" />
        {can('kb.write') && resolved && t.type !== 'change' && (
          <Button icon="book" busy={busy} onClick={() => run(() => api.post(`/api/kb/from-ticket/${t.id}`), 'Brouillon d’article créé').then((a: any) => a && nav(`/kb/${a.id}/edit`))}>
            Créer un article depuis ce ticket
          </Button>
        )}
      </div>
    </Panel>
  )
}
