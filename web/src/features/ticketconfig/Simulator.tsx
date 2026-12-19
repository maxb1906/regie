// Simulateur : déroule un ticket fictif sur la configuration, sans rien écrire ni exécuter.
import { useState } from 'react'
import { api } from '@/lib/api'
import { dateTime } from '@/lib/format'
import { ColorBadge } from '@/components/itsm'
import { blank, CustomFields, layoutFields } from '@/components/fields'
import { Badge, Button, Check, ErrorBox, Field, Input, Notice, Panel, Select, Textarea, useAction } from '@/components/ui'
import { useConfig, useUnsaved } from './state'
import { categoryTone, minutesLabel, type Workflow } from './model'
import { categoryOpts, Multi, none, Num, opts } from './parts'
import { condText, factOpts, valuesOf } from './logic'

interface Step { do: string; key?: string; hours?: number; fields?: Record<string, any> }
interface Clock { counter: string; label?: string; minutes: number; started_at: string | null; paused_at: string | null; stopped_at: string | null; due: string | null; breached: boolean }
interface Choice { key: string; label: string; to_label: string; menu: boolean; allowed: boolean; reason?: string; required: string[] }
interface Frame {
  label: string
  at: string
  status: string
  status_label: string
  status_public: string
  status_category: string
  priority: string
  queue: string
  tags: string[]
  clocks: Clock[] | null
  choices: Choice[] | null
  requester_choices: Choice[] | null
  approval?: { steps: { label: string }[] }
  actions: string[]
  rules: { key: string; label: string; matched: boolean; reason?: string; actions?: string[] }[]
  error?: string
}
interface Result {
  ref: string
  workflow: string
  routing: { queue: string; tags?: string[]; reason: string }
  priority: string
  priority_reason: string
  policy: string
  policy_reason: string
  fields: { key: string; label: string; required: boolean; portal: string; shown: boolean }[]
  frames: Frame[]
  invalid_input?: string
}

