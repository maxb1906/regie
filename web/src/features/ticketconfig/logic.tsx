// Éditeurs communs aux transitions, règles, SLA et formulaires : conditions, actions, approbations.
import { useState } from 'react'
import { Icon } from '@/components/Icon'
import { Button, Check, Field, IconButton, Input, Select } from '@/components/ui'
import { riskLabel } from '@/components/itsm'
import { describe, noValue, opLabels, type Cond } from '@/lib/cond'
import { useConfig, type Ctx } from './state'
import { actionLabel, approverLabel, categoryLabel, recipientLabel, type Action, type Approval, type ApprovalStep, type Workflow } from './model'
import { allStatuses, categoryOpts, Group, Multi, names, none, Num, opts, Sortable, TemplateText, type Opt } from './parts'

const bool: Opt[] = [{ value: 'true', label: 'oui' }, { value: 'false', label: 'non' }]
const isBool = (o?: Opt[]) => o === bool
const pairs = (l: Record<string, string>): Opt[] => Object.entries(l).map(([value, label]) => ({ value, label }))

/** Valeurs connues d'un champ ; undefined = saisie libre. */
export function valuesOf({ model: m, refs }: Pick<Ctx, 'model' | 'refs'>, field: string): Opt[] | undefined {
  if (field.startsWith('cf.')) {
    const f = m.fields.fields.find((x) => `cf.${x.key}` === field)
    if (f?.type === 'bool') return bool
    return f?.type === 'select' || f?.type === 'multiselect' ? names(f.options ?? []) : undefined
  }
  const p = m.priorities
  switch (field) {
    case 'type': return opts(m.types.types)
    case 'variant': return [...new Map(m.types.types.flatMap((t) => t.variants ?? []).map((v) => [v.key, { value: v.key, label: v.label }])).values()]
    case 'status': return allStatuses(m)
    case 'status_category': return pairs(categoryLabel)
    case 'priority': return opts(p.levels)
    case 'impact': return p.impacts.map((l) => ({ value: String(l.value), label: l.label }))
    case 'urgency': return p.urgencies.map((l) => ({ value: String(l.value), label: l.label }))
    case 'category': return categoryOpts(m)
    case 'queue': return opts(m.queues.queues)
    case 'assignee': return names(refs.user)
    case 'source': return opts(m.lists.sources)
    case 'tags': return opts(m.lists.tags)
    case 'risk': return pairs(riskLabel)
    case 'closure_code': return opts(m.lists.closure_codes)
    case 'hold_reason': return opts(m.lists.hold_reasons)
    case 'reject_reason': return opts(m.lists.reject_reasons)
    case 'approval_state': return pairs({ pending: 'en attente', approved: 'obtenue', rejected: 'refusée' })
    case 'ci_class': return names(refs.class)
    case 'ci_criticality': return pairs({ low: 'Faible', medium: 'Moyenne', high: 'Élevée', critical: 'Critique' })
    case 'review_result': return pairs({ success: 'Réussi', partial: 'Partiel', failed: 'Échec' })
    case 'in_freeze':
    case 'freeze_override':
    case 'window': return bool
  }
  return undefined
}

const numeric = new Set(['impact', 'urgency', 'open_tasks', 'open_children'])

/** Opérateurs qui ont un sens pour un champ. */
function opsFor(c: Ctx, field: string): string[] {
  const o = valuesOf(c, field)
  const cf = field.startsWith('cf.') ? c.model.fields.fields.find((x) => `cf.${x.key}` === field)?.type : undefined
  if (isBool(o)) return field === 'window' ? ['set', 'unset'] : ['eq']
  if (numeric.has(field) || cf === 'number' || cf === 'date') return ['eq', 'ne', ...(o ? ['in'] : []), 'gt', 'gte', 'lt', 'lte', 'set', 'unset']
  if (o) return ['in', 'nin', 'set', 'unset']
  return ['contains', 'not_contains', 'eq', 'ne', 'set', 'unset']
}

