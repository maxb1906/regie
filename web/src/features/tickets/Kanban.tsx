import { useState, type DragEvent } from 'react'
import { Link } from 'react-router-dom'
import { api, qs, type Paged } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { ago } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { Button, ErrorBox, Field, Modal, Notice, Textarea, useAction } from '@/components/ui'
import { Priority, Sla, ticketType } from '@/components/itsm'

/** Colonnes du tableau (incidents et demandes) : statuts regroupés. */
export const columns = [
  { id: 'new', label: 'Nouveaux', statuses: ['new'], target: 'new' },
  { id: 'pending_approval', label: 'En approbation', statuses: ['pending_approval'], target: '' },
  { id: 'in_progress', label: 'En cours', statuses: ['in_progress'], target: 'in_progress' },
  { id: 'waiting', label: 'En attente', statuses: ['waiting_requester', 'waiting_third'], target: 'waiting_requester' },
  { id: 'resolved', label: 'Résolus', statuses: ['resolved'], target: 'resolved' },
]

/** Déplacement autorisé (mêmes règles que le serveur pour les incidents et demandes). */
export function canMove(from: string, toCol: (typeof columns)[number]): boolean {
  if (!toCol.target || toCol.statuses.includes(from)) return false
  if (from === 'pending_approval') return false
  return true
}

export function Kanban({ filters }: { filters: Record<string, string> }) {
  const { can } = useAuth()
  const write = can('tickets.write')
  const status = columns.flatMap((c) => c.statuses).join(',')
  const r = useApi<Paged<any>>(`/api/tickets${qs({ ...filters, status, per_page: 500, sort: 'priority', dir: 'asc' })}`, { interval: 60000 })
  const [drag, setDrag] = useState<any>(null)
  const [over, setOver] = useState('')
  const [resolve, setResolve] = useState<any>(null)
  const [error, setError] = useState<any>(null)
  const { run, busy } = useAction()
  const rows = r.data?.items ?? []

  const move = async (t: any, col: (typeof columns)[number], resolution?: string) => {
    setError(null)
    try {
      await api.put(`/api/tickets/${t.id}`, resolution ? { status: col.target, resolution } : { status: col.target })
      r.reload()
    } catch (e) {
      setError(e)
    }
  }
  const request = (t: any, col: (typeof columns)[number]) => {
    if (!canMove(t.status, col)) return
    if (col.target === 'resolved' && !t.resolution) setResolve({ t, col, text: '' })
    else move(t, col)
  }
  const drop = (col: (typeof columns)[number]) => (e: DragEvent) => {
    e.preventDefault()
    setOver('')
    const t = drag
    setDrag(null)
    if (t) request(t, col)
  }
  const visible = columns.filter((c) => c.id !== 'pending_approval' || rows.some((t) => t.status === 'pending_approval'))

  return (
    <div className="stack">
      <ErrorBox error={r.error ?? error} onRetry={r.error ? r.reload : undefined} />
      {r.data && r.data.total > rows.length && <Notice tone="warn">{r.data.total} tickets : seuls les {rows.length} plus prioritaires sont affichés. Affinez les filtres.</Notice>}
      <div className="kanban" role="list" aria-label="Tableau des tickets">
        {visible.map((col) => {
          const cards = rows.filter((t) => col.statuses.includes(t.status))
          const allowed = drag ? canMove(drag.status, col) : false
          return (
            <section
              key={col.id}
              role="listitem"
              aria-label={col.label}
              className={`kanban-col ${drag && over === col.id ? (allowed ? 'drop-ok' : 'drop-no') : ''}`}
              onDragOver={(e) => {
                if (drag && allowed) e.preventDefault()
                setOver(col.id)
              }}
              onDragLeave={() => setOver((o) => (o === col.id ? '' : o))}
              onDrop={drop(col)}
            >
              <div className="kanban-head">
                <span>{col.label}</span>
                <span className="badge badge-muted">{cards.length}</span>
              </div>
              <div className="kanban-list">
                {cards.map((t) => (
                  <div
                    key={t.id}
                    className="kanban-card"
                    draggable={write && t.status !== 'pending_approval'}
                    aria-grabbed={drag?.id === t.id}
                    onDragStart={(e) => {
                      e.dataTransfer.effectAllowed = 'move'
                      e.dataTransfer.setData('text/plain', t.id)
                      setDrag(t)
                    }}
                    onDragEnd={() => {
                      setDrag(null)
                      setOver('')
                    }}
                  >
                    <div className="row" style={{ justifyContent: 'space-between' }}>
                      <span className="mono small">{t.ref}</span>
                      <Priority p={t.priority} />
                    </div>
                    <Link className="title" to={`/tickets/${t.id}`} draggable={false}>
                      {t.title}
                    </Link>
                    <div className="cell-sub">
                      {ticketType[t.type]}
                      {t.requester_name && ` · ${t.requester_name}`}
                    </div>
                    <div className="row small" style={{ justifyContent: 'space-between', marginTop: 4 }}>
                      <span className="muted">{t.assignee_name ?? t.queue_name ?? 'Non assigné'}</span>
                      {t.sla && t.sla !== 'ok' ? <Sla s={t.sla} due={t.resolve_due} /> : <span className="muted">{ago(t.updated_at)}</span>}
                    </div>
                    {write && t.status !== 'pending_approval' && (
                      <select
                        className="input select kanban-move"
                        aria-label={`Déplacer ${t.ref}`}
                        value=""
                        onChange={(e) => {
                          const c = columns.find((x) => x.id === e.target.value)
                          if (c) request(t, c)
                        }}
                      >
                        <option value="">Déplacer vers…</option>
                        {columns.filter((c) => canMove(t.status, c)).map((c) => (
                          <option key={c.id} value={c.id}>
                            {c.label}
                          </option>
                        ))}
                      </select>
                    )}
                  </div>
                ))}
                {cards.length === 0 && <p className="muted small" style={{ textAlign: 'center' }}>{r.loading ? 'Chargement…' : 'Aucun ticket'}</p>}
              </div>
            </section>
          )
        })}
      </div>
      {write && <p className="muted small">Glissez une carte d’une colonne à l’autre, ou utilisez « Déplacer vers… », pour changer son statut. Les demandes en approbation ne se déplacent pas.</p>}
      {resolve && (
        <Modal
          title={`Résoudre ${resolve.t.ref}`}
          onClose={() => setResolve(null)}
          footer={
            <>
              <Button onClick={() => setResolve(null)}>Annuler</Button>
              <Button
                variant="primary"
                busy={busy}
                disabled={!resolve.text.trim()}
                onClick={() => run(async () => { await move(resolve.t, resolve.col, resolve.text.trim()); setResolve(null) })}
              >
                Résoudre
              </Button>
            </>
          }
        >
          <Field label="Résolution" hint="Visible par le demandeur.">
            <Textarea autoFocus rows={4} value={resolve.text} onChange={(e) => setResolve({ ...resolve, text: e.target.value })} />
          </Field>
        </Modal>
      )}
    </div>
  )
}
