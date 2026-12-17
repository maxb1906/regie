import { Suspense, useEffect, useRef, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { allTicketPanels } from '@/app/registry'
import { api, upload } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { bytes, dateTime } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { Badge, Button, Check, ErrorBox, Field, IconButton, Input, KV, Loading, Modal, Notice, PageHeader, Panel, Select, Textarea, useAction } from '@/components/ui'
import { JobStatus } from '@/components/ui'
import {
  changeType,
  CIPicker,
  Crit,
  downloadFile,
  impactOptions,
  Priority,
  riskLabel,
  Sla,
  TicketStatus,
  ticketStatus,
  ticketType,
  urgencyOptions,
  useTicketUsers,
} from '@/components/itsm'

const linkKind: Record<string, string> = { related: 'Lié', fix: 'Correctif', failure: 'Échec' }
const reviewResult: Record<string, string> = { success: 'Réussi', partial: 'Partiel', failed: 'Échec' }

function toLocalInput(v?: string | null) {
  if (!v) return ''
  const d = new Date(v)
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`
}

/** Actions de statut proposées selon le type et l'état. */
function nextStatuses(t: any): { to: string; label: string; primary?: boolean }[] {
  if (t.type === 'change') {
    switch (t.status) {
      case 'approved':
        return [{ to: 'in_progress', label: 'Démarrer la mise en œuvre', primary: true }, { to: 'cancelled', label: 'Annuler' }]
      case 'in_progress':
        return t.change_type === 'standard'
          ? [{ to: 'closed', label: 'Clore', primary: true }, { to: 'review', label: 'Passer en revue' }]
          : [{ to: 'review', label: 'Passer en revue', primary: true }]
      case 'review':
        return [{ to: 'closed', label: 'Clore', primary: true }, { to: 'in_progress', label: 'Reprendre' }]
      case 'draft':
        return [{ to: 'cancelled', label: 'Annuler' }]
      case 'rejected':
        return [{ to: 'closed', label: 'Clore' }]
      default:
        return []
    }
  }
  switch (t.status) {
    case 'new':
      return [{ to: 'in_progress', label: 'Prendre en charge', primary: true }, { to: 'resolved', label: 'Résoudre' }]
    case 'in_progress':
      return [
        { to: 'resolved', label: 'Résoudre', primary: true },
        { to: 'waiting_requester', label: 'Attendre le demandeur' },
        { to: 'waiting_third', label: 'Attendre un tiers' },
      ]
    case 'waiting_requester':
    case 'waiting_third':
      return [{ to: 'in_progress', label: 'Reprendre', primary: true }, { to: 'resolved', label: 'Résoudre' }]
    case 'resolved':
      return [{ to: 'closed', label: 'Clore', primary: true }, { to: 'in_progress', label: 'Rouvrir' }]
    case 'closed':
    case 'rejected':
      return [{ to: 'in_progress', label: 'Rouvrir' }]
    default:
      return []
  }
}

function Conversation({ data, write, onChange }: { data: any; write: boolean; onChange: () => void }) {
  const t = data.ticket
  const [body, setBody] = useState('')
  const [internal, setInternal] = useState(false)
  const [status, setStatus] = useState('')
  const [pct, setPct] = useState<number | null>(null)
  const fileRef = useRef<HTMLInputElement>(null)
  const { run, busy } = useAction()
  // Brouillon proposé par une autre fonctionnalité (assistant IA) : inséré, jamais envoyé seul.
  useEffect(() => {
    const on = (e: Event) => {
      const d = (e as CustomEvent<{ ticketId: string; text: string; internal?: boolean }>).detail
      if (d?.ticketId !== t.id) return
      setBody(d.text)
      setInternal(!!d.internal)
    }
    window.addEventListener('regie:reply-draft', on)
    return () => window.removeEventListener('regie:reply-draft', on)
  }, [t.id])
  const send = () =>
    run(async () => {
      await api.post(`/api/tickets/${t.id}/comments`, { body, internal, status })
      setBody('')
      setStatus('')
      onChange()
    }, internal ? 'Note interne ajoutée' : 'Réponse envoyée')
  const attach = (file: File) => {
    const fd = new FormData()
    fd.append('file', file)
    setPct(0)
    upload(`/api/tickets/${t.id}/attachments${internal ? '?internal=1' : ''}`, fd, setPct)
      .then(onChange)
      .catch((e) => alert(e.message))
      .finally(() => setPct(null))
  }
  return (
    <Panel title="Échanges">
      <div className="thread">
        {data.comments.length === 0 && <p className="muted">Aucun échange pour l’instant.</p>}
        {data.comments.map((c: any) => (
          <div key={c.id} className={`msg msg-${c.kind} ${c.from_user ? 'msg-staff' : 'msg-requester'}`}>
            <div className="msg-head">
              <strong>{c.kind === 'system' ? 'Régie' : c.author_name}</strong>
              {c.kind === 'internal' && <Badge tone="warn">note interne</Badge>}
              <span className="muted small">{dateTime(c.ts)}</span>
            </div>
            <div className="msg-body">{c.body}</div>
          </div>
        ))}
      </div>
      {data.attachments.length > 0 && (
        <div className="chips" style={{ marginTop: 12 }}>
          {data.attachments.map((a: any) => (
            <button key={a.id} className="chip" onClick={() => downloadFile(`/api/tickets/${t.id}/attachments/${a.id}`, a.file_name)} title={`${a.uploaded_by} · ${dateTime(a.created_at)}`}>
              📎 {a.file_name} <span className="muted small">{bytes(a.size_bytes)}</span> {a.internal && <Badge tone="warn">interne</Badge>}
            </button>
          ))}
        </div>
      )}
      {write && (
        <div className="stack" style={{ marginTop: 16 }}>
          <Textarea rows={4} value={body} onChange={(e) => setBody(e.target.value)} placeholder={internal ? 'Note visible des techniciens uniquement…' : 'Réponse visible du demandeur (envoyée par e-mail)…'} />
          <div className="row">
            <Check label="Note interne" checked={internal} onChange={setInternal} />
            {t.type !== 'change' && (
              <Select
                aria-label="Changer le statut"
                style={{ width: 'auto' }}
                value={status}
                onChange={(e) => setStatus(e.target.value)}
                options={[{ value: '', label: 'Statut inchangé' }, ...nextStatuses(t).filter((s) => s.to !== 'resolved' && s.to !== 'closed').map((s) => ({ value: s.to, label: `Puis : ${s.label.toLowerCase()}` }))]}
              />
            )}
            <span className="spacer" />
            <input ref={fileRef} type="file" hidden onChange={(e) => e.target.files?.[0] && attach(e.target.files[0])} />
            <Button icon="upload" busy={pct !== null} onClick={() => fileRef.current?.click()}>
              {pct !== null ? `${pct} %` : 'Joindre'}
            </Button>
            <Button variant="primary" busy={busy} disabled={!body.trim()} onClick={send}>
              {internal ? 'Ajouter la note' : 'Répondre'}
            </Button>
          </div>
        </div>
      )}
    </Panel>
  )
}

function ChangePanel({ data, onChange }: { data: any; onChange: () => void }) {
  const { can, user } = useAuth()
  const t = data.ticket
  const [edit, setEdit] = useState(false)
  const [decide, setDecide] = useState<'approved' | 'rejected' | null>(null)
  const [comment, setComment] = useState('')
  const { run, busy } = useAction()
  const impact = t.impact_analysis && typeof t.impact_analysis === 'object' ? t.impact_analysis : null
  const mine = data.approvals.find((a: any) => a.approver_id === user?.id && a.decision === 'pending' && a.kind === 'cab')
  const editable = ['draft', 'rejected'].includes(t.status) && can('tickets.write')
  const [ct, label] = changeType[t.change_type] ?? ['muted', t.change_type]
  return (
    <>
      <Panel
        title={
          <>
            Changement <Badge tone={ct}>{label}</Badge>
          </>
        }
        actions={
          <>
            {editable && (
              <Button icon="edit" onClick={() => setEdit(true)}>
                Modifier le plan
              </Button>
            )}
            {editable && t.status === 'draft' && (
              <Button variant="primary" icon="approval" busy={busy} onClick={() => run(() => api.post(`/api/changes/${t.id}/submit`), 'Changement soumis au CAB').then(onChange)}>
                Soumettre au CAB
              </Button>
            )}
          </>
        }
      >
        <div className="stack">
          <KV
            items={[
              ['Fenêtre', t.planned_start ? `${dateTime(t.planned_start)} → ${dateTime(t.planned_end)}` : 'À planifier'],
              ['Risque', riskLabel[t.risk] ?? t.risk],
              ['Approbation', t.approval_state || '—'],
              ['Dérogation au gel', t.freeze_override ? 'Oui' : 'Non'],
            ]}
          />
          {[
            ['Justification', t.justification],
            ['Plan de mise en œuvre', t.impl_plan],
            ['Plan de retour arrière', t.backout_plan],
            ['Plan de test', t.test_plan],
          ].map(([k, v]) => (
            <div key={k}>
              <h3 className="small muted">{k}</h3>
              <p style={{ whiteSpace: 'pre-wrap' }}>{v || <span className="muted">—</span>}</p>
            </div>
          ))}
          {(t.status === 'review' || t.status === 'closed') && (
            <div>
              <h3 className="small muted">Revue post-implémentation {t.review_result && <Badge tone={t.review_result === 'success' ? 'ok' : t.review_result === 'failed' ? 'bad' : 'warn'}>{reviewResult[t.review_result]}</Badge>}</h3>
              <p style={{ whiteSpace: 'pre-wrap' }}>{t.review || <span className="muted">À rédiger</span>}</p>
              {t.status === 'review' && <ReviewForm t={t} onChange={onChange} />}
            </div>
          )}
        </div>
      </Panel>
      {(data.conflicts?.length > 0 || data.freezes?.length > 0) && (
        <Notice tone="warn">
          <div className="stack">
            {data.freezes?.map((f: any) => (
              <span key={f.id}>
                Période de gel « {f.name} » du {dateTime(f.starts_at)} au {dateTime(f.ends_at)}. {f.reason}
              </span>
            ))}
            {data.conflicts?.map((c: any) => (
              <span key={c.id}>
                Conflit avec <Link className="link" to={`/tickets/${c.id}`}>{c.ref}</Link> ({c.title}) sur {c.cis?.join(', ')}.
              </span>
            ))}
          </div>
        </Notice>
      )}
      <Panel
        title="Analyse d’impact"
        actions={
          <Button icon="refresh" busy={busy} onClick={() => run(() => api.post(`/api/changes/${t.id}/impact`)).then(onChange)}>
            Recalculer
          </Button>
        }
      >
        {!impact ? (
          <p className="muted">Ajoutez les CI concernés puis recalculez.</p>
        ) : (
          <div className="stack">
            <p>
              {impact.impacted?.length ?? 0} CI impacté(s){impact.max_criticality && <> · criticité maximale <Crit c={impact.max_criticality} /></>}
            </p>
            {impact.services?.length > 0 && (
              <div className="chips">
                {impact.services.map((s: any) => (
                  <Link key={s.id} className="chip" to={`/cmdb/ci/${s.id}`}>
                    {s.name}
                  </Link>
                ))}
              </div>
            )}
            {impact.impacted?.length > 0 && (
              <ul className="list-plain small">
                {impact.impacted.slice(0, 20).map((x: any) => (
                  <li key={x.id}>
                    <Link className="link" to={`/cmdb/ci/${x.id}`}>{x.name}</Link> <span className="muted">{(x.path ?? []).join(' › ')}</span>
                  </li>
                ))}
              </ul>
            )}
          </div>
        )}
      </Panel>
      {data.approvals.some((a: any) => a.kind === 'cab') && (
        <Panel
          title="Décisions du CAB"
          actions={
            mine &&
            t.status === 'assessment' && (
              <>
                <Button variant="primary" icon="check" onClick={() => setDecide('approved')}>
                  Approuver
                </Button>
                <Button variant="danger" onClick={() => setDecide('rejected')}>
                  Refuser
                </Button>
              </>
            )
          }
        >
          <Approvals list={data.approvals.filter((a: any) => a.kind === 'cab')} />
        </Panel>
      )}
      {edit && <ChangePlanForm t={t} onClose={() => setEdit(false)} onSaved={onChange} />}
      {decide && (
        <Modal
          title={decide === 'approved' ? 'Approuver le changement' : 'Refuser le changement'}
          size="sm"
          onClose={() => setDecide(null)}
          footer={
            <Button
              variant={decide === 'approved' ? 'primary' : 'danger'}
              busy={busy}
              disabled={decide === 'rejected' && !comment.trim()}
              onClick={() => run(() => api.post(`/api/changes/${t.id}/decision`, { decision: decide, comment }), 'Décision enregistrée').then(() => { setDecide(null); onChange() })}
            >
              Confirmer
            </Button>
          }
        >
          <Field label={decide === 'rejected' ? 'Motif du refus (obligatoire)' : 'Commentaire'}>
            <Textarea value={comment} onChange={(e) => setComment(e.target.value)} />
          </Field>
        </Modal>
      )}
    </>
  )
}

function ReviewForm({ t, onChange }: { t: any; onChange: () => void }) {
  const [review, setReview] = useState(t.review ?? '')
  const [result, setResult] = useState(t.review_result || 'success')
  const { run, busy } = useAction()
  return (
    <div className="stack">
      <Textarea value={review} onChange={(e) => setReview(e.target.value)} placeholder="Déroulement, écarts, enseignements…" />
      <div className="row">
        <Select value={result} onChange={(e) => setResult(e.target.value)} options={Object.entries(reviewResult).map(([value, label]) => ({ value, label }))} style={{ width: 'auto' }} />
        <Button busy={busy} onClick={() => run(() => api.put(`/api/tickets/${t.id}`, { review, review_result: result }), 'Revue enregistrée').then(onChange)}>
          Enregistrer la revue
        </Button>
      </div>
    </div>
  )
}

function ChangePlanForm({ t, onClose, onSaved }: { t: any; onClose: () => void; onSaved: () => void }) {
  const { can } = useAuth()
  const [v, setV] = useState<any>({
    justification: t.justification,
    impl_plan: t.impl_plan,
    backout_plan: t.backout_plan,
    test_plan: t.test_plan,
    risk: t.risk || 'medium',
    planned_start: toLocalInput(t.planned_start),
    planned_end: toLocalInput(t.planned_end),
    freeze_override: t.freeze_override,
  })
  const { run, busy } = useAction()
  const set = (k: string, x: any) => setV((o: any) => ({ ...o, [k]: x }))
  return (
    <Modal
      title="Plan du changement"
      size="lg"
      onClose={onClose}
      footer={
        <Button
          variant="primary"
          busy={busy}
          onClick={() =>
            run(async () => {
              const body: any = { justification: v.justification, impl_plan: v.impl_plan, backout_plan: v.backout_plan, test_plan: v.test_plan, risk: v.risk }
              if (v.planned_start && v.planned_end) {
                body.planned_start = new Date(v.planned_start).toISOString()
                body.planned_end = new Date(v.planned_end).toISOString()
              } else body.clear_window = true
              if (can('changes.approve') && v.freeze_override !== t.freeze_override) body.freeze_override = v.freeze_override
              await api.put(`/api/tickets/${t.id}`, body)
              onSaved()
              onClose()
            }, 'Plan enregistré')
          }
        >
          Enregistrer
        </Button>
      }
    >
      <div className="form-grid">
        <Field label="Début prévu">
          <Input type="datetime-local" value={v.planned_start} onChange={(e) => set('planned_start', e.target.value)} />
        </Field>
        <Field label="Fin prévue">
          <Input type="datetime-local" value={v.planned_end} onChange={(e) => set('planned_end', e.target.value)} />
        </Field>
        <Field label="Risque">
          <Select value={v.risk} onChange={(e) => set('risk', e.target.value)} options={Object.entries(riskLabel).map(([value, label]) => ({ value, label }))} />
        </Field>
        {can('changes.approve') && (
          <div className="field">
            <Check label="Dérogation à la période de gel" checked={v.freeze_override} onChange={(x) => set('freeze_override', x)} />
          </div>
        )}
        {[
          ['justification', 'Justification'],
          ['impl_plan', 'Plan de mise en œuvre'],
          ['backout_plan', 'Plan de retour arrière'],
          ['test_plan', 'Plan de test'],
        ].map(([k, l]) => (
          <Field key={k} label={l} wide>
            <Textarea value={v[k]} onChange={(e) => set(k, e.target.value)} />
          </Field>
        ))}
      </div>
    </Modal>
  )
}

function Approvals({ list }: { list: any[] }) {
  return (
    <ul className="list-plain">
      {list.map((a) => (
        <li key={a.id} className="row">
          <strong>{a.approver}</strong>
          <Badge tone={a.decision === 'approved' ? 'ok' : a.decision === 'rejected' ? 'bad' : 'muted'}>
            {{ approved: 'approuvé', rejected: 'refusé', pending: 'en attente', skipped: 'non requis' }[a.decision as string] ?? a.decision}
          </Badge>
          {a.decided_at && <span className="muted small">{dateTime(a.decided_at)}</span>}
          {a.comment && <span className="small">« {a.comment} »</span>}
        </li>
      ))}
    </ul>
  )
}

function Tasks({ data, write, onChange }: { data: any; write: boolean; onChange: () => void }) {
  const t = data.ticket
  const [title, setTitle] = useState('')
  const { run } = useAction()
  if (t.type !== 'request' && data.tasks.length === 0) return null
  return (
    <Panel title="Tâches">
      <ul className="list-plain">
        {data.tasks.map((k: any) => (
          <li key={k.id} className="row">
            <input
              type="checkbox"
              aria-label="Terminée"
              checked={k.status === 'done'}
              disabled={!write || k.status === 'cancelled'}
              onChange={(e) => run(() => api.put(`/api/tickets/${t.id}/tasks/${k.id}`, { status: e.target.checked ? 'done' : 'open' })).then(onChange)}
            />
            <span style={{ textDecoration: k.status !== 'open' ? 'line-through' : undefined }}>{k.title}</span>
            <span className="muted small">{k.queue_name ?? ''}</span>
            {k.done_by && <span className="muted small">par {k.done_by}</span>}
          </li>
        ))}
      </ul>
      {write && (
        <div className="row" style={{ marginTop: 8 }}>
          <Input value={title} onChange={(e) => setTitle(e.target.value)} placeholder="Nouvelle tâche" />
          <Button disabled={!title.trim()} onClick={() => run(() => api.post(`/api/tickets/${t.id}/tasks`, { title })).then(() => { setTitle(''); onChange() })}>
            Ajouter
          </Button>
        </div>
      )}
    </Panel>
  )
}

function Side({ data, write, onChange }: { data: any; write: boolean; onChange: () => void }) {
  const { can, user } = useAuth()
  const t = data.ticket
  const users = useTicketUsers()
  const queues = useApi<any[]>('/api/tickets/queues')
  const settings = useApi<any>('/api/tickets/settings')
  const [link, setLink] = useState('')
  const [linkKindV, setLinkKind] = useState('related')
  const { run } = useAction()
  const put = (body: any, msg?: string) => run(() => api.put(`/api/tickets/${t.id}`, body), msg).then(onChange)
  const mineReq = data.approvals.find((a: any) => a.approver_id === user?.id && a.decision === 'pending' && a.kind === 'request')
  return (
    <div className="stack">
      {mineReq && t.status === 'pending_approval' && (
        <Panel title="Votre approbation est demandée">
          <div className="row">
            <Button variant="primary" icon="check" onClick={() => run(() => api.post(`/api/tickets/${t.id}/approvals/decision`, { decision: 'approved', comment: '' }), 'Demande approuvée').then(onChange)}>
              Approuver
            </Button>
            <Button
              variant="danger"
              onClick={() => {
                const c = prompt('Motif du refus')
                if (c !== null) run(() => api.post(`/api/tickets/${t.id}/approvals/decision`, { decision: 'rejected', comment: c }), 'Demande refusée').then(onChange)
              }}
            >
              Refuser
            </Button>
          </div>
        </Panel>
      )}
      <Panel title="Suivi">
        <div className="stack">
          <Field label="Assigné à">
            <Select
              disabled={!write}
              value={t.assignee_id ?? ''}
              onChange={(e) => put({ assignee_id: e.target.value }, 'Ticket assigné')}
              options={[{ value: '', label: 'Personne' }, ...(users.data ?? []).filter((u: any) => u.can_assign || u.id === t.assignee_id).map((u: any) => ({ value: u.id, label: u.display_name || u.username }))]}
            />
          </Field>
          {write && !t.assignee_id && user && (
            <Button variant="ghost" onClick={() => put({ assignee_id: user.id }, 'Ticket pris')}>
              M’assigner
            </Button>
          )}
          <Field label="File">
            <Select disabled={!write} value={t.queue_id ?? ''} onChange={(e) => put({ queue_id: e.target.value })} options={[{ value: '', label: '—' }, ...(queues.data ?? []).map((q) => ({ value: q.id, label: q.name }))]} />
          </Field>
          {t.type !== 'change' && (
            <>
              <Field label="Catégorie">
                <Select disabled={!write} value={t.category} onChange={(e) => put({ category: e.target.value })} options={[{ value: '', label: '—' }, ...(settings.data?.categories ?? []).map((c: string) => ({ value: c, label: c }))]} />
              </Field>
              <Field label="Impact">
                <Select disabled={!write} value={String(t.impact)} onChange={(e) => put({ impact: Number(e.target.value) })} options={impactOptions} />
              </Field>
              <Field label="Urgence">
                <Select disabled={!write} value={String(t.urgency)} onChange={(e) => put({ urgency: Number(e.target.value) })} options={urgencyOptions} />
              </Field>
            </>
          )}
          <KV
            items={[
              ['Demandeur', t.requester_contact_id ? <Link className="link" to={`/cmdb/contacts/${t.requester_contact_id}`}>{t.requester_name}</Link> : t.requester_name || '—'],
              ['E-mail', t.requester_email],
              ['Créé par', t.created_by_name],
              ['Origine', t.source],
              ['Créé le', dateTime(t.created_at)],
              ...(t.type !== 'change'
                ? ([
                    ['Prise en charge avant', t.respond_due ? <span style={{ color: t.respond_breached ? 'var(--alarme)' : undefined }}>{dateTime(t.respond_due)}</span> : '—'],
                    ['Résolution avant', t.resolve_due ? <span style={{ color: t.resolve_breached ? 'var(--alarme)' : undefined }}>{dateTime(t.resolve_due)}</span> : '—'],
                    ['Pris en charge le', t.responded_at ? dateTime(t.responded_at) : '—'],
                  ] as [string, any][])
                : []),
              ['Résolu le', t.resolved_at ? dateTime(t.resolved_at) : null],
              ['Parent', t.parent_id && <Link className="link" to={`/tickets/${t.parent_id}`}>{t.parent_ref}</Link>],
            ]}
          />
        </div>
      </Panel>
      <Panel title="CI concernés">
        <ul className="list-plain">
          {data.cis.map((c: any) => (
            <li key={c.id} className="row">
              {c.online != null && <span className={`dot dot-${c.online ? 'ok' : 'muted'}`} />}
              <Link className="link" to={`/cmdb/ci/${c.id}`}>
                {c.name}
              </Link>
              <span className="muted small">{c.class_label}</span>
              {c.machine_id && (
                <Link className="link small" to={`/machines/${c.machine_id}`}>
                  machine
                </Link>
              )}
              {write && <IconButton icon="close" label="Retirer" onClick={() => run(() => api.del(`/api/tickets/${t.id}/cis/${c.id}`)).then(onChange)} />}
            </li>
          ))}
        </ul>
        {write && <CIPicker value={null} exclude={data.cis.map((c: any) => c.id)} onChange={(c) => c && run(() => api.post(`/api/tickets/${t.id}/cis`, { ci_ids: [c.id] })).then(onChange)} />}
      </Panel>
      <Panel title="Tickets liés">
        <ul className="list-plain">
          {data.links.map((l: any) => (
            <li key={l.id} className="row">
              <Badge>{linkKind[l.kind] ?? l.kind}</Badge>
              <Link className="link" to={`/tickets/${l.id}`}>
                <span className="mono">{l.ref}</span> {l.title}
              </Link>
              <TicketStatus s={l.status} />
              {write && <IconButton icon="close" label="Retirer le lien" onClick={() => run(() => api.del(`/api/tickets/${t.id}/links/${l.id}`)).then(onChange)} />}
            </li>
          ))}
          {data.children.map((c: any) => (
            <li key={c.id} className="row">
              <Badge>Enfant</Badge>
              <Link className="link" to={`/tickets/${c.id}`}>
                <span className="mono">{c.ref}</span> {c.title}
              </Link>
              <TicketStatus s={c.status} />
            </li>
          ))}
        </ul>
        {write && (
          <div className="row" style={{ marginTop: 8 }}>
            <Input value={link} onChange={(e) => setLink(e.target.value)} placeholder="Référence (INC-…)" style={{ maxWidth: 160 }} />
            <Select value={linkKindV} onChange={(e) => setLinkKind(e.target.value)} options={Object.entries(linkKind).map(([value, label]) => ({ value, label }))} style={{ width: 'auto' }} />
            <Button disabled={!link.trim()} onClick={() => run(() => api.post(`/api/tickets/${t.id}/links`, { other: link.trim(), kind: linkKindV })).then(() => { setLink(''); onChange() })}>
              Lier
            </Button>
          </div>
        )}
      </Panel>
      {data.approvals.some((a: any) => a.kind === 'request') && (
        <Panel title="Approbations">
          <Approvals list={data.approvals.filter((a: any) => a.kind === 'request')} />
        </Panel>
      )}
      {data.actions.length > 0 && (
        <Panel title="Actions Régie">
          <ul className="list-plain small">
            {data.actions.map((a: any) => (
              <li key={a.id} className="row">
                {a.job_id ? <Link className="link" to={`/jobs/${a.job_id}`}>{a.label}</Link> : <span>{a.label}</span>}
                {a.hostname && <span className="muted">{a.hostname}</span>}
                {a.job_status && <JobStatus status={a.job_status} />}
                <span className="muted">{dateTime(a.created_at)}</span>
              </li>
            ))}
          </ul>
        </Panel>
      )}
      {allTicketPanels.filter((p) => !p.perm || can(p.perm)).map((p) => (
        <Suspense key={p.id} fallback={null}>
          <p.component ticket={t} reload={onChange} />
        </Suspense>
      ))}
      {can('tickets.write') && t.type === 'incident' && <IncidentToChange t={t} />}
    </div>
  )
}

function IncidentToChange({ t }: { t: any }) {
  const nav = useNavigate()
  const { run, busy } = useAction()
  return (
    <Button
      icon="change"
      busy={busy}
      onClick={() => run(() => api.post(`/api/tickets/${t.id}/change`, { change_type: 'normal' }), 'Changement correctif créé').then((c: any) => c && nav(`/tickets/${c.id}`))}
    >
      Créer un changement correctif
    </Button>
  )
}

function ResolveModal({ t, to, onClose, onDone }: { t: any; to: string; onClose: () => void; onDone: () => void }) {
  const [resolution, setResolution] = useState(t.resolution ?? '')
  const { run, busy } = useAction()
  return (
    <Modal
      title={to === 'resolved' ? 'Résoudre le ticket' : 'Clore le ticket'}
      size="sm"
      onClose={onClose}
      footer={
        <Button variant="primary" busy={busy} disabled={to === 'resolved' && !resolution.trim()} onClick={() => run(() => api.put(`/api/tickets/${t.id}`, { status: to, resolution }), 'Statut mis à jour').then(() => { onDone(); onClose() })}>
          Confirmer
        </Button>
      }
    >
      <Field label="Résolution" hint="Visible du demandeur, qui est prévenu par e-mail">
        <Textarea rows={5} value={resolution} onChange={(e) => setResolution(e.target.value)} />
      </Field>
    </Modal>
  )
}

function EditTitle({ t, onClose, onDone }: { t: any; onClose: () => void; onDone: () => void }) {
  const [title, setTitle] = useState(t.title)
  const [description, setDescription] = useState(t.description)
  const { run, busy } = useAction()
  return (
    <Modal
      title="Modifier le ticket"
      onClose={onClose}
      footer={
        <Button variant="primary" busy={busy} onClick={() => run(() => api.put(`/api/tickets/${t.id}`, { title, description }), 'Ticket enregistré').then(() => { onDone(); onClose() })}>
          Enregistrer
        </Button>
      }
    >
      <div className="stack">
        <Field label="Titre">
          <Input value={title} onChange={(e) => setTitle(e.target.value)} />
        </Field>
        <Field label="Description">
          <Textarea rows={8} value={description} onChange={(e) => setDescription(e.target.value)} />
        </Field>
      </div>
    </Modal>
  )
}

export default function TicketDetail() {
  const { id } = useParams()
  const { can } = useAuth()
  const r = useApi<any>(`/api/tickets/${id}`)
  const [resolve, setResolve] = useState<string | null>(null)
  const [edit, setEdit] = useState(false)
  const { run, busy } = useAction()
  if (r.loading && !r.data) return <Loading />
  if (r.error) return <ErrorBox error={r.error} onRetry={r.reload} />
  const data = r.data
  const t = data.ticket
  const write = can('tickets.write')
  const setStatus = (to: string) => {
    if (t.type !== 'change' && (to === 'resolved' || (to === 'closed' && !t.resolution))) return setResolve(to)
    run(() => api.put(`/api/tickets/${t.id}`, { status: to }), 'Statut mis à jour').then(r.reload)
  }
  const statusLabel = ticketStatus[t.status]?.[1] ?? t.status
  return (
    <div className="page">
      <PageHeader
        title={
          <>
            <span className="mono muted">{t.ref}</span> {t.title}
          </>
        }
        subtitle={
          <span className="row">
            {ticketType[t.type]} {t.type !== 'change' && <Priority p={t.priority} />} <TicketStatus s={t.status} /> {t.type !== 'change' && <Sla s={t.sla} due={t.resolve_due} />}
            {t.catalog_item_name && <span className="muted">· {t.catalog_item_name}</span>}
          </span>
        }
        actions={
          write && (
            <>
              <Button icon="edit" onClick={() => setEdit(true)}>
                Modifier
              </Button>
              {nextStatuses(t).map((s) => (
                <Button key={s.to} variant={s.primary ? 'primary' : 'default'} busy={busy} onClick={() => setStatus(s.to)}>
                  {s.label}
                </Button>
              ))}
            </>
          )
        }
      />
      <div className="ticket-layout">
        <div className="stack">
          <Panel title="Description">
            <p style={{ whiteSpace: 'pre-wrap' }}>{t.description || <span className="muted">Pas de description.</span>}</p>
            {t.form_data && Object.keys(t.form_data).length > 0 && (
              <KV items={Object.entries(t.form_data).map(([k, v]) => [k, typeof v === 'boolean' ? (v ? 'Oui' : 'Non') : Array.isArray(v) ? v.join(', ') : String(v)])} />
            )}
            {t.resolution && (
              <div style={{ marginTop: 12 }}>
                <h3 className="small muted">Résolution</h3>
                <p style={{ whiteSpace: 'pre-wrap' }}>{t.resolution}</p>
              </div>
            )}
            {t.alert_rule_id && <p className="muted small">Ouvert automatiquement par une règle d’alerte.</p>}
          </Panel>
          {t.type === 'change' && <ChangePanel data={data} onChange={r.reload} />}
          <Tasks data={data} write={write} onChange={r.reload} />
          <Conversation data={data} write={write} onChange={r.reload} />
        </div>
        <Side data={data} write={write} onChange={r.reload} />
      </div>
      {resolve && <ResolveModal t={t} to={resolve} onClose={() => setResolve(null)} onDone={r.reload} />}
      {edit && <EditTitle t={t} onClose={() => setEdit(false)} onDone={r.reload} />}
      <p className="muted small">
        Statut actuel : {statusLabel}. <Link className="link" to={t.type === 'change' ? '/changes' : '/tickets'}>← Retour à la liste</Link>
      </p>
    </div>
  )
}
