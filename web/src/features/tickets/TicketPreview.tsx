import { useState } from 'react'
import { api } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { ago, dateTime } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { Button, Drawer, ErrorBox, KV, Loading, Select, Textarea, useAction } from '@/components/ui'
import { CILink, Priority, Sla, TicketStatus, ticketType, useTicketUsers } from '@/components/itsm'

/** Aperçu d'un ticket dans le tiroir latéral (1.5.1) : l'essentiel et les gestes courants. */
export function TicketPreview({ id, onClose }: { id: string; onClose: () => void }) {
  const { can, user } = useAuth()
  const r = useApi<any>(`/api/tickets/${id}`)
  const users = useTicketUsers()
  const [reply, setReply] = useState('')
  const [internal, setInternal] = useState(true)
  const { run, busy } = useAction()
  const write = can('tickets.write')
  const t = r.data?.ticket
  const put = (body: any, msg: string) => run(() => api.put(`/api/tickets/${id}`, body), msg).then(r.reload)
  const comments: any[] = r.data?.comments ?? []
  return (
    <Drawer
      title={t ? t.title : 'Ticket'}
      subtitle={
        t && (
          <span className="row">
            <span className="mono">{t.ref}</span>
            <span>{ticketType[t.type]}</span>
            {t.type !== 'change' && <Priority p={t.priority} />}
            <TicketStatus s={t.status} />
            {t.type !== 'change' && <Sla s={t.sla} due={t.resolve_due} />}
          </span>
        )
      }
      href={`/tickets/${id}`}
      onClose={onClose}
      footer={
        write &&
        t && (
          <div className="stack" style={{ gap: 8 }}>
            <Textarea value={reply} onChange={(e) => setReply(e.target.value)} placeholder="Note ou réponse au demandeur…" rows={3} />
            <div className="row">
              <Select
                aria-label="Visibilité"
                style={{ width: 'auto' }}
                value={internal ? 'internal' : 'public'}
                onChange={(e) => setInternal(e.target.value === 'internal')}
                options={[
                  { value: 'internal', label: 'Note interne' },
                  { value: 'public', label: 'Réponse au demandeur' },
                ]}
              />
              <span className="spacer" />
              <Button
                variant="primary"
                busy={busy}
                disabled={!reply.trim()}
                onClick={() =>
                  run(() => api.post(`/api/tickets/${id}/comments`, { body: reply, internal, status: '' }), internal ? 'Note ajoutée' : 'Réponse envoyée').then(() => {
                    setReply('')
                    r.reload()
                  })
                }
              >
                Envoyer
              </Button>
            </div>
          </div>
        )
      }
    >
      {!r.data && !r.error && <Loading />}
      <ErrorBox error={r.error} onRetry={r.reload} />
      {t && (
        <div className="stack">
          {write && (
            <div className="row">
              {t.assignee_id !== user?.id && (
                <Button icon="user" busy={busy} onClick={() => put({ assignee_id: user?.id }, `${t.ref} vous est assigné`)}>
                  M’assigner
                </Button>
              )}
              {t.status === 'new' && (
                <Button busy={busy} onClick={() => put({ status: 'in_progress' }, `${t.ref} pris en charge`)}>
                  Prendre en charge
                </Button>
              )}
              <Select
                aria-label="Assigné à"
                style={{ width: 'auto' }}
                value={t.assignee_id ?? ''}
                onChange={(e) => put({ assignee_id: e.target.value }, `${t.ref} assigné`)}
                options={[{ value: '', label: 'Non assigné' }, ...(users.data ?? []).filter((u: any) => u.can_assign || u.id === t.assignee_id).map((u: any) => ({ value: u.id, label: u.display_name || u.username }))]}
              />
            </div>
          )}
          <KV
            items={[
              ['Demandeur', t.requester_name || '—'],
              ['File', t.queue_name],
              ['Catégorie', t.category],
              ['Créé', <span title={dateTime(t.created_at)}>{ago(t.created_at)}</span>],
              ['Échéance', t.resolve_due && <span className="mono">{dateTime(t.resolve_due)}</span>],
              ['CI', (r.data.cis ?? []).length ? <span className="row">{r.data.cis.map((c: any) => <CILink key={c.id} id={c.id} name={c.name} />)}</span> : null],
            ]}
          />
          <section>
            <h3 className="drawer-section">Description</h3>
            <p style={{ whiteSpace: 'pre-wrap' }}>{t.description || <span className="muted">Pas de description.</span>}</p>
          </section>
          <section>
            <h3 className="drawer-section">Derniers échanges</h3>
            {comments.length === 0 && <p className="muted">Aucun échange.</p>}
            <div className="thread">
              {comments.slice(-5).map((c) => (
                <div key={c.id} className={`msg msg-${c.kind} ${c.from_user ? 'msg-staff' : 'msg-requester'}`}>
                  <div className="msg-head">
                    <strong>{c.kind === 'system' ? 'Régie' : c.author_name}</strong>
                    <span className="muted small">{ago(c.ts)}</span>
                  </div>
                  <div className="msg-body">{c.body}</div>
                </div>
              ))}
            </div>
          </section>
        </div>
      )}
    </Drawer>
  )
}