export function Simulator() {
  const c = useConfig()
  const { model } = c
  const unsaved = useUnsaved()
  const types = model.types.types.filter((t) => t.active && !t.archived)
  const p = model.priorities
  const hasDrafts = c.docs.some((d) => d.draft_rev > 0)
  const [drafts, setDrafts] = useState(hasDrafts)
  const [v, setV] = useState<Record<string, any>>(() => ({ type: types[0]?.key ?? '', title: 'Ticket d’essai', impact: p.default_impact, urgency: p.default_urgency, source: 'portal', custom: {} }))
  const [steps, setSteps] = useState<Step[]>([])
  const [result, setResult] = useState<Result | null>(null)
  const [error, setError] = useState<Error | null>(null)
  const [more, setMore] = useState(false)
  const { run, busy } = useAction()
  const type = types.find((t) => t.key === v.type)
  const set = (x: Record<string, any>) => {
    setV({ ...v, ...x })
    setResult(null)
    setSteps([])
  }
  const play = (next: Step[]) =>
    run(async () => {
      setError(null)
      try {
        const r = await api.post<Result>('/api/ticket-config/simulate', { ...v, at: v.at ? new Date(v.at).toISOString() : undefined, steps: next, drafts })
        setResult(r)
        setSteps(next)
      } catch (e) {
        setError(e as Error)
      }
    })
  const path: string[] = []
  for (let k: string | undefined = v.category; k && !path.includes(k); k = model.categories.categories.find((x) => x.key === k)?.parent) path.push(k)
  const facts = { type: v.type, category: path, ...Object.fromEntries(model.fields.fields.map((f) => [`cf.${f.key}`, v.custom[f.key] ?? f.default])) }
  const groups = layoutFields({ fields: model.fields.fields, sections: model.fields.sections, categories: model.categories.categories }, v.type, path, facts)
  const text = (k: string, label: string) => (
    <Field label={label}>
      <Input value={v[k] ?? ''} onChange={(e) => set({ [k]: e.target.value || undefined })} />
    </Field>
  )
  const flow = type && model.workflow[(type.variants?.length ? type.variants.find((x) => x.key === (v.variant || type.default_variant))?.workflow : type.workflow) ?? '']
  return (
    <div className="stack">
      <div className="docbar-head">
        <div>
          <h2>Simulateur</h2>
          <p className="muted small">Suivez un ticket fictif étape par étape : file, priorité, SLA, transitions, règles. Rien n’est enregistré, envoyé ni exécuté.</p>
        </div>
      </div>
      {unsaved.size > 0 && <Notice tone="warn">Vos modifications non enregistrées ne sont pas prises en compte : enregistrez d’abord le brouillon.</Notice>}
      <Panel title="Le ticket">
        <div className="stack">
          <Check label="Essayer avec les brouillons" hint={hasDrafts ? 'Sinon, avec la configuration en service' : 'Aucun brouillon pour l’instant'} checked={drafts} onChange={(x) => { setDrafts(x); setResult(null); setSteps([]) }} />
          <div className="form-grid">
            <Field label="Type">
              <Select value={v.type} onChange={(e) => set({ type: e.target.value, variant: undefined })} options={opts(types)} />
            </Field>
            {!!type?.variants?.length && (
              <Field label="Variante">
                <Select value={v.variant ?? type.default_variant ?? ''} onChange={(e) => set({ variant: e.target.value })} options={opts(type.variants)} />
              </Field>
            )}
            <Field label="Catégorie">
              <Select value={v.category ?? ''} onChange={(e) => set({ category: e.target.value || undefined })} options={[none('Aucune'), ...categoryOpts(model)]} />
            </Field>
            <Field label="Titre">
              <Input value={v.title} onChange={(e) => set({ title: e.target.value })} />
            </Field>
            <Field label="Impact">
              <Select value={String(v.impact)} onChange={(e) => set({ impact: Number(e.target.value) })} options={p.impacts.filter((l) => !l.archived).map((l) => ({ value: String(l.value), label: l.label }))} />
            </Field>
            <Field label="Urgence">
              <Select value={String(v.urgency)} onChange={(e) => set({ urgency: Number(e.target.value) })} options={p.urgencies.filter((l) => !l.archived).map((l) => ({ value: String(l.value), label: l.label }))} />
            </Field>
            <Field label="Source">
              <Select value={v.source} onChange={(e) => set({ source: e.target.value })} options={opts(model.lists.sources, v.source)} />
            </Field>
            <Field label="Créé le" hint="Vide : maintenant">
              <Input type="datetime-local" value={v.at ?? ''} onChange={(e) => set({ at: e.target.value || undefined })} />
            </Field>
          </div>
          <button type="button" className="link-btn small" style={{ alignSelf: 'flex-start' }} aria-expanded={more} onClick={() => setMore(!more)}>
            {more ? 'Moins de détails' : 'Plus de détails : demandeur, machine, étiquettes, champs personnalisés'}
          </button>
          {more && (
            <>
              <div className="form-grid">
                <Field label="Description" wide>
                  <Textarea rows={2} value={v.description ?? ''} onChange={(e) => set({ description: e.target.value || undefined })} />
                </Field>
                {text('requester_name', 'Demandeur')}
                {text('department', 'Service du demandeur')}
                {text('site', 'Site')}
                {text('ci', 'Machine ou CI')}
                <Field label="Classe du CI">
                  <Select value={v.ci_class ?? ''} onChange={(e) => set({ ci_class: e.target.value || undefined })} options={[none(), ...(valuesOf(c, 'ci_class') ?? c.refs.class.map((x) => ({ value: x, label: x })))]} />
                </Field>
                <Field label="Criticité du CI">
                  <Select value={v.ci_criticality ?? ''} onChange={(e) => set({ ci_criticality: e.target.value || undefined })} options={[none(), ...(valuesOf(c, 'ci_criticality') ?? [])]} />
                </Field>
                <Field label="Étiquettes">
                  <Multi value={v.tags} options={opts(model.lists.tags)} onChange={(tags) => set({ tags })} />
                </Field>
              </div>
              <CustomFields groups={groups} values={v.custom} onChange={(k, x) => set({ custom: { ...v.custom, [k]: x } })} />
            </>
          )}
          <div>
            <Button variant="primary" busy={busy} onClick={() => play([])}>
              {result ? 'Recommencer' : 'Créer le ticket fictif'}
            </Button>
          </div>
          <ErrorBox error={error} />
        </div>
      </Panel>
      {result && <Story r={result} steps={steps} flow={flow} play={play} busy={busy} />}
    </div>
  )
}