/** Champs utilisables, standard puis personnalisés. */
export function factOpts(c: Pick<Ctx, 'model' | 'refs'>): Opt[] {
  return [...c.refs.facts.map((f) => ({ value: f.key, label: f.label })), ...c.model.fields.fields.filter((f) => !f.archived).map((f) => ({ value: `cf.${f.key}`, label: `${f.label} (personnalisé)` }))]
}

/** Condition en toutes lettres. */
export function condText(x: Ctx, c?: Cond | null): string {
  const facts = factOpts(x)
  return describe(c, (k) => facts.find((f) => f.value === k)?.label ?? k, (f, v) => valuesOf(x, f)?.find((o) => o.value === v)?.label ?? v)
}

// ---------- Conditions ----------

interface CondGroup { mode: 'all' | 'any'; list: Cond[] }

/** Une condition quelconque vue comme un groupe « toutes / au moins une ». */
function asGroup(c?: Cond | null): CondGroup {
  if (!c) return { mode: 'all', list: [] }
  if (c.any?.length && !c.field && !c.all?.length && !c.not) return { mode: 'any', list: c.any }
  const list = [...(c.all ?? [])]
  if (c.field) list.push({ field: c.field, op: c.op, value: c.value })
  if (c.any?.length) list.push({ any: c.any })
  if (c.not) list.push({ not: c.not })
  return { mode: 'all', list }
}
const fromGroup = (g: CondGroup): Cond | undefined => (g.list.length ? { [g.mode]: g.list } : undefined)

/** Champs d'un autre objet qu'un ticket (formulaire du catalogue). */
export interface FactSource { options: Opt[]; values: (field: string) => Opt[] | undefined }
export const boolValues = bool

export function CondEditor({ value, onChange, facts, depth = 0, empty = 'Toujours.' }: {
  value?: Cond | null
  onChange: (c: Cond | undefined) => void
  facts?: FactSource
  depth?: number
  empty?: string
}) {
  const c = useConfig()
  const g = asGroup(value)
  const fields = facts?.options ?? factOpts(c)
  const values = (f: string) => (facts ? facts.values(f) : valuesOf(c, f))
  const ops = (f: string) => {
    if (!facts) return opsFor(c, f)
    const v = facts.values(f)
    return isBool(v) ? ['eq'] : v ? ['in', 'nin', 'set', 'unset'] : ['eq', 'ne', 'contains', 'gt', 'gte', 'lt', 'lte', 'set', 'unset']
  }
  const put = (list: Cond[], mode = g.mode) => onChange(fromGroup({ mode, list }))
  const setAt = (i: number, x: Cond | undefined) => put(x ? g.list.map((y, j) => (j === i ? x : y)) : g.list.filter((_, j) => j !== i))
  const leaf = (field: string): Cond => {
    const op = ops(field)[0]
    return noValue(op) ? { field, op } : { field, op, value: op === 'in' ? [] : isBool(values(field)) ? true : '' }
  }
  return (
    <div className={`cond ${depth ? 'cond-nested' : ''}`}>
      {g.list.length > 1 && (
        <Select aria-label="Combinaison" value={g.mode} onChange={(e) => put(g.list, e.target.value as CondGroup['mode'])} options={[{ value: 'all', label: 'Toutes ces conditions' }, { value: 'any', label: 'Au moins une de ces conditions' }]} />
      )}
      {!g.list.length && <p className="muted small">{empty}</p>}
      {g.list.map((x, i) => {
        const simple = !!x.field && !x.all && !x.any && !x.not
        const negated = !!x.not && !x.field && !x.all && !x.any
        return (
          <div key={i} className="cond-row">
            {simple ? (
              <Leaf c={x} fields={fields} ops={ops(x.field!)} values={values(x.field!)} onField={(f) => setAt(i, leaf(f))} onChange={(y) => setAt(i, y)} />
            ) : (
              <div className="cond-sub">
                {negated && <span className="small">Sauf si</span>}
                <CondEditor value={negated ? x.not : x} facts={facts} depth={depth + 1} empty="Ajoutez une condition." onChange={(y) => setAt(i, y && negated ? { not: y } : y)} />
              </div>
            )}
            <IconButton icon="trash" label="Retirer la condition" onClick={() => setAt(i, undefined)} />
          </div>
        )
      })}
      <div className="row">
        <button type="button" className="link-btn small" disabled={!fields.length} onClick={() => put([...g.list, leaf(fields[0].value)])}>
          + Condition
        </button>
        {depth < 3 && fields.length > 0 && g.list.length > 0 && (
          <>
            <button type="button" className="link-btn small" onClick={() => put([...g.list, { [g.mode === 'all' ? 'any' : 'all']: [leaf(fields[0].value)] }])}>
              + Groupe
            </button>
            <button type="button" className="link-btn small" onClick={() => put([...g.list, { not: { all: [leaf(fields[0].value)] } }])}>
              + Sauf si
            </button>
          </>
        )}
      </div>
    </div>
  )
}

