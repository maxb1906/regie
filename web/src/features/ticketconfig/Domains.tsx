// Éditeurs des domaines simples : types, priorités, files, routage, catégories, listes, messages, règles.
import { useState, type ReactNode } from 'react'
import { useNavigate } from 'react-router-dom'
import { useApi } from '@/lib/hooks'
import { ago } from '@/lib/format'
import { ColorBadge, TicketLink } from '@/components/itsm'
import { Badge, Button, Check, Empty, ErrorBox, Field, IconButton, Input, Loading, Panel, Select, Tabs } from '@/components/ui'
import { useConfig, useDoc, type DocState } from './state'
import { actionLabel, eventLabel, integrationLabel, sinceLabel, slug, type CategoriesDoc, type Category, type Level, type ListsDoc, type MessagesDoc, type PrioritiesDoc, type QueuesDoc, type Rule, type RoutingDoc, type RulesDoc, type TicketTypeDef, type Trigger, type TypesDoc, type Variant } from './model'
import { categoryOpts, ColorPick, Group, ItemList, Multi, names, none, Num, opts, Sortable, TemplateText, type Opt } from './parts'
import { ActionsEditor, CondEditor, condText, factOpts } from './logic'
import { DocBar } from './DocBar'

/** Cadre commun : chargement, barre du document, sélection depuis un problème signalé. */
export function DocPage<T>({ domain, title, hint, children }: { domain: string; title: string; hint?: string; children: (doc: T, set: DocState<T>['set'], x: { d: DocState<T>; sel: string; select: (k: string) => void; ro: boolean }) => ReactNode }) {
  const d = useDoc<T>(domain)
  const [sel, select] = useState('')
  if (!d.doc || !d.server) return d.error ? <ErrorBox error={d.error} onRetry={d.reload} /> : <Loading />
  return (
    <div className="stack">
      <DocBar d={d} title={title} hint={hint} onPick={(i) => i.item && select(i.item)} />
      {children(d.doc, d.set, { d, sel, select, ro: !d.canEdit })}
    </div>
  )
}

const keysOf = (l?: { key: string }[]) => new Set((l ?? []).map((x) => x.key))
const liveTypes = (l: TicketTypeDef[]): Opt[] => opts(l)

// ---------- Types ----------

const workflowOpts = (w: Record<string, { label: string }>) => Object.entries(w).map(([value, x]) => ({ value, label: x.label }))

/** Exemple de numéro, comme le serveur le compose. */
export function sampleRef(t: Pick<TicketTypeDef, 'prefix' | 'format'>, now = new Date()) {
  return (t.format || '{PREFIXE}-{NNNN}')
    .replace('{PREFIXE}', t.prefix)
    .replace('{AAAA}', String(now.getFullYear()))
    .replace('{MM}', String(now.getMonth() + 1).padStart(2, '0'))
    .replace(/\{(N+)\}/, (_, n: string) => '42'.padStart(n.length, '0'))
}

