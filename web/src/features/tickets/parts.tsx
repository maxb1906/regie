// Éléments communs aux écrans de tickets (1.6) : transitions, décisions, champs.
import { useState, type ReactNode } from 'react'
import { api } from '@/lib/api'
import { categoryPath, CIPicker, ColorBadge, ContactPicker, cssColor, factLabel, itemOptions, riskLabel, useTicketConfig, useTicketUsers, type TicketConfig } from '@/components/itsm'
import { blank, CustomFields, FieldBox, layoutFields, showValue, ValueInput, type CustomField } from '@/components/fields'
import { Button, Field, Input, Modal, Notice, Select, Textarea, useAction } from '@/components/ui'
import type { Facts } from '@/lib/cond'

export interface Choice {
  key: string
  label: string
  to: string
  to_label: string
  category: string
  menu: boolean
  allowed: boolean
  reason?: string
  required: string[]
  approval?: boolean
}

export const reviewResult: Record<string, string> = { success: 'Réussi', partial: 'Partiel', failed: 'Échec' }

export function toLocalInput(v?: string | null) {
  if (!v) return ''
  const d = new Date(v)
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`
}

/** Faits d'un ticket connus de l'écran, pour l'affichage conditionnel des champs. */
export function ticketFacts(cfg: TicketConfig | null, t: any): Facts {
  const f: Facts = { ...t, variant: t.change_type, category: categoryPath(cfg?.categories ?? [], t.category_key ?? ''), queue: t.queue_key, priority: t.priority_key, text: `${t.title}\n${t.description}` }
  for (const [k, v] of Object.entries(t.custom ?? {})) f[`cf.${k}`] = v
  return f
}

/** Sélecteurs des champs qui désignent un compte, un contact, un CI ou une pièce jointe. */
export function useFieldPickers(labels: Record<string, string> = {}, files: { id: string; file_name: string }[] = []) {
  const users = useTicketUsers()
  const [names, setNames] = useState<Record<string, string>>({})
  const name = (v: string, key: string) => names[v] ?? labels[key] ?? '…'
  return {
    user: (v: any, set: (v: any) => void) => (
      <Select value={v ?? ''} onChange={(e) => set(e.target.value)} options={[{ value: '', label: '—' }, ...(users.data ?? []).map((u: any) => ({ value: u.id, label: u.display_name || u.username }))]} />
    ),
    contact: (v: any, set: (v: any) => void, f: CustomField) => (
      <ContactPicker value={v ? { id: v, name: name(v, f.key) } : null} onChange={(c) => { if (c) setNames((o) => ({ ...o, [c.id]: c.name })); set(c?.id ?? '') }} />
    ),
    ci: (v: any, set: (v: any) => void, f: CustomField) => (
      <CIPicker classFilter={f.ci_class} value={v ? { id: v, name: name(v, f.key) } : null} onChange={(c) => { if (c) setNames((o) => ({ ...o, [c.id]: c.name })); set(c?.id ?? '') }} />
    ),
    file: (v: any, set: (v: any) => void) =>
      files.length ? (
        <Select value={v ?? ''} onChange={(e) => set(e.target.value)} options={[{ value: '', label: '—' }, ...files.map((x) => ({ value: x.id, label: x.file_name }))]} />
      ) : (
        <span className="muted small">Joignez d’abord un fichier au ticket.</span>
      ),
  }
}

// ---------- Transitions ----------

const plainFields: Record<string, 'textarea' | 'text'> = {
  resolution: 'textarea', impl_plan: 'textarea', backout_plan: 'textarea', test_plan: 'textarea', justification: 'textarea', review: 'textarea', description: 'textarea', title: 'text',
}

/** Saisies demandées avant de déclencher une transition : champs obligatoires encore vides et compléments utiles. */
export function askedFields(cfg: TicketConfig | null, t: any, c: Choice, data: any): string[] {
  const has: Facts = { ...ticketFacts(cfg, t), assignee: t.assignee_id, window: t.planned_start && t.planned_end, ci: data.cis, requester: t.requester_contact_id || t.requester_name, variant: t.change_type }
  const out = c.required.filter((k) => blank(has[k]))
  const add = (k: string) => !out.includes(k) && out.push(k)
  const to = cfg?.workflows[t.workflow_key]?.statuses.find((s) => s.key === c.to)
  if (!t.planned && c.category === 'resolved') add('resolution')
  if (!t.planned && c.category === 'closed' && to?.purpose !== 'rejected' && !t.resolution) add('resolution')
  if (!t.planned && (c.category === 'resolved' || (c.category === 'closed' && !t.closure_code)) && to?.purpose !== 'rejected' && cfg?.closure_codes.some((x) => !x.archived) && out.length) add('closure_code')
  if (to?.purpose === 'rejected' && cfg?.reject_reasons.some((x) => !x.archived)) add('reject_reason')
  return out
}

export function TransitionModal({ data, choice, onClose, onDone }: { data: any; choice: Choice; onClose: () => void; onDone: () => void }) {
  const cfg = useTicketConfig()
  const t = data.ticket
  const asked = askedFields(cfg, t, choice, data)
  const [v, setV] = useState<Record<string, any>>({ resolution: t.resolution ?? '', closure_code: t.closure_code ?? '', start: toLocalInput(t.planned_start), end: toLocalInput(t.planned_end), risk: t.risk, review_result: t.review_result || '' })
  const [note, setNote] = useState('')
  const pickers = useFieldPickers(data.custom_labels, data.attachments)
  const users = useTicketUsers()
  const { run, busy } = useAction()
  const set = (k: string, x: any) => setV((o) => ({ ...o, [k]: x }))
  const req = (k: string) => choice.required.includes(k)
  const unset = (k: string) => (k === 'window' ? !v.start || !v.end : blank(v[k]))
  // Ces champs se renseignent sur la fiche, pas dans cette fenêtre.
  const elsewhere = asked.filter((k) => ['ci', 'requester', 'variant', 'site', 'service', 'ci_class', 'ci_criticality', 'department'].includes(k))
  const submit = () =>
    run(async () => {
      const body: any = { transition: choice.key, note }
      const custom: Record<string, any> = {}
      for (const k of asked) {
        if (elsewhere.includes(k) || unset(k)) continue
        if (k.startsWith('cf.')) custom[k.slice(3)] = v[k]
        else if (k === 'window') Object.assign(body, { planned_start: new Date(v.start).toISOString(), planned_end: new Date(v.end).toISOString() })
        else if (k === 'assignee') body.assignee_id = v[k]
        else if (k === 'queue') body.queue_id = v[k]
        else if (k === 'impact' || k === 'urgency') body[k] = Number(v[k])
        else body[k] = v[k]
      }
      if (Object.keys(custom).length) body.custom = custom
      await api.put(`/api/tickets/${t.id}`, body)
      onDone()
      onClose()
    }, 'Statut mis à jour')
  const input = (k: string): ReactNode => {
    const label = factLabel(cfg, k) + (req(k) ? ' *' : '')
    if (k.startsWith('cf.')) {
      const f = cfg?.fields.find((x) => `cf.${x.key}` === k)
      return f && (
        <FieldBox key={k} type={f.type} label={label} hint={f.help}>
          <ValueInput f={f} value={v[k]} onChange={(x) => set(k, x)} extra={Object.fromEntries(Object.entries(pickers).map(([n, fn]) => [n, (val: any, s: (x: any) => void) => fn(val, s, f)]))} />
        </FieldBox>
      )
    }
    if (k === 'window')
      return (
        <div key={k} className="form-grid">
          <Field label="Début prévu *"><Input type="datetime-local" value={v.start} onChange={(e) => set('start', e.target.value)} /></Field>
          <Field label="Fin prévue *"><Input type="datetime-local" value={v.end} onChange={(e) => set('end', e.target.value)} /></Field>
        </div>
      )
    const lists: Record<string, { value: string; label: string }[]> = {
      closure_code: itemOptions(cfg?.closure_codes, t.closure_code),
      hold_reason: itemOptions(cfg?.hold_reasons, t.hold_reason),
      reject_reason: itemOptions(cfg?.reject_reasons, t.reject_reason),
      category: itemOptions(cfg?.categories),
      risk: [{ value: '', label: '—' }, ...Object.entries(riskLabel).map(([value, l]) => ({ value, label: l }))],
      review_result: [{ value: '', label: '—' }, ...Object.entries(reviewResult).map(([value, l]) => ({ value, label: l }))],
      assignee: [{ value: '', label: '—' }, ...(users.data ?? []).filter((u: any) => u.can_assign).map((u: any) => ({ value: u.id, label: u.display_name || u.username }))],
      queue: [{ value: '', label: '—' }, ...(cfg?.queues ?? []).filter((q) => !q.archived).map((q) => ({ value: q.id, label: q.label }))],
    }
    if (lists[k]) return <Field key={k} label={label}><Select value={v[k] ?? ''} onChange={(e) => set(k, e.target.value)} options={lists[k]} /></Field>
    if (plainFields[k] === 'textarea')
      return (
        <Field key={k} label={label} hint={k === 'resolution' && !t.planned ? 'Visible du demandeur, qui est prévenu par e-mail' : undefined}>
          <Textarea rows={4} autoFocus={k === asked[0]} value={v[k] ?? ''} onChange={(e) => set(k, e.target.value)} />
        </Field>
      )
    return <Field key={k} label={label}><Input value={v[k] ?? ''} onChange={(e) => set(k, e.target.value)} /></Field>
  }
  const missing = asked.filter((k) => req(k) && !elsewhere.includes(k) && unset(k))
  return (
    <Modal
      title={`${choice.label} — ${t.ref}`}
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Annuler
          </Button>
          <Button variant="primary" busy={busy} disabled={missing.length > 0 || elsewhere.length > 0} onClick={submit}>
            {choice.label}
          </Button>
        </>
      }
    >
      <div className="stack">
        {elsewhere.length > 0 && <Notice tone="warn">À renseigner d’abord sur la fiche : {elsewhere.map((k) => factLabel(cfg, k)).join(', ')}.</Notice>}
        {choice.approval && <Notice>Cette action demande une approbation : le statut changera après l’accord.</Notice>}
        {asked.filter((k) => !elsewhere.includes(k)).map(input)}
        <Field label="Note interne (facultative)">
          <Textarea rows={2} value={note} onChange={(e) => setNote(e.target.value)} />
        </Field>
      </div>
    </Modal>
  )
}

/** Boutons des transitions permises, et menu des autres statuts. */
export function Transitions({ data, onDone, compact }: { data: any; onDone: () => void; compact?: boolean }) {
  const cfg = useTicketConfig()
  const t = data.ticket
  const [ask, setAsk] = useState<Choice | null>(null)
  const { run, busy } = useAction()
  const all: Choice[] = data.transitions ?? []
  const main = all.filter((c) => !c.menu)
  // Un statut déjà proposé en bouton n'est pas répété dans le menu.
  const menu = all.filter((c) => c.menu && !main.some((m) => m.to === c.to && m.allowed))
  const go = (c: Choice) => {
    if (askedFields(cfg, t, c, data).length || c.approval) setAsk(c)
    else run(() => api.put(`/api/tickets/${t.id}`, { transition: c.key }), 'Statut mis à jour').then(onDone)
  }
  const first = main.findIndex((c) => c.allowed)
  return (
    <>
      {main.slice(0, compact ? 2 : 6).map((c, i) => (
        <Button key={c.key} variant={i === first ? 'primary' : 'default'} busy={busy} disabled={!c.allowed} title={c.allowed ? `Vers « ${c.to_label} »` : c.reason} onClick={() => go(c)}>
          {c.label}
        </Button>
      ))}
      {!compact && menu.length > 0 && (
        <select
          className="input select"
          style={{ width: 'auto' }}
          aria-label="Autre statut"
          value=""
          onChange={(e) => {
            const c = menu.find((x) => x.key === e.target.value)
            if (c) go(c)
          }}
        >
          <option value="">Autre statut…</option>
          {menu.map((c) => (
            <option key={c.key} value={c.key} disabled={!c.allowed} title={c.reason}>
              {c.label}
              {!c.allowed ? ` — ${c.reason}` : ''}
            </option>
          ))}
        </select>
      )}
      {ask && <TransitionModal data={data} choice={ask} onClose={() => setAsk(null)} onDone={onDone} />}
    </>
  )
}

// ---------- Décisions ----------

/** Accord ou refus d'une approbation ; un refus est toujours motivé. */
export function DecisionModal({ ticket, decision, onClose, onDone }: { ticket: { id: string; ref: string; title: string }; decision: 'approved' | 'rejected'; onClose: () => void; onDone: () => void }) {
  const [comment, setComment] = useState('')
  const { run, busy } = useAction()
  const no = decision === 'rejected'
  return (
    <Modal
      title={`${no ? 'Refuser' : 'Approuver'} ${ticket.ref}`}
      size="sm"
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Annuler
          </Button>
          <Button
            variant={no ? 'danger' : 'primary'}
            busy={busy}
            disabled={no && !comment.trim()}
            onClick={() =>
              run(async () => {
                await api.post(`/api/tickets/${ticket.id}/approvals/decision`, { decision, comment })
                onDone()
                onClose()
              }, 'Décision enregistrée')
            }
          >
            {no ? 'Refuser' : 'Approuver'}
          </Button>
        </>
      }
    >
      <div className="stack">
        <p>{ticket.title}</p>
        <Field label={no ? 'Motif du refus (obligatoire)' : 'Commentaire (facultatif)'}>
          <Textarea autoFocus value={comment} onChange={(e) => setComment(e.target.value)} />
        </Field>
      </div>
    </Modal>
  )
}

// ---------- Champs personnalisés et étiquettes ----------

/** Champs personnalisés de la fiche : lecture, puis modification groupée. */
export function CustomPanel({ data, write, onDone }: { data: any; write: boolean; onDone: () => void }) {
  const cfg = useTicketConfig()
  const t = data.ticket
  const [edit, setEdit] = useState<Record<string, any> | null>(null)
  const pickers = useFieldPickers(data.custom_labels, data.attachments)
  const { run, busy } = useAction()
  if (!cfg) return null
  const facts = ticketFacts(cfg, { ...t, custom: { ...t.custom, ...edit } })
  const groups = layoutFields(cfg, t.type, categoryPath(cfg.categories, t.category_key), facts)
  // Valeurs d'un champ devenu inapplicable ou archivé : toujours lisibles.
  const shown = new Set(groups.flatMap((g) => g.fields.map((f) => f.key)))
  const old = Object.keys(t.custom ?? {}).filter((k) => !shown.has(k) && cfg.fields.some((f) => f.key === k))
  if (!groups.length && !old.length) return null
  const show = (k: string) => data.custom_labels?.[k] ?? showValue(t.custom?.[k])
  return (
    <section className="panel">
      <div className="panel-head">
        <h2>Informations complémentaires</h2>
        {write && groups.length > 0 && (
          <div className="panel-actions">
            {edit ? (
              <>
                <Button variant="ghost" onClick={() => setEdit(null)}>
                  Annuler
                </Button>
                <Button variant="primary" busy={busy} onClick={() => run(() => api.put(`/api/tickets/${t.id}`, { custom: edit }), 'Champs enregistrés').then((r) => { if (r !== undefined) setEdit(null); onDone() })}>
                  Enregistrer
                </Button>
              </>
            ) : (
              <Button icon="edit" onClick={() => setEdit({})}>
                Modifier
              </Button>
            )}
          </div>
        )}
      </div>
      <div className="panel-body">
        {edit ? (
          <CustomFields groups={groups} values={{ ...t.custom, ...edit }} onChange={(k, v) => setEdit({ ...edit, [k]: v })} extra={pickers} />
        ) : (
          <>
            {groups.map((g) => (
              <div key={g.key} className="field-group">
                {g.label && <h3 className="field-group-title">{g.label}</h3>}
                <dl className="kv">
                  {g.fields.map((f) => (
                    <div key={f.key} className="kv-row">
                      <dt>{f.label}</dt>
                      <dd style={{ whiteSpace: 'pre-wrap' }}>{show(f.key)}</dd>
                    </div>
                  ))}
                </dl>
              </div>
            ))}
            {old.length > 0 && <p className="muted small">Anciens champs : {old.map((k) => `${factLabel(cfg, `cf.${k}`)} : ${show(k)}`).join(' · ')}</p>}
          </>
        )}
      </div>
    </section>
  )
}

export function Tags({ tags }: { tags?: string[] }) {
  const cfg = useTicketConfig()
  if (!tags?.length) return null
  return (
    <span className="row" style={{ gap: 4 }}>
      {tags.map((k) => {
        const t = cfg?.tags.find((x) => x.key === k)
        return (
          <ColorBadge key={k} color={t?.color}>
            {t?.label ?? k}
          </ColorBadge>
        )
      })}
    </span>
  )
}

export function TagPicker({ tags, onChange, disabled }: { tags: string[]; onChange: (tags: string[]) => void; disabled?: boolean }) {
  const cfg = useTicketConfig()
  const free = (cfg?.tags ?? []).filter((x) => !x.archived && !tags.includes(x.key))
  return (
    <div className="row" style={{ gap: 4 }}>
      {tags.map((k) => {
        const t = cfg?.tags.find((x) => x.key === k)
        return (
          <span key={k} className="chip" style={{ borderColor: cssColor(t?.color) }}>
            {t?.label ?? k}
            {!disabled && (
              <button type="button" className="icon-btn" aria-label={`Retirer ${t?.label ?? k}`} onClick={() => onChange(tags.filter((x) => x !== k))}>
                ×
              </button>
            )}
          </span>
        )
      })}
      {!disabled && free.length > 0 && (
        <Select aria-label="Ajouter une étiquette" style={{ width: 'auto' }} value="" onChange={(e) => e.target.value && onChange([...tags, e.target.value])} options={[{ value: '', label: '+ étiquette' }, ...free.map((x) => ({ value: x.key, label: x.label }))]} />
      )}
      {!tags.length && (disabled || !free.length) && <span className="muted">—</span>}
    </div>
  )
}
