import { useEffect, useState } from 'react'
import { api } from '@/lib/api'
import { Button, Field, Input, Modal, Select, Textarea, useAction } from '@/components/ui'
import { categoryOptions, categoryPath, CIPicker, ContactPicker, itemOptions, levelOptions, matrixPriority, useTicketConfig, useTicketUsers } from '@/components/itsm'
import { blank, CustomFields, layoutFields } from '@/components/fields'
import { TagPicker, useFieldPickers } from './parts'

/** Sources posées par Régie : jamais choisies à la saisie. */
const reserved = ['portal', 'alert', 'catalog', 'updatepolicy', 'rule', 'api', 'console']

/** Création d'un ticket : types, champs et listes viennent de la configuration. */
export function NewTicket({ type: initialType, ciId, requesterId, machineId, onClose, onCreated }: {
  type?: string
  ciId?: string | null
  requesterId?: string | null
  machineId?: string
  onClose: () => void
  onCreated: (t: any) => void
}) {
  const cfg = useTicketConfig()
  const users = useTicketUsers()
  const [type, setType] = useState(initialType ?? '')
  const [v, setV] = useState<any>({ title: '', description: '', impact: '', urgency: '', category: '', source: '', tags: [], queue_id: '', assignee_id: '', change_type: '', risk: 'medium', justification: '', impl_plan: '', backout_plan: '', test_plan: '', planned_start: '', planned_end: '' })
  const [requester, setRequester] = useState<{ id: string; name: string } | null>(null)
  const [cis, setCis] = useState<{ id: string; name: string }[]>([])
  const [custom, setCustom] = useState<Record<string, any>>({})
  const pickers = useFieldPickers()
  const { run, busy } = useAction()
  const set = (k: string, x: any) => setV((o: any) => ({ ...o, [k]: x }))

  useEffect(() => {
    if (ciId) api.get(`/api/cmdb/cis/${ciId}`).then((r) => setCis([{ id: r.ci.id, name: r.ci.name }])).catch(() => {})
    if (requesterId) api.get(`/api/cmdb/contacts/${requesterId}`).then((r) => setRequester({ id: r.contact.id, name: r.contact.name })).catch(() => {})
  }, [ciId, requesterId])

  const types = (cfg?.types ?? []).filter((t) => t.active && !t.archived)
  const typ = types.find((t) => t.key === type) ?? types[0]
  const isChange = !!typ?.planned
  const variants = (typ?.variants ?? []).filter((x) => !x.template_only)
  const variant = variants.find((x) => x.key === v.change_type) ?? variants.find((x) => x.key === typ?.default_variant) ?? variants[0]
  // Comme en 1.5, un ticket saisi par un technicien part du niveau le plus bas.
  const lowest = (l?: { value: number; archived?: boolean }[]) => String(Math.max(0, ...(l ?? []).filter((x) => !x.archived).map((x) => x.value)))
  const impact = v.impact || lowest(cfg?.impacts)
  const urgency = v.urgency || lowest(cfg?.urgencies)
  const prio = matrixPriority(cfg, typ?.key ?? '', Number(impact), Number(urgency))
  const path = categoryPath(cfg?.categories ?? [], v.category)
  const facts: Record<string, any> = { type: typ?.key, variant: variant?.key, category: path, impact: Number(impact), urgency: Number(urgency), priority: prio?.key, title: v.title, description: v.description, text: `${v.title}\n${v.description}`, tags: v.tags, risk: isChange ? v.risk : '', requester_name: requester?.name, ci: cis.map((c) => c.name), source: v.source || 'console' }
  for (const f of cfg?.fields ?? []) facts[`cf.${f.key}`] = custom[f.key] ?? f.default
  // Une pièce jointe suppose un ticket déjà créé : ces champs se remplissent sur la fiche.
  const groups = cfg && typ ? layoutFields(cfg, typ.key, path, facts).map((g) => ({ ...g, fields: g.fields.filter((f) => f.type !== 'file') })).filter((g) => g.fields.length) : []
  const missing = groups.flatMap((g) => g.fields).find((f) => f.required && f.type !== 'bool' && blank(custom[f.key] ?? f.default))
  const sources = (cfg?.sources ?? []).filter((x) => !x.archived && !reserved.includes(x.key))

  const submit = () =>
    run(async () => {
      const body: any = {
        type: typ!.key,
        title: v.title,
        description: v.description,
        impact: Number(impact),
        urgency: Number(urgency),
        category: v.category,
        requester_contact_id: requester?.id ?? null,
        queue_id: v.queue_id || null,
        assignee_id: v.assignee_id || null,
        ci_ids: cis.map((c) => c.id),
        machine_ids: machineId ? [machineId] : [],
        change_type: variant?.key ?? '',
        tags: v.tags,
        source: v.source,
        custom: Object.fromEntries(groups.flatMap((g) => g.fields).map((f) => [f.key, custom[f.key] ?? f.default]).filter(([, x]) => !blank(x))),
      }
      if (isChange) {
        Object.assign(body, {
          risk: v.risk,
          justification: v.justification,
          impl_plan: v.impl_plan,
          backout_plan: v.backout_plan,
          test_plan: v.test_plan,
          planned_start: v.planned_start ? new Date(v.planned_start).toISOString() : null,
          planned_end: v.planned_end ? new Date(v.planned_end).toISOString() : null,
        })
      }
      const t = await api.post('/api/tickets', body)
      onCreated(t)
      onClose()
    }, 'Ticket créé')

  return (
    <Modal
      title="Nouveau ticket"
      size="lg"
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Annuler
          </Button>
          <Button variant="primary" busy={busy} disabled={!typ || !v.title.trim() || !!missing} title={missing ? `Champ obligatoire : ${missing.label}` : undefined} onClick={submit}>
            Créer
          </Button>
        </>
      }
    >
      <div className="form-grid">
        <Field label="Type">
          <Select
            value={typ?.key ?? ''}
            onChange={(e) => setType(e.target.value)}
            options={types.map((t) => ({ value: t.key, label: t.description ? `${t.label} — ${t.description}` : t.label }))}
          />
        </Field>
        <Field label="Catégorie">
          <Select value={v.category} onChange={(e) => set('category', e.target.value)} options={categoryOptions(cfg, typ?.key)} />
        </Field>
        <Field label="Titre" wide>
          <Input value={v.title} onChange={(e) => set('title', e.target.value)} autoFocus maxLength={200} />
        </Field>
        <Field label="Description" wide>
          <Textarea rows={5} value={v.description} onChange={(e) => set('description', e.target.value)} />
        </Field>
        {!isChange && (
          <>
            <Field label="Impact">
              <Select value={impact} onChange={(e) => set('impact', e.target.value)} options={levelOptions(cfg?.impacts)} />
            </Field>
            <Field label="Urgence" hint={prio ? `Priorité calculée : ${prio.label}` : undefined}>
              <Select value={urgency} onChange={(e) => set('urgency', e.target.value)} options={levelOptions(cfg?.urgencies)} />
            </Field>
            <Field label="Demandeur">
              <ContactPicker value={requester} onChange={setRequester} />
            </Field>
          </>
        )}
        {variants.length > 0 && (
          <Field label={isChange ? 'Type de changement' : 'Variante'}>
            <Select value={variant?.key ?? ''} onChange={(e) => set('change_type', e.target.value)} options={variants.map((x) => ({ value: x.key, label: x.description ? `${x.label} — ${x.description}` : x.label }))} />
          </Field>
        )}
        {isChange && (
          <>
            <Field label="Risque">
              <Select value={v.risk} onChange={(e) => set('risk', e.target.value)} options={[{ value: 'low', label: 'Faible' }, { value: 'medium', label: 'Moyen' }, { value: 'high', label: 'Élevé' }]} />
            </Field>
            <Field label="Début prévu">
              <Input type="datetime-local" value={v.planned_start} onChange={(e) => set('planned_start', e.target.value)} />
            </Field>
            <Field label="Fin prévue">
              <Input type="datetime-local" value={v.planned_end} onChange={(e) => set('planned_end', e.target.value)} />
            </Field>
            <Field label="Justification" wide>
              <Textarea value={v.justification} onChange={(e) => set('justification', e.target.value)} />
            </Field>
            <Field label="Plan de mise en œuvre" wide>
              <Textarea value={v.impl_plan} onChange={(e) => set('impl_plan', e.target.value)} />
            </Field>
            <Field label="Plan de retour arrière" wide>
              <Textarea value={v.backout_plan} onChange={(e) => set('backout_plan', e.target.value)} />
            </Field>
            <Field label="Plan de test" wide>
              <Textarea value={v.test_plan} onChange={(e) => set('test_plan', e.target.value)} />
            </Field>
          </>
        )}
        <Field label="File">
          <Select value={v.queue_id} onChange={(e) => set('queue_id', e.target.value)} options={[{ value: '', label: 'Selon le routage' }, ...(cfg?.queues ?? []).filter((q) => !q.archived && (!q.types.length || q.types.includes(typ?.key ?? ''))).map((q) => ({ value: q.id, label: q.label }))]} />
        </Field>
        <Field label="Assigné à">
          <Select
            value={v.assignee_id}
            onChange={(e) => set('assignee_id', e.target.value)}
            options={[{ value: '', label: 'Personne' }, ...(users.data ?? []).filter((u: any) => u.can_assign).map((u: any) => ({ value: u.id, label: u.display_name || u.username }))]}
          />
        </Field>
        {sources.length > 0 && !isChange && (
          <Field label="Reçu par">
            <Select value={v.source} onChange={(e) => set('source', e.target.value)} options={itemOptions(sources, undefined, 'Saisi dans la console')} />
          </Field>
        )}
        {(cfg?.tags.some((x) => !x.archived) ?? false) && (
          <div className="field">
            <span className="field-label">Étiquettes</span>
            <TagPicker tags={v.tags} onChange={(tags) => set('tags', tags)} />
          </div>
        )}
        {groups.length > 0 && (
          <div className="field-wide">
            <CustomFields groups={groups} values={custom} onChange={(k, x) => setCustom((o) => ({ ...o, [k]: x }))} extra={pickers} />
          </div>
        )}
        <Field label="CI concernés" wide>
          <div className="stack">
            {cis.length > 0 && (
              <div className="chips">
                {cis.map((c) => (
                  <span key={c.id} className="chip">
                    {c.name}
                    <button type="button" className="icon-btn" aria-label="Retirer" onClick={() => setCis(cis.filter((x) => x.id !== c.id))}>
                      ×
                    </button>
                  </span>
                ))}
              </div>
            )}
            <CIPicker value={null} exclude={cis.map((c) => c.id)} onChange={(c) => c && setCis([...cis, c])} />
          </div>
        </Field>
      </div>
    </Modal>
  )
}
