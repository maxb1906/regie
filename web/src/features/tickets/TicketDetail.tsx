import { Suspense, useEffect, useRef, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { allTicketPanels } from '@/app/registry'
import { api, upload } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { bytes, dateTime } from '@/lib/format'
import { useAuth } from '@/app/auth'
import { Badge, Button, Check, ErrorBox, Field, IconButton, Input, KV, Loading, Modal, Notice, PageHeader, Panel, Select, Textarea, useAction, type Tone } from '@/components/ui'
import { JobStatus } from '@/components/ui'
import { categoryOptions, CIPicker, ColorBadge, Crit, downloadFile, itemOptions, levelOptions, Priority, riskLabel, Sla, TicketStatus, typeLabel, useTicketConfig, useTicketUsers, Variant } from '@/components/itsm'
import { CustomPanel, DecisionModal, reviewResult, TagPicker, toLocalInput, Transitions, type Choice } from './parts'

const linkKind: Record<string, string> = { related: 'Lié', fix: 'Correctif', failure: 'Échec' }

/** Variables d'une réponse type remplies depuis la fiche ; le technicien relit avant d'envoyer. */
function fill(body: string, t: any) {
  const v: Record<string, any> = {
    ref: t.ref, title: t.title, description: t.description, type: t.type_label, type_min: String(t.type_label ?? '').toLowerCase(), status: t.status_label, priority: t.priority_short,
    priority_label: t.priority_label, category: t.category, queue: t.queue_name, assignee: t.assignee_name, requester: t.requester_name, creator: t.created_by_name, resolution: t.resolution,
  }
  return body.replace(/\{\{\s*ticket\.([a-z_]+)\s*\}\}/g, (m, k) => (k in v ? String(v[k] ?? '') : m))
}

function Conversation({ data, write, onChange }: { data: any; write: boolean; onChange: () => void }) {
  const t = data.ticket
  const cfg = useTicketConfig()
  const [body, setBody] = useState('')
  const [internal, setInternal] = useState(false)
  const [move, setMove] = useState('')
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
  // Une transition qui demande une saisie ou une approbation garde sa propre fenêtre.
  const moves: Choice[] = (data.transitions ?? []).filter((c: Choice) => c.allowed && !c.menu && !c.approval && !c.required.length)
  const canned = (cfg?.canned ?? []).filter((c) => !c.archived && (!c.types?.length || c.types.includes(t.type)))
  const send = () =>
    run(async () => {
      await api.post(`/api/tickets/${t.id}/comments`, { body, internal, transition: move })
      setBody('')
      setMove('')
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
            {moves.length > 0 && (
              <Select
                aria-label="Changer le statut"
                style={{ width: 'auto' }}
                value={move}
                onChange={(e) => setMove(e.target.value)}
                options={[{ value: '', label: 'Statut inchangé' }, ...moves.map((c) => ({ value: c.key, label: `Puis : ${c.label.toLowerCase()}` }))]}
              />
            )}
            {canned.length > 0 && (
              <Select
                aria-label="Insérer une réponse type"
                style={{ width: 'auto' }}
                value=""
                onChange={(e) => {
                  const c = canned.find((x) => x.key === e.target.value)
                  if (!c) return
                  setBody((b) => (b.trim() ? `${b}\n\n` : '') + fill(c.body, t))
                  setInternal(!!c.internal)
                }}
                options={[{ value: '', label: 'Réponse type…' }, ...canned.map((c) => ({ value: c.key, label: c.label }))]}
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

const approvalLabel: Record<string, string> = { pending: 'En attente', approved: 'Obtenue', rejected: 'Refusée' }

function ChangePanel({ data, onChange }: { data: any; onChange: () => void }) {
  const { can } = useAuth()
  const t = data.ticket
  const [edit, setEdit] = useState(false)
  const { run, busy } = useAction()
  const impact = t.impact_analysis && typeof t.impact_analysis === 'object' ? t.impact_analysis : null
  const editable = can('tickets.write') && (t.status_category === 'new' || t.status_purpose === 'rejected')
  return (
    <>
      <Panel
        title={
          <>
            {t.type_label} <Variant t={t} />
          </>
        }
        actions={
          <>
            {editable && (
              <Button icon="edit" onClick={() => setEdit(true)}>
                Modifier le plan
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
              ['Approbation', approvalLabel[t.approval_state] ?? (t.approval_state || '—')],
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
          {(t.status_purpose === 'review' || t.review || (t.status_category === 'closed' && !t.status_purpose)) && (
            <div>
              <h3 className="small muted">Revue post-implémentation {t.review_result && <Badge tone={t.review_result === 'success' ? 'ok' : t.review_result === 'failed' ? 'bad' : 'warn'}>{reviewResult[t.review_result]}</Badge>}</h3>
              <p style={{ whiteSpace: 'pre-wrap' }}>{t.review || <span className="muted">À rédiger</span>}</p>
              {t.status_purpose === 'review' && <ReviewForm t={t} onChange={onChange} />}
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
      {edit && <ChangePlanForm t={t} onClose={() => setEdit(false)} onSaved={onChange} />}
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

const decisionBadge: Record<string, [Tone, string]> = { approved: ['ok', 'approuvé'], rejected: ['bad', 'refusé'], pending: ['muted', 'en attente'], skipped: ['muted', 'non requis'] }

/** Étapes d'approbation : qui décide maintenant, qui a décidé, et les boutons de la personne attendue. */
function Approvals({ data, onChange }: { data: any; onChange: () => void }) {
  const { user } = useAuth()
  const t = data.ticket
  const [decide, setDecide] = useState<'approved' | 'rejected' | null>(null)
  if (!data.approvals.length) return null
  const mine = data.approvals.find((a: any) => a.approver_id === user?.id && a.decision === 'pending' && a.current)
  const steps = new Map<string, any[]>()
  for (const a of data.approvals) {
    const k = `${a.request_id}/${a.step}`
    steps.set(k, [...(steps.get(k) ?? []), a])
  }
  return (
    <Panel
      title={mine ? 'Votre approbation est demandée' : 'Approbations'}
      actions={
        mine && (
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
      <div className="stack">
        {[...steps.entries()].map(([k, list]) => (
          <div key={k}>
            <h3 className="small muted">
              {list[0].step_label || 'Approbation'} {list[0].current && <Badge tone="warn">décision attendue</Badge>}
            </h3>
            <ul className="list-plain">
              {list.map((a) => {
                const [tone, label] = decisionBadge[a.decision] ?? ['muted', a.decision]
                return (
                  <li key={a.id} className="row">
                    <strong>{a.approver}</strong>
                    <Badge tone={tone}>{label}</Badge>
                    {a.decided_at && <span className="muted small">{dateTime(a.decided_at)}</span>}
                    {a.comment && <span className="small">« {a.comment} »</span>}
                  </li>
                )
              })}
            </ul>
          </div>
        ))}
      </div>
      {decide && <DecisionModal ticket={t} decision={decide} onClose={() => setDecide(null)} onDone={onChange} />}
    </Panel>
  )
}

function Tasks({ data, write, onChange }: { data: any; write: boolean; onChange: () => void }) {
  const t = data.ticket
  const [title, setTitle] = useState('')
  const { run } = useAction()
  if (!t.catalog_item_id && t.type !== 'request' && data.tasks.length === 0) return null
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
  const cfg = useTicketConfig()
  const users = useTicketUsers()
  const [force, setForce] = useState(false)
  const [link, setLink] = useState('')
  const [linkKindV, setLinkKind] = useState('related')
  const { run } = useAction()
  const put = (body: any, msg?: string) => run(() => api.put(`/api/tickets/${t.id}`, body), msg).then(onChange)
  return (
    <div className="stack">
      <Approvals data={data} onChange={onChange} />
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
            <Select disabled={!write} value={t.queue_id ?? ''} onChange={(e) => put({ queue_id: e.target.value })} options={[{ value: '', label: '—' }, ...(cfg?.queues ?? []).filter((q) => q.id === t.queue_id || (!q.archived && (!q.types.length || q.types.includes(t.type)))).map((q) => ({ value: q.id, label: q.label }))]} />
          </Field>
          <Field label="Catégorie">
            <Select disabled={!write} value={t.category_key || ''} onChange={(e) => put({ category: e.target.value })} options={categoryOptions(cfg, t.type, t.category_key)} />
          </Field>
          {!t.planned && (
            <>
              <Field label="Impact">
                <Select disabled={!write} value={String(t.impact)} onChange={(e) => put({ impact: Number(e.target.value) })} options={levelOptions(cfg?.impacts, t.impact)} />
              </Field>
              <Field label="Urgence">
                <Select disabled={!write} value={String(t.urgency)} onChange={(e) => put({ urgency: Number(e.target.value) })} options={levelOptions(cfg?.urgencies, t.urgency)} />
              </Field>
              <div className="field">
                <span className="field-label">Priorité</span>
                <div className="row">
                  <ColorBadge color={t.priority_color}>{t.priority_label}</ColorBadge>
                  {write && !t.priority_forced && (
                    <button type="button" className="link-btn small" onClick={() => setForce(true)}>
                      Forcer…
                    </button>
                  )}
                  {write && t.priority_forced && (
                    <button type="button" className="link-btn small" onClick={() => put({ priority_auto: true }, 'Priorité recalculée')}>
                      Revenir au calcul
                    </button>
                  )}
                </div>
                {t.priority_forced && <span className="field-hint">Forcée : {t.priority_reason}</span>}
              </div>
            </>
          )}
          <div className="field">
            <span className="field-label">Étiquettes</span>
            <TagPicker tags={t.tags ?? []} disabled={!write} onChange={(tags) => put({ tags })} />
          </div>
          {t.status_category === 'waiting' && t.status_purpose !== 'approval' && (cfg?.hold_reasons.length ?? 0) > 0 && (
            <Field label="Motif d’attente">
              <Select disabled={!write} value={t.hold_reason} onChange={(e) => put({ hold_reason: e.target.value })} options={itemOptions(cfg?.hold_reasons, t.hold_reason)} />
            </Field>
          )}
          {(t.status_category === 'resolved' || t.status_category === 'closed') && !t.planned && (cfg?.closure_codes.length ?? 0) > 0 && (
            <Field label="Code de clôture">
              <Select disabled={!write} value={t.closure_code} onChange={(e) => put({ closure_code: e.target.value })} options={itemOptions(cfg?.closure_codes, t.closure_code)} />
            </Field>
          )}
          <KV
            items={[
              ['Demandeur', t.requester_contact_id ? <Link className="link" to={`/cmdb/contacts/${t.requester_contact_id}`}>{t.requester_name}</Link> : t.requester_name || '—'],
              ['E-mail', t.requester_email],
              ['Créé par', t.created_by_name],
              ['Origine', cfg?.sources.find((x) => x.key === t.source)?.label ?? t.source],
              ['Motif de refus', t.reject_reason ? (cfg?.reject_reasons.find((x) => x.key === t.reject_reason)?.label ?? t.reject_reason) : null],
              ['Créé le', dateTime(t.created_at)],
              ['Résolu le', t.resolved_at ? dateTime(t.resolved_at) : null],
              ['Parent', t.parent_id && <Link className="link" to={`/tickets/${t.parent_id}`}>{t.parent_ref}</Link>],
            ].filter(([, v]) => v !== null && v !== '' && v !== undefined) as [string, any][]}
          />
        </div>
      </Panel>
      <Clocks data={data} />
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
              <TicketStatus s={l.status} t={l} />
              {write && <IconButton icon="close" label="Retirer le lien" onClick={() => run(() => api.del(`/api/tickets/${t.id}/links/${l.id}`)).then(onChange)} />}
            </li>
          ))}
          {data.children.map((c: any) => (
            <li key={c.id} className="row">
              <Badge>Enfant</Badge>
              <Link className="link" to={`/tickets/${c.id}`}>
                <span className="mono">{c.ref}</span> {c.title}
              </Link>
              <TicketStatus s={c.status} t={c} />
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
      <Runs data={data} />
      {can('tickets.write') && !t.planned && cfg?.integrations.fix && t.type !== cfg.integrations.catalog && <IncidentToChange t={t} />}
      {force && <ForcePriority t={t} onClose={() => setForce(false)} onDone={onChange} />}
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
      onClick={() => run(() => api.post(`/api/tickets/${t.id}/change`, {}), 'Changement correctif créé').then((c: any) => c && nav(`/tickets/${c.id}`))}
    >
      Créer un changement correctif
    </Button>
  )
}

const minutes = (n: number) => (n % 1440 === 0 && n ? `${n / 1440} j` : n % 60 === 0 && n ? `${n / 60} h` : `${n} min`)

/** Compteurs SLA du ticket : échéance, pause, dépassement. */
function Clocks({ data }: { data: any }) {
  const t = data.ticket
  const list: any[] = data.sla_clocks ?? []
  if (!list.length) return null
  return (
    <Panel title="Délais de service">
      <ul className="list-plain">
        {list.map((c) => {
          const [tone, label]: [Tone, string] = c.stopped_at ? (c.breached ? ['bad', 'dépassé'] : ['ok', c.due ? 'tenu' : 'terminé']) : c.breached ? ['bad', 'dépassé'] : c.paused_at ? ['muted', 'en pause'] : c.started_at ? ['info', 'en cours'] : ['muted', 'pas commencé']
          return (
            <li key={c.counter}>
              <div className="row">
                <strong>{c.label}</strong>
                <Badge tone={tone}>{label}</Badge>
              </div>
              <div className="muted small">
                {c.stopped_at ? `Arrêté le ${dateTime(c.stopped_at)}` : c.due && !c.paused_at ? `Échéance le ${dateTime(c.due)}` : c.minutes ? '' : 'Mesuré, sans objectif'}
                {c.minutes > 0 && `${c.stopped_at || (c.due && !c.paused_at) ? ' · ' : ''}objectif ${minutes(c.minutes)}`}
                {c.paused_minutes > 0 && ` · ${minutes(c.paused_minutes)} de pause`}
              </div>
            </li>
          )
        })}
      </ul>
      {t.sla_reason && <p className="muted small">Politique choisie : {t.sla_reason}.</p>}
    </Panel>
  )
}

/** Journal des règles et automatismes exécutés sur ce ticket. */
function Runs({ data }: { data: any }) {
  const list: any[] = data.rule_runs ?? []
  if (!list.length) return null
  return (
    <Panel title="Automatismes">
      <ul className="list-plain small">
        {list.slice(0, 30).map((x) => (
          <li key={x.id}>
            <div className="row">
              <strong>{x.label || x.key}</strong>
              {x.error && <Badge tone="bad">échec</Badge>}
              <span className="muted">{dateTime(x.ts)}</span>
            </div>
            <div className="muted">{runActions(x.actions)}</div>
            {x.error && <div style={{ color: 'var(--bad-text)' }}>{x.error}</div>}
          </li>
        ))}
      </ul>
    </Panel>
  )
}

const runActions = (l: any) => (Array.isArray(l) ? l.map((a) => (typeof a === 'string' ? a : [a.label || a.kind, a.detail || (a.ok ? '' : 'échec')].filter(Boolean).join(' : '))).join(' · ') : '')

function ForcePriority({ t, onClose, onDone }: { t: any; onClose: () => void; onDone: () => void }) {
  const cfg = useTicketConfig()
  const [key, setKey] = useState(t.priority_key)
  const [reason, setReason] = useState('')
  const { run, busy } = useAction()
  return (
    <Modal
      title="Forcer la priorité"
      size="sm"
      onClose={onClose}
      footer={
        <Button variant="primary" busy={busy} disabled={!reason.trim()} onClick={() => run(async () => { await api.put(`/api/tickets/${t.id}`, { priority: key, priority_reason: reason }); onDone(); onClose() }, 'Priorité forcée')}>
          Forcer
        </Button>
      }
    >
      <div className="stack">
        <Field label="Priorité">
          <Select value={key} onChange={(e) => setKey(e.target.value)} options={(cfg?.priorities ?? []).filter((p) => !p.archived).map((p) => ({ value: p.key, label: p.label }))} />
        </Field>
        <Field label="Motif (obligatoire)" hint="L’impact et l’urgence ne la changeront plus jusqu’au retour au calcul.">
          <Textarea autoFocus rows={3} value={reason} onChange={(e) => setReason(e.target.value)} />
        </Field>
      </div>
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
  const cfg = useTicketConfig()
  const [edit, setEdit] = useState(false)
  if (r.loading && !r.data) return <Loading />
  if (r.error) return <ErrorBox error={r.error} onRetry={r.reload} />
  const data = r.data
  const t = data.ticket
  const write = can('tickets.write')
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
            {typeLabel(cfg, t)} <Variant t={t} /> {!t.planned && <Priority p={t.priority} t={t} />} <TicketStatus s={t.status} t={t} /> {!t.planned && <Sla s={t.sla} due={t.resolve_due} />}
            {t.catalog_item_name && <span className="muted">· {t.catalog_item_name}</span>}
          </span>
        }
        actions={
          write && (
            <>
              <Button icon="edit" onClick={() => setEdit(true)}>
                Modifier
              </Button>
              <Transitions data={data} onDone={r.reload} />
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
          <CustomPanel data={data} write={write} onDone={r.reload} />
          {t.planned && <ChangePanel data={data} onChange={r.reload} />}
          <Tasks data={data} write={write} onChange={r.reload} />
          <Conversation data={data} write={write} onChange={r.reload} />
        </div>
        <Side data={data} write={write} onChange={r.reload} />
      </div>
      {edit && <EditTitle t={t} onClose={() => setEdit(false)} onDone={r.reload} />}
      <p className="muted small">
        <Link className="link" to={t.planned ? '/changes' : '/tickets'}>← Retour à la liste</Link>
      </p>
    </div>
  )
}
