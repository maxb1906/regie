import { Link, useNavigate, useParams } from 'react-router-dom'
import { api } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { dateTime } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { Button, ErrorBox, KV, Loading, PageHeader, Panel, useAction } from '@/components/ui'
import { TicketStatus } from '@/components/itsm'
import { Markdown } from '@/components/Markdown'
import { KindBadge, Visibility } from './KbPage'

export default function KbArticle() {
  const { id } = useParams()
  const { can } = useAuth()
  const nav = useNavigate()
  const r = useApi<any>(`/api/kb/${id}`)
  const { run, busy } = useAction()
  if (r.loading && !r.data) return <Loading />
  if (r.error) return <ErrorBox error={r.error} onRetry={r.reload} />
  const { article: a, cis, tickets } = r.data
  const ke = a.kind === 'known_error'
  return (
    <div className="page">
      <PageHeader
        title={
          <>
            <span className="mono muted">{a.ref}</span> {a.title}
          </>
        }
        subtitle={
          <span className="row">
            <KindBadge a={a} /> <Visibility a={a} />
            {a.category && <span className="muted">· {a.category}</span>}
            {a.tags.length > 0 && <span className="muted">· {a.tags.join(', ')}</span>}
          </span>
        }
        actions={
          can('kb.write') && (
            <>
              <Button
                icon="trash"
                busy={busy}
                onClick={() => confirm(`Supprimer ${a.ref} ?`) && run(() => api.del(`/api/kb/${a.id}`), 'Article supprimé').then(() => nav('/kb'))}
              >
                Supprimer
              </Button>
              <Button variant="primary" icon="edit" onClick={() => nav(`/kb/${a.id}/edit`)}>
                Modifier
              </Button>
            </>
          )
        }
      />
      <div className="ticket-layout">
        <div className="stack">
          {ke && (
            <Panel title="Erreur connue">
              <div className="stack">
                {a.symptoms && (
                  <div>
                    <h3 className="small muted">Symptômes</h3>
                    <Markdown source={a.symptoms} />
                  </div>
                )}
                {a.cause && (
                  <div>
                    <h3 className="small muted">Cause</h3>
                    <Markdown source={a.cause} />
                  </div>
                )}
                {a.workaround && (
                  <div>
                    <h3 className="small muted">Contournement</h3>
                    <Markdown source={a.workaround} />
                  </div>
                )}
              </div>
            </Panel>
          )}
          {!ke && a.symptoms && (
            <Panel title="Symptômes">
              <Markdown source={a.symptoms} />
            </Panel>
          )}
          <Panel title={ke ? 'Solution définitive' : 'Solution'}>{a.body ? <Markdown source={a.body} /> : <p className="muted">Pas encore de contenu.</p>}</Panel>
        </div>
        <div className="stack">
          <Panel title="Informations">
            <KV
              items={[
                ['Créé', `${dateTime(a.created_at)} par ${a.created_by || '—'}`],
                ['Mis à jour', `${dateTime(a.updated_at)} par ${a.updated_by || '—'}`],
                ['Consultations', a.views],
                ['Avis du portail', a.public ? `👍 ${a.helpful} · 👎 ${a.unhelpful}` : '—'],
                ...(a.source_ticket_id ? ([['Ticket d’origine', <Link className="link" to={`/tickets/${a.source_ticket_id}`}>{a.source_ticket_ref}</Link>]] as [string, any][]) : []),
              ]}
            />
          </Panel>
          {cis.length > 0 && (
            <Panel title="CI concernés">
              <ul className="list-plain">
                {cis.map((c: any) => (
                  <li key={c.id}>
                    <Link className="link" to={`/cmdb/ci/${c.id}`}>
                      {c.name}
                    </Link>
                  </li>
                ))}
              </ul>
            </Panel>
          )}
          <Panel title={ke ? `Incidents rattachés (${a.ticket_count})` : `Tickets rattachés (${a.ticket_count})`}>
            {tickets.length === 0 ? (
              <p className="muted small">Aucun ticket rattaché.</p>
            ) : (
              <ul className="list-plain small">
                {tickets.map((t: any) => (
                  <li key={t.id} className="row">
                    <Link className="link mono" to={`/tickets/${t.id}`}>
                      {t.ref}
                    </Link>
                    <span>{t.title}</span>
                    <TicketStatus s={t.status} t={t} />
                  </li>
                ))}
              </ul>
            )}
          </Panel>
        </div>
      </div>
      <p className="muted small">
        <Link className="link" to="/kb">
          ← Retour à la base de connaissances
        </Link>
      </p>
    </div>
  )
}