function Story({ r, steps, flow, play, busy }: { r: Result; steps: Step[]; flow?: Workflow; play: (s: Step[]) => void; busy: boolean }) {
  const c = useConfig()
  const { model } = c
  const queue = (k: string) => model.queues.queues.find((q) => q.key === k)?.label ?? (k || 'aucune')
  const priority = (k: string) => {
    const l = model.priorities.levels.find((x) => x.key === k)
    return l ? <ColorBadge color={l.color}>{l.short}</ColorBadge> : k
  }
  const failed = r.frames[r.frames.length - 1]?.error
  const last = [...r.frames].reverse().find((f) => !f.error)
  return (
    <>
      <Panel title="À la création">
        {r.invalid_input && <Notice tone="warn">Le formulaire refuserait ce ticket : {r.invalid_input}.</Notice>}
        <ul className="list-plain">
          <li>
            <strong>Numéro</strong> : {r.ref} (exemple), workflow « {r.workflow} »
          </li>
          <li>
            <strong>File</strong> : {queue(r.routing.queue)} <span className="muted">({r.routing.reason})</span>
          </li>
          <li>
            <strong>Priorité</strong> : {priority(r.priority)} <span className="muted">({r.priority_reason})</span>
          </li>
          <li>
            <strong>SLA</strong> : {r.policy || 'aucun'} <span className="muted">({r.policy_reason})</span>
          </li>
          {r.fields.length > 0 && (
            <li>
              <strong>Champs du formulaire</strong> :{' '}
              {r.fields.map((f) => `${f.label}${f.required ? ' *' : ''}${f.shown ? '' : ' (masqué)'}${f.portal ? ' (portail)' : ''}`).join(', ')}
            </li>
          )}
        </ul>
      </Panel>
      <ol className="sim">
        {r.frames.map((f, i) => (
          <li key={i} className={`sim-frame ${f.error ? 'sim-failed' : ''}`}>
            <div className="row">
              <strong>{f.label}</strong>
              <span className="muted small">{dateTime(f.at)}</span>
              {i > 0 && i === r.frames.length - 1 && (
                <button type="button" className="link-btn small" onClick={() => play(steps.slice(0, -1))}>
                  Annuler cette étape
                </button>
              )}
            </div>
            {f.error ? (
              <Notice tone="bad">Impossible : {f.error}.</Notice>
            ) : (
              <>
                <div className="row">
                  <ColorBadge color={flow?.statuses.find((s) => s.key === f.status)?.color || categoryTone[f.status_category]}>{f.status_label}</ColorBadge>
                  {f.status_public !== f.status_label && <span className="muted small">demandeur : « {f.status_public} »</span>}
                  {priority(f.priority)}
                  <span className="small">{queue(f.queue)}</span>
                  {f.tags.map((t) => (
                    <Badge key={t}>{model.lists.tags.find((x) => x.key === t)?.label ?? t}</Badge>
                  ))}
                </div>
                {(f.clocks ?? []).filter((k) => k.started_at).length > 0 && (
                  <div className="row small">
                    {(f.clocks ?? [])
                      .filter((k) => k.started_at)
                      .map((k) => (
                        <span key={k.counter} className={`sim-clock ${k.breached ? 'late' : ''}`}>
                          {k.label ?? k.counter} : {k.stopped_at ? (k.breached ? 'arrêté en retard' : 'arrêté') : k.paused_at ? 'en pause' : k.due ? `échéance ${dateTime(k.due)}` : 'mesuré sans objectif'}
                          {k.minutes > 0 && ` (${minutesLabel(k.minutes)})`}
                        </span>
                      ))}
                  </div>
                )}
                {f.approval && <p className="small">En attente d’approbation : {f.approval.steps.map((s) => s.label).join(', puis ')}.</p>}
                {f.actions.length > 0 && (
                  <ul className="small sim-actions">
                    {f.actions.map((a, n) => (
                      <li key={n}>{a}</li>
                    ))}
                  </ul>
                )}
                {f.rules.length > 0 && (
                  <details className="small" open={f.rules.some((x) => x.matched)}>
                    <summary>
                      Règles : {f.rules.filter((x) => x.matched).length} exécutée(s) sur {f.rules.length} examinée(s)
                    </summary>
                    <ul className="sim-actions">
                      {f.rules.map((x, n) => (
                        <li key={n} className={x.matched ? '' : 'muted'}>
                          {x.matched ? '✓' : '–'} {x.label}
                          {x.matched ? (x.actions?.length ? ` : ${x.actions.join(' ; ')}` : '') : ` : ${x.reason || 'conditions non remplies'}`}
                        </li>
                      ))}
                    </ul>
                  </details>
                )}
              </>
            )}
          </li>
        ))}
      </ol>
      {last && <Next key={steps.length + (failed ? 'x' : '')} f={last} flow={flow} failed={!!failed} busy={busy} onStep={(s) => play([...(failed ? steps.slice(0, -1) : steps), s])} />}
    </>
  )
}