export function TypesEditor() {
  const { model, usage } = useConfig()
  const nav = useNavigate()
  const flows = workflowOpts(model.workflow)
  return (
    <DocPage<TypesDoc> domain="types" title="Types de tickets" hint="Ce qu’on peut ouvrir : incident, demande, changement, ou vos propres types.">
      {(doc, set, { d, sel, select, ro }) => {
        const types = (l: TicketTypeDef[]) => set({ ...doc, types: l }, { merge: 'types' })
        return (
          <>
            <Panel>
              <ItemList<TicketTypeDef>
                items={doc.types}
                onChange={types}
                what="un type"
                newLabel="Nouveau type"
                disabled={ro}
                saved={keysOf((d.server!.published as TypesDoc | null)?.types)}
                selected={sel}
                onSelect={select}
                usage={usage.type ?? usage.types}
                create={(label, key) => ({ key, label, prefix: 'TCK', format: '{PREFIXE}-{AAAA}-{NNNN}', workflow: flows[0]?.value, active: true })}
                badge={(t) => !t.active && <Badge>inactif</Badge>}
                locked={(t) => {
                  const by = Object.entries(doc.integrations).filter(([, v]) => v === t.key).map(([k]) => integrationLabel[k]?.[0] ?? k)
                  return by.length ? `Utilisé par : ${by.join(', ')}. Choisissez d’abord un autre type plus bas.` : ''
                }}
                renamed={(l) => l}
                editor={(t, patch) => (
                  <>
                    <div className="form-grid">
                      <Field label="Pluriel">
                        <Input value={t.plural ?? ''} onChange={(e) => patch({ plural: e.target.value || undefined })} placeholder={`${t.label}s`} />
                      </Field>
                      <Field label="Description" hint="Affichée à la création">
                        <Input value={t.description ?? ''} onChange={(e) => patch({ description: e.target.value || undefined })} />
                      </Field>
                      <Field label="Préfixe">
                        <Input value={t.prefix} maxLength={10} onChange={(e) => patch({ prefix: e.target.value })} />
                      </Field>
                      <Field label="Format du numéro" hint={`Exemple : ${sampleRef(t)}. Repères : {PREFIXE}, {AAAA}, {MM} et {NNNN}`}>
                        <Input value={t.format} onChange={(e) => patch({ format: e.target.value })} />
                      </Field>
                    </div>
                    <Check label="Repartir à 1 chaque année" hint="Le format doit alors contenir {AAAA}" checked={!!t.yearly_reset} onChange={(x) => patch({ yearly_reset: x || undefined })} />
                    <Group label="Couleur">
                      <ColorPick value={t.color} onChange={(color) => patch({ color })} />
                    </Group>
                    <Check label="Actif" hint="Inactif : plus de création ; les tickets existants vont jusqu’à leur clôture" checked={t.active} onChange={(active) => patch({ active })} />
                    <Check label="Visible au portail" hint="Le demandeur y suit ses tickets de ce type" checked={!!t.portal} onChange={(x) => patch({ portal: x || undefined, portal_form: x ? t.portal_form : undefined })} />
                    {t.portal && !t.planned && model.types.integrations.portal !== t.key && (
                      <Check label="Au choix dans « Signaler un problème »" hint="Sinon, ce type n’arrive que par le catalogue ou la console" checked={!!t.portal_form} onChange={(x) => patch({ portal_form: x || undefined })} />
                    )}
                    <Check label="Ticket planifié" hint="Plan de mise en œuvre, fenêtre, calendrier des changements et analyse d’impact ; pas de SLA" checked={!!t.planned} onChange={(x) => patch({ planned: x || undefined })} />
                    <Field label="Calendrier ouvré" hint="Pour les SLA de ce type, sauf réglage de la file ou de la politique">
                      <Select value={t.calendar ?? ''} onChange={(e) => patch({ calendar: e.target.value || undefined })} options={[none('Celui de la politique SLA'), ...opts(model.sla.calendars, t.calendar)]} />
                    </Field>
                    {!t.variants?.length && (
                      <Field label="Workflow">
                        <Select value={t.workflow ?? ''} onChange={(e) => patch({ workflow: e.target.value || undefined })} options={[none(), ...flows]} />
                      </Field>
                    )}
                    <Variants t={t} patch={patch} flows={flows} saved={keysOf((d.server!.published as TypesDoc | null)?.types.find((x) => x.key === t.key)?.variants)} />
                    <div className="row">
                      {(t.variants?.length ? [...new Set(t.variants.map((v) => v.workflow))] : [t.workflow]).filter(Boolean).map((k) => (
                        <button key={k} type="button" className="link-btn small" onClick={() => nav(`/tickets/config/workflow/${k}`)}>
                          Ouvrir le workflow « {model.workflow[k!]?.label ?? k} »
                        </button>
                      ))}
                      <button
                        type="button"
                        className="link-btn small"
                        onClick={() => {
                          const label = `${t.label} (copie)`
                          const key = slug(label, doc.types.map((x) => x.key))
                          types([...doc.types, { ...structuredClone(t), key, label, archived: undefined, replaced_by: undefined }])
                          select(key)
                        }}
                      >
                        Dupliquer ce type
                      </button>
                    </div>
                  </>
                )}
              />
            </Panel>
            <Panel title="Qui crée quoi">
              <fieldset className="plain-set form-grid" disabled={ro}>
                {Object.entries(integrationLabel).map(([k, [label, hint]]) => (
                  <Field key={k} label={label} hint={hint}>
                    <Select value={doc.integrations[k] ?? ''} onChange={(e) => set({ ...doc, integrations: { ...doc.integrations, [k]: e.target.value } })} options={[none(), ...liveTypes(doc.types.filter((t) => t.active))]} />
                  </Field>
                ))}
              </fieldset>
            </Panel>
          </>
        )
      }}
    </DocPage>
  )
}

function Variants({ t, patch, flows, saved }: { t: TicketTypeDef; patch: (p: Partial<TicketTypeDef>) => void; flows: Opt[]; saved: Set<string> }) {
  const list = t.variants ?? []
  const put = (l: Variant[]) => patch({ variants: l.length ? l : undefined, default_variant: l.some((v) => v.key === t.default_variant) ? t.default_variant : l[0]?.key, ...(l.length ? { workflow: undefined } : { workflow: t.workflow ?? list[0]?.workflow }) })
  return (
    <Group label="Variantes" hint={list.length ? 'Chaque variante suit son propre workflow' : 'Facultatif : un même type peut suivre plusieurs workflows (changement standard, normal, urgent)'}>
      <Sortable
        items={list}
        rowKey={(_, i) => String(i)}
        onChange={put}
        render={(v, i) => {
          const set = (p: Partial<Variant>) => put(list.map((x, j) => (j === i ? { ...x, ...p } : x)))
          return (
            <div className="stack step">
              <div className="form-grid">
                <Field label="Libellé">
                  <Input value={v.label} onChange={(e) => set({ label: e.target.value, ...(saved.has(v.key) ? {} : { key: slug(e.target.value, list.filter((_, j) => j !== i).map((x) => x.key)) }) })} />
                </Field>
                <Field label="Workflow">
                  <Select value={v.workflow} onChange={(e) => set({ workflow: e.target.value })} options={[none(), ...flows]} />
                </Field>
                <Field label="Description" wide>
                  <Input value={v.description ?? ''} onChange={(e) => set({ description: e.target.value || undefined })} />
                </Field>
              </div>
              <ColorPick value={v.color} onChange={(color) => set({ color })} />
              <div className="row">
                <Check label="Proposée d’office" checked={t.default_variant === v.key} onChange={(x) => x && patch({ default_variant: v.key })} />
                <Check label="Seulement depuis un modèle" checked={!!v.template_only} onChange={(x) => set({ template_only: x || undefined })} />
                <IconButton icon="trash" label="Retirer la variante" onClick={() => put(list.filter((_, j) => j !== i))} />
              </div>
            </div>
          )
        }}
      />
      <button type="button" className="link-btn small" onClick={() => put([...list, { key: slug(`Variante ${list.length + 1}`, list.map((x) => x.key)), label: `Variante ${list.length + 1}`, workflow: t.workflow ?? flows[0]?.value ?? '' }])}>
        + Variante
      </button>
    </Group>
  )
}

// ---------- Priorités ----------

