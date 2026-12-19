// Workflows : liste, éditeur en graphe et en tableaux (même document), aperçu du demandeur.
import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { api } from '@/lib/api'
import { ColorBadge } from '@/components/itsm'
import { Badge, Button, Check, Confirm, Drawer, Empty, ErrorBox, Field, IconButton, Input, Loading, Modal, Panel, Select, Tabs } from '@/components/ui'
import { useConfig, useDoc, useUnsaved, startDoc } from './state'
import { autoLabel, categoryHelp, categoryLabel, categoryTone, purposeLabel, slug, type Status, type Transition, type Workflow } from './model'
import { addStatus, addTransition, ANY, between, removeStatus, removeTransition, renameStatus, setStatus, setTransition, startsFrom, toggleCell } from './graph'
import { ColorPick, Group, Multi, names, none, Num, opts, Sortable } from './parts'
import { ActionsEditor, ApprovalEditor, CondEditor, condText, factOpts } from './logic'
import { DocBar } from './DocBar'
import { WorkflowGraph, type Selection } from './WorkflowGraph'

const presetKeys = ['incident', 'demande', 'changement_normal', 'changement_standard', 'changement_urgent']

const blankFlow = (label: string): Workflow => ({
  label,
  statuses: [
    { key: 'nouveau', label: 'Nouveau', category: 'new', color: 'info', initial: true },
    { key: 'en_cours', label: 'En cours', category: 'open', color: 'warn' },
    { key: 'clos', label: 'Clos', category: 'closed', color: 'muted', final: true },
  ],
  transitions: [
    { key: 'prendre_en_charge', label: 'Prendre en charge', from: ['nouveau'], to: 'en_cours' },
    { key: 'clore', label: 'Clore', from: ['en_cours'], to: 'clos', required: ['resolution'] },
  ],
})

// ---------- Liste ----------