/** Étape suivante : les transitions possibles, puis les événements extérieurs. */
function Next({ f, flow, failed, busy, onStep }: { f: Frame; flow?: Workflow; failed: boolean; busy: boolean; onStep: (s: Step) => void }) {
  const c = useConfig()
  const [ask, setAsk] = useState<Choice | null>(null)
  const [fields, setFields] = useState<Record<string, any>>({})
  const [hours, setHours] = useState(24)
  const facts = factOpts(c)
  const choices = f.choices ?? []
  const other = (what: string, label: string) => (
    <Button disabled={busy} onClick={() => onStep({ do: what })}>
      {label}
    </Button>
  )
  const go = (x: Choice) => {
    if (x.required?.length) {
      setFields({})
      setAsk(x)
    } else onStep({ do: 'transition', key: x.key })
  }
  const button = (x: Choice) => (
    <Button key={x.key} variant={x.menu ? 'ghost' : 'default'} disabled={busy || !x.allowed} title={x.allowed ? `Vers « ${x.to_label} »` : x.reason} onClick={() => go(x)}>
      {x.label}
    </Button>
  )
  const requester = f.requester_choices ?? []
  const cond = ask && flow?.transitions.find((t) => t.key === ask.key)?.conditions
  return (
    <Panel title={failed ? 'Essayer autre chose' : 'Et ensuite ?'}>
      <div className="stack">
        {f.approval ? (
          <div className="row">
            {other('approve', 'Approuver')}
            {other('reject', 'Refuser')}
          </div>
        ) : null}
        {choices.length > 0 && (
          <div className="row">
            <span className="muted small">Un technicien :</span>
            {choices.filter((x) => !x.menu).map(button)}
            {choices.filter((x) => x.menu).map(button)}
          </div>
        )}
        {requester.length > 0 && (
          <p className="small muted">Le demandeur verrait au portail : {requester.map((x) => `« ${x.label} »${x.allowed ? '' : ' (indisponible)'}`).join(', ')}.</p>
        )}
        {ask && (
          <div className="stack step">
            <strong>{ask.label} : champs demandés</strong>
            {cond && <p className="muted small">Condition : {condText(c, cond)}.</p>}
            <div className="form-grid">
              {ask.required.map((k) => {
                const values = valuesOf(c, k)
                return (
                  <Field key={k} label={facts.find((x) => x.value === k)?.label ?? k}>
                    {values ? (
                      <Select value={fields[k] ?? ''} onChange={(e) => setFields({ ...fields, [k]: e.target.value })} options={[none(), ...values]} />
                    ) : (
                      <Input value={fields[k] ?? ''} onChange={(e) => setFields({ ...fields, [k]: e.target.value })} />
                    )}
                  </Field>
                )
              })}
            </div>
            <div className="row">
              <Button variant="primary" disabled={busy || ask.required.some((k) => blank(fields[k]))} onClick={() => onStep({ do: 'transition', key: ask.key, fields })}>
                {ask.label}
              </Button>
              <Button variant="ghost" onClick={() => setAsk(null)}>
                Annuler
              </Button>
            </div>
          </div>
        )}
        <div className="row">
          <span className="muted small">Ou bien :</span>
          {other('assign', 'Assigner un technicien')}
          {other('agent_reply', 'Un technicien répond')}
          {other('requester_reply', 'Le demandeur répond')}
          {other('tasks_done', 'Les tâches sont finies')}
          {other('children_closed', 'Les tickets enfants sont clos')}
        </div>
        <div className="row">
          <span className="small">Attendre</span>
          <Num aria-label="Heures à attendre" min={1} max={8760} style={{ width: 90 }} value={hours} onChange={setHours} />
          <span className="small">heures</span>
          <Button disabled={busy || hours < 1} onClick={() => onStep({ do: 'wait', hours })}>
            Avancer l’horloge
          </Button>
        </div>
      </div>
    </Panel>
  )
}