function Leaf({ c, fields, ops, values, onField, onChange }: { c: Cond; fields: Opt[]; ops: string[]; values?: Opt[]; onField: (f: string) => void; onChange: (c: Cond) => void }) {
  const op = c.op ?? 'eq'
  const list: string[] = Array.isArray(c.value) ? c.value.map(String) : c.value === undefined || c.value === '' ? [] : [String(c.value)]
  const many = op === 'in' || op === 'nin'
  const known = fields.some((f) => f.value === c.field)
  return (
    <div className="cond-leaf">
      <Select aria-label="Champ" value={c.field} onChange={(e) => onField(e.target.value)} options={known ? fields : [{ value: c.field!, label: `${c.field} (inconnu)` }, ...fields]} />
      <Select
        aria-label="Comparaison"
        value={op}
        onChange={(e) => {
          const o = e.target.value
          if (noValue(o)) onChange({ field: c.field, op: o })
          else onChange({ field: c.field, op: o, value: o === 'in' || o === 'nin' ? list : (list[0] ?? '') })
        }}
        options={(ops.includes(op) ? ops : [op, ...ops]).map((o) => ({ value: o, label: opLabels[o] }))}
      />
      {noValue(op) ? null : isBool(values) ? (
        <Select aria-label="Valeur" value={String(c.value ?? true)} onChange={(e) => onChange({ ...c, value: e.target.value === 'true' })} options={bool} />
      ) : many ? (
        <Multi value={list} options={values ?? []} free={values ? undefined : 'Valeur, puis Entrée'} placeholder="Choisir…" onChange={(v) => onChange({ ...c, value: v ?? [] })} />
      ) : values ? (
        <Select aria-label="Valeur" value={list[0] ?? ''} onChange={(e) => onChange({ ...c, value: e.target.value })} options={[none(), ...values]} />
      ) : (
        <Input aria-label="Valeur" value={list[0] ?? ''} onChange={(e) => onChange({ ...c, value: e.target.value })} />
      )}
    </div>
  )
}

// ---------- Actions ----------

export function ActionsEditor({ value, onChange, workflow, empty = 'Aucune action.' }: { value?: Action[]; onChange: (l: Action[] | undefined) => void; workflow?: Workflow; empty?: string }) {
  const { refs } = useConfig()
  const list = value ?? []
  const put = (l: Action[]) => onChange(l.length ? l : undefined)
  return (
    <div className="actions">
      {!list.length && <p className="muted small">{empty}</p>}
      <Sortable
        items={list}
        rowKey={(_, i) => String(i)}
        onChange={put}
        render={(a, i) => (
          <div className="action">
            <div className="row nowrap">
              <Select aria-label="Action" value={a.kind} onChange={(e) => put(list.map((x, j) => (j === i ? { kind: e.target.value } : x)))} options={refs.actions.map((k) => ({ value: k, label: actionLabel[k] ?? k }))} />
              <IconButton icon="trash" label="Retirer l’action" onClick={() => put(list.filter((_, j) => j !== i))} />
            </div>
            <ActionFields a={a} workflow={workflow} set={(patch) => put(list.map((x, j) => (j === i ? { ...x, ...patch } : x)))} />
          </div>
        )}
      />
      <button type="button" className="link-btn small" onClick={() => put([...list, { kind: 'note' }])}>
        + Action
      </button>
    </div>
  )
}