export function WorkflowList() {
  const { docs, model, usage } = useConfig()
  const unsaved = useUnsaved()
  const nav = useNavigate()
  const [create, setCreate] = useState<{ from: string } | null>(null)
  const canEdit = docs.some((d) => d.domain === 'types' && d.can_edit)
  const known = docs.filter((d) => d.domain === 'workflow')
  // Workflows commencés dans cet onglet, pas encore enregistrés.
  const fresh = [...unsaved].filter((k) => k.startsWith('workflow/')).map((k) => k.slice(9)).filter((k) => !known.some((d) => d.key === k))
  const usedBy = (key: string) => model.types.types.filter((t) => !t.archived).flatMap((t) => (t.variants?.length ? t.variants.filter((v) => v.workflow === key).map((v) => `${t.label} ${v.label.toLowerCase()}`) : t.workflow === key ? [t.label] : []))
  return (
    <div className="stack">
      <div className="docbar-head">
        <div>
          <h2>Workflows</h2>
          <p className="muted small">Les statuts par lesquels passe un ticket, et ce qui permet d’aller de l’un à l’autre.</p>
        </div>
        {canEdit && (
          <Button variant="primary" icon="plus" onClick={() => setCreate({ from: '' })}>
            Nouveau workflow
          </Button>
        )}
      </div>
      <Panel flush>
        <div className="table-wrap">
          <table className="table table-click">
            <thead>
              <tr>
                <th>Workflow</th>
                <th>Utilisé par</th>
                <th>Statuts</th>
                <th>Tickets ouverts</th>
                <th>Version</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {fresh.map((k) => (
                <tr key={k} onClick={() => nav(`/tickets/config/workflow/${k}`)}>
                  <td className="cell-main">{k}</td>
                  <td colSpan={4}>
                    <Badge tone="warn">pas encore enregistré</Badge>
                  </td>
                  <td />
                </tr>
              ))}
              {known.map((d) => {
                const w = model.workflow[d.key]
                const by = usedBy(d.key)
                return (
                  <tr key={d.key} onClick={() => nav(`/tickets/config/workflow/${d.key}`)}>
                    <td>
                      <button type="button" className="link-btn cell-main" onClick={() => nav(`/tickets/config/workflow/${d.key}`)}>
                        {d.label}
                      </button>
                      {w?.description && <div className="cell-sub">{w.description}</div>}
                    </td>
                    <td>{by.length ? by.join(', ') : <span className="muted">aucun type</span>}</td>
                    <td>{w?.statuses.length}</td>
                    <td>{usage.workflow?.[d.key]?.open ?? 0}</td>
                    <td>
                      <span className="row">
                        {d.version ? `v${d.version}` : 'jamais publié'}
                        {d.draft_rev > 0 && <Badge tone="info">brouillon</Badge>}
                      </span>
                    </td>
                    <td onClick={(e) => e.stopPropagation()}>{canEdit && <IconButton icon="copy" label={`Dupliquer ${d.label}`} onClick={() => setCreate({ from: d.key })} />}</td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      </Panel>
      {create && <CreateFlow from={create.from} taken={[...known.map((d) => d.key), ...fresh]} onClose={() => setCreate(null)} />}
    </div>
  )
}

function CreateFlow({ from, taken, onClose }: { from: string; taken: string[]; onClose: () => void }) {
  const { model } = useConfig()
  const nav = useNavigate()
  const [base, setBase] = useState(from)
  const [label, setLabel] = useState(from ? `${model.workflow[from]?.label} (copie)` : '')
  const create = () => {
    const key = slug(label, taken)
    startDoc('workflow', key, base ? { ...structuredClone(model.workflow[base]), label } : blankFlow(label))
    nav(`/tickets/config/workflow/${key}`)
  }
  return (
    <Modal
      title="Nouveau workflow"
      size="sm"
      onClose={onClose}
      footer={
        <Button variant="primary" disabled={!label.trim()} onClick={create}>
          Créer
        </Button>
      }
    >
      <div className="stack">
        <Field label="Nom">
          <Input autoFocus value={label} onChange={(e) => setLabel(e.target.value)} placeholder="Réparation de matériel" />
        </Field>
        <Field label="À partir de">
          <Select value={base} onChange={(e) => setBase(e.target.value)} options={[none('Un modèle simple : nouveau, en cours, clos'), ...Object.entries(model.workflow).map(([value, w]) => ({ value, label: `Une copie de « ${w.label} »` }))]} />
        </Field>
      </div>
    </Modal>
  )
}

// ---------- Éditeur ----------

type View = 'graph' | 'table' | 'public'

export function WorkflowEditor({ k }: { k: string }) {
  const d = useDoc<Workflow>('workflow', k)
  const { usage } = useConfig()
  const nav = useNavigate()
  const [view, setView] = useState<View>(() => (window.innerWidth < 900 ? 'table' : 'graph'))
  const [sel, setSel] = useState<Selection>(null)
  const [retire, setRetire] = useState(false)
  if (!d.doc || !d.server) return d.error ? <ErrorBox error={d.error} onRetry={d.reload} /> : <Loading />
  const w = d.doc
  const published: Workflow | null = d.server.published
  const set = (next: Workflow, merge?: string) => d.set(next, { merge })
  const use = (s: string) => usage.status?.[`${k}/${s}`]
  const status = w.statuses.find((s) => s.key === sel?.status)
  const transition = w.transitions.find((t) => t.key === sel?.transition)
  const newStatus = () => {
    const r = addStatus(w, 'Nouveau statut', 'open')
    set(r.w)
    setSel({ status: r.key })
  }
  const connect = (from: string, to: string) => {
    const r = addTransition(w, from, to)
    set(r.w)
    setSel({ transition: r.key })
  }
  return (
    <div className="stack">
      <button type="button" className="link-btn small" style={{ alignSelf: 'flex-start' }} onClick={() => nav('/tickets/config/workflow')}>
        ← Tous les workflows
      </button>
      <DocBar
        d={d}
        title={w.label || k}
        preset={presetKeys.includes(k)}
        onPick={(i) => {
          if (w.statuses.some((s) => s.key === i.item)) setSel({ status: i.item })
          else if (w.transitions.some((t) => t.key === i.item)) setSel({ transition: i.item })
        }}
      />
      <fieldset className="plain-set" disabled={!d.canEdit}>
        <div className="form-grid">
          <Field label="Nom">
            <Input value={w.label} onChange={(e) => set({ ...w, label: e.target.value }, 'label')} />
          </Field>
          <Field label="Description">
            <Input value={w.description ?? ''} onChange={(e) => set({ ...w, description: e.target.value || undefined }, 'desc')} />
          </Field>
        </div>
      </fieldset>
      <div className="row wf-head">
        <Tabs<View> tabs={[{ id: 'graph', label: 'Graphe' }, { id: 'table', label: 'Tableaux' }, { id: 'public', label: 'Vu par le demandeur' }]} value={view} onChange={setView} />
        {d.canEdit && (
          <Button icon="plus" onClick={newStatus}>
            Ajouter un statut
          </Button>
        )}
      </div>
      {view === 'graph' && <WorkflowGraph w={w} usage={use} sel={sel} onSelect={setSel} editable={d.canEdit} onConnect={connect} onLayout={(layout) => set({ ...w, layout }, 'layout')} />}
      {view === 'table' && <WorkflowTable w={w} set={set} sel={sel} onSelect={setSel} usage={use} editable={d.canEdit} />}
      {view === 'public' && <RequesterView w={w} />}
      {d.server.version > 0 && d.canEdit && (
        <div>
          <Button variant="ghost" icon="trash" onClick={() => setRetire(true)}>
            Retirer ce workflow
          </Button>
        </div>
      )}
      {status && (
        <Drawer title={status.label || status.key} subtitle="Statut" onClose={() => setSel(null)}>
          <StatusForm
            key={status.key}
            w={w}
            s={status}
            isNew={!published?.statuses.some((s) => s.key === status.key)}
            editable={d.canEdit}
            open={use(status.key)?.open ?? 0}
            set={(next, key) => {
              set(next, `status:${status.key}`)
              if (key !== undefined) setSel(key ? { status: key } : null)
            }}
            onTransition={(t) => setSel({ transition: t })}
          />
        </Drawer>
      )}
      {transition && (
        <Drawer title={transition.label || transition.key} subtitle="Transition" onClose={() => setSel(null)}>
          <TransitionForm
            w={w}
            t={transition}
            isNew={!published?.transitions.some((t) => t.key === transition.key)}
            editable={d.canEdit}
            set={(next, key) => {
              set(next, 'transition')
              if (key !== undefined) setSel(key ? { transition: key } : null)
            }}
          />
        </Drawer>
      )}
      {retire && (
        <Confirm title={`Retirer « ${w.label} »`} danger confirmLabel="Retirer" onClose={() => setRetire(false)} onConfirm={() => api.del(`/api/ticket-config/docs/workflow/${k}`).then(() => nav('/tickets/config/workflow'))}>
          Aucun type ne doit plus l’utiliser. Les tickets qui le suivent déjà gardent leur version jusqu’à leur clôture.
        </Confirm>
      )}
    </div>
  )
}

// ---------- Réglages d'un statut ----------

function StatusForm({ w, s, isNew, editable, open, set, onTransition }: { w: Workflow; s: Status; isNew: boolean; editable: boolean; open: number; set: (w: Workflow, select?: string) => void; onTransition: (key: string) => void }) {
  const { model } = useConfig()
  const patch = (p: Partial<Status>) => set(setStatus(w, s.key, p))
  const out = w.transitions.filter((t) => startsFrom(t, s))
  const others = w.statuses.filter((x) => x.key !== s.key).map((x) => ({ value: x.key, label: x.label }))
  return (
    <fieldset className="plain-set stack" disabled={!editable}>
      <Field label="Libellé">
        <Input
          value={s.label}
          onChange={(e) => {
            const label = e.target.value
            if (!isNew) return patch({ label })
            const key = slug(label, w.statuses.filter((x) => x.key !== s.key).map((x) => x.key))
            set(setStatus(renameStatus(w, s.key, key), key, { label }), key)
          }}
        />
      </Field>
      <Field label="Libellé vu par le demandeur" hint="Vide : le même">
        <Input value={s.public ?? ''} placeholder={s.label} onChange={(e) => patch({ public: e.target.value || undefined })} />
      </Field>
      <Field label="Catégorie d’état" hint={`${categoryHelp[s.category] ?? ''}. SLA, tableau, rapports et portail raisonnent sur cette catégorie.`}>
        <Select value={s.category} onChange={(e) => patch({ category: e.target.value, final: e.target.value === 'closed' ? s.final : undefined })} options={Object.entries(categoryLabel).map(([value, label]) => ({ value, label }))} />
      </Field>
      <Group label="Couleur">
        <ColorPick value={s.color} onChange={(color) => patch({ color })} />
      </Group>
      <Check label="Statut de départ" hint="Celui des nouveaux tickets" checked={!!s.initial} onChange={(x) => x && patch({ initial: true })} />
      <Check label="Statut final" hint="Le ticket est terminé (catégorie Clos)" checked={!!s.final} onChange={(x) => patch({ final: x || undefined, ...(x ? { category: 'closed' } : {}) })} />
      <Group label="Compteurs SLA en pause dans ce statut">
        <Multi value={s.pause} empty="Aucun" options={[{ value: '*', label: 'Tous les compteurs' }, ...opts(model.sla.counters)]} onChange={(pause) => patch({ pause })} />
      </Group>
      <Field label="Colonne du tableau" hint="Plusieurs statuts peuvent partager une colonne, quand le tableau suit ce workflow">
        <Input value={s.kanban ?? ''} placeholder={s.label} onChange={(e) => patch({ kanban: e.target.value || undefined })} />
      </Field>
      <Field label="Rôle pour les automatismes de Régie" hint="Repère de la politique de mise à jour et du CAB">
        <Select value={s.purpose ?? ''} onChange={(e) => patch({ purpose: e.target.value || undefined })} options={Object.entries(purposeLabel).map(([value, label]) => ({ value, label }))} />
      </Field>
      <Check
        label="Attend une approbation"
        hint="Le ticket reste ici jusqu’à la décision"
        checked={!!s.approval}
        onChange={(x) => patch(x ? { approval: { steps: [{ label: 'Approbation', approvers: [], rule: 'one', veto: true }] }, purpose: s.purpose || 'approval' } : { approval: undefined, purpose: s.purpose === 'approval' ? undefined : s.purpose })}
      />
      {s.approval && <ApprovalEditor value={s.approval} onChange={(approval) => patch({ approval })} outcomes={{ statuses: others, approved: true }} />}
      <Group label="Transitions au départ de ce statut">
        <ul className="list-plain small">
          {out.map((t) => (
            <li key={t.key}>
              <button type="button" className="link-btn" onClick={() => onTransition(t.key)}>
                {t.label}
              </button>{' '}
              <span className="muted">
                → {w.statuses.find((x) => x.key === t.to)?.label ?? t.to}
                {t.menu && ' (menu)'}
              </span>
            </li>
          ))}
          {!out.length && <li className="muted">{s.final || s.approval ? 'Aucune.' : 'Aucune : un ticket resterait bloqué ici.'}</li>}
        </ul>
      </Group>
      <p className="muted small">
        Clé : <code>{s.key}</code>
        {open > 0 && ` · ${open} ticket(s) ouvert(s) ici ; ils gardent leur version du workflow.`}
      </p>
      <div>
        <Button variant="danger" icon="trash" onClick={() => set(removeStatus(w, s.key), '')}>
          Retirer ce statut
        </Button>
      </div>
    </fieldset>
  )
}

// ---------- Réglages d'une transition ----------

const requirable = ['resolution', 'closure_code', 'category', 'assignee', 'queue', 'ci', 'requester', 'hold_reason', 'reject_reason', 'risk', 'window', 'impl_plan', 'backout_plan', 'test_plan', 'justification', 'review', 'review_result']

function TransitionForm({ w, t, isNew, editable, set }: { w: Workflow; t: Transition; isNew: boolean; editable: boolean; set: (w: Workflow, select?: string) => void }) {
  const c = useConfig()
  const { refs } = c
  const patch = (p: Partial<Transition>) => set(setTransition(w, t.key, p))
  const roles = t.roles ?? {}
  const setRoles = (p: Partial<typeof roles>) => {
    const r = Object.fromEntries(Object.entries({ ...roles, ...p }).filter(([, v]) => (Array.isArray(v) ? v.length : v)))
    patch({ roles: Object.keys(r).length ? r : undefined })
  }
  const statuses = w.statuses.map((s) => ({ value: s.key, label: s.label }))
  const fields = factOpts(c).filter((f) => requirable.includes(f.value) || f.value.startsWith('cf.'))
  const delay = t.auto?.find((a) => a.event === 'delay')
  const anyone = !Object.keys(roles).length
  return (
    <fieldset className="plain-set stack" disabled={!editable}>
      <Field label="Libellé du bouton">
        <Input
          value={t.label}
          onChange={(e) => {
            const label = e.target.value
            if (!isNew) return patch({ label })
            const key = slug(label, w.transitions.filter((x) => x.key !== t.key).map((x) => x.key))
            set(setTransition(w, t.key, { label, key }), key)
          }}
        />
      </Field>
      <Group label="Depuis">
        <Multi value={t.from} options={[{ value: ANY, label: 'Tout statut (sauf en approbation)' }, ...statuses]} onChange={(from) => patch({ from: from ?? [] })} />
      </Group>
      <Field label="Vers">
        <Select value={t.to} onChange={(e) => patch({ to: e.target.value })} options={statuses} />
      </Field>
      <Group label="Présentation">
        <Check label="Dans le menu « Autre statut » plutôt qu’en bouton" checked={!!t.menu} onChange={(menu) => patch({ menu: menu || undefined })} />
        <Check label="Automatique seulement, jamais proposée" checked={!!t.auto_only} onChange={(x) => patch({ auto_only: x || undefined })} />
      </Group>
      <Group label="Qui peut la déclencher" hint={anyone ? 'Toute personne pouvant modifier les tickets' : 'Une seule de ces qualités suffit'}>
        <Check label="L’assigné" checked={!!roles.assignee} onChange={(assignee) => setRoles({ assignee })} />
        <Check label="Les membres de la file" checked={!!roles.queue_members} onChange={(queue_members) => setRoles({ queue_members })} />
        <Check label="Les approbateurs" checked={!!roles.approvers} onChange={(approvers) => setRoles({ approvers })} />
        <Check label="Le demandeur, depuis le portail" checked={!!roles.requester} onChange={(requester) => setRoles({ requester })} />
        <Multi value={roles.roles} options={names(refs.role)} placeholder="Un rôle de Régie…" onChange={(l) => setRoles({ roles: l })} />
      </Group>
      <Group label="Conditions">
        <CondEditor value={t.conditions} onChange={(conditions) => patch({ conditions })} empty="Toujours possible." />
        {t.conditions && (
          <>
            <Input aria-label="Raison affichée si ce n’est pas possible" placeholder={`Raison affichée (par défaut : ${condText(c, t.conditions)})`} value={t.unmet_message ?? ''} onChange={(e) => patch({ unmet_message: e.target.value || undefined })} />
            <Check label="Masquer le bouton au lieu de le griser" checked={!!t.hide_unmet} onChange={(x) => patch({ hide_unmet: x || undefined })} />
          </>
        )}
      </Group>
      <Group label="Champs obligatoires" hint="Demandés dans une fenêtre s’ils sont vides">
        <Multi value={t.required} options={fields} empty="Aucun" onChange={(required) => patch({ required })} />
      </Group>
      <Group label="Se déclenche aussi toute seule quand">
        <Multi
          value={t.auto?.map((a) => a.event)}
          options={Object.entries(autoLabel).map(([value, label]) => ({ value, label }))}
          empty="Jamais"
          onChange={(l) => patch({ auto: l?.map((event) => t.auto?.find((a) => a.event === event) ?? { event, ...(event === 'delay' ? { hours: 24 } : {}) }) })}
        />
        {delay && (
          <label className="row small">
            Après
            <Num aria-label="Heures dans le statut" min={1} max={8760} style={{ width: 90 }} value={delay.hours} onChange={(hours) => patch({ auto: t.auto!.map((a) => (a.event === 'delay' ? { ...a, hours } : a)) })} />
            heures dans le statut
          </label>
        )}
      </Group>
      <Group label="Actions après le passage">
        <ActionsEditor value={t.actions} workflow={w} onChange={(actions) => patch({ actions })} />
      </Group>
      <Check label="Demande une approbation" hint="Le statut ne change qu’après l’accord" checked={!!t.approval} onChange={(x) => patch({ approval: x ? { steps: [{ label: 'Approbation', approvers: [], rule: 'one', veto: true }] } : undefined })} />
      {t.approval && <ApprovalEditor value={t.approval} onChange={(approval) => patch({ approval })} outcomes={{ statuses, approved: false }} />}
      <p className="muted small">
        Clé : <code>{t.key}</code>
      </p>
      <div>
        <Button variant="danger" icon="trash" onClick={() => set(removeTransition(w, t.key), '')}>
          Retirer cette transition
        </Button>
      </div>
    </fieldset>
  )
}

// ---------- Tableaux ----------

function WorkflowTable({ w, set, sel, onSelect, usage, editable }: { w: Workflow; set: (w: Workflow, merge?: string) => void; sel: Selection; onSelect: (s: Selection) => void; usage: (s: string) => { open: number } | undefined; editable: boolean }) {
  const label = (k: string) => (k === ANY ? 'tout statut' : (w.statuses.find((s) => s.key === k)?.label ?? k))
  return (
    <div className="stack">
      <Panel title="Statuts">
        <Sortable
          items={w.statuses}
          disabled={!editable}
          rowKey={(s) => s.key}
          onChange={(statuses) => set({ ...w, statuses })}
          render={(s) => (
            <button type="button" className={`wf-row ${sel?.status === s.key ? 'active' : ''}`} onClick={() => onSelect({ status: s.key })}>
              <ColorBadge color={s.color || categoryTone[s.category]}>{s.label || s.key}</ColorBadge>
              <span className="muted small">{categoryLabel[s.category]}</span>
              <span className="small">
                {[s.initial && 'départ', s.final && 'fin', s.approval && 'approbation', s.pause?.length && 'SLA en pause', s.public && `demandeur : « ${s.public} »`].filter(Boolean).join(' · ')}
              </span>
              {!!usage(s.key)?.open && <Badge tone="info">{usage(s.key)!.open} ouvert(s)</Badge>}
            </button>
          )}
        />
      </Panel>
      <Panel title="De → vers">
        {w.statuses.length > 1 ? (
          <div className="table-wrap">
            <table className="table wf-matrix">
              <thead>
                <tr>
                  <th scope="col">De ↓ vers →</th>
                  {w.statuses.map((s) => (
                    <th key={s.key} scope="col">
                      {s.label}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {w.statuses.map((from) => (
                  <tr key={from.key}>
                    <th scope="row">{from.label}</th>
                    {w.statuses.map((to) => {
                      if (from.key === to.key) return <td key={to.key} className="wf-self" />
                      const l = between(w, from.key, to.key)
                      const any = l.some((t) => t.from.includes(ANY))
                      return (
                        <td key={to.key}>
                          <div className="wf-cell">
                            <input
                              type="checkbox"
                              aria-label={`De ${from.label} vers ${to.label}`}
                              checked={l.length > 0}
                              disabled={!editable || any}
                              title={any ? 'Possible depuis tout statut : réglez la transition elle-même' : undefined}
                              onChange={() => {
                                const r = toggleCell(w, from.key, to.key)
                                set(r.w)
                                if (r.key) onSelect({ transition: r.key })
                              }}
                            />
                            {l.map((t) => (
                              <button key={t.key} type="button" className={`link-btn small ${t.menu ? 'muted' : ''}`} onClick={() => onSelect({ transition: t.key })}>
                                {t.label}
                              </button>
                            ))}
                          </div>
                        </td>
                      )
                    })}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : (
          <Empty title="Ajoutez un deuxième statut pour créer des transitions" />
        )}
      </Panel>
      <Panel title="Transitions, dans l’ordre des boutons">
        <Sortable
          items={w.transitions}
          disabled={!editable}
          rowKey={(t) => t.key}
          onChange={(transitions) => set({ ...w, transitions })}
          render={(t) => (
            <button type="button" className={`wf-row ${sel?.transition === t.key ? 'active' : ''}`} onClick={() => onSelect({ transition: t.key })}>
              <strong>{t.label}</strong>
              <span className="muted small">
                {t.from.map(label).join(', ')} → {label(t.to)}
              </span>
              <span className="small">
                {[
                  t.menu && 'menu',
                  t.auto_only && 'automatique',
                  t.roles?.requester && 'demandeur',
                  t.conditions && 'conditions',
                  t.required?.length && `${t.required.length} champ(s) obligatoire(s)`,
                  t.actions?.length && `${t.actions.length} action(s)`,
                  t.approval && 'approbation',
                ]
                  .filter(Boolean)
                  .join(' · ')}
              </span>
            </button>
          )}
        />
        {!w.transitions.length && <p className="muted">Cochez une case du tableau ci-dessus pour créer une transition.</p>}
      </Panel>
    </div>
  )
}

// ---------- Vu par le demandeur ----------

function RequesterView({ w }: { w: Workflow }) {
  const { model } = useConfig()
  const fields = model.fields.fields.filter((f) => !f.archived && f.portal)
  return (
    <div className="stack">
      <p className="muted">Voici tout ce que le portail montre de ce workflow : les libellés des statuts et les boutons ouverts au demandeur. Le reste ne sort pas de la console.</p>
      <div className="preview-grid">
        {w.statuses.map((s) => {
          const buttons = w.transitions.filter((t) => t.roles?.requester && !t.auto_only && startsFrom(t, s))
          const reply = s.category === 'waiting' && w.transitions.some((t) => startsFrom(t, s) && t.auto?.some((a) => a.event === 'requester_reply'))
          return (
            <div key={s.key} className="preview-card">
              <div>
                <ColorBadge color={s.color || categoryTone[s.category]}>{s.public || s.label}</ColorBadge>
              </div>
              {reply && <p className="small">« Une réponse est attendue de votre part »</p>}
              <div className="row">
                {buttons.map((t) => (
                  <span key={t.key} className="btn btn-static">
                    {t.label}
                  </span>
                ))}
                {!buttons.length && <span className="muted small">aucun bouton</span>}
              </div>
              {s.public && s.public !== s.label && <p className="muted small">En console : {s.label}</p>}
            </div>
          )
        })}
      </div>
      <p className="muted small">
        {fields.length ? `Champs personnalisés visibles au portail : ${fields.map((f) => f.label).join(', ')}.` : 'Aucun champ personnalisé n’est visible au portail.'}
      </p>
    </div>
  )
}