export function PrioritiesEditor() {
  const { usage, model } = useConfig()
  const [by, setBy] = useState('')
  return (
    <DocPage<PrioritiesDoc> domain="priorities" title="Priorités" hint="L’impact et l’urgence donnent la priorité ; un technicien peut la forcer en donnant un motif.">
      {(doc, set, { d, sel, select, ro }) => {
        const imp = doc.impacts.filter((l) => !l.archived)
        const urg = doc.urgencies.filter((l) => !l.archived)
        const matrix = by ? (doc.by_type?.[by] ?? {}) : doc.matrix
        const level = (k?: string) => doc.levels.find((l) => l.key === k && !l.archived)
        const cell = (k: string, v: string) => {
          if (!by) return set({ ...doc, matrix: { ...doc.matrix, [k]: v } })
          const m = { ...matrix }
          if (v) m[k] = v
          else delete m[k]
          const all = { ...doc.by_type, [by]: m }
          if (!Object.keys(m).length) delete all[by]
          set({ ...doc, by_type: Object.keys(all).length ? all : undefined })
        }
        return (
          <>
            <Panel
              title="Matrice impact × urgence"
              actions={<Select aria-label="Matrice" value={by} onChange={(e) => setBy(e.target.value)} options={[none('Pour tous les types'), ...model.types.types.filter((t) => !t.archived).map((t) => ({ value: t.key, label: `${t.label}${doc.by_type?.[t.key] ? ' (propre)' : ''}` }))]} />}
            >
              <fieldset className="plain-set" disabled={ro}>
                <div className="table-wrap">
                  <table className="table matrix">
                    <thead>
                      <tr>
                        <th scope="col">Impact ↓ urgence →</th>
                        {urg.map((u) => (
                          <th key={u.value} scope="col">
                            {u.label}
                          </th>
                        ))}
                      </tr>
                    </thead>
                    <tbody>
                      {imp.map((i) => (
                        <tr key={i.value}>
                          <th scope="row">{i.label}</th>
                          {urg.map((u) => {
                            const k = `${i.value}:${u.value}`
                            const l = level(matrix[k]) ?? level(doc.matrix[k])
                            return (
                              <td key={u.value}>
                                <div className="matrix-cell">
                                  {l ? <ColorBadge color={l.color}>{l.short}</ColorBadge> : <Badge tone="bad">à choisir</Badge>}
                                  <Select aria-label={`${i.label} × ${u.label}`} value={matrix[k] ?? ''} onChange={(e) => cell(k, e.target.value)} options={[none(by ? 'Comme les autres types' : '—'), ...opts(doc.levels, matrix[k])]} />
                                </div>
                              </td>
                            )
                          })}
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </fieldset>
            </Panel>
            <Panel title="Niveaux de priorité">
              <p className="muted small">Du plus urgent au moins urgent.</p>
              <ItemList
                items={doc.levels}
                onChange={(levels) => set({ ...doc, levels }, { merge: 'levels' })}
                what="un niveau"
                newLabel="Nouvelle priorité"
                disabled={ro}
                saved={keysOf((d.server!.published as PrioritiesDoc | null)?.levels)}
                selected={sel}
                onSelect={select}
                usage={usage.priority ?? usage.priorities}
                create={(label, key) => ({ key, label, short: `P${doc.levels.filter((l) => !l.archived).length + 1}`, color: 'muted' })}
                badge={(l) => <ColorBadge color={l.color}>{l.short}</ColorBadge>}
                locked={(l) => (Object.values(doc.matrix).includes(l.key) || doc.fallback === l.key ? 'Employée par la matrice : choisissez d’abord une autre priorité dans ces cases.' : '')}
                editor={(l, patch) => (
                  <>
                    <Field label="Abréviation" hint="Affichée dans les listes">
                      <Input value={l.short} maxLength={8} onChange={(e) => patch({ short: e.target.value })} />
                    </Field>
                    <Group label="Couleur">
                      <ColorPick value={l.color} onChange={(color) => patch({ color })} />
                    </Group>
                    <p className="muted small">Les délais de chaque priorité se règlent dans « SLA ».</p>
                  </>
                )}
              />
            </Panel>
            <div className="two-col">
              <Levels title="Impact" list={doc.impacts} def={doc.default_impact} ro={ro} onChange={(impacts, default_impact) => set({ ...doc, impacts, default_impact }, { merge: 'impacts' })} />
              <Levels title="Urgence" list={doc.urgencies} def={doc.default_urgency} ro={ro} onChange={(urgencies, default_urgency) => set({ ...doc, urgencies, default_urgency }, { merge: 'urgencies' })} />
            </div>
            <Panel title="Priorité de repli">
              <fieldset className="plain-set" disabled={ro}>
                <Field label="Si la matrice ne donne rien" hint="Tickets planifiés, ou niveau archivé depuis">
                  <Select value={doc.fallback} onChange={(e) => set({ ...doc, fallback: e.target.value })} options={opts(doc.levels, doc.fallback)} />
                </Field>
              </fieldset>
            </Panel>
          </>
        )
      }}
    </DocPage>
  )
}

function Levels({ title, list, def, ro, onChange }: { title: string; list: Level[]; def: number; ro: boolean; onChange: (l: Level[], def: number) => void }) {
  const live = list.filter((l) => !l.archived)
  const old = list.filter((l) => l.archived)
  const put = (l: Level[], d = def) => onChange([...l, ...old], d)
  return (
    <Panel title={title}>
      <fieldset className="plain-set stack" disabled={ro}>
        <Sortable
          items={live}
          disabled={ro}
          rowKey={(l) => String(l.value)}
          onChange={put}
          render={(l, i) => {
            const set = (p: Partial<Level>) => put(live.map((x, j) => (j === i ? { ...x, ...p } : x)))
            return (
              <div className="stack step">
                <Field label="Libellé">
                  <Input value={l.label} onChange={(e) => set({ label: e.target.value })} />
                </Field>
                <Field label="Aide à la saisie (console)">
                  <Input value={l.help ?? ''} onChange={(e) => set({ help: e.target.value || undefined })} />
                </Field>
                <Field label="Formulation du portail">
                  <Input value={l.public ?? ''} placeholder={l.label} onChange={(e) => set({ public: e.target.value || undefined })} />
                </Field>
                <div className="row">
                  <Check label="Par défaut" checked={def === l.value} onChange={(x) => x && put(live, l.value)} />
                  {live.length > 1 && (
                    <Button variant="ghost" onClick={() => onChange([...live.filter((x) => x !== l), ...old, { ...l, archived: true }], def === l.value ? live.find((x) => x !== l)!.value : def)}>
                      Archiver
                    </Button>
                  )}
                </div>
              </div>
            )
          }}
        />
        <div className="row">
          <Button icon="plus" onClick={() => put([...live, { value: Math.max(0, ...list.map((l) => l.value)) + 1, label: 'Nouveau niveau' }])}>
            Ajouter un niveau
          </Button>
          {old.map((l) => (
            <button key={l.value} type="button" className="link-btn small" onClick={() => onChange([...live, { ...l, archived: undefined }, ...old.filter((x) => x !== l)], def)}>
              Rétablir « {l.label} »
            </button>
          ))}
        </div>
      </fieldset>
    </Panel>
  )
}

// ---------- Files ----------

export function QueuesEditor() {
  const { model, refs, usage } = useConfig()
  return (
    <DocPage<QueuesDoc> domain="queues" title="Files" hint="Qui traite quoi. S’applique dès l’enregistrement.">
      {(doc, set, { d, sel, select, ro }) => (
        <>
          <Panel>
            <ItemList
              items={doc.queues}
              onChange={(queues) => set({ ...doc, queues }, { merge: 'queues' })}
              what="une file"
              newLabel="Nouvelle file"
              disabled={ro}
              saved={keysOf((d.server!.published as QueuesDoc | null)?.queues)}
              selected={sel}
              onSelect={select}
              usage={usage.queue ?? usage.queues}
              create={(label, key) => ({ key, label })}
              badge={(q) => doc.default === q.key && <Badge tone="info">par défaut</Badge>}
              locked={(q) => (doc.default === q.key ? 'File par défaut : choisissez-en d’abord une autre.' : '')}
              editor={(q, patch) => {
                const members = (kind: string) => (q.members ?? []).filter((m) => m.kind === kind).map((m) => m.value)
                const setMembers = (kind: string, l?: string[]) => {
                  const next = [...(q.members ?? []).filter((m) => m.kind !== kind), ...(l ?? []).map((value) => ({ kind, value }))]
                  patch({ members: next.length ? next : undefined })
                }
                return (
                  <>
                    <Field label="Description">
                      <Input value={q.description ?? ''} onChange={(e) => patch({ description: e.target.value || undefined })} />
                    </Field>
                    <Group label="Membres">
                      <Multi value={members('user')} options={names(refs.user)} placeholder="Un compte…" onChange={(l) => setMembers('user', l)} />
                    </Group>
                    <Group label="Groupes LDAP">
                      <Multi value={members('ldap_group')} options={[]} free="Nom du groupe, puis Entrée" onChange={(l) => setMembers('ldap_group', l)} />
                    </Group>
                    <div className="form-grid">
                      <Field label="Responsable" hint="Destinataire possible des alertes SLA et des règles">
                        <Select value={q.lead ?? ''} onChange={(e) => patch({ lead: e.target.value || undefined })} options={[none('Personne'), ...names(refs.user)]} />
                      </Field>
                      <Group label="Types acceptés">
                        <Multi value={q.types} options={liveTypes(model.types.types)} empty="Tous" onChange={(types) => patch({ types })} />
                      </Group>
                      <Field label="E-mail de la file" hint="Prévenu de chaque nouveau ticket">
                        <Input type="email" value={q.email ?? ''} onChange={(e) => patch({ email: e.target.value || undefined })} />
                      </Field>
                      <Field label="Adresse d’expédition" hint="Vide : celle de Régie. Votre serveur SMTP doit l’accepter">
                        <Input type="email" value={q.from_email ?? ''} onChange={(e) => patch({ from_email: e.target.value || undefined })} />
                      </Field>
                      <Field label="Calendrier ouvré">
                        <Select value={q.calendar ?? ''} onChange={(e) => patch({ calendar: e.target.value || undefined })} options={[none('Celui de la politique SLA'), ...opts(model.sla.calendars, q.calendar)]} />
                      </Field>
                      <Field label="Politique SLA">
                        <Select value={q.policy ?? ''} onChange={(e) => patch({ policy: e.target.value || undefined })} options={[none('Selon le type'), ...opts(model.sla.policies, q.policy)]} />
                      </Field>
                    </div>
                  </>
                )
              }}
            />
          </Panel>
          <Panel title="Réglages communs">
            <fieldset className="plain-set stack" disabled={ro}>
              <Field label="File par défaut" hint="Reçoit les tickets qu’aucune règle de routage n’oriente">
                <Select value={doc.default} onChange={(e) => set({ ...doc, default: e.target.value })} options={opts(doc.queues, doc.default)} />
              </Field>
              <Check label="L’assigné doit être membre de la file" hint="Une file sans membre accepte tout le monde" checked={!!doc.check_membership} onChange={(x) => set({ ...doc, check_membership: x || undefined })} />
            </fieldset>
          </Panel>
        </>
      )}
    </DocPage>
  )
}

// ---------- Routage ----------

export function RoutingEditor() {
  const c = useConfig()
  const { model } = c
  const nav = useNavigate()
  return (
    <DocPage<RoutingDoc> domain="routing" title="Routage" hint="La première règle qui correspond choisit la file ; sinon, la file par défaut.">
      {(doc, set, { d, sel, select, ro }) => (
        <>
          <Panel
            actions={
              <Button onClick={() => nav('/tickets/config/simulate')}>Tester un ticket</Button>
            }
            title="Règles, dans l’ordre d’essai"
          >
            <ItemList
              items={doc.rules}
              plain
              onChange={(rules) => set({ ...doc, rules }, { merge: 'routing' })}
              what="une règle"
              newLabel="Nouvelle règle"
              disabled={ro}
              saved={keysOf((d.server!.published as RoutingDoc | null)?.rules)}
              selected={sel}
              onSelect={select}
              create={(label, key) => ({ key, label, enabled: true, queue: model.queues.default })}
              badge={(r) => (r.enabled ? <Badge tone="info">{model.queues.queues.find((q) => q.key === r.queue)?.label ?? r.queue}</Badge> : <Badge>en pause</Badge>)}
              editor={(r, patch) => (
                <>
                  <Check label="Active" checked={r.enabled} onChange={(enabled) => patch({ enabled })} />
                  <Group label="Si">
                    <CondEditor value={r.when} onChange={(when) => patch({ when })} empty="Aucune condition : la règle prend tous les tickets qui arrivent jusqu’à elle." />
                  </Group>
                  <div className="form-grid">
                    <Field label="Alors, la file">
                      <Select value={r.queue} onChange={(e) => patch({ queue: e.target.value })} options={[none(), ...opts(model.queues.queues, r.queue)]} />
                    </Field>
                    <Field label="Et la priorité">
                      <Select value={r.priority ?? ''} onChange={(e) => patch({ priority: e.target.value || undefined })} options={[none('Inchangée'), ...opts(model.priorities.levels, r.priority)]} />
                    </Field>
                  </div>
                  <Group label="Et les étiquettes">
                    <Multi value={r.tags} options={opts(model.lists.tags, r.tags)} empty="Aucune" onChange={(tags) => patch({ tags })} />
                  </Group>
                </>
              )}
            />
            {doc.rules.length > 0 && (
              <ol className="small muted rules-text">
                {doc.rules.filter((r) => r.enabled).map((r) => (
                  <li key={r.key}>
                    Si {condText(c, r.when)} → {model.queues.queues.find((q) => q.key === r.queue)?.label ?? r.queue}
                  </li>
                ))}
                <li>Sinon → {model.queues.queues.find((q) => q.key === model.queues.default)?.label}</li>
              </ol>
            )}
          </Panel>
          <Panel>
            <fieldset className="plain-set" disabled={ro}>
              <Check label="Refaire le routage quand la catégorie change" hint="Sinon, il n’a lieu qu’à la création" checked={!!doc.on_category_change} onChange={(x) => set({ ...doc, on_category_change: x || undefined })} />
            </fieldset>
          </Panel>
        </>
      )}
    </DocPage>
  )
}

// ---------- Catégories ----------

export function CategoriesEditor() {
  const { model, refs, usage } = useConfig()
  return (
    <DocPage<CategoriesDoc> domain="categories" title="Catégories" hint="Arbre de profondeur libre. S’applique dès l’enregistrement.">
      {(doc, set, { d, sel, select, ro }) => {
        const list = doc.categories
        // Présentation en arbre : chaque enfant suit son parent, la liste garde l'ordre choisi.
        const ordered: Category[] = []
        const level = new Map<string, number>()
        const walk = (parent: string, n: number) => {
          for (const c of list.filter((x) => (x.parent ?? '') === parent && !level.has(x.key))) {
            level.set(c.key, n)
            ordered.push(c)
            walk(c.key, n + 1)
          }
        }
        walk('', 0)
        for (const c of list) if (!level.has(c.key)) ordered.push(c)
        const under = (k: string): string[] => list.filter((c) => c.parent === k).flatMap((c) => [c.key, ...under(c.key)])
        return (
          <Panel>
            <ItemList<Category>
              items={ordered}
              onChange={(categories) => set({ categories }, { merge: 'categories' })}
              what="une catégorie"
              newLabel="Nouvelle catégorie"
              disabled={ro}
              saved={keysOf((d.server!.published as CategoriesDoc | null)?.categories)}
              selected={sel}
              onSelect={select}
              usage={usage.category ?? usage.categories}
              create={(label, key) => ({ key, label, parent: list.find((c) => c.key === sel)?.parent })}
              renamed={(l, from, to) => l.map((c) => (c.parent === from ? { ...c, parent: to } : c))}
              badge={(c) => (
                <span className="row nowrap">
                  {(level.get(c.key) ?? 0) > 0 && <span className="muted small">sous {list.find((x) => x.key === c.parent)?.label}</span>}
                  {c.portal && <Badge tone="info">portail</Badge>}
                </span>
              )}
              locked={(c) => (under(c.key).length ? 'Contient des sous-catégories : déplacez-les d’abord.' : '')}
              editor={(c, patch) => {
                const below = under(c.key)
                return (
                  <>
                    <div className="form-grid">
                      <Field label="Sous">
                        <Select value={c.parent ?? ''} onChange={(e) => patch({ parent: e.target.value || undefined })} options={[none('À la racine'), ...categoryOpts({ ...model, categories: doc }, c.parent).filter((o) => o.value !== c.key && !below.includes(o.value))]} />
                      </Field>
                      <Group label="Types concernés">
                        <Multi value={c.types} options={liveTypes(model.types.types)} empty="Tous" onChange={(types) => patch({ types })} />
                      </Group>
                      <Field label="File suggérée" hint="Si aucune règle de routage ne s’applique">
                        <Select value={c.queue ?? ''} onChange={(e) => patch({ queue: e.target.value || undefined })} options={[none('Aucune'), ...opts(model.queues.queues, c.queue)]} />
                      </Field>
                      <Field label="Priorité suggérée" hint="Remplace celle de la matrice, à la création">
                        <Select value={c.priority ?? ''} onChange={(e) => patch({ priority: e.target.value || undefined })} options={[none('Aucune'), ...opts(model.priorities.levels, c.priority)]} />
                      </Field>
                    </div>
                    <Check label="Proposée au portail" checked={!!c.portal} onChange={(x) => patch({ portal: x || undefined })} />
                    {c.portal && (
                      <Field label="Libellé au portail">
                        <Input value={c.public ?? ''} placeholder={c.label} onChange={(e) => patch({ public: e.target.value || undefined })} />
                      </Field>
                    )}
                    <Group label="Articles associés" hint="Proposés sur les tickets de cette catégorie">
                      <Multi value={c.articles} options={names(refs.article)} empty="Aucun" onChange={(articles) => patch({ articles })} />
                    </Group>
                  </>
                )
              }}
            />
          </Panel>
        )
      }}
    </DocPage>
  )
}

// ---------- Listes et délais ----------

type ListKey = 'closure_codes' | 'tags' | 'sources' | 'hold_reasons' | 'reject_reasons'
const listTabs: { id: ListKey; label: string; what: string; fresh: string; usage: string }[] = [
  { id: 'closure_codes', label: 'Codes de clôture', what: 'un code', fresh: 'Nouveau code', usage: 'closure_code' },
  { id: 'tags', label: 'Étiquettes', what: 'une étiquette', fresh: 'Nouvelle étiquette', usage: 'tag' },
  { id: 'sources', label: 'Sources', what: 'une source', fresh: 'Nouvelle source', usage: 'source' },
  { id: 'hold_reasons', label: 'Motifs d’attente', what: 'un motif', fresh: 'Nouveau motif', usage: 'hold_reason' },
  { id: 'reject_reasons', label: 'Motifs de refus', what: 'un motif', fresh: 'Nouveau motif', usage: 'reject_reason' },
]

export function ListsEditor() {
  const { model, usage } = useConfig()
  const [tab, setTab] = useState<ListKey>('closure_codes')
  const t = listTabs.find((x) => x.id === tab)!
  return (
    <DocPage<ListsDoc> domain="lists" title="Listes et délais" hint="S’applique dès l’enregistrement.">
      {(doc, set, { d, sel, select, ro }) => {
        const delay = (k: keyof ListsDoc['delays'], label: string, hint: string) => (
          <Field label={label} hint={hint}>
            <Num max={365} value={doc.delays[k]} onChange={(v) => set({ ...doc, delays: { ...doc.delays, [k]: v } }, { merge: k })} />
          </Field>
        )
        return (
          <>
            <Panel>
              <Tabs tabs={listTabs.map((x) => ({ id: x.id, label: x.label }))} value={tab} onChange={(x) => { setTab(x); select('') }} />
              <ItemList<any>
                key={tab}
                items={doc[tab]}
                onChange={(l) => set({ ...doc, [tab]: l }, { merge: tab })}
                what={t.what}
                newLabel={t.fresh}
                disabled={ro}
                saved={keysOf((d.server!.published as ListsDoc | null)?.[tab])}
                selected={sel}
                onSelect={select}
                usage={usage[t.usage]}
                create={(label, key) => ({ key, label, ...(tab === 'tags' ? { color: 'info' } : {}) })}
                badge={(x) => tab === 'tags' && <ColorBadge color={x.color}>{x.label}</ColorBadge>}
                editor={(x, patch) =>
                  tab === 'tags' ? (
                    <Group label="Couleur">
                      <ColorPick value={x.color} onChange={(color) => patch({ color })} />
                    </Group>
                  ) : null
                }
              />
            </Panel>
            <Panel title="Délais automatiques">
              <fieldset className="plain-set form-grid" disabled={ro}>
                {delay('auto_close_days', 'Clore un ticket résolu après (jours)', '0 : jamais')}
                {delay('reopen_days', 'Réouverture par le demandeur pendant (jours)', '0 : sans limite')}
                {delay('remind_days', 'Relancer le demandeur en attente après (jours)', '0 : jamais')}
                {delay('give_up_days', 'Puis clore sans réponse après (jours)', 'Compté depuis la relance ; 0 : jamais')}
              </fieldset>
            </Panel>
            <Panel title="Tableau des tickets">
              <fieldset className="plain-set form-grid" disabled={ro}>
                <Field label="Colonnes">
                  <Select value={doc.kanban.mode} onChange={(e) => set({ ...doc, kanban: e.target.value === 'workflow' ? { mode: 'workflow', workflow: doc.kanban.workflow || Object.keys(model.workflow)[0] } : { mode: 'category' } })} options={[{ value: 'category', label: 'Par catégorie d’état' }, { value: 'workflow', label: 'Par statut d’un workflow' }]} />
                </Field>
                {doc.kanban.mode === 'workflow' && (
                  <Field label="Workflow" hint="Seuls ses tickets paraissent dans le tableau">
                    <Select value={doc.kanban.workflow ?? ''} onChange={(e) => set({ ...doc, kanban: { mode: 'workflow', workflow: e.target.value } })} options={workflowOpts(model.workflow)} />
                  </Field>
                )}
              </fieldset>
            </Panel>
            <Panel title="Fenêtre proposée pour un changement">
              <fieldset className="plain-set form-grid" disabled={ro}>
                <Field label="Début">
                  <Input type="time" value={doc.change.window_start} onChange={(e) => set({ ...doc, change: { ...doc.change, window_start: e.target.value } }, { merge: 'win' })} />
                </Field>
                <Field label="Durée (minutes)">
                  <Num min={5} max={10080} value={doc.change.window_minutes} onChange={(window_minutes) => set({ ...doc, change: { ...doc.change, window_minutes } }, { merge: 'winm' })} />
                </Field>
              </fieldset>
              <p className="muted small">Les périodes de gel se règlent dans Changements › Calendrier.</p>
            </Panel>
          </>
        )
      }}
    </DocPage>
  )
}

// ---------- Messages ----------

const core = ['created_requester', 'created_queue', 'assigned', 'reply', 'requester_reply', 'resolved', 'rejected', 'approval', 'approval_done', 'sla', 'reminder']

const sample: Record<string, string> = {
  'ticket.ref': 'INC-2026-0042', 'ticket.title': 'Écran noir au démarrage', 'ticket.description': 'L’écran reste noir depuis ce matin.', 'ticket.type': 'Incident', 'ticket.type_min': 'incident', 'ticket.status': 'En cours',
  'ticket.priority': 'P2', 'ticket.priority_label': 'P2 — Haute', 'ticket.category': 'Matériel', 'ticket.queue': 'Support', 'ticket.assignee': 'Camille Martin', 'ticket.requester': 'Alex Dupont', 'ticket.creator': 'Alex Dupont',
  'ticket.resolution': 'Câble remplacé.', 'ticket.window': '', 'ticket.url': 'https://regie.exemple/tickets/42', 'ticket.portal_url': 'https://portail.exemple/tickets/42', message: 'Pouvez-vous redémarrer le poste ?',
}
const render = (s: string) => s.replace(/\{\{\s*([a-z0-9_.]+)\s*\}\}/g, (m, k) => sample[k] ?? (k.startsWith('cf.') ? '…' : m)).trim()

export function MessagesEditor() {
  const { model } = useConfig()
  const [tab, setTab] = useState<'templates' | 'canned'>('templates')
  return (
    <DocPage<MessagesDoc> domain="messages" title="Messages" hint="E-mails envoyés par Régie et réponses prêtes à insérer. S’applique dès l’enregistrement.">
      {(doc, set, { d, sel, select, ro }) => {
        const pub = d.server!.published as MessagesDoc | null
        return (
          <Panel>
            <Tabs tabs={[{ id: 'templates', label: 'Modèles d’e-mail' }, { id: 'canned', label: 'Réponses types' }]} value={tab} onChange={(x) => { setTab(x); select('') }} />
            {tab === 'templates' ? (
              <ItemList
                items={doc.templates}
                onChange={(templates) => set({ ...doc, templates }, { merge: 'templates' })}
                what="un modèle"
                newLabel="Nouveau modèle"
                disabled={ro}
                saved={keysOf(pub?.templates)}
                selected={sel}
                onSelect={select}
                create={(label, key) => ({ key, label, subject: '[{{ticket.ref}}] {{ticket.title}}', body: '{{message}}' })}
                badge={(t) => t.off && <Badge>désactivé</Badge>}
                locked={(t) => (core.includes(t.key) ? 'Employé par Régie : désactivez-le pour ne plus l’envoyer.' : '')}
                editor={(t, patch) => (
                  <>
                    <Check label="Envoyer cet e-mail" checked={!t.off} onChange={(x) => patch({ off: x ? undefined : true })} />
                    <Field label="Objet">
                      <Input value={t.subject} onChange={(e) => patch({ subject: e.target.value })} />
                    </Field>
                    <Group label="Texte">
                      <TemplateText label="Texte" rows={9} value={t.body} onChange={(body) => patch({ body })} />
                    </Group>
                    <Group label="Aperçu">
                      <div className="mail-preview">
                        <strong>{render(t.subject)}</strong>
                        <p>{render(t.body)}</p>
                      </div>
                    </Group>
                  </>
                )}
              />
            ) : (
              <ItemList
                items={doc.canned}
                onChange={(canned) => set({ ...doc, canned }, { merge: 'canned' })}
                what="une réponse"
                newLabel="Nouvelle réponse"
                disabled={ro}
                saved={keysOf(pub?.canned)}
                selected={sel}
                onSelect={select}
                create={(label, key) => ({ key, label, body: '' })}
                badge={(t) => t.internal && <Badge>note interne</Badge>}
                editor={(t, patch) => (
                  <>
                    <Group label="Texte">
                      <TemplateText label="Texte" rows={7} value={t.body} onChange={(body) => patch({ body })} />
                    </Group>
                    <Check label="Note interne" hint="Insérée comme note, jamais envoyée au demandeur" checked={!!t.internal} onChange={(x) => patch({ internal: x || undefined })} />
                    <Group label="Types de tickets">
                      <Multi value={t.types} options={liveTypes(model.types.types)} empty="Tous" onChange={(types) => patch({ types })} />
                    </Group>
                  </>
                )}
              />
            )}
          </Panel>
        )
      }}
    </DocPage>
  )
}

// ---------- Règles ----------

export function RulesEditor() {
  const { model } = useConfig()
  const [journal, setJournal] = useState<string | null>(null)
  return (
    <DocPage<RulesDoc> domain="rules" title="Règles" hint="Quand… si… alors… Exécutées dans l’ordre de la liste.">
      {(doc, set, { d, sel, select, ro }) => {
        const saved = keysOf((d.server!.published as RulesDoc | null)?.rules)
        return (
          <>
            <Panel>
              <ItemList<Rule>
                items={doc.rules}
                plain
                onChange={(rules) => set({ ...doc, rules }, { merge: 'rules' })}
                what="une règle"
                newLabel="Nouvelle règle"
                disabled={ro}
                saved={saved}
                selected={sel}
                onSelect={(k) => {
                  select(k)
                  setJournal(null)
                }}
                create={(label, key) => ({ key, label, enabled: true, trigger: { event: 'created' }, actions: [{ kind: 'note', body: '' }] })}
                badge={(r) => !r.enabled && <Badge>en pause</Badge>}
                editor={(r, patch) => (
                  <>
                    <Check label="Active" checked={r.enabled} onChange={(enabled) => patch({ enabled })} />
                    <Group label="Quand">
                      <TriggerEditor t={r.trigger} onChange={(trigger) => patch({ trigger })} />
                    </Group>
                    <Group label="Pour les types">
                      <Multi value={r.types} options={liveTypes(model.types.types)} empty="Tous" onChange={(types) => patch({ types })} />
                    </Group>
                    <Group label="Si">
                      <CondEditor value={r.when} onChange={(when) => patch({ when })} empty="À chaque fois." />
                    </Group>
                    <Group label="Alors">
                      <ActionsEditor value={r.actions} onChange={(l) => patch({ actions: l ?? [] })} />
                    </Group>
                    <Check label="Ne pas essayer les règles suivantes" hint="Si celle-ci s’applique" checked={!!r.stop} onChange={(x) => patch({ stop: x || undefined })} />
                    {saved.has(r.key) && (
                      <div>
                        <button type="button" className="link-btn small" onClick={() => setJournal(journal === r.key ? null : r.key)}>
                          {journal === r.key ? 'Masquer' : 'Voir'} les dernières exécutions
                        </button>
                        {journal === r.key && <Journal rule={r.key} />}
                      </div>
                    )}
                  </>
                )}
              />
            </Panel>
            <Panel title="Garde-fou">
              <fieldset className="plain-set" disabled={ro}>
                <Field label="Exécutions au plus, par ticket et par heure" hint="Au-delà, les règles s’arrêtent sur ce ticket et le journal le dit. Une règle ne peut pas non plus en déclencher une autre plus de 5 fois de suite.">
                  <Num min={1} max={500} value={doc.hourly_cap} onChange={(hourly_cap) => set({ ...doc, hourly_cap }, { merge: 'cap' })} />
                </Field>
              </fieldset>
            </Panel>
          </>
        )
      }}
    </DocPage>
  )
}

function TriggerEditor({ t, onChange }: { t: Trigger; onChange: (t: Trigger) => void }) {
  const c = useConfig()
  const start: Record<string, Partial<Trigger>> = { field_changed: { field: 'priority' }, delay: { since: 'requester_reply', hours: 72 }, sla: { pct: 100 } }
  const pcts = [...new Set([...c.model.sla.policies.flatMap((p) => (p.thresholds ?? []).map((x) => x.pct)), 100, ...(t.pct ? [t.pct] : [])])].sort((a, b) => a - b)
  return (
    <div className="form-grid">
      <Select aria-label="Déclencheur" value={t.event} onChange={(e) => onChange({ event: e.target.value, ...start[e.target.value] })} options={c.refs.events.map((k) => ({ value: k, label: eventLabel[k] ?? k }))} />
      {t.event === 'field_changed' && <Select aria-label="Champ surveillé" value={t.field} onChange={(e) => onChange({ ...t, field: e.target.value })} options={factOpts(c)} />}
      {t.event === 'commented' && (
        <>
          <Select aria-label="Sorte de commentaire" value={t.kind ?? ''} onChange={(e) => onChange({ ...t, kind: e.target.value || undefined })} options={[none('Public ou interne'), { value: 'public', label: 'Public' }, { value: 'internal', label: 'Interne' }]} />
          <Select aria-label="Auteur" value={t.by ?? ''} onChange={(e) => onChange({ ...t, by: e.target.value || undefined })} options={[none('De n’importe qui'), { value: 'requester', label: 'Du demandeur' }, { value: 'agent', label: 'D’un technicien' }]} />
        </>
      )}
      {t.event === 'delay' && (
        <>
          <Field label="Heures écoulées">
            <Num min={1} max={8760} value={t.hours} onChange={(hours) => onChange({ ...t, hours })} />
          </Field>
          <Field label="Depuis">
            <Select value={t.since} onChange={(e) => onChange({ ...t, since: e.target.value })} options={Object.entries(sinceLabel).map(([value, label]) => ({ value, label }))} />
          </Field>
        </>
      )}
      {t.event === 'sla' && (
        <>
          <Field label="Compteur">
            <Select value={t.counter ?? ''} onChange={(e) => onChange({ ...t, counter: e.target.value || undefined })} options={[none('N’importe lequel'), ...opts(c.model.sla.counters, t.counter)]} />
          </Field>
          <Field label="Seuil" hint="Les seuils surveillés se règlent dans les politiques SLA">
            <Select value={String(t.pct ?? 100)} onChange={(e) => onChange({ ...t, pct: Number(e.target.value) })} options={pcts.map((p) => ({ value: String(p), label: p === 100 ? '100 % (dépassement)' : `${p} %` }))} />
          </Field>
        </>
      )}
    </div>
  )
}

function Journal({ rule }: { rule: string }) {
  const r = useApi<any[]>(`/api/ticket-rule-runs?source=rule&rule=${encodeURIComponent(rule)}`)
  if (r.error) return <p className="muted small">Journal illisible : il faut aussi le droit de voir les tickets.</p>
  if (!r.data) return <Loading />
  if (!r.data.length) return <Empty title="Aucune exécution pour l’instant" />
  return (
    <ul className="facts small journal">
      {r.data.slice(0, 50).map((x) => (
        <li key={x.id}>
          <div className="row">
            <TicketLink id={x.ticket_id} ref={x.ref} title={x.title} />
            <span className="muted">{ago(x.ts)}</span>
            {x.error && <Badge tone="bad">échec</Badge>}
          </div>
          <div className="muted">
            {(x.actions ?? []).map((a: any) => `${a.label || (actionLabel[a.kind] ?? a.kind)}${a.ok ? '' : ` : ${a.detail || 'échec'}`}`).join(' · ')}
            {x.run_as && ` — avec les droits de ${x.run_as}`}
          </div>
          {x.error && <div>{x.error}</div>}
        </li>
      ))}
    </ul>
  )
}

