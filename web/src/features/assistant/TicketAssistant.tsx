import { useState } from 'react'
import { api } from '@/lib/api'
import { useAuth } from '@/app/auth'
import { Button, Input, Notice, Panel, useAction } from '@/components/ui'
import { Destination, useAssistant } from './common'

/** Panneau « Assistant IA » de la fiche ticket : rien n'est envoyé ni appliqué sans le technicien. */
export default function TicketAssistant({ ticket, reload }: { ticket: any; reload: () => void }) {
  const status = useAssistant()
  const { can } = useAuth()
  const write = can('tickets.write')
  const [summary, setSummary] = useState<string | null>(null)
  const [category, setCategory] = useState<{ category: string; current: string } | null>(null)
  const [hint, setHint] = useState('')
  const [drafted, setDrafted] = useState(false)
  const [truncated, setTruncated] = useState(false)
  const sum = useAction()
  const cat = useAction()
  const rep = useAction()
  const apply = useAction()
  if (!status?.enabled) return null
  const base = `/api/assistant/tickets/${ticket.id}`

  const doSummary = () =>
    sum.run(async () => {
      const r = await api.post<any>(`${base}/summary`, {})
      setSummary(r.text)
      setTruncated(!!r.truncated)
    })
  const doCategory = () =>
    cat.run(async () => {
      const r = await api.post<any>(`${base}/category`, {})
      setCategory({ category: r.category, current: r.current })
    })
  const doReply = () =>
    rep.run(async () => {
      const r = await api.post<any>(`${base}/reply`, { hint })
      setTruncated(!!r.truncated)
      window.dispatchEvent(new CustomEvent('regie:reply-draft', { detail: { ticketId: ticket.id, text: r.text, internal: false } }))
      setDrafted(true)
    })
  const doApply = () =>
    apply.run(async () => {
      await api.put(`/api/tickets/${ticket.id}`, { category: category!.category })
      setCategory(null)
      reload()
    }, 'Catégorie appliquée')

  return (
    <Panel title="Assistant IA">
      <div className="stack">
        <Destination status={status} />
        <div className="row">
          <Button icon="sparkle" busy={sum.busy} onClick={doSummary}>
            Résumer
          </Button>
          {write && (
            <Button busy={cat.busy} onClick={doCategory}>
              Proposer une catégorie
            </Button>
          )}
        </div>
        {summary && (
          <div className="stack">
            <div style={{ whiteSpace: 'pre-wrap' }}>{summary}</div>
            <div className="row">
              <Button variant="ghost" icon="copy" onClick={() => navigator.clipboard?.writeText(summary)}>
                Copier
              </Button>
              <Button variant="ghost" onClick={() => setSummary(null)}>
                Masquer
              </Button>
            </div>
          </div>
        )}
        {category && (
          <div className="row">
            <span>
              Catégorie proposée : <strong>{category.category}</strong>
            </span>
            {category.category === category.current ? (
              <span className="muted small">(déjà celle du ticket)</span>
            ) : (
              <Button variant="primary" busy={apply.busy} onClick={doApply}>
                Appliquer
              </Button>
            )}
            <Button variant="ghost" onClick={() => setCategory(null)}>
              Ignorer
            </Button>
          </div>
        )}
        {write && (
          <div className="stack">
            <Input value={hint} maxLength={500} onChange={(e) => setHint(e.target.value)} placeholder="Consigne pour le brouillon (facultatif) : demander une capture…" />
            <div className="row">
              <Button busy={rep.busy} onClick={doReply}>
                Brouillon de réponse
              </Button>
            </div>
            {drafted && <Notice tone="info">Brouillon inséré dans la zone de réponse : relisez-le avant l’envoi.</Notice>}
          </div>
        )}
        {truncated && <p className="muted small">Ticket très long : les messages les plus anciens n’ont pas été transmis.</p>}
      </div>
    </Panel>
  )
}
