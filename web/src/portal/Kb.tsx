import { useState } from 'react'
import { Link, useParams } from 'react-router-dom'
import { api } from '@/lib/api'
import { useApi, useDebounced } from '@/lib/hooks'
import { date } from '@/lib/format'
import { Badge, ErrorBox, Loading, Panel, SearchBox } from '@/components/ui'
import { Markdown } from '@/components/Markdown'

function Cards({ items }: { items: any[] }) {
  return (
    <ul className="portal-list">
      {items.map((a) => (
        <li key={a.id}>
          <Link to={`/help/${a.id}`} className="portal-card">
            <span className="portal-card-head">
              <span className="mono small muted">{a.ref}</span>
              {a.kind === 'known_error' && <Badge tone={a.ke_status === 'fixed' ? 'ok' : 'warn'}>{a.ke_status === 'fixed' ? 'problème corrigé' : 'problème connu'}</Badge>}
            </span>
            <strong>{a.title}</strong>
            {a.excerpt && <span className="muted small">{a.excerpt}</span>}
          </Link>
        </li>
      ))}
    </ul>
  )
}

/** Suggestions d'articles pendant la saisie d'un ticket (titre + détails). */
export function KbSuggestions({ text }: { text: string }) {
  const dq = useDebounced(text, 500)
  const r = useApi<any[]>(dq.trim().length >= 4 ? `/api/portal/kb?q=${encodeURIComponent(dq)}` : null)
  const items = (r.data ?? []).slice(0, 4)
  if (!items.length) return null
  return (
    <Panel title="Ces articles peuvent peut-être vous aider">
      <Cards items={items} />
      <p className="muted small">Si aucun ne règle votre problème, envoyez votre demande ci-dessus : nous vous répondons.</p>
    </Panel>
  )
}

export function HelpList() {
  const [q, setQ] = useState('')
  const dq = useDebounced(q)
  const r = useApi<any[]>(`/api/portal/kb${dq.trim() ? `?q=${encodeURIComponent(dq)}` : ''}`)
  return (
    <div className="stack">
      <h1 className="portal-h1">Aide</h1>
      <SearchBox value={q} onChange={setQ} placeholder="Décrivez votre problème : imprimante, mot de passe, VPN…" />
      <ErrorBox error={r.error} />
      {r.loading && !r.data ? <Loading /> : r.data?.length ? <Cards items={r.data} /> : <p className="muted">{dq ? 'Aucun article ne correspond. Vous pouvez signaler le problème.' : 'Aucun article publié pour l’instant.'}</p>}
      <p>
        <Link className="btn btn-default" to="/tickets/new">
          Signaler un problème
        </Link>
      </p>
    </div>
  )
}

export function HelpArticle() {
  const { id } = useParams()
  const r = useApi<any>(`/api/portal/kb/${id}`)
  const [voted, setVoted] = useState<boolean | null>(null)
  if (r.loading && !r.data) return <Loading />
  if (r.error) return <ErrorBox error={r.error} />
  const a = r.data
  const current = voted ?? a.voted ?? null
  const vote = (helpful: boolean) => api.post(`/api/portal/kb/${a.id}/vote`, { helpful }).then(() => setVoted(helpful))
  return (
    <div className="stack portal-narrow">
      <p className="small">
        <Link className="link" to="/help">
          ← Aide
        </Link>
      </p>
      <h1 className="portal-h1">{a.title}</h1>
      <p className="muted small">
        {a.ref} · mis à jour le {date(a.updated_at)}
        {a.kind === 'known_error' && (a.ke_status === 'fixed' ? ' · problème corrigé' : ' · problème connu, en cours de traitement')}
      </p>
      {a.symptoms && (
        <Panel title="Symptômes">
          <Markdown source={a.symptoms} />
        </Panel>
      )}
      {a.workaround && (
        <Panel title="En attendant">
          <Markdown source={a.workaround} />
        </Panel>
      )}
      {a.body && (
        <Panel title="Solution">
          <Markdown source={a.body} />
        </Panel>
      )}
      <Panel>
        <div className="row">
          <span>Cet article vous a-t-il aidé ?</span>
          <button className={`btn ${current === true ? 'btn-primary' : 'btn-default'}`} onClick={() => vote(true)}>
            Oui
          </button>
          <button className={`btn ${current === false ? 'btn-primary' : 'btn-default'}`} onClick={() => vote(false)}>
            Non
          </button>
          <span className="spacer" />
          <Link className="link" to="/tickets/new">
            Signaler un problème
          </Link>
        </div>
      </Panel>
    </div>
  )
}