function ActionFields({ a, set, workflow }: { a: Action; set: (p: Partial<Action>) => void; workflow?: Workflow }) {
  const c = useConfig()
  const { model: m, refs } = c
  const v = a.value === undefined || a.value === null ? '' : a.value
  const one = (label: string, options: Opt[], hint?: string) => (
    <Field label={label} hint={hint}>
      <Select value={String(v)} onChange={(e) => set({ value: e.target.value || undefined })} options={[none(), ...options]} />
    </Field>
  )
  const queue = (empty: string) => (
    <Field label="File">
      <Select value={a.queue ?? ''} onChange={(e) => set({ queue: e.target.value || undefined })} options={[none(empty), ...opts(m.queues.queues, a.queue)]} />
    </Field>
  )
  const ref = (label: string, l: string[], empty = '—') => (
    <Field label={label}>
      <Select value={a.ref ?? ''} onChange={(e) => set({ ref: e.target.value || undefined })} options={[none(empty), ...names(a.ref && !l.includes(a.ref) ? [a.ref, ...l] : l)]} />
    </Field>
  )
  const machine = <p className="muted small">Agit avec les droits et sur les machines de la personne qui publie. Son droit est revérifié à chaque exécution.</p>
  switch (a.kind) {
    case 'set_field': {
      const fields = [
        ...refs.settable.map((k) => ({ value: k, label: refs.facts.find((f) => f.key === k)?.label ?? k })),
        ...m.fields.fields.filter((f) => !f.archived && f.type !== 'file').map((f) => ({ value: `cf.${f.key}`, label: f.label })),
      ]
      const values = a.field ? valuesOf(c, a.field) : undefined
      const type = m.fields.fields.find((f) => `cf.${f.key}` === a.field)?.type
      const parse = (s: string) => (s === '' ? undefined : isBool(values) ? s === 'true' : type === 'number' || a.field === 'impact' || a.field === 'urgency' ? Number(s) : s)
      return (
        <div className="form-grid">
          <Field label="Champ">
            <Select value={a.field ?? ''} onChange={(e) => set({ field: e.target.value || undefined, value: undefined })} options={[none(), ...fields]} />
          </Field>
          {a.field && (
            <Group label="Valeur" hint="Vide : le champ est effacé">
              {type === 'multiselect' ? (
                <Multi value={Array.isArray(v) ? v : []} options={values ?? []} onChange={(x) => set({ value: x })} />
              ) : values ? (
                <Select aria-label="Valeur" value={String(v)} onChange={(e) => set({ value: parse(e.target.value) })} options={[none(), ...values]} />
              ) : (
                <Input aria-label="Valeur" type={type === 'number' ? 'number' : type === 'date' ? 'date' : 'text'} value={v} onChange={(e) => set({ value: parse(e.target.value) })} />
              )}
            </Group>
          )}
        </div>
      )
    }
    case 'transition':
      return one('Vers le statut', workflow ? workflow.statuses.map((s) => ({ value: s.key, label: s.label })) : allStatuses(m), 'Seulement si une transition permise y mène')
    case 'assign':
      return one('À', [{ value: 'actor', label: 'La personne qui agit' }, { value: 'lead', label: 'Le responsable de la file' }, ...names(refs.user)])
    case 'queue':
      return queue('—')
    case 'priority':
      return one('Priorité', [{ value: 'up', label: 'Un niveau plus haut' }, { value: 'down', label: 'Un niveau plus bas' }, ...opts(m.priorities.levels)])
    case 'comment':
    case 'note':
      return <TemplateText label="Message" rows={3} value={a.body ?? ''} onChange={(body) => set({ body })} />
    case 'notify':
      return (
        <div className="stack">
          <Group label="Destinataires">
            <Multi value={a.to} options={refs.recipients.map((k) => ({ value: k, label: recipientLabel[k] ?? k }))} free="Adresse e-mail, puis Entrée" onChange={(to) => set({ to })} />
          </Group>
          <Field label="Modèle">
            <Select value={a.template ?? ''} onChange={(e) => set({ template: e.target.value || undefined })} options={[none('Message propre à cette action'), ...opts(m.messages.templates, a.template)]} />
          </Field>
          {!a.template && (
            <>
              <Field label="Objet">
                <Input value={a.title ?? ''} onChange={(e) => set({ title: e.target.value })} />
              </Field>
              <TemplateText label="Message" rows={4} value={a.body ?? ''} onChange={(body) => set({ body })} />
            </>
          )}
        </div>
      )
    case 'add_tag':
    case 'remove_tag':
      return one('Étiquette', opts(m.lists.tags, String(v)), m.lists.tags.length ? undefined : 'Créez d’abord des étiquettes dans « Listes et délais »')
    case 'child_ticket':
    case 'linked_change': {
      const types = m.types.types.filter((t) => t.active && !t.archived)
      const fix = a.kind === 'linked_change'
      const t = types.find((x) => x.key === (a.type || (fix ? m.types.integrations.fix : '')))
      const variants = (t?.variants ?? []).filter((x) => !x.template_only)
      return (
        <div className="stack">
          <div className="form-grid">
            <Field label="Type">
              <Select value={a.type ?? ''} onChange={(e) => set({ type: e.target.value || undefined, variant: undefined })} options={[none(fix ? 'Type des changements correctifs' : '—'), ...types.map((x) => ({ value: x.key, label: x.label }))]} />
            </Field>
            {variants.length > 0 && (
              <Field label="Variante">
                <Select value={a.variant ?? ''} onChange={(e) => set({ variant: e.target.value || undefined })} options={[none('Par défaut'), ...variants.map((x) => ({ value: x.key, label: x.label }))]} />
              </Field>
            )}
            {queue('Selon le routage')}
            <Field label="Titre" wide>
              <Input value={a.title ?? ''} onChange={(e) => set({ title: e.target.value })} placeholder="Suite de {{ticket.ref}}" />
            </Field>
          </div>
          <TemplateText label="Description" rows={3} value={a.body ?? ''} onChange={(body) => set({ body })} />
        </div>
      )
    }
    case 'task':
      return (
        <div className="form-grid">
          <Field label="Intitulé">
            <Input value={a.title ?? ''} onChange={(e) => set({ title: e.target.value })} />
          </Field>
          {queue('Celle du ticket')}
        </div>
      )
    case 'link_kb':
      return ref('Article', refs.article)
    case 'run_script':
      return <>{ref('Script', refs.script)}{machine}</>
    case 'deploy_app':
      return <>{ref('Application', refs.app)}{machine}</>
    case 'apply_config':
      return <>{ref('Politique', refs.policy, 'Toutes celles de la machine')}{machine}</>
    case 'webhook':
      return ref('Webhook', refs.webhook)
    case 'request_approval':
      return <ApprovalEditor value={a.approval ?? { steps: [] }} onChange={(approval) => set({ approval })} />
  }
  return null
}

