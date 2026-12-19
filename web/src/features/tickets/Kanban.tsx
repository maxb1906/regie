import { useMemo, useState, type DragEvent } from 'react'
import { Link } from 'react-router-dom'
import { api, qs, type Paged } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { ago } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { ErrorBox, Notice } from '@/components/ui'
import { Priority, Sla, TicketType, useTicketConfig } from '@/components/itsm'
import { askedFields, Tags, TransitionModal, type Choice } from './parts'
import { columnsFor, moveTo, type Column } from './columns'

export function Kanban({ filters }: { filters: Record<string, string> }) {
  const { can } = useAuth()
  const cfg = useTicketConfig()
  const write = can('tickets.write')
  const columns = useMemo(() => columnsFor(cfg?.kanban, cfg?.workflows ?? {}), [cfg])
  const r = useApi<Paged<any>>(`/api/tickets${qs({ ...filters, status: 'all', status_category: 'new,open,waiting,resolved', per_page: 500, sort: 'priority', dir: 'asc' })}`, { interval: 60000 })
  const [drag, setDrag] = useState<any>(null)
  // Détail du ticket tenu : ses transitions disent où il peut aller.
  const [held, setHeld] = useState<any>(null)
  const [over, setOver] = useState('')
  const [ask, setAsk] = useState<{ data: any; choice: Choice } | null>(null)
  const [error, setError] = useState<any>(null)
  const rows = r.data?.items ?? []

  const request = async (t: any, col: Column) => {
    if (col.locked || col.has(t)) return
    setError(null)
    try {
      const data = held?.ticket?.id === t.id ? held : await api.get(`/api/tickets/${t.id}`)
      const c = moveTo(data.transitions ?? [], col) as Choice | undefined
      if (!c) throw new Error(`${t.ref} : aucune transition vers « ${col.label} » depuis « ${data.ticket.status_label} »`)
      if (!c.allowed) throw new Error(`${t.ref} : ${c.reason}`)
      if (askedFields(cfg, data.ticket, c, data).length || c.approval) return setAsk({ data, choice: c })
      await api.put(`/api/tickets/${t.id}`, { transition: c.key })
      r.reload()
    } catch (e) {
      setError(e)
    }
  }
  const drop = (col: Column) => (e: DragEvent) => {
    e.preventDefault()
    setOver('')
    const t = drag
    setDrag(null)
    if (t) request(t, col)
  }
  const allowed = (col: Column) => {
    if (!drag || col.locked || col.has(drag)) return false
    return held?.ticket?.id === drag.id ? !!moveTo(held.transitions ?? [], col)?.allowed : true
  }
  const visible = columns.filter((c) => !c.locked || rows.some((t) => c.has(t)))
  const shown = rows.filter((t) => columns.some((c) => c.has(t)))

  return (
    <div className="stack">
      <ErrorBox error={r.error ?? error} onRetry={r.error ? r.reload : undefined} />
      {r.data && r.data.total > rows.length && <Notice tone="warn">{r.data.total} tickets : seuls les {rows.length} plus prioritaires sont affichés. Affinez les filtres.</Notice>}
      {cfg?.kanban.mode === 'workflow' && shown.length < rows.length && (
        <Notice>
          Ce tableau suit le workflow « {cfg.workflows[cfg.kanban.workflow ?? '']?.label} » : {rows.length - shown.length} ticket(s) d’autres workflows n’y figurent pas.
        </Notice>
      )}
      <div className="kanban" role="list" aria-label="Tableau des tickets">
        {visible.map((col) => {
          const cards = rows.filter((t) => col.has(t))
          return (
            <section
              key={col.id}
              role="listitem"
              aria-label={col.label}
              className={`kanban-col ${drag && over === col.id ? (allowed(col) ? 'drop-ok' : 'drop-no') : ''}`}
              onDragOver={(e) => {
                if (allowed(col)) e.preventDefault()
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
                    draggable={write && !col.locked}
                    aria-grabbed={drag?.id === t.id}
                    onDragStart={(e) => {
                      e.dataTransfer.effectAllowed = 'move'
                      e.dataTransfer.setData('text/plain', t.id)
                      setDrag(t)
                      setHeld(null)
                      api.get(`/api/tickets/${t.id}`).then(setHeld).catch(() => {})
                    }}
                    onDragEnd={() => {
                      setDrag(null)
                      setOver('')
                    }}
                  >
                    <div className="row" style={{ justifyContent: 'space-between' }}>
                      <span className="mono small">{t.ref}</span>
                      <Priority p={t.priority} t={t} />
                    </div>
                    <Link className="title" to={`/tickets/${t.id}`} draggable={false}>
                      {t.title}
                    </Link>
                    <Tags tags={t.tags} />
                    <div className="cell-sub">
                      <TicketType t={t} />
                      {col.label !== t.status_label && ` · ${t.status_label}`}
                      {t.requester_name && ` · ${t.requester_name}`}
                    </div>
                    <div className="row small" style={{ justifyContent: 'space-between', marginTop: 4 }}>
                      <span className="muted">{t.assignee_name ?? t.queue_name ?? 'Non assigné'}</span>
                      {t.sla && t.sla !== 'ok' ? <Sla s={t.sla} due={t.resolve_due} /> : <span className="muted">{ago(t.updated_at)}</span>}
                    </div>
                    {write && !col.locked && (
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
                        {columns
                          .filter((c) => !c.locked && c.id !== col.id)
                          .map((c) => (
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
      {ask && <TransitionModal data={ask.data} choice={ask.choice} onClose={() => setAsk(null)} onDone={r.reload} />}
    </div>
  )
}