// ---------- Approbations ----------

/** Étapes d'approbation en séquence. outcomes : statuts d'issue à proposer. */
export function ApprovalEditor({ value, onChange, outcomes }: { value: Approval; onChange: (a: Approval) => void; outcomes?: { statuses: Opt[]; approved: boolean } }) {
  const steps = value.steps ?? []
  const put = (l: ApprovalStep[]) => onChange({ ...value, steps: l })
  return (
    <div className="stack">
      <Sortable
        items={steps}
        rowKey={(_, i) => String(i)}
        onChange={put}
        render={(s, i) => <Step n={i + 1} s={s} set={(patch) => put(steps.map((x, j) => (j === i ? { ...x, ...patch } : x)))} remove={() => put(steps.filter((_, j) => j !== i))} />}
      />
      <div>
        <button type="button" className="link-btn small" onClick={() => put([...steps, { label: steps.length ? `Étape ${steps.length + 1}` : 'Approbation', approvers: [], rule: 'one', veto: true }])}>
          + Étape d’approbation
        </button>
      </div>
      {outcomes && (
        <div className="form-grid">
          {outcomes.approved && (
            <Field label="Si c’est approuvé, aller à">
              <Select value={value.approved_to ?? ''} onChange={(e) => onChange({ ...value, approved_to: e.target.value || undefined })} options={[none(), ...outcomes.statuses]} />
            </Field>
          )}
          <Field label="Si c’est refusé, aller à" hint={outcomes.approved ? undefined : 'Vide : le ticket reste où il est'}>
            <Select value={value.rejected_to ?? ''} onChange={(e) => onChange({ ...value, rejected_to: e.target.value || undefined })} options={[none(), ...outcomes.statuses]} />
          </Field>
        </div>
      )}
    </div>
  )
}

function Step({ n, s, set, remove }: { n: number; s: ApprovalStep; set: (p: Partial<ApprovalStep>) => void; remove: () => void }) {
  const { refs, model } = useConfig()
  const [kind, setKind] = useState('role')
  const value: Record<string, Opt[]> = { user: names(refs.user), role: names(refs.role), permission: names(refs.permissions), queue: opts(model.queues.queues) }
  const show = (a: { kind: string; value?: string }) => (a.value ? `${approverLabel[a.kind] ?? a.kind} : ${value[a.kind]?.find((o) => o.value === a.value)?.label ?? a.value}` : approverLabel[a.kind])
  const add = (v?: string) => {
    if (!s.approvers.some((a) => a.kind === kind && (a.value ?? '') === (v ?? ''))) set({ approvers: [...s.approvers, { kind, ...(v ? { value: v } : {}) }] })
  }
  return (
    <div className="stack step">
      <div className="row nowrap">
        <Input aria-label={`Nom de l’étape ${n}`} value={s.label} onChange={(e) => set({ label: e.target.value })} />
        <IconButton icon="trash" label="Retirer l’étape" onClick={remove} />
      </div>
      <Group label="Approbateurs">
        {s.approvers.length > 0 && (
          <div className="multi">
            {s.approvers.map((a, i) => (
              <span key={i} className="chip">
                {show(a)}
                <button type="button" className="chip-x" aria-label={`Retirer ${show(a)}`} onClick={() => set({ approvers: s.approvers.filter((_, j) => j !== i) })}>
                  <Icon name="close" size={12} />
                </button>
              </span>
            ))}
          </div>
        )}
        <div className="row nowrap">
          <Select aria-label="Type d’approbateur" value={kind} onChange={(e) => setKind(e.target.value)} options={pairs(approverLabel)} />
          {value[kind] ? (
            <Select aria-label="Approbateur à ajouter" value="" onChange={(e) => e.target.value && add(e.target.value)} options={[none('Ajouter…'), ...value[kind]]} />
          ) : kind === 'ldap_group' ? (
            <Multi value={[]} options={[]} free="Nom du groupe, puis Entrée" onChange={(l) => l?.[0] && add(l[0])} />
          ) : (
            <Button onClick={() => add()}>Ajouter</Button>
          )}
        </div>
      </Group>
      <div className="form-grid">
        <Field label="Accord requis">
          <Select value={s.rule} onChange={(e) => set({ rule: e.target.value, quorum: e.target.value === 'quorum' ? s.quorum || 2 : undefined })} options={[{ value: 'one', label: 'D’une seule personne' }, { value: 'all', label: 'De tous' }, { value: 'quorum', label: 'D’un nombre de personnes' }]} />
        </Field>
        {s.rule === 'quorum' && (
          <Field label="Nombre d’accords">
            <Num min={1} max={20} value={s.quorum} onChange={(quorum) => set({ quorum })} />
          </Field>
        )}
        <Field label="Expire après (heures)" hint="0 : jamais">
          <Num max={8760} value={s.timeout_hours ?? 0} onChange={(h) => set({ timeout_hours: h || undefined, on_timeout: h ? s.on_timeout || 'remind' : undefined })} />
        </Field>
        {!!s.timeout_hours && (
          <Field label="À l’expiration">
            <Select value={s.on_timeout ?? 'remind'} onChange={(e) => set({ on_timeout: e.target.value })} options={[{ value: 'remind', label: 'Relancer les approbateurs' }, { value: 'approve', label: 'Approuver (accord tacite)' }, { value: 'reject', label: 'Refuser' }]} />
          </Field>
        )}
      </div>
      <Check label="Un seul refus suffit à refuser" checked={!!s.veto} onChange={(veto) => set({ veto: veto || undefined })} />
    </div>
  )
}
